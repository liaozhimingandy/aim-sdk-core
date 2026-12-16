#!/usr/bin/env node
// 构建 Web SDK 所需的 wasm 产物：
//   1) 用仓库内的 Go 交叉编译 wasm/p7d -> wasm/aim.wasm
//   2) 从 GOROOT/lib/wasm 复制官方 wasm_exec.js（保留 BSD 许可证头）
// 产物不入仓（体积大），由本脚本可复现生成。

import { execFileSync } from "node:child_process";
import { mkdirSync, copyFileSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const pkgRoot = resolve(here, "..");
const repoRoot = resolve(pkgRoot, "../..");
const outDir = join(pkgRoot, "wasm");

const goBin = process.env.GO ?? "go";
const env = {
  ...process.env,
  CGO_ENABLED: "0",
  GOOS: "js",
  GOARCH: "wasm",
  GOFLAGS: "-mod=readonly",
  GOPROXY: process.env.GOPROXY ?? "https://goproxy.cn,direct",
};

mkdirSync(outDir, { recursive: true });

const wasmOut = join(outDir, "aim.wasm");
console.log(`[wasm] go build ./wasm/p7d -> ${wasmOut}`);
execFileSync(goBin, ["build", "-trimpath", "-ldflags", "-s -w", "-o", wasmOut, "./wasm/p7d"], {
  cwd: repoRoot,
  env,
  stdio: "inherit",
});

const goroot = execFileSync(goBin, ["env", "GOROOT"], { encoding: "utf8" }).trim();
const execSrc = join(goroot, "lib", "wasm", "wasm_exec.js");
const execDst = join(outDir, "wasm_exec.js");
copyFileSync(execSrc, execDst);
console.log(`[wasm] wasm_exec.js <- ${execSrc}`);

// DB 桥：wasm 版 Go Core 的本地库实现依赖它（wasm/exec 调用 JS 全局函数）。
const dbBridgeSrc = join(repoRoot, "wasm", "js", "aim-db-bridge.js");
const dbBridgeDst = join(outDir, "aim-db-bridge.js");
copyFileSync(dbBridgeSrc, dbBridgeDst);
console.log(`[wasm] aim-db-bridge.js <- ${dbBridgeSrc}`);

const size = statSync(wasmOut).size;
console.log(`[wasm] aim.wasm ${size} bytes`);
if (size < 1_000_000) {
  console.error("[wasm] 产物异常偏小，构建可能失败");
  process.exit(1);
}
