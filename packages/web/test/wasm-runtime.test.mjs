// WASM 运行时集成测试：真实 Go Core（wasm）在 Node 中加载并走统一协议。
// 前置：`npm run build:wasm` 生成 wasm/aim.wasm 与 wasm/wasm_exec.js（缺失时自动 skip）。
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { AIMClient, AIMError, ErrorCode, WasmRuntime } from "../dist/index.js";

const here = dirname(fileURLToPath(import.meta.url));
const wasmDir = resolve(here, "../wasm");
const wasmPath = join(wasmDir, "aim.wasm");
const wasmExecPath = join(wasmDir, "wasm_exec.js");
const ready = existsSync(wasmPath) && existsSync(wasmExecPath);

const source = { wasmPath, wasmExecPath };

test("wasm runtime opens a client and reports protocol status", { skip: !ready && "run npm run build:wasm first" }, async () => {
  const runtime = new WasmRuntime();
  await runtime.start(source);
  assert.equal(typeof globalThis.__aimUnifiedEvent, "function");
  assert.equal(typeof globalThis.__aimEngineSend, "function");

  const handle = await runtime.open(
    JSON.stringify({
      apiUrl: "http://127.0.0.1:1",
      wsUrl: "ws://127.0.0.1:1",
      engine: "none",
      systemType: "node-test",
      platformID: 5,
      deviceID: "p7d-node-test",
    }),
  );
  assert.match(handle, /^c\d+$/);

  const status = JSON.parse(await runtime.call(handle, "client.status", {}));
  assert.equal(status.protocol, "aim.v1");
  assert.equal(status.handle, handle);
  assert.equal(status.deviceID, "p7d-node-test");
  assert.equal(status.initialized, true);

  await assert.rejects(
    () => runtime.call(handle, "rtc.group.definitelyMissing", {}),
    (err) => err instanceof AIMError && err.code === ErrorCode.UnknownMethod,
  );

  runtime.close(handle);
  await assert.rejects(
    () => runtime.call(handle, "client.status", {}),
    (err) => err instanceof AIMError && err.code === ErrorCode.InvalidArgument,
  );

  // 同一 Go 实例可再开第二个句柄，说明句柄隔离生效。
  const second = await runtime.open(
    JSON.stringify({ apiUrl: "http://127.0.0.1:1", wsUrl: "ws://127.0.0.1:1", engine: "none", platformID: 5 }),
  );
  assert.notEqual(second, handle);
  runtime.close(second);
  runtime.dispose();
  assert.equal(globalThis.__aimUnifiedEvent, undefined);
});

test("AIMClient exposes unified IM/RTC API surface", { skip: !ready && "run npm run build:wasm first" }, async () => {
  const client = new AIMClient({
    apiUrl: "http://127.0.0.1:1",
    wsUrl: "ws://127.0.0.1:1",
    engine: "none",
    platformID: 5,
    systemType: "node-test",
    deviceID: "p7d-client-test",
    wasm: source,
  });

  await assert.rejects(() => client.status(), (err) => err instanceof AIMError && err.code === ErrorCode.NotInitialized);
  await client.initialize();
  await client.initialize(); // 幂等

  const status = await client.status();
  assert.equal(status.protocol, "aim.v1");
  assert.equal(status.systemType ?? "node-test", "node-test");

  const info = await client.device.info();
  assert.equal(info.deviceID, "p7d-client-test");
  assert.equal(info.protocol, "aim.v1");

  // 未登录时 IM/RTC 必须返回统一错误码，而不是 JS 侧假成功。
  await assert.rejects(() => client.im.sendText({ recvID: "u", text: "hi" }), (err) => err instanceof AIMError);
  await assert.rejects(() => client.rtc.startCall("u", 1), (err) => err instanceof AIMError);

  let unsubscribed = false;
  const off = client.on("call.started", () => {
    unsubscribed = true;
  });
  off();
  assert.equal(unsubscribed, false);

  await client.close();
  await assert.rejects(() => client.status(), (err) => err instanceof AIMError && err.code === ErrorCode.NotInitialized);
  await client.close(); // 幂等
});
