import type { EventEnvelope } from "./protocol.js";

export type Unsubscribe = () => void;

/**
 * 统一事件总线：按 Core 的事件 Type 订阅，返回退订函数。
 *
 * 与 Core 的事件信封一一对应，不做业务改写；因此 Web/iOS/Android/Flutter/RN
 * 收到的事件顺序与 payload 语义完全一致。
 */
export class EventBus {
  private handlers = new Map<string, Set<(env: EventEnvelope) => void>>();
  private anyHandlers = new Set<(env: EventEnvelope) => void>();

  on(type: string, handler: (env: EventEnvelope) => void): Unsubscribe {
    let set = this.handlers.get(type);
    if (!set) {
      set = new Set();
      this.handlers.set(type, set);
    }
    set.add(handler);
    return () => {
      set.delete(handler);
      if (set.size === 0) this.handlers.delete(type);
    };
  }

  onAny(handler: (env: EventEnvelope) => void): Unsubscribe {
    this.anyHandlers.add(handler);
    return () => this.anyHandlers.delete(handler);
  }

  /** 由 WASM 事件桥调用；单个 handler 抛错不影响其它订阅者。 */
  emit(env: EventEnvelope): void {
    const exact = this.handlers.get(env.type);
    if (exact) {
      for (const h of [...exact]) {
        try {
          h(env);
        } catch {
          // 宿主回调异常不能中断事件分发。
        }
      }
    }
    for (const h of [...this.anyHandlers]) {
      try {
        h(env);
      } catch {
        // 同上。
      }
    }
  }

  /** 关闭时清空所有订阅，避免页面卸载后仍持有闭包。 */
  clear(): void {
    this.handlers.clear();
    this.anyHandlers.clear();
  }
}
