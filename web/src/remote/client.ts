// E2EE WebSocket transport client with multi-route fallback, strict FIFO frame
// sequencing, RPC multiplexing, Push streaming, and encrypted workspace blob transfer.

import type { Push, RemoteEndpoint } from "../types";
import {
  b64Decode,
  b64uDecode,
  b64uEncode,
  computeRemoteTranscript,
  decodeWireJSON,
  deriveClientSessionKeys,
  E2EECipher,
  encodeWireJSON,
  generateEphemeralX25519,
  loadOrCreateClientIdentity,
  randomBytes,
  REMOTE_PROTOCOL,
  signTranscript,
  verifyTranscript,
  type ClientIdentity,
} from "./crypto";

export type RemoteConnState =
  | "idle"
  | "connecting"
  | "waiting_approval"
  | "connected"
  | "reconnecting"
  | "error";

export interface RemoteClientOptions {
  endpoints: RemoteEndpoint[];
  expectedHostPubKey?: string;
  pairCode?: string;
  clientName?: string;
  identity?: ClientIdentity;
  autoReconnect?: boolean;
  onStateChange?: (state: RemoteConnState, routeLabel: string, error?: string) => void;
  onPairedHost?: (info: { deviceId: string; deviceName: string; hostPubKey: string }) => void;
  onReconnect?: () => void;
}

interface PendingRPC {
  resolve: (value: unknown) => void;
  reject: (err: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

interface PendingBlob {
  mimeType: string;
  chunks: Uint8Array<ArrayBuffer>[];
  resolve: (res: { blob: Blob; mimeType: string; size: number }) => void;
  reject: (err: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

interface WireMessage {
  kind: "rpc_req" | "rpc_res" | "push" | "blob_req" | "blob_chunk" | "blob_err" | "ping" | "pong";
  id?: string;
  method?: string;
  args?: unknown[];
  result?: unknown;
  error?: string;
  push?: Push;
  cwd?: string;
  path?: string;
  mimeType?: string;
  size?: number;
  seq?: number;
  eof?: boolean;
  data?: string;
}

function defaultClientName(): string {
  if (typeof navigator === "undefined") return "Remote Client";
  const ua = navigator.userAgent || "";
  if (/iPhone/.test(ua)) return "iPhone 浏览器";
  if (/iPad/.test(ua)) return "iPad 浏览器";
  if (/Android/.test(ua)) return "Android 浏览器";
  if (/Mac/.test(ua)) return "macOS 浏览器";
  if (/Windows/.test(ua)) return "Windows 浏览器";
  return "Web 远程端";
}

function isMixedContentBlocked(wsURL: string): boolean {
  if (typeof window === "undefined" || !window.location) return false;
  if (window.location.protocol !== "https:") return false;
  try {
    const u = new URL(wsURL);
    if (u.protocol !== "ws:") return false;
    return u.hostname !== "127.0.0.1" && u.hostname !== "localhost" && u.hostname !== "::1";
  } catch {
    return false;
  }
}

export class RemoteConnection {
  private opts: RemoteClientOptions;
  private ws: WebSocket | null = null;
  private cipher: E2EECipher | null = null;
  private sendChain: Promise<void> = Promise.resolve();
  private recvChain: Promise<void> = Promise.resolve();
  private pendingRPCs = new Map<string, PendingRPC>();
  private pendingBlobs = new Map<string, PendingBlob>();
  private pushListeners = new Set<(p: Push) => void>();
  private closed = false;
  private hasConnectedOnce = false;
  private reqSeq = 0;
  private pingTimer: ReturnType<typeof setInterval> | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private lastActivityAt = 0;
  private retryMs = 800;
  private activeRoute = "";
  private activeHostPubKey = "";
  private activeDeviceId = "";
  private activeDeviceName = "";

  constructor(opts: RemoteClientOptions) {
    this.opts = opts;
    this.activeHostPubKey = opts.expectedHostPubKey ?? "";
  }

  get routeLabel(): string {
    return this.activeRoute;
  }

  get hostInfo() {
    return {
      deviceId: this.activeDeviceId,
      deviceName: this.activeDeviceName,
      hostPubKey: this.activeHostPubKey,
    };
  }

  private setState(state: RemoteConnState, routeLabel = this.activeRoute, error = "") {
    this.opts.onStateChange?.(state, routeLabel, error);
  }

  async connect(): Promise<{ deviceId: string; deviceName: string; hostPubKey: string }> {
    this.closed = false;
    const identity = this.opts.identity ?? (await loadOrCreateClientIdentity());
    const sorted = [...this.opts.endpoints].sort((a, b) => a.priority - b.priority);
    if (sorted.length === 0) {
      this.setState("error", "", "没有可用的远程连接地址");
      throw new Error("没有可用的远程连接地址");
    }

    const usable = sorted.filter((ep) => !isMixedContentBlocked(ep.url));
    if (usable.length === 0) {
      const msg =
        "当前为 HTTPS 页面，浏览器禁止连接明文 ws:// 局域网地址。请先在桌面端「设置 → 远程控制」开启「一键临时公网」或配置 Tailscale HTTPS / 自部署 Relay（wss://）后，刷新配对码再扫码。";
      this.setState("error", "", msg);
      throw new Error(msg);
    }

    let lastErr: Error = new Error("无法连接到远程桌面端");
    for (const ep of usable) {
      if (this.closed) throw new Error("连接已取消");
      this.activeRoute = ep.label || ep.kind;
      this.setState(this.hasConnectedOnce ? "reconnecting" : "connecting", this.activeRoute);
      try {
        const info = await this.dialAndHandshake(ep, identity);
        this.retryMs = 800;
        const reconnected = this.hasConnectedOnce;
        this.hasConnectedOnce = true;
        this.setState("connected", this.activeRoute);
        this.opts.onPairedHost?.(info);
        if (reconnected) {
          this.opts.onReconnect?.();
        }
        return info;
      } catch (e) {
        lastErr = e instanceof Error ? e : new Error(String(e));
        // Auth / rejection / MITM errors should abort immediately instead of retrying other routes.
        if (lastErr.name === "RemoteFatalError") {
          this.setState("error", this.activeRoute, lastErr.message);
          throw lastErr;
        }
      }
    }
    this.setState("error", this.activeRoute, lastErr.message);
    throw lastErr;
  }

  private dialAndHandshake(
    ep: RemoteEndpoint,
    identity: ClientIdentity,
  ): Promise<{ deviceId: string; deviceName: string; hostPubKey: string }> {
    return new Promise((resolve, reject) => {
      let settled = false;
      const fail = (err: Error, fatal = false) => {
        if (fatal) err.name = "RemoteFatalError";
        if (settled) return;
        settled = true;
        clearTimeout(connectTimer);
        try {
          ws.close();
        } catch {
          /* ignore */
        }
        reject(err);
      };

      let ws: WebSocket;
      try {
        ws = new WebSocket(ep.url);
      } catch (e) {
        reject(e instanceof Error ? e : new Error(String(e)));
        return;
      }
      ws.binaryType = "arraybuffer";

      // Longer timeout once pair_pending arrives (desktop user has up to 2m to approve).
      let connectTimer = setTimeout(() => {
        fail(new Error(`连接 ${ep.label || ep.url} 超时`));
      }, 8000);

      let ephPriv: Uint8Array<ArrayBuffer> | null = null;
      let ephPubRaw: Uint8Array<ArrayBuffer> | null = null;
      let clientNonce: Uint8Array<ArrayBuffer> | null = null;

      ws.onopen = async () => {
        try {
          const eph = await generateEphemeralX25519();
          ephPriv = eph.privateKey;
          ephPubRaw = eph.publicKeyRaw;
          clientNonce = randomBytes(16);
          ws.send(
            JSON.stringify({
              type: "client_hello",
              protocol: REMOTE_PROTOCOL,
              clientPubKey: identity.pubB64,
              clientEphemeral: b64uEncode(ephPubRaw),
              clientNonce: b64uEncode(clientNonce),
              clientName: this.opts.clientName || defaultClientName(),
              pairCode: this.opts.pairCode || undefined,
            }),
          );
        } catch (e) {
          fail(e instanceof Error ? e : new Error(String(e)));
        }
      };

      ws.onerror = () => {
        fail(new Error(`无法连接到 ${ep.label || ep.url}`));
      };

      ws.onclose = () => {
        if (!settled) {
          fail(new Error("远程连接在握手前已关闭"));
        }
      };

      ws.onmessage = async (ev) => {
        if (settled) return;
        if (typeof ev.data !== "string") {
          fail(new Error("握手阶段收到意外的二进制帧"), true);
          return;
        }
        let msg: Record<string, unknown>;
        try {
          msg = JSON.parse(ev.data) as Record<string, unknown>;
        } catch {
          fail(new Error("握手报文格式无效"), true);
          return;
        }
        if (msg.type === "pair_pending") {
          clearTimeout(connectTimer);
          connectTimer = setTimeout(() => fail(new Error("等待桌面端批准超时"), true), 125_000);
          this.setState("waiting_approval", this.activeRoute);
          return;
        }
        if (msg.type === "error") {
          const code = String(msg.code ?? "");
          const text = String(msg.message ?? "远程认证失败");
          const fatal =
            code === "unauthorized" ||
            code === "pair_rejected" ||
            code === "pair_timeout" ||
            code === "auth_failed" ||
            code === "bad_hello";
          fail(new Error(text), fatal);
          return;
        }
        if (msg.type !== "server_hello") return;

        try {
          const deviceId = String(msg.deviceId ?? "");
          const deviceName = String(msg.deviceName ?? "");
          const hostPubKey = String(msg.hostPubKey ?? "");
          const serverEphB64 = String(msg.serverEphemeral ?? "");
          const serverNonceB64 = String(msg.serverNonce ?? "");
          const serverSigB64 = String(msg.serverSig ?? "");

          if (this.activeHostPubKey && hostPubKey !== this.activeHostPubKey) {
            fail(new Error("安全警告：目标主机公钥指纹与已配对记录不匹配，已中止连接"), true);
            return;
          }
          const hostPubRaw = b64uDecode(hostPubKey);
          const serverEphRaw = b64uDecode(serverEphB64);
          const serverNonce = b64uDecode(serverNonceB64);
          const serverSig = b64uDecode(serverSigB64);

          if (!ephPriv || !ephPubRaw || !clientNonce) {
            fail(new Error("内部握手状态异常"), true);
            return;
          }
          const transcript = await computeRemoteTranscript(
            identity.pubRaw,
            ephPubRaw,
            clientNonce,
            hostPubRaw,
            serverEphRaw,
            serverNonce,
          );
          const valid = await verifyTranscript(hostPubRaw, "server", transcript, serverSig);
          if (!valid) {
            fail(new Error("安全警告：桌面端身份签名校验失败"), true);
            return;
          }
          const clientSig = await signTranscript(identity.privateKey, "client", transcript);
          ws.send(
            JSON.stringify({
              type: "client_auth",
              clientSig: b64uEncode(clientSig),
            }),
          );
          const sessionKeys = await deriveClientSessionKeys(ephPriv, serverEphRaw, transcript);
          const cipher = new E2EECipher(sessionKeys);

          // Handshake complete: promote socket to live E2EE session.
          settled = true;
          clearTimeout(connectTimer);
          this.opts.pairCode = undefined; // pair code only needed once
          this.activeHostPubKey = hostPubKey;
          this.activeDeviceId = deviceId;
          this.activeDeviceName = deviceName;
          this.attachLiveSession(ws, cipher);
          resolve({ deviceId, deviceName, hostPubKey });
        } catch (e) {
          fail(e instanceof Error ? e : new Error(String(e)), true);
        }
      };
    });
  }

  private attachLiveSession(ws: WebSocket, cipher: E2EECipher) {
    this.ws = ws;
    this.cipher = cipher;
    this.sendChain = Promise.resolve();
    this.recvChain = Promise.resolve();
    this.lastActivityAt = Date.now();

    ws.onmessage = (ev) => {
      // Strictly serialize decryptions so seq verification matches wire arrival order.
      this.recvChain = this.recvChain
        .then(async () => {
          if (this.ws !== ws || !this.cipher) return;
          let raw: Uint8Array<ArrayBuffer>;
          if (ev.data instanceof ArrayBuffer) {
            raw = new Uint8Array(ev.data);
          } else if (typeof Blob !== "undefined" && ev.data instanceof Blob) {
            raw = new Uint8Array(await ev.data.arrayBuffer());
          } else {
            return;
          }
          const plain = await this.cipher.open(raw);
          this.lastActivityAt = Date.now();
          const msg = decodeWireJSON<WireMessage>(plain);
          this.dispatchWireMessage(msg);
        })
        .catch(() => {
          try {
            ws.close();
          } catch {
            /* ignore */
          }
        });
    };

    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.teardownActiveSocket(new Error("与远程桌面端断开连接"));
      if (!this.closed && this.opts.autoReconnect !== false && this.hasConnectedOnce) {
        this.scheduleReconnect();
      }
    };

    ws.onerror = () => {
      /* onclose handles teardown + reconnect */
    };

    this.pingTimer = setInterval(() => {
      if (this.ws !== ws || ws.readyState !== WebSocket.OPEN) return;
      // If no frame (including pong) arrived for >65s, assume a half-open socket and reconnect.
      if (Date.now() - this.lastActivityAt > 65_000) {
        try {
          ws.close();
        } catch {
          /* ignore */
        }
        return;
      }
      void this.sendEncrypted({ kind: "ping", id: `p-${Date.now()}` }).catch(() => {});
    }, 20_000);
  }

  private teardownActiveSocket(err: Error) {
    if (this.pingTimer) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
    this.ws = null;
    this.cipher = null;
    for (const [, p] of this.pendingRPCs) {
      clearTimeout(p.timer);
      p.reject(err);
    }
    this.pendingRPCs.clear();
    for (const [, b] of this.pendingBlobs) {
      clearTimeout(b.timer);
      b.reject(err);
    }
    this.pendingBlobs.clear();
  }

  private scheduleReconnect() {
    if (this.closed || this.reconnectTimer) return;
    this.setState("reconnecting", this.activeRoute);
    const delay = this.retryMs;
    this.retryMs = Math.min(this.retryMs * 2, 10_000);
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (this.closed) return;
      void this.connect().catch(() => {
        if (!this.closed) this.scheduleReconnect();
      });
    }, delay);
  }

  private sendEncrypted(msg: WireMessage): Promise<void> {
    const task = this.sendChain.then(async () => {
      const ws = this.ws;
      const cipher = this.cipher;
      if (!ws || !cipher || ws.readyState !== WebSocket.OPEN) {
        throw new Error("远程加密通道未连接");
      }
      const frame = await cipher.seal(encodeWireJSON(msg));
      if (this.ws !== ws || ws.readyState !== WebSocket.OPEN) {
        throw new Error("远程加密通道已断开");
      }
      ws.send(frame);
    });
    // Keep sendChain alive even if one send fails.
    this.sendChain = task.catch(() => {});
    return task;
  }

  private dispatchWireMessage(msg: WireMessage) {
    switch (msg.kind) {
      case "rpc_res": {
        if (!msg.id) return;
        const p = this.pendingRPCs.get(msg.id);
        if (!p) return;
        this.pendingRPCs.delete(msg.id);
        clearTimeout(p.timer);
        if (msg.error) p.reject(new Error(msg.error));
        else p.resolve(msg.result);
        return;
      }
      case "push": {
        if (!msg.push) return;
        for (const fn of this.pushListeners) {
          try {
            fn(msg.push);
          } catch {
            /* isolate listener errors */
          }
        }
        return;
      }
      case "blob_chunk": {
        if (!msg.id) return;
        const b = this.pendingBlobs.get(msg.id);
        if (!b) return;
        if (msg.mimeType) b.mimeType = msg.mimeType;
        if (msg.data) b.chunks.push(b64Decode(msg.data));
        if (msg.eof) {
          this.pendingBlobs.delete(msg.id);
          clearTimeout(b.timer);
          const blob = new Blob(b.chunks, { type: b.mimeType || "application/octet-stream" });
          b.resolve({ blob, mimeType: b.mimeType, size: msg.size ?? blob.size });
        }
        return;
      }
      case "blob_err": {
        if (!msg.id) return;
        const b = this.pendingBlobs.get(msg.id);
        if (!b) return;
        this.pendingBlobs.delete(msg.id);
        clearTimeout(b.timer);
        b.reject(new Error(msg.error || "远程读取文件失败"));
        return;
      }
      case "pong":
        return;
    }
  }

  call<T>(method: string, args: unknown[], signal?: AbortSignal): Promise<T> {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return Promise.reject(new Error("远程桌面未连接"));
    }
    const id = `r-${++this.reqSeq}`;
    return new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pendingRPCs.delete(id);
        reject(new Error(`远程调用 ${method} 超时`));
      }, 120_000);

      const onAbort = () => {
        this.pendingRPCs.delete(id);
        clearTimeout(timer);
        reject(new DOMException("Aborted", "AbortError"));
      };
      if (signal) {
        if (signal.aborted) {
          clearTimeout(timer);
          reject(new DOMException("Aborted", "AbortError"));
          return;
        }
        signal.addEventListener("abort", onAbort, { once: true });
      }

      this.pendingRPCs.set(id, {
        resolve: (v) => {
          signal?.removeEventListener("abort", onAbort);
          resolve(v as T);
        },
        reject: (err) => {
          signal?.removeEventListener("abort", onAbort);
          reject(err);
        },
        timer,
      });

      void this.sendEncrypted({ kind: "rpc_req", id, method, args }).catch((err) => {
        if (this.pendingRPCs.delete(id)) {
          clearTimeout(timer);
          signal?.removeEventListener("abort", onAbort);
          reject(err instanceof Error ? err : new Error(String(err)));
        }
      });
    });
  }

  fetchBlob(cwd: string, path: string): Promise<{ blob: Blob; mimeType: string; size: number }> {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return Promise.reject(new Error("远程桌面未连接"));
    }
    const id = `b-${++this.reqSeq}`;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pendingBlobs.delete(id);
        reject(new Error("远程文件传输超时"));
      }, 60_000);
      this.pendingBlobs.set(id, {
        mimeType: "application/octet-stream",
        chunks: [],
        resolve,
        reject,
        timer,
      });
      void this.sendEncrypted({ kind: "blob_req", id, cwd, path }).catch((err) => {
        if (this.pendingBlobs.delete(id)) {
          clearTimeout(timer);
          reject(err instanceof Error ? err : new Error(String(err)));
        }
      });
    });
  }

  onPush(listener: (p: Push) => void): () => void {
    this.pushListeners.add(listener);
    return () => {
      this.pushListeners.delete(listener);
    };
  }

  close() {
    this.closed = true;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    const ws = this.ws;
    this.teardownActiveSocket(new Error("已断开远程连接"));
    if (ws) {
      try {
        ws.close();
      } catch {
        /* ignore */
      }
    }
  }
}
