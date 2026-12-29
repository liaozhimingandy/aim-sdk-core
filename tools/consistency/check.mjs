#!/usr/bin/env node
// 跨平台一致性检查：以 spec/aim-protocol.json（Go 生成）为唯一真源，
// 校验各平台源码里的方法表、错误码、事件名与文档能力矩阵。
//
// 用法：node tools/consistency/check.mjs [--json]

import { readFileSync, existsSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const spec = JSON.parse(readFileSync(join(root, "spec/aim-protocol.json"), "utf8"));

const targets = [
  {
    name: "web",
    path: "packages/web/src/protocol.ts",
    eventPath: "packages/web/src/events.ts",
  },
  {
    name: "react-native",
    path: "packages/react-native/src/protocol.ts",
    eventPath: "packages/react-native/src/client.ts",
  },
  {
    name: "ios",
    path: "platforms/ios/Sources/AIMSDK/AIMProtocol.swift",
    eventPath: "platforms/ios/Sources/AIMSDK/AIMClient.swift",
  },
  {
    name: "android",
    path: "platforms/android/aim-sdk/src/main/java/im/aim/sdk/AIMProtocol.kt",
    eventPath: "platforms/android/aim-sdk/src/main/java/im/aim/sdk/AIMClient.kt",
  },
  {
    name: "flutter",
    path: "platforms/flutter/aim_sdk_flutter/lib/src/aim_protocol.dart",
    eventPath: "platforms/flutter/aim_sdk_flutter/lib/src/aim_client.dart",
  },
];

const failures = [];
const results = [];

for (const target of targets) {
  const full = join(root, target.path);
  if (!existsSync(full)) {
    failures.push(`${target.name}: missing ${target.path}`);
    continue;
  }
  const source = readFileSync(full, "utf8");
  const missingMethods = spec.methods.filter((m) => !source.includes(m));
  const missingCodes = spec.errors.filter((e) => !new RegExp(`\\b${e.value}\\b`).test(source));

  const eventSource = existsSync(join(root, target.eventPath)) ? readFileSync(join(root, target.eventPath), "utf8") : "";
  const missingEvents = spec.events.filter(
    (k) => !source.includes(k) && !eventSource.includes(k),
  );

  results.push({
    name: target.name,
    methods: `${spec.methods.length - missingMethods.length}/${spec.methods.length}`,
    codes: `${spec.errors.length - missingCodes.length}/${spec.errors.length}`,
    events: `${spec.events.length - missingEvents.length}/${spec.events.length}`,
  });
  if (missingMethods.length) failures.push(`${target.name}: missing methods ${missingMethods.join(", ")}`);
  if (missingCodes.length) failures.push(`${target.name}: missing codes ${missingCodes.map((e) => e.value).join(", ")}`);
  if (missingEvents.length) failures.push(`${target.name}: missing events ${missingEvents.slice(0, 6).join(", ")}${missingEvents.length > 6 ? " ..." : ""}`);
}

// 移动端产品版本：version/version 是唯一真源，根 AIM_VERSION、Android AAR 元数据与
// Android/iOS 版本兜底常量必须一致，避免 27.0.0-beta 与运行时版本再次漂移。
const productVersion = readFileSync(join(root, "version/version"), "utf8").trim().replace(/^v/, "");
const escapedVersion = productVersion.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const mobileVersionTargets = [
  ["AIM_VERSION", join(root, "AIM_VERSION"), new RegExp(`^${escapedVersion}\\s*$`)],
  ["android gradle", join(root, "platforms/android/aim-sdk/build.gradle.kts"), new RegExp(`^version\\s*=\\s*"${escapedVersion}"`, "m")],
  ["android protocol", join(root, "platforms/android/aim-sdk/src/main/java/im/aim/sdk/AIMProtocol.kt"), new RegExp(`const val SDK_VERSION = "${escapedVersion}"`)],
  ["ios protocol", join(root, "platforms/ios/Sources/AIMSDK/AIMProtocol.swift"), new RegExp(`static let sdkVersion = "${escapedVersion}"`)],
];
for (const [name, path, pattern] of mobileVersionTargets) {
  if (!existsSync(path)) {
    failures.push(`version: missing ${name} (${path.slice(root.length + 1)})`);
    continue;
  }
  const text = readFileSync(path, "utf8");
  if (!pattern.test(text)) failures.push(`version: ${name} does not match version/version (${productVersion})`);
}
results.push({ name: "mobile-ver", methods: productVersion, codes: `${mobileVersionTargets.length}/${mobileVersionTargets.length}`, events: "n/a" });

// 文档能力矩阵：14 项能力 × 5 个平台。
const matrixPath = join(root, "docs/platform/AIM_PLATFORM_SUPPORT_MATRIX.md");
if (!existsSync(matrixPath)) {
  failures.push("docs: missing AIM_PLATFORM_SUPPORT_MATRIX.md");
} else {
  const matrix = readFileSync(matrixPath, "utf8");
  const capabilities = [
    "登录", "Token 刷新", "IM 收发", "消息历史", "会话", "群组", "离线消息",
    "一对一语音", "一对一视频", "群语音", "群视频", "事件订阅", "断线恢复", "生命周期清理",
  ];
  const missingCaps = capabilities.filter((c) => !matrix.includes(c));
  const missingPlatforms = ["Web", "iOS", "Android", "Flutter", "React Native"].filter((p) => !matrix.includes(p));
  if (missingCaps.length) failures.push(`matrix: missing capabilities ${missingCaps.join(", ")}`);
  if (missingPlatforms.length) failures.push(`matrix: missing platforms ${missingPlatforms.join(", ")}`);
}

// Go 侧 spec 是否与源码一致（有 go 工具链时强制执行）。
const go = process.env.GO || "go";
try {
  const out = execFileSync(go, ["run", "./tools/genprotocol", "-stdout"], {
    cwd: root,
    env: { ...process.env, CGO_ENABLED: "0" },
    encoding: "utf8",
  });
  const live = JSON.parse(out);
  if (live.methods.length !== spec.methods.length) {
    failures.push(`go: method count drift ${live.methods.length} != ${spec.methods.length}`);
  }
  results.push({ name: "go-spec", methods: `${live.methods.length}`, codes: `${live.errors.length}`, events: "n/a" });
} catch (error) {
  failures.push(`go: genprotocol failed: ${error.message.split("\n")[0]}`);
}

if (process.argv.includes("--json")) {
  console.log(JSON.stringify({ spec: spec.protocol, results, failures }, null, 2));
} else {
  console.log(`protocol: ${spec.protocol}`);
  for (const r of results) console.log(`  ${r.name.padEnd(13)} methods=${r.methods} codes=${r.codes} events=${r.events}`);
  if (failures.length) {
    console.error("\nCONSISTENCY FAIL");
    for (const f of failures) console.error(`  - ${f}`);
    process.exit(1);
  }
  console.log("\nCONSISTENCY OK");
}
