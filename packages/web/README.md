# `@aim-im/sdk-web`

AIM 统一 SDK 的 Web 实现：Go Core 编译为 WASM，TypeScript 门面，LiveKit 负责媒体。

```ts
import { AIMClient } from "@aim-im/sdk-web";

const client = new AIMClient({
  apiUrl: "https://im.example.com",
  wsUrl: "wss://im.example.com/ws",
  wasm: {
    wasmURL: "/aim-sdk/aim.wasm",
    execURL: "/aim-sdk/wasm_exec.js",
    dbBridgeURL: "/aim-sdk/aim-db-bridge.js",
  },
});
await client.initialize();
await client.login({ userID: "u1", token });
await client.im.sendText("u2", "hello");
client.on("im.message.new", (e) => console.log(e.type, e.payload));
```

完整文档：`docs/platform/AIM_WEB_SDK.md`；API 清单：`docs/platform/AIM_SDK_API_REFERENCE.md`。

## 构建

```bash
node scripts/build-wasm.mjs
npx tsc -p tsconfig.json
node --test test/*.test.mjs
node scripts/check-protocol.mjs
```

## 安全提示

- 不要在前端放置 LiveKit API Secret 或服务端租户密钥。
- IM WebSocket 与 LiveKit WebRTC 是两条独立通道，不要合并。
- 一个 WASM 实例内 IM 内核是单例，多账号请用多页面/多实例。

## 许可证

包元数据声明 `Apache-2.0`，但内含 Go Core（AGPL-3.0），分发前需按 `docs/platform/AIM_SDK_RELEASE_GUIDE.md` 第 7 节处理。
