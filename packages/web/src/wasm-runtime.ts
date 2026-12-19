/**
 * WASM 运行时：加载 Go Core（wasm）并把 JS ↔ Go 的全局函数桥封装成 Promise。
 *
 * 关键约束：
 *  - 所有 Go 调用都通过回调 + Promise 完成，不阻塞浏览器主线程；
 *  - Go 侧 `jsEngineBridge.Send` 在等待媒体命令结果时只阻塞自身 goroutine，
 *    Go runtime 会把控制权交回 JS 事件循环；
 *  - 页面卸载时调用 dispose()，拒绝所有挂起 Promise 并摘除全局回调，避免泄漏。
 */

import { AIMError, ErrorCode, EventEnvelope } from "./protocol.js";

interface GoRuntime {
  importObject: WebAssembly.Imports;
  run(instance: WebAssembly.Instance): Promise<void>;
  exited?: boolean;
}

interface WasmGlobals {
  Go?: new () => GoRuntime;
  aimUnifiedOpen?: (configJSON: string) => string;
  aimUnifiedCall?: (handle: string, method: string, argsJSON: string, cbID: number) => void;
  aimUnifiedClose?: (handle: string) => string;
  aimUnifiedEngineEvent?: (handle: string, eventJSON: string) => string;
  aimUnifiedEngineReply?: (cmdID: number, resultJSON: string, errorJSON: string) => void;
  __aimUnifiedResult?: (cbID: number, resultJSON: string, errorJSON: string) => void;
  __aimEngineSend?: (cmdID: number, method: string, paramsJSON: string) => void;
  __aimUnifiedEvent?: (envelopeJSON: string) => void;
}

/** 平台媒体桥：把 Core 的媒体命令交给 livekit-client（或测试替身）。 */
export type EngineCommandHandler = (
  method: string,
  params: Record<string, unknown>,
) => Promise<Record<string, unknown> | void>;

export interface WasmSource {
  /** 浏览器：wasm 文件 URL。 */
  wasmUrl?: string;
  /** Node/测试：wasm 文件绝对路径。 */
  wasmPath?: string;
  /** 直接给字节，跳过网络/文件读取。 */
  wasmBytes?: BufferSource;
  /** 浏览器：wasm_exec.js URL（默认同目录 wasm_exec.js）。 */
  wasmExecUrl?: string;
  /** Node/测试：wasm_exec.js 绝对路径。 */
  wasmExecPath?: string;
  /** 直接给 wasm_exec.js 源码。 */
  wasmExecCode?: string;
  /** 浏览器：本地数据库桥 aim-db-bridge.js 的 URL。 */
  dbBridgeUrl?: string;
  /** Node/测试：本地数据库桥的绝对路径。 */
  dbBridgePath?: string;
  /** 直接给本地数据库桥源码。 */
  dbBridgeCode?: string;
}

interface PendingCall {
  resolve: (raw: string) => void;
  reject: (err: AIMError) => void;
  timer: ReturnType<typeof setTimeout>;
}

const CALL_TIMEOUT_MS = 65_000;

const g = globalThis as unknown as WasmGlobals & {
  process?: { versions?: { node?: string } };
  document?: unknown;
};

const isNode = typeof g.process?.versions?.node === "string";

export class WasmRuntime {
  private started = false;
  private starting?: Promise<void>;
  private nextCbID = 1;
  private pending = new Map<number, PendingCall>();
  private eventSink?: (env: EventEnvelope) => void;
  private handleSinks = new Map<string, Set<(env: EventEnvelope) => void>>();
  private engineHandler?: EngineCommandHandler;

  async start(source: WasmSource): Promise<void> {
    if (this.started) return;
    if (!this.starting) {
      this.starting = this.doStart(source).catch((err) => {
        this.starting = undefined;
        throw err;
      });
    }
    await this.starting;
  }

  private async doStart(source: WasmSource): Promise<void> {
    await this.loadGoRuntime(source);
    await this.loadDbBridge(source);
    const bytes = await this.loadWasmBytes(source);
    const GoCtor = g.Go;
    if (!GoCtor) {
      throw new AIMError(ErrorCode.NotInitialized, "wasm_runtime_missing", "Go runtime not loaded");
    }
    const go = new GoCtor();
    const instance = await WebAssembly.instantiate(bytes, go.importObject);
    // Go 的 main 永不退出，run() 的 Promise 只在 Go 侧 panic/exit 时 resolve。
    void go.run(instance.instance).catch((err: unknown) => {
      this.failAll(new AIMError(ErrorCode.Internal, "wasm_exited", String(err)));
    });
    this.installGlobals();
    this.started = true;
  }

  private async loadGoRuntime(source: WasmSource): Promise<void> {
    if (g.Go) return;
    const code = source.wasmExecCode ?? (await this.readText(source));
    if (isNode) {
      // Node 下 Go runtime 依赖 fs/path/crypto/performance/require，先补全局。
      await prepareNodeGlobalsLazy();
    }
    // Go 官方 wasm_exec.js 是自执行脚本，只在全局注册 Go 构造函数。
    // 浏览器与 Node 都不需要 eval 之外的额外权限；Node 的 CSP 限制不适用于测试。
    (0, eval)(code);
    if (!g.Go) {
      throw new AIMError(ErrorCode.NotInitialized, "wasm_exec_failed", "wasm_exec.js did not define Go");
    }
  }

  /**
   * 加载本地数据库桥：Go 的 wasm 版本地库（wasm/exec）要求若干 JS 全局函数，
   * 由 aim-db-bridge.js 用 IndexedDB 实现。缺了它登录会返回 10006。
   */
  private async loadDbBridge(source: WasmSource): Promise<void> {
    const anyGlobal = globalThis as unknown as { __aimDbBridgeReady?: boolean };
    if (anyGlobal.__aimDbBridgeReady) return;
    let code = source.dbBridgeCode;
    if (!code) {
      if (isNode) {
        const p = source.dbBridgePath ?? defaultSiblingPath(source.wasmPath, "aim-db-bridge.js");
        const mod = await import("./node-support.js");
        code = mod.readTextFile(p);
      } else {
        const url = source.dbBridgeUrl ?? defaultAssetUrl("aim-db-bridge.js");
        const resp = await fetch(url);
        if (!resp.ok) {
          throw new AIMError(ErrorCode.NotInitialized, "db_bridge_load_failed", `load ${url}: HTTP ${resp.status}`);
        }
        code = await resp.text();
      }
    }
    (0, eval)(code);
    anyGlobal.__aimDbBridgeReady = true;
  }

  private async readText(source: WasmSource): Promise<string> {
    if (source.wasmExecCode) return source.wasmExecCode;
    if (isNode) {
      if (!source.wasmExecPath) {
        throw new AIMError(ErrorCode.InvalidArgument, "wasm_exec_path_missing", "wasmExecPath is required in Node");
      }
      const mod = await import("./node-support.js");
      return mod.readTextFile(source.wasmExecPath);
    }
    const url = source.wasmExecUrl ?? defaultAssetUrl("wasm_exec.js");
    const resp = await fetch(url);
    if (!resp.ok) {
      throw new AIMError(ErrorCode.NotInitialized, "wasm_exec_failed", `load ${url}: HTTP ${resp.status}`);
    }
    return resp.text();
  }

  private async loadWasmBytes(source: WasmSource): Promise<BufferSource> {
    if (source.wasmBytes) return source.wasmBytes;
    if (isNode) {
      if (!source.wasmPath) {
        throw new AIMError(ErrorCode.InvalidArgument, "wasm_path_missing", "wasmPath is required in Node");
      }
      const mod = await import("./node-support.js");
      return mod.readBinaryFile(source.wasmPath);
    }
    const url = source.wasmUrl ?? defaultAssetUrl("aim.wasm");
    const resp = await fetch(url);
    if (!resp.ok) {
      throw new AIMError(ErrorCode.NotInitialized, "wasm_load_failed", `load ${url}: HTTP ${resp.status}`);
    }
    return resp.arrayBuffer();
  }

  private installGlobals(): void {
    const anyGlobal = g as unknown as Record<string, unknown>;
    anyGlobal.__aimUnifiedResult = (cbID: number, resultJSON: string, errorJSON: string) => {
      const call = this.pending.get(cbID);
      if (!call) return;
      this.pending.delete(cbID);
      clearTimeout(call.timer);
      if (errorJSON) {
        call.reject(parseErrorJSON(errorJSON));
      } else {
        call.resolve(resultJSON);
      }
    };
    anyGlobal.__aimUnifiedEvent = (envelopeJSON: string) => {
      let env: EventEnvelope;
      try {
        env = JSON.parse(envelopeJSON) as EventEnvelope;
      } catch {
        return; // 事件解析失败不能影响 Go runtime。
      }
      // 共享 runtime 时按句柄路由，避免后初始化的 Client 覆盖前一个 Client 的事件。
      const perHandle = env.handle ? this.handleSinks.get(env.handle) : undefined;
      if (perHandle) {
        for (const sink of [...perHandle]) {
          try {
            sink(env);
          } catch {
            // 单个订阅者异常不能影响其它 Client / 事件分发。
          }
        }
      }
      if (!this.eventSink) return;
      try {
        this.eventSink(env);
      } catch {
        // 同上。
      }
    };
    anyGlobal.__aimEngineSend = (cmdID: number, method: string, paramsJSON: string) => {
      const reply = (resultJSON: string, errorJSON: string) => {
        g.aimUnifiedEngineReply?.(cmdID, resultJSON, errorJSON);
      };
      if (!this.engineHandler) {
        reply("", "web: no media engine attached");
        return;
      }
      let params: Record<string, unknown> = {};
      try {
        params = paramsJSON ? (JSON.parse(paramsJSON) as Record<string, unknown>) : {};
      } catch {
        reply("", "web: invalid engine params");
        return;
      }
      void this.engineHandler(method, params).then(
        (result) => reply(result ? JSON.stringify(result) : "{}", ""),
        (err: unknown) => reply("", err instanceof Error ? err.message : String(err)),
      );
    };
  }

  setEventSink(sink: ((env: EventEnvelope) => void) | undefined): void {
    this.eventSink = sink;
  }

  /**
   * 按 Client 句柄注册事件接收器。同一 runtime 可被多个 Client 共享，
   * 每个 Client 只会收到 handle 与自身一致的事件。
   */
  addEventSink(handle: string, sink: (env: EventEnvelope) => void): () => void {
    let set = this.handleSinks.get(handle);
    if (!set) {
      set = new Set();
      this.handleSinks.set(handle, set);
    }
    set.add(sink);
    return () => {
      set!.delete(sink);
      if (set!.size === 0) this.handleSinks.delete(handle);
    };
  }

  setEngineHandler(handler: EngineCommandHandler | undefined): void {
    this.engineHandler = handler;
  }

  async open(configJSON: string): Promise<string> {
    this.ensureStarted();
    const raw = g.aimUnifiedOpen?.(configJSON) ?? "";
    const parsed = parseJSON<{ ok?: boolean; handle?: string; error?: { code: number; kind: string; message: string } }>(raw);
    if (parsed?.ok && parsed.handle) return parsed.handle;
    throw parseErrorJSON(raw);
  }

  /** 调用协议方法，返回 Core 的原始 JSON 结果。 */
  call(handle: string, method: string, args: Record<string, unknown>): Promise<string> {
    this.ensureStarted();
    const cbID = this.nextCbID++;
    return new Promise<string>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(cbID);
        reject(new AIMError(ErrorCode.Internal, "timeout", `${method} timed out`, true));
      }, CALL_TIMEOUT_MS);
      this.pending.set(cbID, { resolve, reject, timer });
      try {
        g.aimUnifiedCall?.(handle, method, JSON.stringify(args ?? {}), cbID);
      } catch (err) {
        clearTimeout(timer);
        this.pending.delete(cbID);
        reject(err instanceof AIMError ? err : new AIMError(ErrorCode.Internal, "internal", String(err)));
      }
    });
  }

  close(handle: string): void {
    if (!this.started) return;
    const errJSON = g.aimUnifiedClose?.(handle) ?? "";
    if (errJSON) throw parseErrorJSON(errJSON);
  }

  engineEvent(handle: string, event: Record<string, unknown>): void {
    if (!this.started) return;
    const errJSON = g.aimUnifiedEngineEvent?.(handle, JSON.stringify(event)) ?? "";
    if (errJSON) throw parseErrorJSON(errJSON);
  }

  /** 页面卸载/引擎销毁时调用：拒绝挂起调用并摘除全局回调。 */
  dispose(): void {
    this.failAll(new AIMError(ErrorCode.NotInitialized, "disposed", "wasm runtime disposed"));
    const anyGlobal = g as unknown as Record<string, unknown>;
    delete anyGlobal.__aimUnifiedResult;
    delete anyGlobal.__aimEngineSend;
    delete anyGlobal.__aimUnifiedEvent;
    this.eventSink = undefined;
    this.handleSinks.clear();
    this.engineHandler = undefined;
    this.started = false;
    this.starting = undefined;
  }

  private failAll(err: AIMError): void {
    for (const call of this.pending.values()) {
      clearTimeout(call.timer);
      call.reject(err);
    }
    this.pending.clear();
  }

  private ensureStarted(): void {
    if (!this.started) {
      throw new AIMError(ErrorCode.NotInitialized, "not_initialized", "call initialize() before using AIMClient");
    }
  }
}

function parseJSON<T>(raw: string): T | undefined {
  if (!raw) return undefined;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return undefined;
  }
}

function parseErrorJSON(raw: string): AIMError {
  const obj = parseJSON<{ code?: number; kind?: string; message?: string; retryable?: boolean; error?: { code: number; kind: string; message: string } }>(raw);
  const src = obj?.error ?? obj;
  if (src && typeof src.code === "number") {
    return new AIMError(src.code, src.kind ?? "internal", src.message ?? raw, Boolean((src as { retryable?: boolean }).retryable));
  }
  if (obj && typeof obj.message === "string") {
    return new AIMError(ErrorCode.Internal, "internal", obj.message);
  }
  return new AIMError(ErrorCode.Internal, "internal", raw || "unknown error");
}

/** 默认资源地址：与 SDK 入口同目录的 wasm/ 子目录。 */
function defaultAssetUrl(file: string): string {
  const base = import.meta.url;
  const dir = base.slice(0, base.lastIndexOf("/") + 1);
  return `${dir}../wasm/${file}`;
}

/** Node 下按同目录推导资源路径（wasm 与 db bridge 一起发布）。 */
function defaultSiblingPath(wasmPath: string | undefined, name: string): string {
  if (!wasmPath) {
    throw new AIMError(ErrorCode.InvalidArgument, "db_bridge_path_missing", "dbBridgePath is required in Node");
  }
  const idx = Math.max(wasmPath.lastIndexOf("/"), wasmPath.lastIndexOf("\\"));
  return `${wasmPath.slice(0, idx + 1)}${name}`;
}

/** 懒加载 Node 辅助模块（浏览器路径不会执行到这里）。 */
async function prepareNodeGlobalsLazy(): Promise<void> {
  const mod = await import("./node-support.js");
  mod.prepareNodeGlobals(import.meta.url);
}
