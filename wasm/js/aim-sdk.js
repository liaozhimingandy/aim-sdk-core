/*
 * AIM Web SDK（wasm）门面
 *
 * 目标：让网页开发者只引一个 script，就能用 AIM 的 Go 内核：
 *   <script src="/sdk/aim-sdk.js"></script>
 *   const sdk = await AIMWasm.create({ apiAddr, wsAddr, dataDir });
 *   sdk.on('message', (evt) => ...);
 *   await sdk.login('userID', 'token');
 *
 * 内部做了三件事：
 *   1. 加载 wasm_exec.js（Go 官方胶水，版本需与编译 wasm 的 Go 一致）；
 *   2. 加载 aim-db-bridge.js（IndexedDB 桥，wasm 版 Go SDK 的本地库依赖它）；
 *   3. 加载 aim-sdk-core.wasm 并等待 Go 侧注册全局函数。
 *
 * 所有 SDK API 都遵循 Go 侧约定：globalThis[name](operationID, ...params)，
 * 异步 API 返回 Promise，resolve 值被 Go 包成数组（这里统一拆一层）。
 */
(function (global) {
  'use strict';

  var DEFAULTS = {
    assetBase: 'sdk',
    wasmFile: 'aim-sdk-core.wasm',
    execFile: 'wasm_exec.js',
    dbBridgeFile: 'aim-db-bridge.js',
    readyFunction: 'initSDK',
    readyTimeout: 180000,
    // 打开后把 SDK 日志与 DB 桥统计镜像到 DOM（仅排查问题用，生产建议关闭）
    debug: false
  };

  var state = {
    configured: false,
    options: null,
    loaded: null,
    bootFailure: '',
    handler: null,
    listeners: [],
    typed: { exact: Object.create(null), prefixes: [], any: [] },
    recentEvents: [],
    stats: { emitted: 0, delivered: 0, failed: 0 },
    operationSeq: 0
  };

  /* ---------------- 调试：把内核日志镜像到 DOM，便于自动化读取 ---------------- */

  var logBuffer = [];

  function captureConsole() {
    if (!global.console || !global.document) return;
    ['log', 'info', 'warn', 'error'].forEach(function (level) {
      var origin = global.console[level];
      if (!origin || origin.__aimWrapped) return;
      var wrapped = function () {
        try {
          var text = Array.prototype.map.call(arguments, function (v) {
            if (typeof v === 'string') return v;
            try { return JSON.stringify(v); } catch (e) { return String(v); }
          }).join(' ').slice(0, 1200);
          logBuffer.push(level + ': ' + text);
          if (logBuffer.length > 400) logBuffer.splice(0, logBuffer.length - 400);
          var root = global.document.documentElement;
          if (root) root.dataset.aimlogs = JSON.stringify(logBuffer.slice(-120));
        } catch (e) { /* ignore */ }
        return origin.apply(global.console, arguments);
      };
      wrapped.__aimWrapped = true;
      global.console[level] = wrapped;
    });
  }

  function readLogs() {
    return logBuffer.slice();
  }

  /* ---------------- 工具 ---------------- */

  function joinUrl(base, file) {
    if (!base) return file;
    return base.replace(/\/+$/, '') + '/' + file.replace(/^\/+/, '');
  }

  function loadScript(src, marker) {
    return new Promise(function (resolve, reject) {
      var existing = document.querySelector('script[data-aim="' + marker + '"]');
      if (existing) { resolve(); return; }
      var script = document.createElement('script');
      script.src = src;
      script.async = true;
      script.setAttribute('data-aim', marker);
      script.onload = function () { resolve(); };
      script.onerror = function () { reject(new Error('加载脚本失败: ' + src)); };
      document.head.appendChild(script);
    });
  }

  function waitForGlobal(name, timeout) {
    var started = (global.performance && performance.now) ? performance.now() : Date.now();
    return new Promise(function (resolve, reject) {
      var tick = function () {
        if (typeof global[name] === 'function') { resolve(); return; }
        if (state.bootFailure) { reject(new Error('wasm 运行时已退出：' + state.bootFailure)); return; }
        var now = (global.performance && performance.now) ? performance.now() : Date.now();
        if (now - started > timeout) { reject(new Error('等待 wasm SDK 就绪超时：' + name)); return; }
        setTimeout(tick, 100);
      };
      tick();
    });
  }

  function nextOperationID() {
    state.operationSeq += 1;
    return 'aim_' + state.operationSeq + '_' + Math.random().toString(36).slice(2, 8);
  }

  function toError(info) {
    if (!info) return new Error('unknown sdk error');
    if (info instanceof Error) return info;
    var err = new Error((info.errMsg || ('errCode ' + info.errCode)) + (info.errCode ? ' (' + info.errCode + ')' : ''));
    err.errCode = info.errCode;
    err.operationID = info.operationID;
    return err;
  }

  function unwrap(value) {
    if (Array.isArray(value)) {
      if (value.length === 1) return value[0];
      if (value.length === 0) return undefined;
      return value;
    }
    return value;
  }

  function parseMaybeJson(value) {
    if (typeof value !== 'string') return value;
    var text = value.trim();
    if (!text) return value;
    if ((text.charAt(0) === '{' && text.charAt(text.length - 1) === '}') ||
        (text.charAt(0) === '[' && text.charAt(text.length - 1) === ']')) {
      try { return JSON.parse(text); } catch (e) { return value; }
    }
    return value;
  }

  /* ---------------- 加载 ---------------- */

  function configure(options) {
    var merged = {};
    Object.keys(DEFAULTS).forEach(function (k) { merged[k] = DEFAULTS[k]; });
    Object.keys(options || {}).forEach(function (k) { merged[k] = options[k]; });
    state.options = merged;
    state.configured = true;
    return merged;
  }

  function ensureOptions() {
    if (!state.configured) configure({});
    return state.options;
  }

  /* ---------------- wasm 二进制浏览器缓存 ---------------- */

  // aim.wasm 约 37MB，且静态站点（GitHub Pages/CDN）无法为单文件配置 Cache-Control。
  // 这里用 Cache Storage 做一层持久缓存：首次下载并校验 wasm 魔数后写入；
  // 后续页面加载直接命中缓存，不再重复下载。缓存按 URL（含 ?v= 构建版本/内容哈希）区分，
  // 新版本写入后清理同路径旧版本，避免同源缓存无限增长。无 Cache API / 配额不足时自动回退网络。
  var WASM_CACHE_NAME = 'aim-wasm-cache-v1';
  var wasmCacheWarned = false;

  function warnWasmCache(error) {
    if (wasmCacheWarned) return;
    wasmCacheWarned = true;
    if (global.console && console.warn) {
      console.warn('[aim-sdk] wasm 浏览器缓存不可用，已回退网络加载', error && error.message ? error.message : error);
    }
  }

  function isWasmBinary(bytes) {
    var view = new Uint8Array(bytes);
    return view.length >= 8 && view[0] === 0 && view[1] === 97 && view[2] === 115 && view[3] === 109;
  }

  function normalizeCacheURL(url) {
    try {
      if (typeof URL === 'function' && global.location && global.location.href) {
        return new URL(url, global.location.href).href;
      }
    } catch { /* ignore */ }
    return url;
  }

  function openWasmCache() {
    if (!global.caches || typeof global.caches.open !== 'function') return Promise.resolve(null);
    try {
      return global.caches.open(WASM_CACHE_NAME).catch(function (error) {
        warnWasmCache(error);
        return null;
      });
    } catch (error) {
      warnWasmCache(error);
      return Promise.resolve(null);
    }
  }

  function cleanupStaleWasmCache(cache, currentKey, wasmUrl) {
    if (!cache || typeof cache.keys !== 'function') return Promise.resolve();
    var currentPath = wasmUrl.split('?')[0];
    try { currentPath = new URL(currentKey).pathname; } catch { /* ignore */ }
    return cache.keys().then(function (keys) {
      return Promise.all(keys.map(function (item) {
        var key = typeof item === 'string' ? item : item && item.url;
        if (!key || key === currentKey) return null;
        var path = key.split('?')[0];
        try { path = new URL(key).pathname; } catch { /* ignore */ }
        // 只清理同一路径的旧版本 wasm 缓存，避免误删同站点其它缓存
        if (path === currentPath) return cache.delete(item);
        return null;
      }));
    }).catch(function (error) {
      warnWasmCache(error);
    });
  }

  function readCachedWasm(cache, key) {
    if (!cache) return Promise.resolve(null);
    return cache.match(key).then(function (cached) {
      if (!cached) return null;
      return cached.arrayBuffer().then(function (bytes) {
        if (isWasmBinary(bytes)) return bytes;
        // 缓存损坏或被 HTML 404 页面污染：删除后回退网络重新下载
        return cache.delete(key).catch(function () { return false; }).then(function () { return null; });
      });
    }).catch(function (error) {
      warnWasmCache(error);
      return null;
    });
  }

  function loadWasmBytes(wasmUrl) {
    var key = normalizeCacheURL(wasmUrl);
    var cacheRef = null;
    return openWasmCache().then(function (cache) {
      cacheRef = cache;
      return readCachedWasm(cache, key);
    }).then(function (cachedBytes) {
      if (cachedBytes) return cachedBytes;
      return fetch(wasmUrl).then(function (resp) {
        if (!resp.ok) throw new Error('下载 ' + wasmUrl + ' 失败：HTTP ' + resp.status + '（请确认 public/sdk 下四个文件齐全，且服务端静态目录没漏拷）');
        return resp.arrayBuffer();
      }).then(function (bytes) {
        if (!isWasmBinary(bytes)) {
          throw new Error('下载 ' + wasmUrl + ' 失败：返回内容不是有效的 wasm 二进制（可能被静态站点 404 页面替代）');
        }
        if (!cacheRef || typeof global.Response !== 'function') return bytes;
        var response = new global.Response(bytes, {
          status: 200,
          headers: { 'Content-Type': 'application/wasm', 'Content-Length': String(bytes.byteLength) }
        });
        return cacheRef.put(key, response).then(function () {
          return cleanupStaleWasmCache(cacheRef, key, wasmUrl);
        }).catch(function (error) {
          warnWasmCache(error);
        }).then(function () { return bytes; });
      });
    });
  }

  function boot() {
    var opts = ensureOptions();
    global.AIMDB_DEBUG = !!opts.debug;
    if (opts.debug) captureConsole();
    return loadScript(joinUrl(opts.assetBase, opts.execFile), 'exec')
      .then(function () {
        var GoCtor = global.Go;
        if (typeof GoCtor !== 'function') throw new Error('wasm_exec.js 未注册 Go 运行时');
        return loadScript(joinUrl(opts.assetBase, opts.dbBridgeFile), 'db-bridge');
      })
      .then(function () {
        var wasmUrl = joinUrl(opts.assetBase, opts.wasmFile);
        return loadWasmBytes(wasmUrl);
      })
      .then(function (bytes) {
        var go = new global.Go();
        return WebAssembly.instantiate(bytes, go.importObject).then(function (result) {
          go.run(result.instance).then(
            function () { state.bootFailure = state.bootFailure || 'Go 主协程已退出'; },
            function (error) { state.bootFailure = error && error.message ? error.message : String(error); }
          );
          return waitForGlobal(opts.readyFunction, opts.readyTimeout);
        });
      });
  }

  function load(options) {
    if (options) configure(options);
    if (!state.loaded) {
      state.loaded = boot().catch(function (error) {
        state.loaded = null;
        throw error;
      });
    }
    return state.loaded;
  }

  /* ---------------- 事件 ---------------- */

  function addTyped(container, handler) {
    if (typeof handler !== 'function') throw new Error('event handler must be a function');
    if (container.indexOf(handler) < 0) container.push(handler);
    return function () {
      var index = container.indexOf(handler);
      if (index >= 0) container.splice(index, 1);
    };
  }

  function addExact(type, handler, once) {
    if (typeof handler !== 'function') throw new Error('event handler must be a function');
    var list = state.typed.exact[type] || (state.typed.exact[type] = []);
    var wrapper = once ? function (payload) {
      offExact(type, wrapper);
      handler(payload);
    } : handler;
    list.push(wrapper);
    return function () { offExact(type, wrapper); };
  }

  function offExact(type, handler) {
    var list = state.typed.exact[type];
    if (!list) return;
    if (!handler) { delete state.typed.exact[type]; return; }
    var index = list.indexOf(handler);
    if (index >= 0) list.splice(index, 1);
    if (list.length === 0) delete state.typed.exact[type];
  }

  /** 订阅事件：'*' 等价于 onAny；'im.*' 等价于 onPrefix('im.')；其余为精确事件名。 */
  function onEvent(type, handler) {
    if (typeof type === 'function') return addTyped(state.typed.any, type); // 兼容旧版 onEvent(listener)
    if (!type || type === '*') return addTyped(state.typed.any, handler);
    if (typeof type === 'string' && type.slice(-2) === '.*') {
      return addPrefix(type.slice(0, -1), handler);
    }
    return addExact(type, handler, false);
  }

  function onceEvent(type, handler) {
    if (typeof type === 'string' && type.slice(-2) === '.*') {
      var prefix = type.slice(0, -1);
      var wrapper = function (payload) {
        offPrefix(prefix, wrapper);
        handler(payload);
      };
      return addPrefix(prefix, wrapper);
    }
    return addExact(type, handler, true);
  }

  function onPrefix(prefix, handler) {
    if (typeof handler !== 'function') throw new Error('event handler must be a function');
    var entry = { prefix: prefix, handler: handler };
    state.typed.prefixes.push(entry);
    return function () { offPrefix(prefix, handler); };
  }

  function offPrefix(prefix, handler) {
    state.typed.prefixes = state.typed.prefixes.filter(function (entry) {
      if (!handler) return entry.prefix !== prefix;
      return !(entry.prefix === prefix && entry.handler === handler);
    });
  }

  function offEvent(type, handler) {
    if (typeof type === 'function') {
      var fi = state.typed.any.indexOf(type);
      if (fi >= 0) state.typed.any.splice(fi, 1);
      return;
    }
    if (!type || type === '*') {
      if (!handler) { state.typed.any = []; return; }
      var ai = state.typed.any.indexOf(handler);
      if (ai >= 0) state.typed.any.splice(ai, 1);
      return;
    }
    if (type.slice(-2) === '.*') { offPrefix(type.slice(0, -1), handler); return; }
    offExact(type, handler);
  }

  function waitForEvent(type, options) {
    var opt = options || {};
    var timeoutMs = typeof opt.timeoutMs === 'number' ? opt.timeoutMs : 10000;
    return new Promise(function (resolve, reject) {
      var settled = false;
      var timer = null;
      var off = null;
      function finish(fn, value) {
        if (settled) return;
        settled = true;
        if (timer) clearTimeout(timer);
        if (opt.signal && opt.signal.removeEventListener) opt.signal.removeEventListener('abort', onAbort);
        if (off) off();
        fn(value);
      }
      function onAbort() { finish(reject, new Error('waitFor(' + type + ') aborted')); }
      if (opt.signal && opt.signal.aborted) { reject(new Error('waitFor(' + type + ') aborted')); return; }
      if (opt.signal && opt.signal.addEventListener) opt.signal.addEventListener('abort', onAbort, { once: true });
      timer = setTimeout(function () { finish(reject, new Error('waitFor(' + type + ') timed out after ' + timeoutMs + 'ms')); }, timeoutMs);
      off = onEvent(type, function (payload) {
        if (opt.predicate) {
          var matched = false;
          try { matched = !!opt.predicate(payload); } catch (error) { finish(reject, error); return; }
          if (!matched) return;
        }
        finish(resolve, payload);
      });
    });
  }

  function invokeListener(listener, payload) {
    try {
      listener(payload);
      state.stats.delivered += 1;
    } catch (error) {
      state.stats.failed += 1;
      if (global.console) console.error('[aim-sdk] listener error', error);
    }
  }

  function dispatch(json) {
    var payload;
    if (typeof json === 'string') {
      try { payload = JSON.parse(json); } catch (e) { payload = { event: 'unknown', raw: json }; }
    } else if (json && typeof json === 'object') {
      payload = json;
    } else {
      payload = { event: 'unknown', raw: String(json) };
    }
    state.stats.emitted += 1;
    state.recentEvents.push(payload);
    if (state.recentEvents.length > 100) state.recentEvents.splice(0, state.recentEvents.length - 100);
    var type = payload && payload.event ? String(payload.event) : 'unknown';
    // 固定分发顺序：精确订阅 → 前缀订阅（按注册顺序）→ 通配订阅 → 旧版全量监听。
    var exact = (state.typed.exact[type] || []).slice();
    for (var i = 0; i < exact.length; i += 1) invokeListener(exact[i], payload);
    var prefixes = state.typed.prefixes.slice();
    for (var p = 0; p < prefixes.length; p += 1) {
      if (type.indexOf(prefixes[p].prefix) === 0) invokeListener(prefixes[p].handler, payload);
    }
    var any = state.typed.any.slice();
    for (var a = 0; a < any.length; a += 1) invokeListener(any[a], payload);
    var legacy = state.listeners.slice();
    for (var l = 0; l < legacy.length; l += 1) invokeListener(legacy[l], payload);
  }

  function getEventStats() {
    var exactCount = 0;
    Object.keys(state.typed.exact).forEach(function (k) { exactCount += state.typed.exact[k].length; });
    return {
      emitted: state.stats.emitted,
      delivered: state.stats.delivered,
      failed: state.stats.failed,
      recent: state.recentEvents.length,
      exactListeners: exactCount,
      prefixListeners: state.typed.prefixes.length,
      anyListeners: state.typed.any.length,
      legacyListeners: state.listeners.length
    };
  }

  function getRecentEvents(limit) {
    var count = typeof limit === 'number' && limit > 0 ? limit : 100;
    return state.recentEvents.slice(-count);
  }

  function bindHandler() {
    if (state.handler) return;
    var register = global.commonEventFunc;
    if (typeof register !== 'function') throw new Error('wasm SDK 尚未注册 commonEventFunc');
    state.handler = function (json) { dispatch(json); };
    register(state.handler);
  }

  /* ---------------- 通用调用 ---------------- */

  function rawCall(name, params) {
    var fn = global[name];
    if (typeof fn !== 'function') {
      return Promise.reject(new Error('SDK 未导出方法: ' + name));
    }
    var opID = nextOperationID();
    var args = [opID].concat(params || []);
    var ret;
    try {
      ret = fn.apply(null, args);
    } catch (error) {
      return Promise.reject(error);
    }
    if (ret && typeof ret.then === 'function') {
      return ret.then(unwrap, function (info) { throw toError(info); });
    }
    return Promise.resolve(unwrap(ret));
  }

  function rawSync(name, params) {
    var fn = global[name];
    if (typeof fn !== 'function') throw new Error('SDK 未导出方法: ' + name);
    var opID = nextOperationID();
    return unwrap(fn.apply(null, [opID].concat(params || [])));
  }

  /* ---------------- 高层 API ---------------- */

  function createSession(config) {
    var session = {
      config: config || {},
      ready: false
    };

    session.on = function (type, handler) {
      if (typeof type === 'function') return addTyped(state.listeners, type);
      return onEvent(type, handler);
    };

    session.once = onceEvent;

    session.off = function (type, handler) {
      if (typeof type === 'function') {
        var index = state.listeners.indexOf(type);
        if (index >= 0) state.listeners.splice(index, 1);
        return;
      }
      offEvent(type, handler);
    };

    session.call = function (name) {
      return rawCall(name, Array.prototype.slice.call(arguments, 1));
    };

    session.callSync = function (name) {
      return rawSync(name, Array.prototype.slice.call(arguments, 1));
    };

    session.initialize = function (overrides) {
      var cfg = {};
      Object.keys(config || {}).forEach(function (k) { cfg[k] = config[k]; });
      Object.keys(overrides || {}).forEach(function (k) { cfg[k] = overrides[k]; });
      var payload = {
        systemType: cfg.systemType || 'web',
        platformID: cfg.platformID || 5,
        apiAddr: cfg.apiAddr,
        wsAddr: cfg.wsAddr,
        dataDir: cfg.dataDir || 'AIM_WEB_SDK',
        logLevel: cfg.logLevel === undefined ? 5 : cfg.logLevel,
        isLogStandardOutput: cfg.isLogStandardOutput === undefined ? false : cfg.isLogStandardOutput,
        isExternalExtensions: false
      };
      return load(cfg)
        .then(function () {
          bindHandler();
          var returned = global.initSDK(nextOperationID(), JSON.stringify(payload));
          var okFlag = unwrap(returned);
          if (okFlag === false) throw new Error('initSDK 返回 false');
          session.ready = true;
          return true;
        })
        .then(function () {
          session.login = function (userID, token) {
            return rawCall('login', [userID, token]);
          };
          session.logout = function () { return rawCall('logout', []); };
          session.getLoginStatus = function () { return rawCall('getLoginStatus', []); };
          session.sendMessage = function (message, recvID, groupID, options) {
            var opt = options || {};
            return rawCall('sendMessage', [
              JSON.stringify(message),
              recvID || '',
              groupID || '',
              JSON.stringify(opt.offlinePush || {}),
              !!opt.isOnlineOnly
            ]);
          };
          session.createTextMessage = function (text) {
            return parseMaybeJson(rawSync('createTextMessage', [text]));
          };
          session.getConversations = function () { return parseMaybeJson(rawCall('getAllConversationList', [])); };
          session.getHistory = function (params) { return parseMaybeJson(rawCall('getAdvancedHistoryMessageList', [JSON.stringify(params || {})])); };
          session.markAsRead = function (conversationID) { return rawCall('markConversationMessageAsRead', [conversationID]); };
          session.revokeMessage = function (conversationID, clientMsgID) {
            return rawCall('revokeMessage', [conversationID, clientMsgID]);
          };
          session.getTotalUnread = function () { return rawCall('getTotalUnreadMsgCount', []); };
          session.getFriends = function () { return parseMaybeJson(rawCall('getFriendList', [])); };
          session.getGroups = function () { return parseMaybeJson(rawCall('getJoinedGroupList', [])); };
          session.getSelf = function () { return parseMaybeJson(rawCall('getSelfUserInfo', [])); };
          return session;
        });
    };

    session.withSession = function (fn) {
      return load().then(function () { bindHandler(); return fn(session); });
    };

    return session;
  }

  global.AIMWasm = {
    version: '1.0.0',
    configure: configure,
    load: load,
    dispatch: dispatch,
    create: function (config) {
      var session = createSession(config);
      return session;
    },
    ready: function (config) {
      var session = createSession(config);
      return session.initialize();
    },
    call: function (name) {
      return rawCall(name, Array.prototype.slice.call(arguments, 1));
    },
    callSync: function (name) {
      return rawSync(name, Array.prototype.slice.call(arguments, 1));
    },
    unwrap: unwrap,
    bindHandler: bindHandler,
    on: onEvent,
    onEvent: onEvent,
    onPrefix: onPrefix,
    onAny: function (handler) { return addTyped(state.typed.any, handler); },
    once: onceEvent,
    off: offEvent,
    waitFor: waitForEvent,
    getEventStats: getEventStats,
    getRecentEvents: getRecentEvents,
    getRuntimeFailure: function () { return state.bootFailure; },
    readLogs: readLogs,
    isReady: function () { return !!state.loaded && typeof global.initSDK === 'function'; }
  };
})(typeof globalThis !== 'undefined' ? globalThis : window);
