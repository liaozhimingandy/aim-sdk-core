/*
 * AIM SDK 的 JS 侧本地数据库桥（IndexedDB 实现）
 *
 * 背景：aim-core-sdk 的 wasm 版本通过 wasm/exec/executor.go 调用
 * `globalThis.<methodName>(...)`，每个数据库方法对应一个 JS 全局函数，
 * 返回值必须是一个 Promise，resolve 一个 JSON 字符串：
 *   { "errCode": 0 | 10002(not found) | 其它错误, "errMsg": "...", "data": ... }
 * 其中 data 为数组/对象时必须是「JSON 字符串」，为数值/布尔时用原始类型。
 *
 * 本文件按 aim-core-sdk/wasm/indexdb/*.go 的实际调用签名与语义实现，
 * 每个函数签名、参数顺序与 Go 侧 exec.Exec(...) 完全一致。
 */
(function (global) {
  'use strict';

  var NOT_FOUND_CODE = 10002;
  var ERROR_CODE = 10001;
  var STORE = 'kv';

  // 表名与 SDK Core SQLite 保持一致：单数、im_ 前缀、向服务端表名靠齐。
  var T = {
    users: 'im_user',
    conversations: 'im_conversation',
    messages: 'im_message',
    friends: 'im_friend',
    groups: 'im_group',
    groupMembers: 'im_group_member',
    blacks: 'im_blacklist',
    unread: 'im_conversation_unread_message',
    notifications: 'im_notification_seq',
    uploads: 'im_upload',
    sending: 'im_sending_message',
    userCommands: 'im_user_command',
    versionSync: 'im_sync_version',
    appVersions: 'im_app_sdk_version'
  };

  // 旧版本写入 IndexedDB 的表前缀；打开数据库时自动迁移到新表名，保留已有浏览器本地数据。
  var LEGACY_T = {
    local_users: 'im_user',
    local_conversations: 'im_conversation',
    local_chat_logs: 'im_message',
    local_friends: 'im_friend',
    local_groups: 'im_group',
    local_group_members: 'im_group_member',
    local_blacks: 'im_blacklist',
    local_conversation_unread_messages: 'im_conversation_unread_message',
    local_notification_seqs: 'im_notification_seq',
    local_uploads: 'im_upload',
    local_sending_messages: 'im_sending_message',
    local_user_command: 'im_user_command',
    local_sync_version: 'im_sync_version',
    local_app_sdk_version: 'im_app_sdk_version'
  };

  var state = {
    userID: '',
    dbName: '',
    db: null,
    mem: Object.create(null),
    opened: false
  };

  /* ---------------- 基础工具 ---------------- */

  function encodeData(data) {
    if (data === undefined || data === null) return '{}';
    if (typeof data === 'string' || typeof data === 'number' || typeof data === 'boolean') return data;
    return JSON.stringify(data);
  }

  function ok(data) {
    return JSON.stringify({ errCode: 0, errMsg: '', data: encodeData(data) });
  }

  function notFound() {
    return JSON.stringify({ errCode: NOT_FOUND_CODE, errMsg: 'record not found', data: '{}' });
  }

  function fail(msg) {
    return JSON.stringify({ errCode: ERROR_CODE, errMsg: String(msg || 'js bridge error'), data: '{}' });
  }

  function parse(v) {
    if (v === undefined || v === null) return undefined;
    if (typeof v === 'string') {
      try { return JSON.parse(v); } catch (e) { return undefined; }
    }
    return v;
  }

  function parseArray(v) {
    var r = parse(v);
    if (!r) return [];
    return Array.isArray(r) ? r : [r];
  }

  function num(v, def) {
    var n = typeof v === 'number' ? v : parseFloat(v);
    return isNaN(n) ? (def || 0) : n;
  }

  function tableMap(t) {
    if (!state.mem[t]) state.mem[t] = new Map();
    return state.mem[t];
  }

  function rows(t) {
    // 注意：Map.values() 是迭代器，不能用 slice.call 取（会得到空数组），必须走 Array.from
    return Array.from(tableMap(t).values());
  }

  function put(t, key, obj) {
    tableMap(t).set(key, obj);
    if (!state.db) return Promise.resolve();
    return new Promise(function (resolve) {
      try {
        var tx = state.db.transaction(STORE, 'readwrite');
        tx.objectStore(STORE).put({ k: t + '|' + key, t: t, v: obj });
        tx.oncomplete = function () { resolve(); };
        tx.onerror = function () { resolve(); };
        tx.onabort = function () { resolve(); };
      } catch (e) { resolve(); }
    });
  }

  function del(t, key) {
    tableMap(t).delete(key);
    if (!state.db) return Promise.resolve();
    return new Promise(function (resolve) {
      try {
        var tx = state.db.transaction(STORE, 'readwrite');
        tx.objectStore(STORE).delete(t + '|' + key);
        tx.oncomplete = function () { resolve(); };
        tx.onerror = function () { resolve(); };
        tx.onabort = function () { resolve(); };
      } catch (e) { resolve(); }
    });
  }

  function delWhere(t, predicate) {
    var m = tableMap(t);
    var jobs = [];
    m.forEach(function (row, key) {
      if (predicate(row, key)) jobs.push(del(t, key));
    });
    return Promise.all(jobs);
  }

  function clearTable(t) {
    var m = tableMap(t);
    var keys = Array.from(m.keys());
    m.clear();
    if (!state.db) return Promise.resolve();
    return new Promise(function (resolve) {
      try {
        var tx = state.db.transaction(STORE, 'readwrite');
        var store = tx.objectStore(STORE);
        keys.forEach(function (k) { store.delete(t + '|' + k); });
        tx.oncomplete = function () { resolve(); };
        tx.onerror = function () { resolve(); };
        tx.onabort = function () { resolve(); };
      } catch (e) { resolve(); }
    });
  }

  // 大小写不敏感的字段合并（Go 侧更新时用的字段名与存储时的 json tag 一致，但兜底处理差异）
  function mergeRow(row, patch) {
    var p = typeof patch === 'string' ? parse(patch) : patch;
    if (!p || typeof p !== 'object') return row;
    var lower = Object.create(null);
    Object.keys(row).forEach(function (k) { lower[k.toLowerCase()] = k; });
    Object.keys(p).forEach(function (k) {
      if (k.indexOf('__') === 0) return;
      var target = lower[k.toLowerCase()];
      if (target) row[target] = p[k];
      else row[k] = p[k];
    });
    return row;
  }

  function mergeInto(patch, base) {
    var out = {};
    if (base) Object.keys(base).forEach(function (k) { out[k] = base[k]; });
    return mergeRow(out, patch);
  }

  function includes(str, keyword) {
    return String(str === undefined || str === null ? '' : str).toLowerCase().indexOf(String(keyword || '').toLowerCase()) >= 0;
  }

  function byNumberDesc(field) {
    return function (a, b) { return num(b[field]) - (num(a[field]) || 0) + 0; };
  }

  function sortBy(field, desc) {
    return function (a, b) {
      var av = num(a[field], 0), bv = num(b[field], 0);
      if (av === bv) {
        var as = num(a.seq, 0), bs = num(b.seq, 0);
        if (as !== bs) return desc ? bs - as : as - bs;
        return 0;
      }
      return desc ? bv - av : av - bv;
    };
  }

  function clone(row) {
    return row ? JSON.parse(JSON.stringify(row)) : row;
  }

  /* ---------------- IndexedDB 生命周期 ---------------- */

  function openDB(dbName) {
    return new Promise(function (resolve, reject) {
      var req = global.indexedDB.open(dbName, 1);
      req.onupgradeneeded = function (ev) {
        var db = ev.target.result;
        if (!db.objectStoreNames.contains(STORE)) {
          var store = db.createObjectStore(STORE, { keyPath: 'k' });
          store.createIndex('t', 't', { unique: false });
        }
      };
      req.onsuccess = function (ev) { resolve(ev.target.result); };
      req.onerror = function (ev) { reject(ev.target.error || new Error('indexedDB open failed')); };
      req.onblocked = function () { reject(new Error('indexedDB blocked')); };
    });
  }

  function loadAll(db) {
    return new Promise(function (resolve) {
      var loaded = Object.create(null);
      try {
        var tx = db.transaction(STORE, 'readwrite');
        var store = tx.objectStore(STORE);
        var cursorReq = store.openCursor();
        cursorReq.onsuccess = function (ev) {
          var cursor = ev.target.result;
          if (!cursor) { return; }
          var rec = cursor.value;
          if (rec && rec.t && rec.v) {
            var newT = LEGACY_T[rec.t] || rec.t;
            if (newT !== rec.t) {
              // 旧表前缀迁移：写到新表 key 并删除旧记录
              try {
                store.put({ k: newT + '|' + keyOfMem(newT, rec.v), t: newT, v: rec.v });
                cursor.delete();
              } catch (e) { /* 迁移失败时仍按新表名加载到内存 */ }
            }
            if (!loaded[newT]) loaded[newT] = [];
            loaded[newT].push(rec.v);
          }
          cursor.continue();
        };
        cursorReq.onerror = function () { resolve(loaded); };
        tx.oncomplete = function () { resolve(loaded); };
        tx.onerror = function () { resolve(loaded); };
        tx.onabort = function () { resolve(loaded); };
      } catch (e) { resolve(loaded); }
    });
  }

  function resetMemory(loaded) {
    state.mem = Object.create(null);
    Object.keys(loaded || {}).forEach(function (t) {
      var m = new Map();
      (loaded[t] || []).forEach(function (v) { m.set(keyOfMem(t, v), v); });
      state.mem[t] = m;
    });
  }

  // 仅用于内存重建时确定 key；与各函数的 key 规则一致
  function keyOfMem(t, row) {
    switch (t) {
      case T.users: return row.userID;
      case T.conversations: return row.conversationID;
      case T.messages: return row.clientMsgID;
      case T.friends: return (row.ownerUserID || '') + '|' + (row.userID || '');
      case T.groups: return row.groupID;
      case T.groupMembers: return (row.groupID || '') + '|' + (row.userID || '');
      case T.blacks: return (row.ownerUserID || '') + '|' + (row.userID || '');
      case T.unread: return (row.conversationID || '') + '|' + (row.clientMsgID || '');
      case T.notifications: return row.conversationID;
      case T.uploads: return row.partHash;
      case T.sending: return (row.conversationID || '') + '|' + (row.clientMsgID || '');
      case T.userCommands: return (row.userID || '') + '|' + row.type + '|' + (row.uuid || '');
      case T.versionSync: return (row.tableName || '') + '|' + (row.entityID || '');
      case T.appVersions: return row.version;
      default: return JSON.stringify(row);
    }
  }

  // 调试用的调用统计：{ name: { calls, errors, lastError } }
  var stats = Object.create(null);
  var errorLog = [];
  var totalCalls = 0;

  function publishDiagnostics(lastName) {
    // 仅在 SDK 门面开启 debug（global.AIMDB_DEBUG=true）时才写 DOM，正式运行零开销
    if (!global.AIMDB_DEBUG) return;
    if (!global.document || !global.document.documentElement) return;
    var root = global.document.documentElement;
    root.dataset.aimdbCalls = String(totalCalls);
    root.dataset.aimdbLast = lastName;
    root.dataset.aimdbCallNames = Object.keys(stats).join(',');
    root.dataset.aimdbConv = String(state.mem[T.conversations] ? state.mem[T.conversations].size : 0);
    root.dataset.aimdbUsers = String(state.mem[T.users] ? state.mem[T.users].size : 0);
    root.dataset.aimdbErrors = JSON.stringify(errorLog.slice(-15));
  }

  function define(name, fn) {
    global[name] = function () {
      var args = Array.prototype.slice.call(arguments);
      var s = stats[name] || (stats[name] = { calls: 0, errors: 0, lastError: '' });
      s.calls += 1;
      totalCalls += 1;
      publishDiagnostics(name);
      return Promise.resolve()
        .then(function () { return fn.apply(null, args); })
        .catch(function (e) {
          s.errors += 1;
          s.lastError = e && e.message ? e.message : String(e);
          errorLog.push(name + ': ' + s.lastError);
          publishDiagnostics(name);
          if (global.console && console.error) console.error('[aim-db-bridge] ' + name + ' failed', e);
          return fail(s.lastError);
        });
    };
  }

  function requireDB(name) {
    if (!state.opened) throw new Error('database not initialized, call initDB first (' + name + ')');
  }

  /* ---------------- init / close ---------------- */

  /* ---------------- 本地账号注册表（IndexedDB + WebCrypto） ---------------------------- */

  // 账号注册表存放在独立的 aim_system 库中，记录以 AES-GCM 加密保存；
  // 数据密钥是不可导出的 CryptoKey，持久化在 keys 对象仓库里。
  var SYSTEM_DB = 'aim_system';
  var ACCOUNT_STORE = 'account_registry';
  var KEY_STORE = 'keys';
  var REGISTRY_KEY_ID = 'account_registry';
  var INDEX_KEY_ID = 'account_index';
  var REQUIRE_DB = 'aim_account_';

  state.accountID = '';
  state.dbName = '';

  function openSystemDB() {
    return new Promise(function (resolve, reject) {
      var req = global.indexedDB.open(SYSTEM_DB, 1);
      req.onupgradeneeded = function () {
        var db = req.result;
        if (!db.objectStoreNames.contains(ACCOUNT_STORE)) {
          var store = db.createObjectStore(ACCOUNT_STORE, { keyPath: 'localAccountId' });
          store.createIndex('userKey', 'userKey', { unique: true });
        }
        if (!db.objectStoreNames.contains(KEY_STORE)) {
          db.createObjectStore(KEY_STORE);
        }
      };
      req.onsuccess = function () { resolve(req.result); };
      req.onerror = function () { reject(req.target.error || new Error('open aim_system failed')); };
      req.onblocked = function () { reject(new Error('aim_system blocked by another tab')); };
    });
  }

  function txDone(tx) {
    return new Promise(function (resolve, reject) {
      tx.oncomplete = function () { resolve(); };
      tx.onerror = function () { reject(tx.error || new Error('transaction failed')); };
      tx.onabort = function () { reject(tx.error || new Error('transaction aborted')); };
    });
  }

  function getOrCreateKey(db, keyID, generate) {
    return new Promise(function (resolve, reject) {
      var read = db.transaction(KEY_STORE, 'readonly').objectStore(KEY_STORE).get(keyID);
      read.onsuccess = function () {
        if (read.result) { resolve(read.result); return; }
        var subtle = global.crypto && global.crypto.subtle;
        if (!subtle) { reject(new Error('Web Crypto API unavailable')); return; }
        generate(subtle)
          .then(function (key) {
            var tx = db.transaction(KEY_STORE, 'readwrite');
            tx.objectStore(KEY_STORE).put(key, keyID);
            return txDone(tx).then(function () { resolve(key); });
          })
          .catch(reject);
      };
      read.onerror = function () { reject(read.error || new Error('read registry key failed')); };
    });
  }

  function getRegistryKey(db) {
    return getOrCreateKey(db, REGISTRY_KEY_ID, function (subtle) {
      return subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
    });
  }

  function getIndexKey(db) {
    return getOrCreateKey(db, INDEX_KEY_ID, function (subtle) {
      return subtle.generateKey({ name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
    });
  }

  // HMAC 索引值：用于按 UserID 查找映射，但不把 UserID 明文写入注册表记录。
  function hmacUserKey(db, userID) {
    return getIndexKey(db).then(function (key) {
      var bytes = new global.TextEncoder().encode(userID);
      return global.crypto.subtle.sign('HMAC', key, bytes).then(function (sig) {
        return Array.prototype.map.call(new Uint8Array(sig), function (x) {
          return ('0' + x.toString(16)).slice(-2);
        }).join('');
      });
    });
  }

  function bufToArr(buf) { return Array.from(new Uint8Array(buf)); }

  function encryptRecord(key, obj) {
    var subtle = global.crypto.subtle;
    var iv = global.crypto.getRandomValues(new Uint8Array(12));
    var plain = new global.TextEncoder().encode(JSON.stringify(obj));
    return subtle.encrypt({ name: 'AES-GCM', iv: iv }, key, plain).then(function (ct) {
      return { v: 1, iv: bufToArr(iv), ct: bufToArr(ct) };
    });
  }

  function decryptRecord(key, rec) {
    var subtle = global.crypto.subtle;
    var iv = new Uint8Array(rec.iv);
    var ct = new Uint8Array(rec.ct);
    return subtle.decrypt({ name: 'AES-GCM', iv: iv }, key, ct).then(function (plain) {
      return JSON.parse(new global.TextDecoder().decode(plain));
    });
  }

  function legacyDatabaseName(userID) {
    // 仅用于识别改造前已存在、以 UserID 命名的旧库；不会创建新库。
    if (!global.indexedDB.databases) return Promise.resolve(null);
    return global.indexedDB.databases().then(function (list) {
      var names = (list || []).map(function (d) { return d.name; });
      var legacy = 'AIM_v3_' + userID;
      return names.indexOf(legacy) >= 0 ? legacy : null;
    }).catch(function () { return null; });
  }

  function lookupAccount(db, userKey) {
    return new Promise(function (resolve, reject) {
      var req = db.transaction(ACCOUNT_STORE, 'readonly').objectStore(ACCOUNT_STORE).index('userKey').get(userKey);
      req.onsuccess = function () { resolve(req.result || null); };
      req.onerror = function () { reject(req.error || new Error('account registry lookup failed')); };
    });
  }

  function addAccount(db, userKey, plain, key) {
    return encryptRecord(key, plain).then(function (record) {
      return new Promise(function (resolve, reject) {
        var tx = db.transaction(ACCOUNT_STORE, 'readwrite');
        var put = tx.objectStore(ACCOUNT_STORE).add({
          localAccountId: plain.localAccountId,
          userKey: userKey,
          record: record
        });
        put.onsuccess = function () { resolve(plain); };
        put.onerror = function () {
          // 唯一索引冲突：另一标签页已并发创建，回读已存在的映射。
          lookupAccount(db, userKey).then(function (row) {
            if (!row) { reject(put.error || new Error('account registry put failed')); return; }
            decryptRecord(key, row.record).then(resolve).catch(reject);
          }).catch(reject);
        };
      });
    });
  }

  function resolveAccount(userID) {
    return openSystemDB().then(function (db) {
      return Promise.all([getRegistryKey(db), hmacUserKey(db, userID)]).then(function (out) {
        var key = out[0];
        var userKey = out[1];
        return lookupAccount(db, userKey).then(function (row) {
          if (row) {
            return decryptRecord(key, row.record);
          }
          var id = (global.crypto.randomUUID ? global.crypto.randomUUID() : fallbackUUID()).toLowerCase();
          return legacyDatabaseName(userID).then(function (legacy) {
            return addAccount(db, userKey, {
              localAccountId: id,
              userId: userID,
              dbName: legacy || (REQUIRE_DB + id),
              legacyDbName: legacy || '',
              createdAt: new Date().toISOString()
            }, key);
          });
        });
      });
    });
  }

  function fallbackUUID() {
    var b = new Uint8Array(16);
    global.crypto.getRandomValues(b);
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    var hex = Array.prototype.map.call(b, function (x) { return ('0' + x.toString(16)).slice(-2); }).join('');
    return hex.slice(0, 8) + '-' + hex.slice(8, 12) + '-' + hex.slice(12, 16) + '-' + hex.slice(16, 20) + '-' + hex.slice(20);
  }

  define('initDB', function (userID, dataDir) {
    state.userID = String(userID || '');
    if (state.db) {
      try { state.db.close(); } catch (e) { /* ignore */ }
      state.db = null;
    }
    state.dbName = '';
    return resolveAccount(state.userID).then(function (account) {
      state.accountID = account.localAccountId;
      state.dbName = account.dbName;
      if (account.legacyDbName && global.console && console.info) {
        console.info('[aim-db-bridge] using legacy account database for migration compatibility');
      }
      return openDB(state.dbName).then(function (db) {
        state.db = db;
        return loadAll(db).then(function (loaded) {
          resetMemory(loaded);
          state.opened = true;
          return requestPersistence()
            .then(refreshQuota)
            .then(function () { return openOPFS(state.accountID); })
            .then(function () {
              if (!storageState.persistGranted && global.console && console.warn) {
                console.warn('[aim-db-bridge] browser did not grant persistent storage; data may be evicted under quota pressure');
              }
              return ok('');
            });
        });
      });
    });
  });

  define('close', function () {
    state.opened = false;
    if (state.db) {
      try { state.db.close(); } catch (e) { /* ignore */ }
      state.db = null;
    }
    state.mem = Object.create(null);
    return Promise.resolve(ok(''));
  });

  /* ---------------- 用户 ---------------- */

  define('getLoginUser', function (userID) {
    requireDB('getLoginUser');
    var row = tableMap(T.users).get(userID);
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('insertLoginUser', function (json) {
    requireDB('insertLoginUser');
    var row = parse(json) || {};
    if (!row.userID) throw new Error('insertLoginUser: userID is empty');
    return put(T.users, row.userID, row).then(function () { return ok(''); });
  });

  define('updateLoginUser', function (json) {
    requireDB('updateLoginUser');
    var row = parse(json) || {};
    if (!row.userID) throw new Error('updateLoginUser: userID is empty');
    var merged = mergeInto(row, tableMap(T.users).get(row.userID) || {});
    return put(T.users, merged.userID, merged).then(function () { return ok(''); });
  });

  define('updateLoginUserByMap', function (userID, patch) {
    requireDB('updateLoginUserByMap');
    var row = tableMap(T.users).get(userID);
    if (!row) return notFound();
    mergeRow(row, patch);
    return put(T.users, userID, row).then(function () { return ok(''); });
  });

  /* ---------------- 会话 ---------------- */

  function convList(filter) {
    return rows(T.conversations).filter(filter || function () { return true; });
  }

  function convSortTime(c) {
    return Math.max(num(c.latestMsgSendTime, 0), num(c.draftTextTime, 0));
  }

  function sortConversations(list) {
    return list.sort(function (a, b) {
      var ap = a.isPinned ? 0 : 1, bp = b.isPinned ? 0 : 1;
      if (ap !== bp) return ap - bp;
      return convSortTime(b) - convSortTime(a);
    });
  }

  define('getAllConversationListDB', function () {
    requireDB('getAllConversationListDB');
    var all = rows(T.conversations);
    var list = convList(function (c) { return num(c.latestMsgSendTime, 0) > 0; });
    if (global.AIMDB_DEBUG && global.document && global.document.documentElement) {
      var m = state.mem[T.conversations];
      global.document.documentElement.dataset.aimdbConvLen = String(list.length) + '/' + String(all.length);
      global.document.documentElement.dataset.aimdbDbg = JSON.stringify({
        memKeys: Object.keys(state.mem),
        convType: T.conversations,
        memSize: m ? m.size : -1,
        rowsLen: rows(T.conversations).length,
        sameRef: m === tableMap(T.conversations)
      });
    }
    return ok(sortConversations(list).map(clone));
  });

  define('getAllConversations', function () {
    requireDB('getAllConversations');
    return ok(rows(T.conversations).map(clone));
  });

  define('getHiddenConversationList', function () {
    requireDB('getHiddenConversationList');
    return ok(convList(function (c) { return num(c.latestMsgSendTime, 0) === 0; }).map(clone));
  });

  define('findAllUnreadConversationConversationID', function () {
    requireDB('findAllUnreadConversationConversationID');
    return ok(convList(function (c) { return num(c.unreadCount, 0) > 0; }).map(function (c) { return c.conversationID; }));
  });

  define('getConversation', function (conversationID) {
    requireDB('getConversation');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getConversationByUserID', function (userID) {
    requireDB('getConversationByUserID');
    var found = convList(function (c) { return c.userID === userID; })[0];
    if (!found) return notFound();
    return ok(clone(found));
  });

  define('getConversationListSplitDB', function (offset, count) {
    requireDB('getConversationListSplitDB');
    var list = sortConversations(convList(function (c) { return num(c.latestMsgSendTime, 0) > 0; }));
    var start = num(offset, 0), size = num(count, 20);
    return ok(list.slice(start, start + size).map(clone));
  });

  define('getMultipleConversationDB', function (idsJSON) {
    requireDB('getMultipleConversationDB');
    var ids = parseArray(idsJSON);
    var list = convList(function (c) { return ids.indexOf(c.conversationID) >= 0; });
    return ok(sortConversations(list).map(clone));
  });

  define('getAllConversationIDList', function () {
    requireDB('getAllConversationIDList');
    return ok(rows(T.conversations).map(function (c) { return c.conversationID; }));
  });

  define('getAllSingleConversationIDList', function () {
    requireDB('getAllSingleConversationIDList');
    return ok(convList(function (c) { return num(c.conversationType, 0) === 1; }).map(function (c) { return c.conversationID; }));
  });

  define('getTotalUnreadMsgCountDB', function () {
    requireDB('getTotalUnreadMsgCountDB');
    var total = convList(function (c) { return num(c.recvMsgOpt, 0) < 2; })
      .reduce(function (sum, c) { return sum + num(c.unreadCount, 0); }, 0);
    return ok(total);
  });

  define('conversationIfExists', function (conversationID) {
    requireDB('conversationIfExists');
    return ok(tableMap(T.conversations).has(conversationID));
  });

  define('searchConversations', function (searchParam) {
    requireDB('searchConversations');
    var list = convList(function (c) {
      return includes(c.conversationID, searchParam) || includes(c.showName, searchParam)
        || includes(c.userID, searchParam) || includes(c.groupID, searchParam);
    });
    return ok(list.map(clone));
  });

  function saveConversations(list) {
    var job = Promise.resolve();
    list.forEach(function (row) {
      if (!row || !row.conversationID) return;
      job = job.then(function () { return put(T.conversations, row.conversationID, row); });
    });
    return job;
  }

  define('insertConversation', function (json) {
    requireDB('insertConversation');
    var row = parse(json) || {};
    if (!row.conversationID) throw new Error('insertConversation: conversationID is empty');
    return put(T.conversations, row.conversationID, row).then(function () { return ok(''); });
  });

  define('batchInsertConversationList', function (json) {
    requireDB('batchInsertConversationList');
    return saveConversations(parseArray(json)).then(function () { return ok(''); });
  });

  // 上游 updateConversation 是 UPDATE 语义，行不存在时 rowsAffected=0 仍算成功；
  // 但 SDK 的 doMsgSyncByReinstalled 会直接传会话对象期望落库，所以带会话字段时补建。
  function updateConvByID(conversationID, patch, allowCreate) {
    var p = typeof patch === 'string' ? parse(patch) : patch;
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) {
      if (allowCreate && p && p.conversationType !== undefined) {
        var created = mergeInto(p, { conversationID: conversationID });
        created.conversationID = conversationID;
        return put(T.conversations, conversationID, created).then(function () { return ok(''); });
      }
      return Promise.resolve(ok(''));
    }
    mergeRow(row, p);
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  }

  define('updateConversation', function (conversationID, patch) {
    requireDB('updateConversation');
    return updateConvByID(conversationID, patch, true);
  });

  define('updateConversationForSync', function (conversationID, patch) {
    requireDB('updateConversationForSync');
    return updateConvByID(conversationID, patch, false);
  });

  define('updateColumnsConversation', function (conversationID, patch) {
    requireDB('updateColumnsConversation');
    return updateConvByID(conversationID, patch, false);
  });

  define('updateAllConversation', function () {
    requireDB('updateAllConversation');
    return ok('');
  });

  define('setMultipleConversationRecvMsgOpt', function (idsJSON, opt) {
    requireDB('setMultipleConversationRecvMsgOpt');
    var ids = parseArray(idsJSON);
    var job = Promise.resolve();
    ids.forEach(function (id) {
      job = job.then(function () { return updateConvByID(id, { recvMsgOpt: num(opt, 0) }); });
    });
    return job.then(function () { return ok(''); });
  });

  define('deleteConversation', function (conversationID) {
    requireDB('deleteConversation');
    return del(T.conversations, conversationID).then(function () { return ok(''); });
  });

  define('deleteAllConversation', function () {
    requireDB('deleteAllConversation');
    return clearTable(T.conversations).then(function () { return ok(''); });
  });

  function resetConversations(all) {
    var target = all ? rows(T.conversations) : [];
    return Promise.all(target.map(function (c) {
      c.unreadCount = 0;
      c.latestMsg = '';
      c.latestMsgSendTime = 0;
      c.draftText = '';
      c.draftTextTime = 0;
      return put(T.conversations, c.conversationID, c);
    })).then(function () { return ok(''); });
  }

  function resetOne(id, opts) {
    var row = tableMap(T.conversations).get(id);
    if (!row) return Promise.resolve(notFound());
    if (opts.unread) row.unreadCount = 0;
    if (opts.latest) { row.latestMsg = ''; row.latestMsgSendTime = 0; }
    if (opts.draft) { row.draftText = ''; row.draftTextTime = 0; }
    return put(T.conversations, id, row).then(function () { return ok(''); });
  }

  define('resetConversation', function (id) {
    requireDB('resetConversation');
    return resetOne(id, { unread: true, latest: true, draft: true });
  });

  define('resetAllConversation', function () {
    requireDB('resetAllConversation');
    return resetConversations(true);
  });

  define('clearConversation', function (id) {
    requireDB('clearConversation');
    return resetOne(id, { unread: true, draft: true });
  });

  define('clearAllConversation', function () {
    requireDB('clearAllConversation');
    return Promise.all(rows(T.conversations).map(function (c) {
      c.unreadCount = 0; c.latestMsg = ''; c.draftText = ''; c.draftTextTime = 0;
      return put(T.conversations, c.conversationID, c);
    })).then(function () { return ok(''); });
  });

  define('setConversationDraftDB', function (conversationID, draftText) {
    requireDB('setConversationDraftDB');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    var now = Date.now();
    row.draftText = draftText || '';
    row.draftTextTime = now;
    if (num(row.latestMsgSendTime, 0) === 0) row.latestMsgSendTime = now;
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  });

  define('removeConversationDraft', function (conversationID, draftText) {
    requireDB('removeConversationDraft');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    row.draftText = draftText || '';
    row.draftTextTime = 0;
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  });

  define('unPinConversation', function (conversationID, isPinned) {
    requireDB('unPinConversation');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    row.isPinned = !!num(isPinned, 0);
    if (!row.draftText) row.draftTextTime = 0;
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  });

  define('incrConversationUnreadCount', function (conversationID) {
    requireDB('incrConversationUnreadCount');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    row.unreadCount = num(row.unreadCount, 0) + 1;
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  });

  define('decrConversationUnreadCount', function (conversationID, count) {
    requireDB('decrConversationUnreadCount');
    var row = tableMap(T.conversations).get(conversationID);
    if (!row) return notFound();
    row.unreadCount = Math.max(0, num(row.unreadCount, 0) - num(count, 0));
    return put(T.conversations, conversationID, row).then(function () { return ok(''); });
  });

  define('updateOrCreateConversations', function (json) {
    requireDB('updateOrCreateConversations');
    return saveConversations(parseArray(json)).then(function () { return ok(''); });
  });

  /* ---------------- 消息 ---------------- */

  function msgRows(conversationID) {
    return rows(T.messages).filter(function (m) { return m.__conv === conversationID; });
  }

  function visible(m) { return num(m.status, 0) < 4; }

  function saveMessage(conversationID, msg) {
    var row = msg || {};
    if (!row.clientMsgID) throw new Error('message clientMsgID is empty');
    row.__conv = conversationID;
    return put(T.messages, row.clientMsgID, row).then(function () { return row; });
  }

  define('insertMessage', function (conversationID, json) {
    requireDB('insertMessage');
    return saveMessage(conversationID, parse(json) || {}).then(function () { return ok(''); });
  });

  define('batchInsertMessageList', function (conversationID, json) {
    requireDB('batchInsertMessageList');
    var list = parseArray(json);
    var job = Promise.resolve();
    list.forEach(function (m) {
      job = job.then(function () { return saveMessage(conversationID, m); });
    });
    return job.then(function () { return ok(''); });
  });

  define('getMessage', function (conversationID, clientMsgID) {
    requireDB('getMessage');
    var row = tableMap(T.messages).get(clientMsgID);
    if (!row || row.__conv !== conversationID) return notFound();
    return ok(clone(row));
  });

  function updateMsg(key, patch) {
    var row = tableMap(T.messages).get(key);
    if (!row) return Promise.resolve(notFound());
    mergeRow(row, patch);
    return put(T.messages, key, row).then(function () { return ok(''); });
  }

  define('updateMessage', function (conversationID, clientMsgID, patch) {
    requireDB('updateMessage');
    return updateMsg(clientMsgID, patch);
  });

  define('updateColumnsMessage', function (conversationID, clientMsgID, patch) {
    requireDB('updateColumnsMessage');
    return updateMsg(clientMsgID, patch);
  });

  define('updateColumnsMessageList', function (idsJSON, patch) {
    requireDB('updateColumnsMessageList');
    var ids = parseArray(idsJSON);
    return Promise.all(ids.map(function (id) { return updateMsg(id, patch); })).then(function () { return ok(''); });
  });

  define('updateMessageBySeq', function (conversationID, seq, patch) {
    requireDB('updateMessageBySeq');
    var list = msgRows(conversationID).filter(function (m) { return num(m.seq, 0) === num(seq, 0); });
    return Promise.all(list.map(function (m) { return updateMsg(m.clientMsgID, patch); })).then(function () { return ok(''); });
  });

  define('updateMessageTimeAndStatus', function (conversationID, clientMsgID, serverMsgID, sendTime, status) {
    requireDB('updateMessageTimeAndStatus');
    var row = tableMap(T.messages).get(clientMsgID);
    if (!row || num(row.seq, 0) !== 0) return ok('');
    row.serverMsgID = serverMsgID;
    row.sendTime = num(sendTime, 0);
    row.status = num(status, 0);
    return put(T.messages, clientMsgID, row).then(function () { return ok(''); });
  });

  define('updateMessageStatusBySourceID', function (sourceID, status, sessionType, loginUserID) {
    requireDB('updateMessageStatusBySourceID');
    var list = rows(T.messages).filter(function (m) {
      return m.clientMsgID === sourceID || m.serverMsgID === sourceID;
    });
    return Promise.all(list.map(function (m) {
      m.status = num(status, 0);
      return put(T.messages, m.clientMsgID, m);
    })).then(function () { return ok(''); });
  });

  function sortMessages(list, isReverse) {
    return list.sort(function (a, b) {
      var at = num(a.sendTime, 0), bt = num(b.sendTime, 0);
      if (at === bt) {
        var as = num(a.seq, 0), bs = num(b.seq, 0);
        return isReverse ? as - bs : bs - as;
      }
      return isReverse ? at - bt : bt - at;
    });
  }

  define('getMessageList', function (conversationID, count, startTime, startSeq, startClientMsgID, isReverse, loginUserID) {
    requireDB('getMessageList');
    var list = msgRows(conversationID).filter(visible);
    var reverse = !!isReverse;
    if (startClientMsgID) {
      var anchor = tableMap(T.messages).get(startClientMsgID);
      if (anchor && anchor.__conv === conversationID) {
        list = list.filter(function (m) {
          var t = num(m.sendTime, 0), seq = num(m.seq, 0);
          var at = num(anchor.sendTime, 0), aseq = num(anchor.seq, 0);
          if (reverse) return t > at || (t === at && seq > aseq);
          return t < at || (t === at && seq < aseq);
        });
      } else {
        list = [];
      }
    } else if (num(startSeq, 0) > 0) {
      list = list.filter(function (m) { return reverse ? num(m.seq, 0) > num(startSeq, 0) : num(m.seq, 0) < num(startSeq, 0); });
    } else if (num(startTime, 0) > 0) {
      list = list.filter(function (m) { return reverse ? num(m.sendTime, 0) > num(startTime, 0) : num(m.sendTime, 0) < num(startTime, 0); });
    }
    var sorted = sortMessages(list, reverse).slice(0, num(count, 20));
    return ok(sorted.map(clone));
  });

  define('getLatestActiveMessage', function (conversationID, isReverse) {
    requireDB('getLatestActiveMessage');
    var list = sortMessages(msgRows(conversationID).filter(visible), !!isReverse).slice(0, 1);
    return ok(list.map(clone));
  });

  define('getLatestValidServerMessage', function (conversationID, startTime, isReverse) {
    requireDB('getLatestValidServerMessage');
    var list = msgRows(conversationID).filter(function (m) {
      if (!visible(m) || num(m.seq, 0) <= 0) return false;
      if (num(startTime, 0) > 0) {
        return isReverse ? num(m.sendTime, 0) > num(startTime, 0) : num(m.sendTime, 0) < num(startTime, 0);
      }
      return true;
    });
    var sorted = sortMessages(list, !!isReverse).slice(0, 1);
    if (!sorted.length) return notFound();
    return ok(clone(sorted[0]));
  });

  define('getMessageBySeq', function (conversationID, seq) {
    requireDB('getMessageBySeq');
    var row = msgRows(conversationID).filter(function (m) { return num(m.seq, 0) === num(seq, 0); })[0];
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getMultipleMessage', function (idsJSON) {
    requireDB('getMultipleMessage');
    var ids = parseArray(idsJSON);
    var list = rows(T.messages).filter(function (m) { return ids.indexOf(m.clientMsgID) >= 0; });
    return ok(sortMessages(list, false).map(clone));
  });

  define('getMessagesByClientMsgIDs', function (conversationID, idsJSON) {
    requireDB('getMessagesByClientMsgIDs');
    var ids = parseArray(idsJSON);
    var list = msgRows(conversationID).filter(function (m) { return ids.indexOf(m.clientMsgID) >= 0; });
    return ok(sortMessages(list, false).map(clone));
  });

  define('getMessagesBySeqs', function (conversationID, seqsJSON) {
    requireDB('getMessagesBySeqs');
    var seqs = parseArray(seqsJSON).map(function (s) { return num(s, 0); });
    var list = msgRows(conversationID).filter(function (m) { return seqs.indexOf(num(m.seq, 0)) >= 0; });
    return ok(sortMessages(list, false).map(clone));
  });

  define('getAlreadyExistSeqList', function (conversationID, seqsJSON) {
    requireDB('getAlreadyExistSeqList');
    var seqs = parseArray(seqsJSON).map(function (s) { return num(s, 0); });
    var exist = msgRows(conversationID)
      .filter(function (m) { return seqs.indexOf(num(m.seq, 0)) >= 0; })
      .map(function (m) { return num(m.seq, 0); });
    return ok(exist);
  });

  define('messageIfExists', function (clientMsgID) {
    requireDB('messageIfExists');
    return ok(tableMap(T.messages).has(clientMsgID));
  });

  define('messageIfExistsBySeq', function (seq) {
    requireDB('messageIfExistsBySeq');
    var exist = rows(T.messages).some(function (m) { return num(m.seq, 0) === num(seq, 0) && num(m.seq, 0) > 0; });
    return ok(exist);
  });

  define('isExistsInErrChatLogBySeq', function (seq) {
    requireDB('isExistsInErrChatLogBySeq');
    return ok(false);
  });

  define('getMsgSeqByClientMsgID', function (clientMsgID) {
    requireDB('getMsgSeqByClientMsgID');
    var row = tableMap(T.messages).get(clientMsgID);
    if (!row) return notFound();
    return ok(num(row.seq, 0));
  });

  function maxSeqOf(list) {
    var max = 0;
    list.forEach(function (m) {
      var s = num(m.seq, 0);
      if (s > max) max = s;
    });
    return max;
  }

  define('getConversationNormalMsgSeq', function (conversationID) {
    requireDB('getConversationNormalMsgSeq');
    return ok(maxSeqOf(msgRows(conversationID)));
  });

  define('checkConversationNormalMsgSeq', function (conversationID) {
    requireDB('checkConversationNormalMsgSeq');
    return ok(maxSeqOf(msgRows(conversationID)));
  });

  define('getConversationPeerNormalMsgSeq', function (conversationID) {
    requireDB('getConversationPeerNormalMsgSeq');
    var list = msgRows(conversationID).filter(function (m) { return m.sendID !== state.userID; });
    return ok(maxSeqOf(list));
  });

  define('getConversationAbnormalMsgSeq', function () {
    requireDB('getConversationAbnormalMsgSeq');
    return ok(0);
  });

  define('getSuperGroupAbnormalMsgSeq', function () {
    requireDB('getSuperGroupAbnormalMsgSeq');
    return ok(0);
  });

  define('getLostMsgSeqList', function () {
    requireDB('getLostMsgSeqList');
    return ok([]);
  });

  define('getTestMessage', function (seq) {
    requireDB('getTestMessage');
    var row = rows(T.messages).filter(function (m) { return num(m.seq, 0) === num(seq, 0); })[0];
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getMsgSeqListByGroupID', function (groupID) {
    requireDB('getMsgSeqListByGroupID');
    var list = rows(T.messages).filter(function (m) {
      return m.groupID === groupID && num(m.seq, 0) > 0;
    }).map(function (m) { return num(m.seq, 0); });
    return ok(list);
  });

  define('getMsgSeqListByPeerUserID', function (userID) {
    requireDB('getMsgSeqListByPeerUserID');
    var list = rows(T.messages).filter(function (m) {
      return num(m.seq, 0) > 0 && (m.recvID === userID || m.sendID === userID);
    }).map(function (m) { return num(m.seq, 0); });
    return ok(list);
  });

  define('getMsgSeqListBySelfUserID', function (userID) {
    requireDB('getMsgSeqListBySelfUserID');
    var list = rows(T.messages).filter(function (m) {
      return m.sendID === userID && num(m.seq, 0) > 0;
    }).map(function (m) { return num(m.seq, 0); });
    return ok(list);
  });

  define('getUnreadMessage', function (conversationID, loginUserID) {
    requireDB('getUnreadMessage');
    var list = msgRows(conversationID).filter(function (m) {
      return m.sendID !== loginUserID && !m.isRead && visible(m);
    });
    return ok(sortMessages(list, false).map(clone));
  });

  function markRead(list) {
    return Promise.all(list.map(function (m) {
      m.isRead = true;
      return put(T.messages, m.clientMsgID, m);
    })).then(function () { return list.length; });
  }

  define('markConversationMessageAsReadDB', function (conversationID, idsJSON, loginUserID) {
    requireDB('markConversationMessageAsReadDB');
    var ids = parseArray(idsJSON);
    var list = msgRows(conversationID).filter(function (m) {
      return ids.indexOf(m.clientMsgID) >= 0 && m.sendID !== loginUserID;
    });
    return markRead(list).then(ok);
  });

  define('markConversationMessageAsReadBySeqs', function (conversationID, seqsJSON, loginUserID) {
    requireDB('markConversationMessageAsReadBySeqs');
    var seqs = parseArray(seqsJSON).map(function (s) { return num(s, 0); });
    var list = msgRows(conversationID).filter(function (m) {
      return seqs.indexOf(num(m.seq, 0)) >= 0 && m.sendID !== loginUserID;
    });
    return markRead(list).then(ok);
  });

  define('markConversationAllMessageAsRead', function (conversationID, loginUserID) {
    requireDB('markConversationAllMessageAsRead');
    var list = msgRows(conversationID).filter(function (m) {
      return m.sendID !== loginUserID;
    });
    return markRead(list).then(ok);
  });

  define('updateSingleMessageHasRead', function (sendID, idsJSON) {
    requireDB('updateSingleMessageHasRead');
    var ids = parseArray(idsJSON);
    var list = rows(T.messages).filter(function (m) {
      return m.sendID === sendID && ids.indexOf(m.clientMsgID) >= 0;
    });
    return markRead(list).then(function () { return ok(''); });
  });

  define('updateGroupMessageHasRead', function (idsJSON, sessionType) {
    requireDB('updateGroupMessageHasRead');
    var ids = parseArray(idsJSON);
    var list = rows(T.messages).filter(function (m) {
      return ids.indexOf(m.clientMsgID) >= 0 && num(m.sessionType, 0) === num(sessionType, 0);
    });
    return markRead(list).then(function () { return ok(''); });
  });

  define('updateMsgSenderFaceURLAndSenderNickname', function (conversationID, sendID, faceURL, nickname) {
    requireDB('updateMsgSenderFaceURLAndSenderNickname');
    var list = msgRows(conversationID).filter(function (m) { return m.sendID === sendID; });
    return Promise.all(list.map(function (m) {
      m.senderFaceURL = faceURL;
      m.senderNickname = nickname;
      return put(T.messages, m.clientMsgID, m);
    })).then(function () { return ok(''); });
  });

  function searchMessages(conversationID, types, startTime, endTime, offset, count, keywords, matchType) {
    var typeList = types.map(function (t) { return num(t, 0); });
    var from = num(startTime, 0), to = num(endTime, 0) || Date.now();
    var list = msgRows(conversationID).filter(function (m) {
      if (!visible(m)) return false;
      var st = num(m.sendTime, 0);
      if (st < from || st > to) return false;
      if (typeList.length && typeList.indexOf(num(m.contentType, 0)) < 0) return false;
      if (keywords && keywords.length) {
        var text = String(m.content || '');
        var all = num(matchType, 0) !== 0;
        var hit = keywords.map(function (k) { return text.indexOf(String(k)) >= 0; });
        return all ? hit.every(Boolean) : hit.some(Boolean);
      }
      return true;
    });
    var sorted = sortMessages(list, false);
    if (offset !== undefined && count !== undefined && offset !== null && count !== null && (num(offset, -1) >= 0)) {
      sorted = sorted.slice(num(offset, 0), num(offset, 0) + num(count, 20));
    } else if (count !== undefined && count !== null) {
      sorted = sorted.slice(0, num(count, 50));
    }
    return sorted.map(clone);
  }

  define('searchMessageByContentType', function (conversationID, typesJSON, startTime, endTime, offset, count) {
    requireDB('searchMessageByContentType');
    return ok(searchMessages(conversationID, parseArray(typesJSON), startTime, endTime, offset, count, null, 0));
  });

  define('searchMessageByContentTypeAndKeyword', function (conversationID, typesJSON, keywordsJSON, matchType, startTime, endTime) {
    requireDB('searchMessageByContentTypeAndKeyword');
    return ok(searchMessages(conversationID, parseArray(typesJSON), startTime, endTime, undefined, undefined, parseArray(keywordsJSON), num(matchType, 0)));
  });

  define('searchMessageByKeyword', function (conversationID, typesJSON, keywordsJSON, matchType, startTime, endTime, offset, count) {
    requireDB('searchMessageByKeyword');
    return ok(searchMessages(conversationID, parseArray(typesJSON), startTime, endTime, offset, count, parseArray(keywordsJSON), num(matchType, 0)));
  });

  define('searchAllMessageByContentType', function (conversationID, contentType) {
    requireDB('searchAllMessageByContentType');
    var list = msgRows(conversationID).filter(function (m) { return num(m.contentType, 0) === num(contentType, 0); });
    return ok(list.map(clone));
  });

  define('deleteAllMessage', function () {
    requireDB('deleteAllMessage');
    return clearTable(T.messages).then(function () { return ok(''); });
  });

  define('deleteConversationAllMessages', function (conversationID) {
    requireDB('deleteConversationAllMessages');
    return delWhere(T.messages, function (m) { return m.__conv === conversationID; }).then(function () { return ok(''); });
  });

  define('markDeleteConversationAllMessages', function (conversationID) {
    requireDB('markDeleteConversationAllMessages');
    var list = msgRows(conversationID);
    return Promise.all(list.map(function (m) {
      m.status = 4;
      return put(T.messages, m.clientMsgID, m);
    })).then(function () { return ok(''); });
  });

  define('deleteConversationMsgs', function (conversationID, idsJSON) {
    requireDB('deleteConversationMsgs');
    var ids = parseArray(idsJSON);
    return delWhere(T.messages, function (m) {
      return m.__conv === conversationID && ids.indexOf(m.clientMsgID) >= 0;
    }).then(function () { return ok(''); });
  });

  define('deleteConversationMsgsBySeqs', function (conversationID, seqsJSON) {
    requireDB('deleteConversationMsgsBySeqs');
    var seqs = parseArray(seqsJSON).map(function (s) { return num(s, 0); });
    return delWhere(T.messages, function (m) {
      return m.__conv === conversationID && seqs.indexOf(num(m.seq, 0)) >= 0;
    }).then(function () { return ok(''); });
  });

  define('cleanDuplicateInvalidMessages', function (conversationID) {
    requireDB('cleanDuplicateInvalidMessages');
    var list = msgRows(conversationID);
    var seen = Object.create(null);
    var drops = [];
    sortMessages(list, false).forEach(function (m) {
      var seq = num(m.seq, 0);
      if (seq <= 0) return;
      if (seen[seq]) drops.push(m.clientMsgID);
      else seen[seq] = true;
    });
    return Promise.all(drops.map(function (id) { return del(T.messages, id); })).then(function () { return ok(''); });
  });

  /* ---------------- 好友 ---------------- */

  function friendKey(owner, friendID) { return String(owner || '') + '|' + String(friendID || ''); }

  define('insertFriend', function (json) {
    requireDB('insertFriend');
    var row = parse(json) || {};
    if (!row.userID) throw new Error('insertFriend: userID is empty');
    return put(T.friends, friendKey(row.ownerUserID, row.userID), row).then(function () { return ok(''); });
  });

  define('batchInsertFriend', function (json) {
    requireDB('batchInsertFriend');
    var job = Promise.resolve();
    parseArray(json).forEach(function (row) {
      if (!row || !row.userID) return;
      job = job.then(function () { return put(T.friends, friendKey(row.ownerUserID, row.userID), row); });
    });
    return job.then(function () { return ok(''); });
  });

  define('updateFriend', function (json) {
    requireDB('updateFriend');
    var row = parse(json) || {};
    var key = friendKey(row.ownerUserID, row.userID);
    var merged = mergeInto(row, tableMap(T.friends).get(key) || {});
    return put(T.friends, key, merged).then(function () { return ok(''); });
  });

  define('deleteFriendDB', function (friendUserID, loginUserID) {
    requireDB('deleteFriendDB');
    return del(T.friends, friendKey(loginUserID, friendUserID)).then(function () { return ok(''); });
  });

  define('deleteAllFriend', function () {
    requireDB('deleteAllFriend');
    return clearTable(T.friends).then(function () { return ok(''); });
  });

  define('getFriendListCount', function () {
    requireDB('getFriendListCount');
    return ok(rows(T.friends).length);
  });

  function friendRows(owner) {
    return rows(T.friends).filter(function (f) { return !owner || f.ownerUserID === owner; });
  }

  define('getAllFriendList', function (loginUserID) {
    requireDB('getAllFriendList');
    return ok(friendRows(loginUserID).map(clone));
  });

  define('getPageFriendList', function (offset, count, loginUserID) {
    requireDB('getPageFriendList');
    var list = friendRows(loginUserID).sort(function (a, b) { return num(b.createTime, 0) - num(a.createTime, 0); });
    return ok(list.slice(num(offset, 0), num(offset, 0) + num(count, 20)).map(clone));
  });

  define('searchFriendList', function (keyword, isSearchUserID, isSearchNickname, isSearchRemark) {
    requireDB('searchFriendList');
    var list = rows(T.friends).filter(function (f) {
      var hit = false;
      if (isSearchUserID) hit = hit || includes(f.userID, keyword);
      if (isSearchNickname) hit = hit || includes(f.nickname, keyword);
      if (isSearchRemark) hit = hit || includes(f.remark, keyword);
      return hit;
    });
    return ok(list.map(clone));
  });

  define('getFriendInfoByFriendUserID', function (friendUserID, loginUserID) {
    requireDB('getFriendInfoByFriendUserID');
    var row = tableMap(T.friends).get(friendKey(loginUserID, friendUserID));
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getFriendInfoList', function (idsJSON) {
    requireDB('getFriendInfoList');
    var ids = parseArray(idsJSON);
    var list = rows(T.friends).filter(function (f) { return ids.indexOf(f.userID) >= 0; });
    return ok(list.map(clone));
  });

  define('updateColumnsFriend', function (idsJSON, patchJSON) {
    requireDB('updateColumnsFriend');
    var ids = parseArray(idsJSON);
    var patch = parse(patchJSON) || {};
    var list = rows(T.friends).filter(function (f) { return ids.indexOf(f.userID) >= 0; });
    return Promise.all(list.map(function (f) {
      mergeRow(f, patch);
      return put(T.friends, friendKey(f.ownerUserID, f.userID), f);
    })).then(function () { return ok(''); });
  });

  /* ---------------- 群组 ---------------- */

  define('insertGroup', function (json) {
    requireDB('insertGroup');
    var row = parse(json) || {};
    if (!row.groupID) throw new Error('insertGroup: groupID is empty');
    return put(T.groups, row.groupID, row).then(function () { return ok(''); });
  });

  define('batchInsertGroup', function (json) {
    requireDB('batchInsertGroup');
    var job = Promise.resolve();
    parseArray(json).forEach(function (row) {
      if (!row || !row.groupID) return;
      job = job.then(function () { return put(T.groups, row.groupID, row); });
    });
    return job.then(function () { return ok(''); });
  });

  define('updateGroup', function (groupID, json) {
    requireDB('updateGroup');
    var patch = parse(json) || {};
    var base = tableMap(T.groups).get(groupID);
    if (!base) return notFound();
    mergeRow(base, patch);
    return put(T.groups, groupID, base).then(function () { return ok(''); });
  });

  define('deleteGroup', function (groupID) {
    requireDB('deleteGroup');
    return del(T.groups, groupID).then(function () { return ok(''); });
  });

  define('deleteAllGroup', function () {
    requireDB('deleteAllGroup');
    return clearTable(T.groups).then(function () { return ok(''); });
  });

  define('getJoinedGroupListDB', function () {
    requireDB('getJoinedGroupListDB');
    return ok(rows(T.groups).map(clone));
  });

  define('getGroups', function (idsJSON) {
    requireDB('getGroups');
    var ids = parseArray(idsJSON);
    return ok(rows(T.groups).filter(function (g) { return ids.indexOf(g.groupID) >= 0; }).map(clone));
  });

  define('getGroupInfoByGroupID', function (groupID) {
    requireDB('getGroupInfoByGroupID');
    var row = tableMap(T.groups).get(groupID);
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getAllGroupInfoByGroupIDOrGroupName', function (keyword, isSearchGroupID, isSearchGroupName) {
    requireDB('getAllGroupInfoByGroupIDOrGroupName');
    var list = rows(T.groups).filter(function (g) {
      var hit = false;
      if (isSearchGroupID) hit = hit || includes(g.groupID, keyword);
      if (isSearchGroupName) hit = hit || includes(g.groupName, keyword);
      return hit;
    });
    return ok(list.map(clone));
  });

  /* ---------------- 群成员 ---------------- */

  function memberKey(groupID, userID) { return String(groupID || '') + '|' + String(userID || ''); }

  function memberRows(groupID) {
    return rows(T.groupMembers).filter(function (m) { return !groupID || m.groupID === groupID; });
  }

  function memberFilter(list, filter) {
    var f = num(filter, 0);
    if (f === 1) return list.filter(function (m) { return num(m.roleLevel, 0) >= 60; });
    if (f === 2) return list.filter(function (m) { return num(m.roleLevel, 0) < 60; });
    return list;
  }

  function sortMembers(list) {
    return list.sort(function (a, b) {
      var ar = num(a.roleLevel, 0), br = num(b.roleLevel, 0);
      if (ar !== br) return br - ar;
      return num(b.joinTime, 0) - num(a.joinTime, 0);
    });
  }

  define('insertGroupMember', function (json) {
    requireDB('insertGroupMember');
    var row = parse(json) || {};
    if (!row.groupID || !row.userID) throw new Error('insertGroupMember: groupID/userID is empty');
    return put(T.groupMembers, memberKey(row.groupID, row.userID), row).then(function () { return ok(''); });
  });

  define('batchInsertGroupMember', function (json) {
    requireDB('batchInsertGroupMember');
    var job = Promise.resolve();
    parseArray(json).forEach(function (row) {
      if (!row || !row.groupID || !row.userID) return;
      job = job.then(function () { return put(T.groupMembers, memberKey(row.groupID, row.userID), row); });
    });
    return job.then(function () { return ok(''); });
  });

  define('updateGroupMember', function (json) {
    requireDB('updateGroupMember');
    var row = parse(json) || {};
    var key = memberKey(row.groupID, row.userID);
    var merged = mergeInto(row, tableMap(T.groupMembers).get(key) || {});
    return put(T.groupMembers, key, merged).then(function () { return ok(''); });
  });

  define('deleteGroupMember', function (groupID, userID) {
    requireDB('deleteGroupMember');
    return del(T.groupMembers, memberKey(groupID, userID)).then(function () { return ok(''); });
  });

  define('deleteGroupAllMembers', function (groupID) {
    requireDB('deleteGroupAllMembers');
    return delWhere(T.groupMembers, function (m) { return m.groupID === groupID; }).then(function () { return ok(''); });
  });

  define('getGroupMemberInfoByGroupIDUserID', function (groupID, userID) {
    requireDB('getGroupMemberInfoByGroupIDUserID');
    var row = tableMap(T.groupMembers).get(memberKey(groupID, userID));
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getAllGroupMemberUserIDList', function () {
    requireDB('getAllGroupMemberUserIDList');
    return ok(rows(T.groupMembers).map(clone));
  });

  define('getGroupMemberCount', function (groupID) {
    requireDB('getGroupMemberCount');
    return ok(memberRows(groupID).length);
  });

  define('getGroupSomeMemberInfo', function (groupID, idsJSON) {
    requireDB('getGroupSomeMemberInfo');
    var ids = parseArray(idsJSON);
    var list = memberRows(groupID).filter(function (m) { return ids.indexOf(m.userID) >= 0; });
    return ok(list.map(clone));
  });

  define('getGroupMemberListByGroupID', function (groupID) {
    requireDB('getGroupMemberListByGroupID');
    return ok(sortMembers(memberRows(groupID)).map(clone));
  });

  define('getGroupMemberListByUserIDs', function (groupID, filter, idsJSON) {
    requireDB('getGroupMemberListByUserIDs');
    var ids = parseArray(idsJSON);
    var list = memberFilter(memberRows(groupID).filter(function (m) { return ids.indexOf(m.userID) >= 0; }), filter);
    return ok(sortMembers(list).map(clone));
  });

  define('getGroupMemberListSplit', function (groupID, filter, offset, count) {
    requireDB('getGroupMemberListSplit');
    var list = sortMembers(memberFilter(memberRows(groupID), filter));
    var start = num(offset, 0);
    return ok(list.slice(start, start + num(count, 20)).map(clone));
  });

  define('getGroupMemberOwnerAndAdminDB', function (groupID) {
    requireDB('getGroupMemberOwnerAndAdminDB');
    var list = memberRows(groupID).filter(function (m) { return num(m.roleLevel, 0) >= 60; });
    return ok(sortMembers(list).map(clone));
  });

  define('getGroupMemberListSplitByJoinTimeFilter', function (groupID, offset, count, begin, end, idsJSON) {
    requireDB('getGroupMemberListSplitByJoinTimeFilter');
    var ids = parseArray(idsJSON);
    var from = num(begin, 0), to = num(end, 0);
    var list = memberRows(groupID).filter(function (m) {
      if (ids.length && ids.indexOf(m.userID) < 0) return false;
      var jt = num(m.joinTime, 0);
      if (from > 0 && jt < from) return false;
      if (to > 0 && jt > to) return false;
      return true;
    });
    list = sortMembers(list);
    var start = num(offset, 0);
    return ok(list.slice(start, start + num(count, 20)).map(clone));
  });

  define('searchGroupMembersDB', function (keyword, groupID, isSearchNickname, isSearchUserID, offset, count) {
    requireDB('searchGroupMembersDB');
    var list = memberRows(groupID).filter(function (m) {
      var hit = false;
      if (isSearchNickname) hit = hit || includes(m.nickname, keyword);
      if (isSearchUserID) hit = hit || includes(m.userID, keyword);
      return hit;
    });
    list = sortMembers(list);
    var start = num(offset, 0);
    return ok(list.slice(start, start + num(count, 20)).map(clone));
  });

  define('getUserJoinedGroupIDs', function (userID) {
    requireDB('getUserJoinedGroupIDs');
    var ids = rows(T.groupMembers).filter(function (m) { return m.userID === userID; }).map(function (m) { return m.groupID; });
    return ok(ids);
  });

  /* ---------------- 黑名单 ---------------- */

  function blackKey(owner, userID) { return String(owner || '') + '|' + String(userID || ''); }

  define('insertBlack', function (json) {
    requireDB('insertBlack');
    var row = parse(json) || {};
    if (!row.userID) throw new Error('insertBlack: userID is empty');
    return put(T.blacks, blackKey(row.ownerUserID, row.userID), row).then(function () { return ok(''); });
  });

  define('updateBlack', function (ownerUserID, blockUserID, patchJSON) {
    requireDB('updateBlack');
    var key = blackKey(ownerUserID, blockUserID);
    var row = tableMap(T.blacks).get(key);
    if (!row) return notFound();
    mergeRow(row, parse(patchJSON) || {});
    return put(T.blacks, key, row).then(function () { return ok(''); });
  });

  define('deleteBlack', function (blockUserID, loginUserID) {
    requireDB('deleteBlack');
    return del(T.blacks, blackKey(loginUserID, blockUserID)).then(function () { return ok(''); });
  });

  define('getBlackListDB', function () {
    requireDB('getBlackListDB');
    return ok(rows(T.blacks).map(clone));
  });

  define('getBlackListUserID', function () {
    requireDB('getBlackListUserID');
    return ok(rows(T.blacks).map(function (b) { return b.userID; }));
  });

  define('getBlackInfoByBlockUserID', function (blockUserID, loginUserID) {
    requireDB('getBlackInfoByBlockUserID');
    var row = tableMap(T.blacks).get(blackKey(loginUserID, blockUserID))
      || rows(T.blacks).filter(function (b) { return b.userID === blockUserID; })[0];
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('getBlackInfoList', function (idsJSON) {
    requireDB('getBlackInfoList');
    var ids = parseArray(idsJSON);
    return ok(rows(T.blacks).filter(function (b) { return ids.indexOf(b.userID) >= 0; }).map(clone));
  });

  /* ---------------- 会话未读消息表 ---------------- */

  define('batchInsertConversationUnreadMessageList', function (json) {
    requireDB('batchInsertConversationUnreadMessageList');
    var job = Promise.resolve();
    parseArray(json).forEach(function (row) {
      if (!row || !row.conversationID || !row.clientMsgID) return;
      job = job.then(function () {
        return put(T.unread, row.conversationID + '|' + row.clientMsgID, row);
      });
    });
    return job.then(function () { return ok(''); });
  });

  define('deleteConversationUnreadMessageList', function (conversationID, sendTime) {
    requireDB('deleteConversationUnreadMessageList');
    var limit = num(sendTime, 0);
    var list = rows(T.unread).filter(function (r) {
      return r.conversationID === conversationID && (limit <= 0 || num(r.sendTime, 0) <= limit);
    });
    return Promise.all(list.map(function (r) {
      return del(T.unread, r.conversationID + '|' + r.clientMsgID);
    })).then(function () { return ok(list.length); });
  });

  /* ---------------- 通知 seq ---------------- */

  define('setNotificationSeq', function (conversationID, seq) {
    requireDB('setNotificationSeq');
    var row = tableMap(T.notifications).get(conversationID) || { conversationID: conversationID };
    row.conversationID = conversationID;
    row.seq = num(seq, 0);
    return put(T.notifications, conversationID, row).then(function () { return ok(''); });
  });

  define('batchInsertNotificationSeq', function (json) {
    requireDB('batchInsertNotificationSeq');
    var job = Promise.resolve();
    parseArray(json).forEach(function (row) {
      if (!row || !row.conversationID) return;
      job = job.then(function () { return put(T.notifications, row.conversationID, row); });
    });
    return job.then(function () { return ok(''); });
  });

  define('getNotificationAllSeqs', function () {
    requireDB('getNotificationAllSeqs');
    return ok(rows(T.notifications).map(clone));
  });

  /* ---------------- 上传任务 ---------------- */

  define('insertUpload', function (json) {
    requireDB('insertUpload');
    var row = parse(json) || {};
    if (!row.partHash) throw new Error('insertUpload: partHash is empty');
    return put(T.uploads, row.partHash, row).then(function () { return ok(''); });
  });

  define('updateUpload', function (json) {
    requireDB('updateUpload');
    var row = parse(json) || {};
    var merged = mergeInto(row, tableMap(T.uploads).get(row.partHash) || {});
    return put(T.uploads, row.partHash, merged).then(function () { return ok(''); });
  });

  define('getUpload', function (partHash) {
    requireDB('getUpload');
    var row = tableMap(T.uploads).get(partHash);
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('deleteUpload', function (partHash) {
    requireDB('deleteUpload');
    return del(T.uploads, partHash).then(function () { return ok(''); });
  });

  define('deleteExpireUpload', function () {
    requireDB('deleteExpireUpload');
    var now = Date.now();
    return delWhere(T.uploads, function (row) {
      var expire = num(row.expireTime, 0);
      return expire > 0 && expire < now;
    }).then(function () { return ok(''); });
  });

  /* ---------------- 用户命令 ---------------- */

  function commandKey(row) { return String(row.userID || '') + '|' + num(row.type, 0) + '|' + String(row.uuid || ''); }

  define('processUserCommandGetAll', function () {
    requireDB('processUserCommandGetAll');
    return ok(rows(T.userCommands).map(clone));
  });

  define('processUserCommandAdd', function (json) {
    requireDB('processUserCommandAdd');
    var row = parse(json) || {};
    return put(T.userCommands, commandKey(row), row).then(function () { return ok(''); });
  });

  define('processUserCommandUpdate', function (json) {
    requireDB('processUserCommandUpdate');
    var row = parse(json) || {};
    var key = commandKey(row);
    var merged = mergeInto(row, tableMap(T.userCommands).get(key) || {});
    return put(T.userCommands, key, merged).then(function () { return ok(''); });
  });

  define('processUserCommandDelete', function (json) {
    requireDB('processUserCommandDelete');
    var row = parse(json) || {};
    return del(T.userCommands, commandKey(row)).then(function () { return ok(''); });
  });

  /* ---------------- 版本同步 ---------------- */

  function versionKey(tableName, entityID) { return String(tableName || '') + '|' + String(entityID || ''); }

  define('getVersionSync', function (tableName, entityID) {
    requireDB('getVersionSync');
    var row = tableMap(T.versionSync).get(versionKey(tableName, entityID));
    if (!row) return notFound();
    return ok(clone(row));
  });

  define('setVersionSync', function (json) {
    requireDB('setVersionSync');
    var row = parse(json) || {};
    if (!row.tableName) throw new Error('setVersionSync: tableName is empty');
    return put(T.versionSync, versionKey(row.tableName, row.entityID), row).then(function () { return ok(''); });
  });

  define('deleteVersionSync', function (tableName, entityID) {
    requireDB('deleteVersionSync');
    return del(T.versionSync, versionKey(tableName, entityID)).then(function () { return ok(''); });
  });

  /* ---------------- SDK 版本 / 表清单 ---------------- */

  define('getAppSDKVersion', function () {
    requireDB('getAppSDKVersion');
    var list = rows(T.appVersions);
    if (!list.length) return notFound();
    return ok(clone(list[list.length - 1]));
  });

  define('setAppSDKVersion', function (json) {
    requireDB('setAppSDKVersion');
    var row = parse(json) || {};
    if (!row.version) throw new Error('setAppSDKVersion: version is empty');
    return put(T.appVersions, row.version, row).then(function () { return ok(''); });
  });

  define('getExistTables', function () {
    requireDB('getExistTables');
    return ok(Object.keys(T).map(function (k) { return T[k]; }));
  });

  /* ---------------- 发送中消息 ---------------- */

  function sendingKey(conversationID, clientMsgID) { return String(conversationID || '') + '|' + String(clientMsgID || ''); }

  define('insertSendingMessage', function (json) {
    requireDB('insertSendingMessage');
    var row = parse(json) || {};
    return put(T.sending, sendingKey(row.conversationID, row.clientMsgID), row).then(function () { return ok(''); });
  });

  define('deleteSendingMessage', function (conversationID, clientMsgID) {
    requireDB('deleteSendingMessage');
    return del(T.sending, sendingKey(conversationID, clientMsgID)).then(function () { return ok(''); });
  });

  define('getAllSendingMessages', function () {
    requireDB('getAllSendingMessages');
    return ok(rows(T.sending).map(clone));
  });

  /* ---------------- 供宿主 SDK 使用的辅助接口 ---------------- */

  /* ---------------- 浏览器持久化与 OPFS ---------------- */

  // storageState records what this browser actually granted. It never claims
  // OPFS or persistence when the platform refused them.
  var storageState = {
    persistSupported: false,
    persistGranted: false,
    quotaSupported: false,
    usage: 0,
    quota: 0,
    opfsSupported: false,
    opfsReady: false,
    error: ''
  };

  function storageManager() {
    return (global.navigator && global.navigator.storage) ? global.navigator.storage : null;
  }

  function requestPersistence() {
    var storage = storageManager();
    if (!storage) return Promise.resolve(storageState);
    storageState.persistSupported = typeof storage.persist === 'function';
    if (!storageState.persistSupported) return Promise.resolve(storageState);
    var probe = typeof storage.persisted === 'function' ? storage.persisted() : Promise.resolve(false);
    return Promise.resolve(probe).then(function (already) {
      if (already) {
        storageState.persistGranted = true;
        return storageState;
      }
      return Promise.resolve(storage.persist()).then(function (granted) {
        storageState.persistGranted = !!granted;
        return storageState;
      }, function (err) {
        storageState.error = 'persist: ' + (err && err.message ? err.message : err);
        return storageState;
      });
    }, function (err) {
      storageState.error = 'persisted: ' + (err && err.message ? err.message : err);
      return storageState;
    });
  }

  function refreshQuota() {
    var storage = storageManager();
    if (!storage || typeof storage.estimate !== 'function') return Promise.resolve(storageState);
    storageState.quotaSupported = true;
    return Promise.resolve(storage.estimate()).then(function (est) {
      storageState.usage = num(est && est.usage, 0);
      storageState.quota = num(est && est.quota, 0);
      return storageState;
    }, function (err) {
      storageState.error = 'estimate: ' + (err && err.message ? err.message : err);
      return storageState;
    });
  }

  // openOPFS creates aim/accounts/<localAccountId>/ inside the origin private
  // file system. IndexedDB database names are logical identifiers only; this is
  // the real, file-backed directory for Web storage.
  function openOPFS(accountID) {
    var storage = storageManager();
    if (!storage || typeof storage.getDirectory !== 'function' || !accountID) {
      return Promise.resolve(storageState);
    }
    storageState.opfsSupported = true;
    return Promise.resolve(storage.getDirectory()).then(function (root) {
      return root.getDirectoryHandle('aim', { create: true });
    }).then(function (aimDir) {
      return aimDir.getDirectoryHandle('accounts', { create: true });
    }).then(function (accountsDir) {
      return accountsDir.getDirectoryHandle(accountID, { create: true });
    }).then(function (accountDir) {
      return accountDir.getDirectoryHandle('resources', { create: true });
    }).then(function () {
      storageState.opfsReady = true;
      return storageState;
    }, function (err) {
      storageState.error = 'opfs: ' + (err && err.name ? err.name : err);
      return storageState;
    });
  }

  /* ---------------- 供宿主 SDK 使用的辅助接口 ---------------- */

  global.AIMDBBridge = {
    version: '1.0.0',
    isReady: function () { return state.opened; },
    // 仅暴露本地账号标识与存储空间名，不暴露服务端 UserID。
    localAccountID: function () { return state.accountID; },
    databaseName: function () { return state.dbName; },
    // storageStatus 返回浏览器实际授予的持久化、配额与 OPFS 状态。
    storageStatus: function () {
      return refreshQuota().then(function (s) {
        var out = {};
        Object.keys(s).forEach(function (k) { out[k] = s[k]; });
        out.localAccountId = state.accountID;
        return out;
      });
    },
    close: function () { return global.close(); },
    stats: function () { return stats; },
    errors: function () { return errorLog.slice(); },
    resetStats: function () { stats = Object.create(null); errorLog = []; totalCalls = 0; }
  };
})(typeof globalThis !== 'undefined' ? globalThis : window);
