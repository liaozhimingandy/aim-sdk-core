# Web SDK 示例

## 准备

```bash
# 1. 仓库根目录构建 SDK 与 wasm
cd packages/web
node scripts/build-wasm.mjs
npx tsc -p tsconfig.json
cd ../..

# 2. 把 wasm 产物放到示例可访问的路径
mkdir -p examples/platform/web/wasm
cp packages/web/wasm/* examples/platform/web/wasm/

# 3. 以仓库根目录为静态根启动本地服务（保证 /packages/web/dist 可访问）
npx http-server . -p 8080
```

打开 `http://127.0.0.1:8080/examples/platform/web/`（需 localhost 或 HTTPS 才能使用媒体）。

## 使用

1. 填写 API/WS，以及服务端签发的 user token（**不要把 Secret 放进浏览器**）。
2. 点击「初始化 + 登录」，日志出现 `login ok`。
3. 向另一个在线用户发送消息，事件区出现 `im.message.new`；对方回复时同样出现。
4. 「登出 + 关闭」验证句柄与媒体释放；重复点击不会报错。

## 说明

- 示例直接 import `packages/web/dist/index.js`（ESM），生产环境应使用打包器或 npm 包。
- 双账号需两个页面/两个 wasm 实例：一个 wasm 实例内 IM 内核是单例。
