// Node 专用辅助：只在检测到 Node 运行时动态加载，浏览器打包不会引入 node 内置模块。
import { createRequire } from "node:module";
import fs from "node:fs";

/** Go 官方 wasm runtime 在 Node 下需要的全局（对齐 wasm_exec_node.js 的准备工作）。 */
export function prepareNodeGlobals(fromUrl: string): void {
  const require = createRequire(fromUrl);
  const g = globalThis as unknown as Record<string, unknown>;
  g.require ??= require;
  g.fs ??= fs;
  g.path ??= require("node:path");
  // Node 20+ 的 crypto/performance 是只读 getter，不能直接赋值。
  if (!("crypto" in g)) {
    Object.defineProperty(g, "crypto", { value: require("node:crypto").webcrypto ?? require("node:crypto"), configurable: true });
  }
  if (!("performance" in g)) {
    Object.defineProperty(g, "performance", { value: require("node:perf_hooks").performance, configurable: true });
  }
}

export function readTextFile(path: string): string {
  return fs.readFileSync(path, "utf8");
}

export function readBinaryFile(path: string): ArrayBuffer {
  const buf = fs.readFileSync(path);
  return buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength) as ArrayBuffer;
}
