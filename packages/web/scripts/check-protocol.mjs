#!/usr/bin/env node
// 协议一致性门禁：TS 的 METHODS 必须与 Go `bindings/unified/protocol.go` 完全一致。
// 其它语言（Swift/Kotlin/Dart）的常量清单也由 check-platform-protocols 脚本按同一清单校验。

import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, "../../..");

function goMethods() {
  const src = readFileSync(join(repoRoot, "bindings/unified/protocol.go"), "utf8");
  const start = src.indexOf("func MethodNames()");
  if (start < 0) throw new Error("MethodNames not found in protocol.go");
  const end = src.indexOf("\n}", start);
  const block = src.slice(start, end);
  return [...block.matchAll(/"([^"]+)"/g)].map((m) => m[1]);
}

function tsMethods() {
  const src = readFileSync(join(here, "../src/protocol.ts"), "utf8");
  const start = src.indexOf("export const METHODS = [");
  const end = src.indexOf("] as const;", start);
  const block = src.slice(start, end);
  return [...block.matchAll(/"([^"]+)"/g)].map((m) => m[1]);
}

const go = goMethods();
const ts = tsMethods();
const missing = go.filter((m) => !ts.includes(m));
const extra = ts.filter((m) => !go.includes(m));

if (missing.length || extra.length) {
  console.error("protocol mismatch");
  if (missing.length) console.error("missing in TS:", missing);
  if (extra.length) console.error("extra in TS:", extra);
  process.exit(1);
}
if (go.join() !== ts.join()) {
  console.error("protocol order mismatch (order is part of the contract for codegen)");
  process.exit(1);
}
console.log(`protocol OK: ${go.length} methods identical`);
