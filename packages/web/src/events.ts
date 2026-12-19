import type { EventEnvelope } from "./protocol.js";

export type Unsubscribe = () => void;

export interface EventBusOptions {
  /** 保留最近事件条数，供 DevTools / 排障读取；默认 100。 */
  historySize?: number;
  /** 订阅者抛错时回调，便于宿主上报日志；不影响其它订阅者。 */
  onError?: (error: unknown, env: EventEnvelope) => void;
}

export interface WaitForOptions<T = unknown> {
  /** 仅当事件负载满足条件时完成等待；超时或 signal 取消会 reject。 */
  predicate?: (env: EventEnvelope<T>) => boolean;
  timeoutMs?: number;
  signal?: AbortSignal;
}

export interface EventBusStats {
  emitted: number;
  delivered: number;
  failed: number;
  history: number;
  exactListeners: number;
  prefixListeners: number;
  anyListeners: number;
}

type Handler = (env: EventEnvelope) => void;

/**
 * 统一事件总线：按 Core 的事件 Type 订阅，返回退订函数。
 *
 * 与 Core 的事件信封一一对应，不做业务改写；因此 Web/iOS/Android/Flutter/RN
 * 收到的事件顺序与 payload 语义完全一致。
 *
 * 分发顺序固定为：精确订阅 → 前缀订阅（按注册顺序）→ 全局订阅；
 * 单个 handler 抛错不会中断后续订阅者，并通过 onError 上报。
 */
export class EventBus {
  private handlers = new Map<string, Set<Handler>>();
  private prefixHandlers = new Map<string, Set<Handler>>();
  private anyHandlers = new Set<Handler>();
  private waiters = new Set<{
    type: string;
    predicate?: (env: EventEnvelope) => boolean;
    resolve: (env: EventEnvelope) => void;
    reject: (error: Error) => void;
    timer?: ReturnType<typeof setTimeout>;
    cleanup: () => void;
  }>();
  private history: EventEnvelope[] = [];
  private readonly historySize: number;
  private onError?: (error: unknown, env: EventEnvelope) => void;
  private counters = { emitted: 0, delivered: 0, failed: 0 };

  constructor(options: EventBusOptions = {}) {
    this.historySize = Math.max(0, options.historySize ?? 100);
    this.onError = options.onError;
  }

  on(type: string, handler: Handler): Unsubscribe {
    let set = this.handlers.get(type);
    if (!set) {
      set = new Set();
      this.handlers.set(type, set);
    }
    set.add(handler);
    return () => {
      set!.delete(handler);
      if (set!.size === 0) this.handlers.delete(type);
    };
  }

  /** 一次性订阅：首次触发后自动退订。 */
  once(type: string, handler: Handler): Unsubscribe {
    let active = true;
    const off = this.on(type, (env) => {
      if (!active) return;
      active = false;
      off();
      this.invoke(handler, env);
    });
    return () => {
      active = false;
      off();
    };
  }

  /** 按事件类型前缀订阅，例如 `onPrefix("im.", fn)` 接收所有 IM 事件。 */
  onPrefix(prefix: string, handler: Handler): Unsubscribe {
    let set = this.prefixHandlers.get(prefix);
    if (!set) {
      set = new Set();
      this.prefixHandlers.set(prefix, set);
    }
    set.add(handler);
    return () => {
      set!.delete(handler);
      if (set!.size === 0) this.prefixHandlers.delete(prefix);
    };
  }

  onAny(handler: Handler): Unsubscribe {
    this.anyHandlers.add(handler);
    return () => this.anyHandlers.delete(handler);
  }

  off(type: string, handler?: Handler): void {
    if (!handler) {
      this.handlers.delete(type);
      return;
    }
    const set = this.handlers.get(type);
    if (!set) return;
    set.delete(handler);
    if (set.size === 0) this.handlers.delete(type);
  }

  /**
   * 等待下一条（或满足 predicate 的）指定事件。
   * 适合请求-响应型流程（如等待撤回事件、通话结束事件）；默认 10 秒超时。
   */
  waitFor<T = unknown>(type: string, options: WaitForOptions<T> = {}): Promise<EventEnvelope<T>> {
    const timeoutMs = options.timeoutMs ?? 10_000;
    return new Promise<EventEnvelope<T>>((resolve, reject) => {
      let settled = false;
      const done = (fn: () => void) => {
        if (settled) return;
        settled = true;
        fn();
      };
      const waiter = {
        type,
        predicate: options.predicate as ((env: EventEnvelope) => boolean) | undefined,
        resolve: (env: EventEnvelope) => done(() => resolve(env as EventEnvelope<T>)),
        reject: (err: Error) => done(() => reject(err)),
        timer: undefined as ReturnType<typeof setTimeout> | undefined,
        cleanup: () => {
          if (waiter.timer !== undefined) clearTimeout(waiter.timer);
          options.signal?.removeEventListener("abort", onAbort);
          this.waiters.delete(waiter);
        },
      };
      const onAbort = () => waiter.reject(new Error(`waitFor(${type}) aborted`));
      if (options.signal?.aborted) {
        reject(new Error(`waitFor(${type}) aborted`));
        return;
      }
      waiter.timer = setTimeout(() => waiter.reject(new Error(`waitFor(${type}) timed out after ${timeoutMs}ms`)), timeoutMs);
      options.signal?.addEventListener("abort", onAbort, { once: true });
      this.waiters.add(waiter);
    });
  }

  /** 由 WASM 事件桥调用；单个 handler 抛错不影响其它订阅者。 */
  emit(env: EventEnvelope): void {
    this.counters.emitted += 1;
    if (this.historySize > 0) {
      this.history.push(env);
      if (this.history.length > this.historySize) {
        this.history.splice(0, this.history.length - this.historySize);
      }
    }

    const exact = this.handlers.get(env.type);
    if (exact) {
      for (const h of [...exact]) this.invoke(h, env);
    }
    for (const [prefix, set] of [...this.prefixHandlers]) {
      if (!env.type.startsWith(prefix)) continue;
      for (const h of [...set]) this.invoke(h, env);
    }
    for (const h of [...this.anyHandlers]) this.invoke(h, env);

    for (const waiter of [...this.waiters]) {
      if (waiter.type !== env.type) continue;
      let matched = true;
      if (waiter.predicate) {
        try {
          matched = waiter.predicate(env);
        } catch (error) {
          waiter.cleanup();
          waiter.reject(error instanceof Error ? error : new Error(String(error)));
          this.reportError(error, env);
          continue;
        }
      }
      if (!matched) continue;
      waiter.cleanup();
      waiter.resolve(env);
    }
  }

  /** 最近事件快照（旧到新）。 */
  recent(limit = this.historySize): EventEnvelope[] {
    if (limit <= 0) return [];
    return this.history.slice(-limit);
  }

  stats(): EventBusStats {
    return {
      emitted: this.counters.emitted,
      delivered: this.counters.delivered,
      failed: this.counters.failed,
      history: this.history.length,
      exactListeners: this.countHandlers(this.handlers),
      prefixListeners: this.countHandlers(this.prefixHandlers),
      anyListeners: this.anyHandlers.size,
    };
  }

  /** 关闭时清空所有订阅、等待者与历史，避免页面卸载后仍持有闭包。 */
  clear(): void {
    for (const waiter of [...this.waiters]) {
      waiter.cleanup();
      waiter.reject(new Error(`waitFor(${waiter.type}) cancelled`));
    }
    this.handlers.clear();
    this.prefixHandlers.clear();
    this.anyHandlers.clear();
    this.waiters.clear();
    this.history = [];
  }

  private invoke(handler: Handler, env: EventEnvelope): void {
    try {
      handler(env);
      this.counters.delivered += 1;
    } catch (error) {
      this.counters.failed += 1;
      this.reportError(error, env);
    }
  }

  private reportError(error: unknown, env: EventEnvelope): void {
    try {
      this.onError?.(error, env);
    } catch {
      // 日志回调自身异常也绝不能中断事件分发。
    }
  }

  private countHandlers(source: Map<string, Set<Handler>>): number {
    let total = 0;
    for (const set of source.values()) total += set.size;
    return total;
  }
}