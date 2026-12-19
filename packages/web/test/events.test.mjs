// 事件总线单测：精确/前缀/通配顺序、once、waitFor、异常隔离与历史统计。
import assert from "node:assert/strict";
import test from "node:test";

import { EventBus } from "../dist/index.js";

const env = (type, seq = 1, payload = {}) => ({
  protocol: "aim.v1",
  handle: "c1",
  seq,
  category: type.split(".")[0],
  type,
  key: `${type}:${seq}`,
  at: Date.now(),
  payload,
});

test("event bus dispatches exact -> prefix -> any and isolates throwing listeners", () => {
  const errors = [];
  const bus = new EventBus({ historySize: 3, onError: (error) => errors.push(error) });
  const order = [];
  const offExact = bus.on("im.message", () => order.push("exact"));
  bus.onPrefix("im.", () => order.push("prefix"));
  bus.onAny(() => order.push("any"));
  bus.on("im.message", () => { throw new Error("boom"); });

  bus.emit(env("im.message", 1, { text: "hi" }));
  assert.deepEqual(order, ["exact", "prefix", "any"]);
  assert.equal(errors.length, 1);
  assert.equal(errors[0].message, "boom");

  const stats = bus.stats();
  assert.equal(stats.emitted, 1);
  assert.equal(stats.failed, 1);
  assert.equal(stats.delivered, 3); // 成功回调：exact + prefix + any；抛错回调只计 failed
  offExact();
  bus.emit(env("rtc.call", 2));
  assert.equal(bus.stats().emitted, 2);
});

test("event bus once and waitFor only resolve on matching event", async () => {
  const bus = new EventBus();
  let onceCount = 0;
  bus.once("im.revoke", () => { onceCount += 1; });
  const wait = bus.waitFor("im.revoke", { predicate: (e) => e.payload?.clientMsgID === "m2", timeoutMs: 1000 });
  bus.emit(env("im.revoke", 1, { clientMsgID: "m1" }));
  bus.emit(env("im.revoke", 2, { clientMsgID: "m2" }));
  const got = await wait;
  assert.equal(got.payload.clientMsgID, "m2");
  bus.emit(env("im.revoke", 3, { clientMsgID: "m3" }));
  assert.equal(onceCount, 1);
});

test("event bus waitFor times out and recent history is bounded", async () => {
  const bus = new EventBus({ historySize: 2 });
  bus.emit(env("a", 1));
  bus.emit(env("b", 2));
  bus.emit(env("c", 3));
  assert.deepEqual(bus.recent().map((e) => e.type), ["b", "c"]);
  await assert.rejects(bus.waitFor("missing", { timeoutMs: 20 }), /timed out/);
});