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
        return fetch(wasmUrl).then(function (resp) {
          if (!resp.ok) throw new Error('下载 ' + wasmUrl + ' 失败：HTTP ' + resp.status + '（请确认 public/sdk 下四个文件齐全，且服务端静态目录没漏拷）');
          return resp.arrayBuffer();
        });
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

  function dispatch(json) {
    var payload;
    try { payload = JSON.parse(json); } catch (e) { payload = { event: 'unknown', raw: json }; }
    state.listeners.slice().forEach(function (listener) {
      try { listener(payload); } catch (error) {
        if (global.console) console.error('[aim-sdk] listener error', error);
      }
    });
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

    session.on = function (listener) {
      state.listeners.push(listener);
      return function () {
        var index = state.listeners.indexOf(listener);
        if (index >= 0) state.listeners.splice(index, 1);
      };
    };

    session.off = function (listener) {
      var index = state.listeners.indexOf(listener);
      if (index >= 0) state.listeners.splice(index, 1);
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
    onEvent: function (listener) {
      state.listeners.push(listener);
      return function () {
        var index = state.listeners.indexOf(listener);
        if (index >= 0) state.listeners.splice(index, 1);
      };
    },
    getRuntimeFailure: function () { return state.bootFailure; },
    readLogs: readLogs,
    isReady: function () { return !!state.loaded && typeof global.initSDK === 'function'; }
  };
})(typeof globalThis !== 'undefined' ? globalThis : window);
