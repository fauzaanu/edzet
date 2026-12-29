import WebSocket from 'ws';
import { RpcMessage } from './types';

export type RequestHandler = (params: unknown) => unknown | Promise<unknown>;
export type NotificationHandler = (params: unknown) => void | Promise<void>;

export interface ShellBridgeOptions {
  url: string;
  token: string;
  defaultTimeoutMs?: number;
  onClose?: (code: number, reason: string) => void;
  onError?: (err: Error) => void;
}

interface PendingCall {
  resolve: (value: unknown) => void;
  reject: (reason: Error) => void;
  timer: NodeJS.Timeout;
}

/**
 * Bidirectional JSON-over-WebSocket RPC bridge between Electron and edzet-core.
 *
 * Protocol (matching Go internal/desktop/rpc/shell.go):
 * - Request:      {"id":"...","method":"...","params":{...}}
 * - Response:     {"id":"...","result":...} or {"id":"...","error":"..."}
 * - Notification: {"method":"...","params":{...}}
 */
export class ShellBridge {
  private readonly url: string;
  private readonly token: string;
  private readonly defaultTimeoutMs: number;
  private readonly onCloseCb?: (code: number, reason: string) => void;
  private readonly onErrorCb?: (err: Error) => void;

  private ws: WebSocket | null = null;
  private nextId = 1;
  private readonly pending = new Map<string, PendingCall>();
  private readonly requestHandlers = new Map<string, RequestHandler>();
  private readonly notificationHandlers = new Map<string, Set<NotificationHandler>>();
  private closed = false;

  constructor(options: ShellBridgeOptions) {
    this.url = options.url;
    this.token = options.token;
    this.defaultTimeoutMs = options.defaultTimeoutMs ?? 30_000;
    this.onCloseCb = options.onClose;
    this.onErrorCb = options.onError;
  }

  /** Register a handler for an inbound RPC request from edzet-core. */
  handle(method: string, handler: RequestHandler): void {
    this.requestHandlers.set(method, handler);
  }

  /** Remove a previously registered request handler. */
  unhandle(method: string): void {
    this.requestHandlers.delete(method);
  }

  /** Subscribe to an inbound notification from edzet-core. */
  onNotification(method: string, handler: NotificationHandler): () => void {
    let set = this.notificationHandlers.get(method);
    if (!set) {
      set = new Set();
      this.notificationHandlers.set(method, set);
    }
    set.add(handler);
    return () => {
      set?.delete(handler);
      if (set && set.size === 0) {
        this.notificationHandlers.delete(method);
      }
    };
  }

  /** Connect to edzet-core's shell WebSocket endpoint with X-Edzet-Shell-Token auth. */
  connect(timeoutMs = 15_000): Promise<void> {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      return Promise.resolve();
    }
    this.closed = false;

    return new Promise<void>((resolve, reject) => {
      let settled = false;
      const ws = new WebSocket(this.url, {
        headers: {
          'X-Edzet-Shell-Token': this.token,
        },
      });
      this.ws = ws;

      const timer = setTimeout(() => {
        if (!settled) {
          settled = true;
          try {
            ws.terminate();
          } catch {
            // ignore
          }
          reject(new Error(`ShellBridge connection timed out after ${timeoutMs}ms`));
        }
      }, timeoutMs);

      ws.once('open', () => {
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          resolve();
        }
      });

      ws.on('message', (data: WebSocket.RawData) => {
        this.handleRawMessage(data);
      });

      ws.on('error', (err: Error) => {
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          reject(err);
          return;
        }
        this.onErrorCb?.(err);
      });

      ws.on('close', (code: number, reasonBuf: Buffer) => {
        const reason = reasonBuf ? reasonBuf.toString('utf8') : '';
        if (!settled) {
          settled = true;
          clearTimeout(timer);
          reject(new Error(`ShellBridge closed before open (code=${code}, reason=${reason})`));
        }
        this.rejectAllPending(new Error(`ShellBridge disconnected (code=${code})`));
        if (this.ws === ws) {
          this.ws = null;
        }
        this.onCloseCb?.(code, reason);
      });
    });
  }

  isConnected(): boolean {
    return this.ws !== null && this.ws.readyState === WebSocket.OPEN;
  }

  /** Send an outbound RPC request to edzet-core and await its response. */
  call<TResult = unknown>(
    method: string,
    params?: unknown,
    timeoutMs: number = this.defaultTimeoutMs,
  ): Promise<TResult> {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return Promise.reject(new Error(`ShellBridge is not connected (method=${method})`));
    }

    const id = `el-${this.nextId++}`;
    const payload: RpcMessage = {
      id,
      method,
      params: params === undefined ? {} : params,
    };

    return new Promise<TResult>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`ShellBridge RPC timeout for "${method}" after ${timeoutMs}ms`));
      }, timeoutMs);

      this.pending.set(id, {
        resolve: (value) => resolve(value as TResult),
        reject,
        timer,
      });

      this.sendJson(payload).catch((err) => {
        const entry = this.pending.get(id);
        if (entry) {
          clearTimeout(entry.timer);
          this.pending.delete(id);
          entry.reject(err instanceof Error ? err : new Error(String(err)));
        }
      });
    });
  }

  /** Send a fire-and-forget notification to edzet-core. */
  notify(method: string, params?: unknown): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return false;
    }
    const payload: RpcMessage = {
      method,
      params: params === undefined ? {} : params,
    };
    this.sendJson(payload).catch((err) => {
      this.onErrorCb?.(err instanceof Error ? err : new Error(String(err)));
    });
    return true;
  }

  /** Close the WebSocket and reject any pending outbound calls. */
  close(): void {
    this.closed = true;
    this.rejectAllPending(new Error('ShellBridge closed'));
    if (this.ws) {
      try {
        this.ws.close(1000, 'shutdown');
      } catch {
        try {
          this.ws.terminate();
        } catch {
          // ignore
        }
      }
      this.ws = null;
    }
  }

  private sendJson(msg: RpcMessage): Promise<void> {
    return new Promise((resolve, reject) => {
      const ws = this.ws;
      if (!ws || ws.readyState !== WebSocket.OPEN) {
        reject(new Error('ShellBridge WebSocket is not open'));
        return;
      }
      let serialized: string;
      try {
        serialized = JSON.stringify(msg);
      } catch (err) {
        reject(err instanceof Error ? err : new Error(String(err)));
        return;
      }
      ws.send(serialized, (err) => {
        if (err) {
          reject(err);
        } else {
          resolve();
        }
      });
    });
  }

  private rejectAllPending(err: Error): void {
    for (const [id, entry] of this.pending.entries()) {
      clearTimeout(entry.timer);
      entry.reject(err);
      this.pending.delete(id);
    }
  }

  private handleRawMessage(raw: WebSocket.RawData): void {
    let text: string;
    if (typeof raw === 'string') {
      text = raw;
    } else if (Buffer.isBuffer(raw)) {
      text = raw.toString('utf8');
    } else if (Array.isArray(raw)) {
      text = Buffer.concat(raw).toString('utf8');
    } else {
      text = Buffer.from(raw).toString('utf8');
    }

    let msg: RpcMessage;
    try {
      msg = JSON.parse(text) as RpcMessage;
    } catch (err) {
      this.onErrorCb?.(
        new Error(`ShellBridge received invalid JSON: ${err instanceof Error ? err.message : String(err)}`),
      );
      return;
    }

    if (!msg || typeof msg !== 'object') {
      return;
    }

    // Inbound request or notification (has method).
    if (typeof msg.method === 'string' && msg.method.length > 0) {
      if (typeof msg.id === 'string' && msg.id.length > 0) {
        void this.dispatchRequest(msg.id, msg.method, msg.params);
      } else {
        this.dispatchNotification(msg.method, msg.params);
      }
      return;
    }

    // Response to an outbound call (has id, no method).
    if (typeof msg.id === 'string' && msg.id.length > 0) {
      const pending = this.pending.get(msg.id);
      if (!pending) {
        return;
      }
      clearTimeout(pending.timer);
      this.pending.delete(msg.id);
      if (typeof msg.error === 'string' && msg.error.length > 0) {
        pending.reject(new Error(msg.error));
      } else if (msg.error && typeof msg.error === 'object') {
        const errMsg = msg.error.message || msg.error.code || 'shell RPC error';
        pending.reject(new Error(errMsg));
      } else {
        pending.resolve(msg.result);
      }
    }
  }

  private async dispatchRequest(id: string, method: string, params: unknown): Promise<void> {
    const handler = this.requestHandlers.get(method);
    if (!handler) {
      await this.safeSendResponse({
        id,
        error: {
          code: 'method_not_found',
          message: `unknown shell method: ${method}`,
        },
      });
      return;
    }

    try {
      const result = await handler(params);
      await this.safeSendResponse({ id, result: result === undefined ? null : result });
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      await this.safeSendResponse({
        id,
        error: {
          code: 'internal',
          message: message || 'internal shell error',
        },
      });
    }
  }

  private dispatchNotification(method: string, params: unknown): void {
    const handlers = this.notificationHandlers.get(method);
    if (!handlers || handlers.size === 0) {
      return;
    }
    for (const fn of handlers) {
      try {
        const maybePromise = fn(params);
        if (maybePromise && typeof (maybePromise as Promise<void>).catch === 'function') {
          (maybePromise as Promise<void>).catch((err) => {
            this.onErrorCb?.(err instanceof Error ? err : new Error(String(err)));
          });
        }
      } catch (err) {
        this.onErrorCb?.(err instanceof Error ? err : new Error(String(err)));
      }
    }
  }

  private async safeSendResponse(msg: RpcMessage): Promise<void> {
    if (this.closed || !this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return;
    }
    try {
      await this.sendJson(msg);
    } catch (err) {
      this.onErrorCb?.(err instanceof Error ? err : new Error(String(err)));
    }
  }
}
