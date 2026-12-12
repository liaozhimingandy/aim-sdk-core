# Node.js binding

`aim_sdk.js` loads the same C ABI library as C/C++/Qt, Python, .NET and Java.
It uses [koffi](https://koffi.dev/) (prebuilt FFI, no node-gyp).

```bash
npm install
AIM_SDK_LIBRARY=/path/to/libaim_sdk.so node test_smoke.js
```

```js
const { AimSdk } = require('@aim-im/aim-sdk');
const sdk = new AimSdk(process.env.AIM_SDK_LIBRARY);

sdk.onEvent((event, data) => console.log(event, data));
sdk.init({ ... });
const result = await sdk.callSync('GetSdkVersion');
console.log(result.code, result.data);
```

Works in Node.js and Electron main process. The SDK is a native library, so it
must not be loaded in a browser renderer process.
