'use strict';

const koffi = require('koffi');

const ResultCb = koffi.proto('void AimResultCb(int code, const char *data, const char *errMsg, void *userData)');
const EventCb = koffi.proto('void AimEventCb(const char *eventJson, void *userData)');

class AimSdk {
  constructor(libraryPath) {
    const path = libraryPath || process.env.AIM_SDK_LIBRARY;
    if (!path) throw new Error('set AIM_SDK_LIBRARY or pass library path');
    this.lib = koffi.load(path);
    this.versionFn = this.lib.func('void *aim_sdk_version()');
    this.freeFn = this.lib.func('void aim_sdk_free_string(void *value)');
    this.setEventFn = this.lib.func('void aim_sdk_set_event_callback(AimEventCb *cb, void *userData)');
    this.initFn = this.lib.func('int aim_sdk_init(const char *configJson, const char *operationId)');
    this.uninitFn = this.lib.func('void aim_sdk_uninit(const char *operationId)');
    this.loginFn = this.lib.func('int aim_sdk_login(const char *userId, const char *token, const char *operationId, AimResultCb *cb, void *userData)');
    this.logoutFn = this.lib.func('int aim_sdk_logout(const char *operationId, AimResultCb *cb, void *userData)');
    this.callFn = this.lib.func('int aim_sdk_call(const char *method, const char *argsJson, const char *operationId, AimResultCb *cb, void *userData)');
    this.statusFn = this.lib.func('int aim_sdk_get_login_status(const char *operationId)');
    this.userIdFn = this.lib.func('void *aim_sdk_get_login_user_id()');
    this._eventCb = null;
  }

  _takeString(ptr) {
    if (!ptr) return '';
    const value = koffi.decode(ptr, 'char', -1);
    this.freeFn(ptr);
    return value;
  }

  version() {
    return this._takeString(this.versionFn());
  }

  onEvent(handler) {
    if (this._eventCb) koffi.unregister(this._eventCb);
    this._eventCb = handler ? koffi.register((eventJson) => {
      let parsed;
      try { parsed = JSON.parse(eventJson); } catch (_) { parsed = { event: 'raw', data: eventJson }; }
      handler(parsed.event, parsed.data);
    }, 'AimEventCb *') : null;
    this.setEventFn(this._eventCb, null);
  }

  init(config, operationId = 'node-init') {
    const json = typeof config === 'string' ? config : JSON.stringify(config);
    return this.initFn(json, operationId);
  }

  uninit(operationId = 'node-uninit') {
    this.uninitFn(operationId);
  }

  _resultPromise(invoke) {
    return new Promise((resolve) => {
      const cb = koffi.register((code, data, errMsg) => {
        koffi.unregister(cb);
        resolve({ code, data: data || '', error: errMsg || '' });
      }, 'AimResultCb *');
      const rc = invoke(cb);
      if (rc < 0) {
        koffi.unregister(cb);
        resolve({ code: rc, data: '', error: 'local argument error' });
      }
    });
  }

  login(userId, token, operationId = 'node-login') {
    return this._resultPromise((cb) => this.loginFn(userId, token, operationId, cb, null));
  }

  logout(operationId = 'node-logout') {
    return this._resultPromise((cb) => this.logoutFn(operationId, cb, null));
  }

  call(method, args = [], operationId = `node-${method}`) {
    const argsJson = JSON.stringify(args);
    return this._resultPromise((cb) => this.callFn(method, argsJson, operationId, cb, null));
  }

  async callSync(method, args = [], operationId = `node-${method}`) {
    return this.call(method, args, operationId);
  }

  loginStatus(operationId = 'node-status') {
    return this.statusFn(operationId);
  }

  loginUserId() {
    return this._takeString(this.userIdFn());
  }
}

module.exports = { AimSdk };
