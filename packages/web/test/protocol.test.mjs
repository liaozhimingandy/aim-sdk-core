// 协议常量、错误映射、事件总线、LiveKit 适配的纯 JS 单测（不需要 wasm）。
import assert from "node:assert/strict";
import test from "node:test";

import {
  AIMError,
  ErrorCode,
  EventBus,
  LiveKitMediaEngine,
  METHODS,
  PROTOCOL_VERSION,
  parseError,
} from "../dist/index.js";

test("protocol constants are stable", () => {
  assert.equal(PROTOCOL_VERSION, "aim.v1");
  assert.ok(METHODS.length >= 40, `method count ${METHODS.length}`);
  assert.equal(new Set(METHODS).size, METHODS.length, "duplicate method names");
  for (const m of ["client.status", "auth.login", "im.sendText", "rtc.startCall", "rtc.group.start"]) {
    assert.ok(METHODS.includes(m), `missing ${m}`);
  }
});

test("error codes match cross-platform table", () => {
  assert.equal(ErrorCode.InvalidArgument, 4001);
  assert.equal(ErrorCode.NotInitialized, 4002);
  assert.equal(ErrorCode.NotLoggedIn, 4003);
  assert.equal(ErrorCode.GroupCallFull, 1810);
  assert.equal(ErrorCode.EngineNotReady, 1820);
  assert.equal(ErrorCode.MediaNotConnected, 1821);
});

test("parseError maps Go error JSON to AIMError", () => {
  const err = parseError('{"code":1810,"kind":"rtc_group_full","message":"group full","retryable":false}');
  assert.ok(err instanceof AIMError);
  assert.equal(err.code, 1810);
  assert.equal(err.kind, "rtc_group_full");
  assert.equal(err.message, "group full");
  assert.equal(err.canRetry, false);

  const wrapped = parseError('{"ok":false,"error":{"code":4001,"kind":"invalid_argument","message":"bad"}}');
  assert.equal(wrapped.code, 4001);

  const plain = parseError("not json");
  assert.equal(plain.code, ErrorCode.Internal);
  assert.equal(parseError("").code, ErrorCode.Internal);
});

test("event bus supports unsubscribe and isolates handler errors", () => {
  const bus = new EventBus();
  const got = [];
  const off = bus.on("call.started", (env) => got.push(env.type));
  bus.on("call.started", () => {
    throw new Error("boom");
  });
  const any = [];
  bus.onAny((env) => any.push(env.seq));

  bus.emit({ protocol: "aim.v1", handle: "c1", seq: 1, category: "rtc", type: "call.started", key: "k", at: 1 });
  assert.deepEqual(got, ["call.started"]);
  assert.deepEqual(any, [1]);

  off();
  bus.emit({ protocol: "aim.v1", handle: "c1", seq: 2, category: "rtc", type: "call.started", key: "k", at: 2 });
  assert.deepEqual(got, ["call.started"]);
  assert.deepEqual(any, [1, 2]);
  bus.clear();
  bus.emit({ protocol: "aim.v1", handle: "c1", seq: 3, category: "rtc", type: "call.started", key: "k", at: 3 });
  assert.deepEqual(any, [1, 2]);
});

test("livekit media engine translates core commands", async () => {
  const events = [];
  const calls = [];
  const handlers = new Map();
  const fakeModule = {
    Room: class {
      localParticipant = {
        identity: "local",
        setMicrophoneEnabled: async (enabled) => calls.push(["mic", enabled]),
        setCameraEnabled: async (enabled) => calls.push(["cam", enabled]),
        setVideoQuality: async (q) => calls.push(["quality", q]),
      };
      constructor() {
        this.localParticipant = this.localParticipant;
      }
      async connect(url, token) {
        calls.push(["connect", url, token]);
        handlers.get("Connected")?.();
      }
      async disconnect() {
        calls.push(["disconnect"]);
      }
      on(event, handler) {
        handlers.set(event, handler);
      }
      off(event) {
        handlers.delete(event);
      }
    },
    RoomEvent: {
      Connected: "Connected",
      Reconnecting: "Reconnecting",
      Reconnected: "Reconnected",
      Disconnected: "Disconnected",
      ParticipantConnected: "ParticipantConnected",
      ParticipantDisconnected: "ParticipantDisconnected",
      TrackSubscribed: "TrackSubscribed",
      TrackUnsubscribed: "TrackUnsubscribed",
    },
  };

  const engine = new LiveKitMediaEngine({ module: fakeModule, onEvent: (e) => events.push(e) });
  await engine.handler("connect", { url: "ws://lk", token: "tok" });
  assert.deepEqual(calls[0], ["connect", "ws://lk", "tok"]);
  assert.equal(events.at(-1).kind, "connected");

  await engine.handler("publishAudio", { enabled: true });
  await engine.handler("setMicrophoneEnabled", { enabled: false });
  await engine.handler("publishVideo", { enabled: true });
  await engine.handler("setVideoQuality", { quality: "high" });
  assert.deepEqual(calls.slice(1), [
    ["mic", true],
    ["mic", false],
    ["cam", true],
    ["quality", "high"],
  ]);

  const devices = await engine.handler("devices", {});
  assert.deepEqual(devices, { devices: [] });

  await assert.rejects(() => engine.handler("nope", {}), /unsupported media command/);

  await engine.dispose();
  assert.ok(calls.some((c) => c[0] === "disconnect"));
});
