// AIM SDK Web 本地账号注册表测试：IndexedDB + WebCrypto，真实桥接文件。
// 运行：node --test test/account-registry.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { indexedDB, IDBKeyRange } from "fake-indexeddb";

const here = dirname(fileURLToPath(import.meta.url));
globalThis.indexedDB = indexedDB;
globalThis.IDBKeyRange = IDBKeyRange;
globalThis.crypto ??= (await import("node:crypto")).webcrypto;

const bridgeSource = readFileSync(join(here, "..", "wasm", "aim-db-bridge.js"), "utf8");

function loadBridge() {
  // 桥接文件是 IIFE，直接在当前全局上下文执行。
  new Function(bridgeSource)();
  return globalThis.AIMDBBridge;
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

test("local account id is a stable lower-case uuid and db name hides user id", async () => {
  const bridge = loadBridge();
  const first = await globalThis.initDB("alice@example.com", "/tmp");
  assert.equal(JSON.parse(first).errCode, 0);
  const id = bridge.localAccountID();
  assert.match(id, UUID_RE);
  assert.equal(id, id.toLowerCase());
  assert.ok(!bridge.databaseName().includes("alice"), "database name must not embed user id");

  await globalThis.close();
  await globalThis.initDB("alice@example.com", "/tmp");
  assert.equal(bridge.localAccountID(), id, "same user must reuse the same local account id");

  await globalThis.close();
  await globalThis.initDB("bob@example.com", "/tmp");
  assert.notEqual(bridge.localAccountID(), id, "different users must get different accounts");
});

test("registry record is encrypted at rest", async () => {
  loadBridge();
  await globalThis.initDB("carol@example.com", "/tmp");
  const rows = await new Promise((resolve, reject) => {
    const req = indexedDB.open("aim_system", 1);
    req.onsuccess = () => {
      const db = req.result;
      const tx = db.transaction("account_registry", "readonly");
      const all = tx.objectStore("account_registry").getAll();
      all.onsuccess = () => resolve(all.result);
      all.onerror = () => reject(all.error);
    };
    req.onerror = () => reject(req.error);
  });
  assert.ok(rows.length >= 1);
  const serialized = JSON.stringify(rows);
  assert.ok(!serialized.includes("carol@example.com"), "plaintext user id must not be stored");
  assert.ok(rows[0].record && rows[0].record.ct && rows[0].record.iv, "record must be ciphertext");
});

test("legacy user-id named database is adopted without data loss", async () => {
  await new Promise((resolve, reject) => {
    const req = indexedDB.open("AIM_v3_dave", 1);
    req.onupgradeneeded = () => req.result.createObjectStore("kv", { keyPath: "k" });
    req.onsuccess = () => { req.result.close(); resolve(); };
    req.onerror = () => reject(req.error);
  });
  const bridge = loadBridge();
  await globalThis.initDB("dave", "/tmp");
  assert.equal(bridge.databaseName(), "AIM_v3_dave", "existing legacy data must stay readable");
  assert.match(bridge.localAccountID(), UUID_RE);
});
