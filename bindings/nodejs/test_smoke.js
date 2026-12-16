'use strict';
const assert = require('assert');
const path = require('path');
const { AimSdk } = require('./aim_sdk');

(async () => {
  const guard = setTimeout(() => { console.error('callback timeout'); process.exit(1); }, 8000);
  const lib = process.env.AIM_SDK_LIBRARY || path.join(__dirname, '../../build/libaim_sdk.so');
  const sdk = new AimSdk(lib);
  assert.strictEqual(sdk.version(), 'v26.12.0-beta');

  let r = await sdk.callSync('GetSdkVersion');
  assert.strictEqual(r.code, 0);
  assert.strictEqual(r.data, 'v26.12.0-beta');

  r = await sdk.callSync('NoSuchMethod');
  assert.notStrictEqual(r.code, 0);
  assert.ok(r.error);

  r = await sdk.login('u', 't', 'op-node');
  assert.notStrictEqual(r.code, 0);
  assert.ok(r.error);

  clearTimeout(guard);
  console.log('Node.js C ABI smoke PASS');
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
