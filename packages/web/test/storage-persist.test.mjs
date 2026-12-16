// AIM SDK Web 持久化/OPFS 测试：真实桥接文件 + 模拟浏览器 storage manager。
// 运行：node --test test/storage-persist.test.mjs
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

function setNavigator(value) {
  Object.defineProperty(globalThis, "navigator", { value, configurable: true });
}

function loadBridge() {
  new Function(bridgeSource)();
  return globalThis.AIMDBBridge;
}

// fakeFileSystem 记录 OPFS 目录创建路径，便于断言账号隔离。
function fakeFileSystem() {
  const created = [];
  function dir(name) {
    return {
      getDirectoryHandle(child, opts) {
        created.push(child);
        if (!opts || !opts.create) {
          const err = new Error("not found");
          err.name = "NotFoundError";
          return Promise.reject(err);
        }
        return Promise.resolve(dir(child));
      },
    };
  }
  return { created, root: dir("root") };
}

function grantingStorage(fs, calls) {
  return {
    storage: {
      persisted: async () => {
        calls.persisted++;
        return false;
      },
      persist: async () => {
        calls.persist++;
        return true;
      },
      estimate: async () => ({ usage: 1024, quota: 512 * 1024 * 1024 }),
      getDirectory: async () => fs.root,
    },
  };
}

test("browser grants persistence: request is made once and OPFS is scoped per account", async () => {
  const calls = { persist: 0, persisted: 0 };
  const fs = fakeFileSystem();
  setNavigator(grantingStorage(fs, calls));
  const bridge = loadBridge();
  await globalThis.initDB("erin@example.com", "/tmp");
  assert.equal(calls.persist, 1, "persist() must be requested exactly once per init");
  assert.equal(calls.persisted, 1, "persisted() must be checked before requesting");
  const status = await bridge.storageStatus();
  assert.equal(status.persistSupported, true);
  assert.equal(status.persistGranted, true);
  assert.equal(status.quotaSupported, true);
  assert.equal(status.quota, 512 * 1024 * 1024);
  assert.equal(status.opfsReady, true, "OPFS must be ready when the browser supports it");
  assert.ok(fs.created.includes("aim"), "OPFS root must be aim/");
  assert.ok(fs.created.includes(bridge.localAccountID()), "OPFS must be scoped to the local account id");
  assert.ok(fs.created.includes("resources"), "OPFS account must own a resources directory");
});

test("browser denies persistence: state stays truthful and data still works", async () => {
  setNavigator({
    storage: {
      persisted: async () => false,
      persist: async () => false,
      estimate: async () => ({ usage: 0, quota: 0 }),
      getDirectory: async () => fakeFileSystem().root,
    },
  });
  const bridge = loadBridge();
  const res = await globalThis.initDB("frank@example.com", "/tmp");
  assert.equal(JSON.parse(res).errCode, 0, "denied persistence must not break the SDK");
  const status = await bridge.storageStatus();
  assert.equal(status.persistGranted, false);
  assert.equal(status.opfsReady, true);
});

test("storage API missing: bridge reports unsupported instead of pretending", async () => {
  setNavigator({});
  const bridge = loadBridge();
  await globalThis.initDB("gina@example.com", "/tmp");
  const status = await bridge.storageStatus();
  assert.equal(status.persistSupported, false);
  assert.equal(status.persistGranted, false);
  assert.equal(status.opfsSupported, false);
  assert.equal(status.opfsReady, false);
});

test("persist() rejection is recorded, not swallowed", async () => {
  setNavigator({
    storage: {
      persisted: async () => false,
      persist: async () => {
        throw new Error("blocked by permissions policy");
      },
      estimate: async () => ({ usage: 0, quota: 0 }),
      getDirectory: async () => {
        const err = new Error("opfs disabled");
        err.name = "SecurityError";
        throw err;
      },
    },
  });
  const bridge = loadBridge();
  await globalThis.initDB("helen@example.com", "/tmp");
  const status = await bridge.storageStatus();
  assert.equal(status.persistGranted, false);
  assert.match(status.error, /persist|opfs/);
  assert.equal(status.opfsReady, false);
});
