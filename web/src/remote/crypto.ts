// End-to-end encryption primitives for x-chat-remote/v1 using audited pure-JS
// @noble crypto (Ed25519 + X25519 + HKDF-SHA256 + AES-256-GCM).
// Byte-for-byte compatible with internal/host/remote_crypto.go and works in BOTH
// HTTPS (GitHub Pages / Cloudflare / Tailscale) AND plain HTTP LAN browsers
// where window.crypto.subtle is unavailable.

import { gcm } from "@noble/ciphers/aes.js";
import { ed25519, x25519 } from "@noble/curves/ed25519.js";
import { hkdf } from "@noble/hashes/hkdf.js";
import { sha256 } from "@noble/hashes/sha2.js";
import type { RemotePairPayload } from "../types";

export const REMOTE_PROTOCOL = "x-chat-remote/v1";

const te = new TextEncoder();
const td = new TextDecoder();

export function hasWebCrypto(): boolean {
  return typeof globalThis.crypto !== "undefined" && typeof globalThis.crypto.getRandomValues === "function";
}

export function b64uEncode(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function b64uDecode(str: string): Uint8Array<ArrayBuffer> {
  const s = str.trim().replace(/-/g, "+").replace(/_/g, "/");
  const pad = s.length % 4 === 0 ? "" : "=".repeat(4 - (s.length % 4));
  const bin = atob(s + pad);
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function b64Decode(str: string): Uint8Array<ArrayBuffer> {
  const bin = atob(str);
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

function toArrayBufferBytes(src: Uint8Array): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(new ArrayBuffer(src.byteLength));
  out.set(src);
  return out;
}

export function randomBytes(len: number): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(new ArrayBuffer(len));
  globalThis.crypto.getRandomValues(out);
  return out;
}

function concatBytes(...parts: Uint8Array[]): Uint8Array<ArrayBuffer> {
  let total = 0;
  for (const p of parts) total += p.byteLength;
  const out = new Uint8Array(new ArrayBuffer(total));
  let offset = 0;
  for (const p of parts) {
    out.set(p, offset);
    offset += p.byteLength;
  }
  return out;
}

export async function remoteFingerprint(pubRaw: Uint8Array): Promise<string> {
  const digest = sha256(pubRaw);
  let hex = "";
  for (let i = 0; i < 6; i++) hex += digest[i].toString(16).padStart(2, "0");
  const u = hex.toUpperCase();
  return `${u.slice(0, 4)}-${u.slice(4, 8)}-${u.slice(8, 12)}`;
}

export async function computeRemoteTranscript(
  clientPub: Uint8Array,
  clientEph: Uint8Array,
  clientNonce: Uint8Array,
  hostPub: Uint8Array,
  serverEph: Uint8Array,
  serverNonce: Uint8Array,
): Promise<Uint8Array<ArrayBuffer>> {
  if (
    clientPub.byteLength !== 32 ||
    clientEph.byteLength !== 32 ||
    clientNonce.byteLength !== 16 ||
    hostPub.byteLength !== 32 ||
    serverEph.byteLength !== 32 ||
    serverNonce.byteLength !== 16
  ) {
    throw new Error("Invalid handshake parameter lengths");
  }
  const buf = concatBytes(
    te.encode(REMOTE_PROTOCOL),
    clientPub,
    clientEph,
    clientNonce,
    hostPub,
    serverEph,
    serverNonce,
  );
  return toArrayBufferBytes(sha256(buf));
}

export async function signTranscript(
  privateKey: Uint8Array,
  role: "client" | "server",
  transcript: Uint8Array,
): Promise<Uint8Array<ArrayBuffer>> {
  const msg = concatBytes(te.encode(`${role}:`), transcript);
  return toArrayBufferBytes(ed25519.sign(msg, privateKey));
}

export async function verifyTranscript(
  pubRaw: Uint8Array,
  role: "client" | "server",
  transcript: Uint8Array,
  sig: Uint8Array,
): Promise<boolean> {
  if (pubRaw.byteLength !== 32 || sig.byteLength !== 64) return false;
  const msg = concatBytes(te.encode(`${role}:`), transcript);
  try {
    return ed25519.verify(sig, msg, pubRaw);
  } catch {
    return false;
  }
}

export async function generateEphemeralX25519(): Promise<{
  privateKey: Uint8Array<ArrayBuffer>;
  publicKeyRaw: Uint8Array<ArrayBuffer>;
}> {
  const priv = toArrayBufferBytes(x25519.utils.randomSecretKey());
  const pubRaw = toArrayBufferBytes(x25519.getPublicKey(priv));
  return { privateKey: priv, publicKeyRaw: pubRaw };
}

export interface ClientIdentity {
  privateKey: Uint8Array<ArrayBuffer>;
  pubRaw: Uint8Array<ArrayBuffer>;
  pubB64: string;
  fingerprint: string;
}

export async function generateClientIdentity(_extractable = false): Promise<ClientIdentity> {
  const priv = toArrayBufferBytes(ed25519.utils.randomSecretKey());
  const pubRaw = toArrayBufferBytes(ed25519.getPublicKey(priv));
  const fingerprint = await remoteFingerprint(pubRaw);
  return {
    privateKey: priv,
    pubRaw,
    pubB64: b64uEncode(pubRaw),
    fingerprint,
  };
}

const IDB_NAME = "x-chat-remote-e2ee";
const IDB_STORE = "identity";
const IDB_SEED_KEY = "client-ed25519-seed-v2";
const LS_SEED_KEY = "x-chat-remote.ed25519-seed.v2";

function openIdentityDB(): Promise<IDBDatabase | null> {
  if (typeof indexedDB === "undefined") return Promise.resolve(null);
  return new Promise((resolve) => {
    try {
      const req = indexedDB.open(IDB_NAME, 1);
      req.onupgradeneeded = () => {
        if (!req.result.objectStoreNames.contains(IDB_STORE)) {
          req.result.createObjectStore(IDB_STORE);
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => resolve(null);
    } catch {
      resolve(null);
    }
  });
}

let cachedIdentity: ClientIdentity | null = null;

async function identityFromSeed(seed: Uint8Array): Promise<ClientIdentity> {
  const priv = toArrayBufferBytes(seed);
  const pubRaw = toArrayBufferBytes(ed25519.getPublicKey(priv));
  const fingerprint = await remoteFingerprint(pubRaw);
  return { privateKey: priv, pubRaw, pubB64: b64uEncode(pubRaw), fingerprint };
}

/** Loads the persistent Ed25519 client identity from IndexedDB / localStorage (or generates one). */
export async function loadOrCreateClientIdentity(): Promise<ClientIdentity> {
  if (cachedIdentity) return cachedIdentity;
  if (!hasWebCrypto()) {
    throw new Error("当前运行环境缺少安全随机数生成器，无法启用端到端加密");
  }

  // 1. Try IndexedDB first.
  const db = await openIdentityDB();
  if (db) {
    try {
      const saved = await new Promise<unknown>((resolve) => {
        const tx = db.transaction(IDB_STORE, "readonly");
        const req = tx.objectStore(IDB_STORE).get(IDB_SEED_KEY);
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => resolve(undefined);
      });
      if (saved instanceof Uint8Array && saved.byteLength === 32) {
        cachedIdentity = await identityFromSeed(saved);
        db.close();
        return cachedIdentity;
      }
    } catch {
      /* fall through */
    }
  }

  // 2. Fallback to localStorage (reliable across plain HTTP LAN sessions).
  try {
    if (typeof localStorage !== "undefined") {
      const b64 = localStorage.getItem(LS_SEED_KEY);
      if (b64) {
        const seed = b64uDecode(b64);
        if (seed.byteLength === 32) {
          cachedIdentity = await identityFromSeed(seed);
          db?.close();
          return cachedIdentity;
        }
      }
    }
  } catch {
    /* fall through */
  }

  // 3. Generate fresh persistent identity and save.
  const id = await generateClientIdentity(false);
  if (db) {
    try {
      await new Promise<void>((resolve) => {
        const tx = db.transaction(IDB_STORE, "readwrite");
        tx.objectStore(IDB_STORE).put(id.privateKey, IDB_SEED_KEY);
        tx.oncomplete = () => resolve();
        tx.onerror = () => resolve();
      });
    } catch {
      /* ignore */
    }
    db.close();
  }
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.setItem(LS_SEED_KEY, b64uEncode(id.privateKey));
    }
  } catch {
    /* ignore */
  }
  cachedIdentity = id;
  return id;
}

export interface SessionCipherKeys {
  sendKey: Uint8Array<ArrayBuffer>;
  sendIvBase: Uint8Array<ArrayBuffer>;
  recvKey: Uint8Array<ArrayBuffer>;
  recvIvBase: Uint8Array<ArrayBuffer>;
}

export async function deriveClientSessionKeys(
  myEphPriv: Uint8Array,
  peerEphRaw: Uint8Array,
  transcript: Uint8Array,
): Promise<SessionCipherKeys> {
  const shared = x25519.getSharedSecret(myEphPriv, peerEphRaw);
  const c2sRaw = toArrayBufferBytes(hkdf(sha256, shared, transcript, te.encode(`${REMOTE_PROTOCOL}/c2s`), 32));
  const s2cRaw = toArrayBufferBytes(hkdf(sha256, shared, transcript, te.encode(`${REMOTE_PROTOCOL}/s2c`), 32));
  const c2sIv = toArrayBufferBytes(hkdf(sha256, shared, transcript, te.encode(`${REMOTE_PROTOCOL}/c2s-iv`), 12));
  const s2cIv = toArrayBufferBytes(hkdf(sha256, shared, transcript, te.encode(`${REMOTE_PROTOCOL}/s2c-iv`), 12));
  return { sendKey: c2sRaw, sendIvBase: c2sIv, recvKey: s2cRaw, recvIvBase: s2cIv };
}

function makeFrameNonce(base: Uint8Array, seq: bigint): Uint8Array<ArrayBuffer> {
  const nonce = new Uint8Array(new ArrayBuffer(12));
  nonce.set(base);
  const seqBytes = new Uint8Array(8);
  new DataView(seqBytes.buffer).setBigUint64(0, seq, false);
  for (let i = 0; i < 8; i++) nonce[4 + i] ^= seqBytes[i];
  return nonce;
}

/**
 * Framed AES-256-GCM cipher with strict monotonic 64-bit sequence numbers.
 * Wire layout: `[8B big-endian seq][AES-256-GCM ciphertext + 16B tag]`.
 */
export class E2EECipher {
  private sendSeq = 1n;
  private recvSeq = 1n;
  private keys: SessionCipherKeys;

  constructor(keys: SessionCipherKeys) {
    this.keys = keys;
  }

  async seal(plaintext: Uint8Array): Promise<Uint8Array<ArrayBuffer>> {
    const seq = this.sendSeq;
    this.sendSeq += 1n;
    const aad = new Uint8Array(new ArrayBuffer(8));
    new DataView(aad.buffer).setBigUint64(0, seq, false);
    const nonce = makeFrameNonce(this.keys.sendIvBase, seq);
    const ct = gcm(this.keys.sendKey, nonce, aad).encrypt(plaintext);
    const out = new Uint8Array(new ArrayBuffer(8 + ct.byteLength));
    out.set(aad, 0);
    out.set(ct, 8);
    return out;
  }

  async open(frame: Uint8Array): Promise<Uint8Array<ArrayBuffer>> {
    if (frame.byteLength < 24) {
      throw new Error("Encrypted frame too short");
    }
    const view = new DataView(frame.buffer, frame.byteOffset, 8);
    const seq = view.getBigUint64(0, false);
    if (seq !== this.recvSeq) {
      throw new Error(`Unexpected frame sequence: got ${seq}, want ${this.recvSeq}`);
    }
    const aad = frame.subarray(0, 8);
    const ct = frame.subarray(8);
    const nonce = makeFrameNonce(this.keys.recvIvBase, seq);
    const pt = gcm(this.keys.recvKey, nonce, aad).decrypt(ct);
    this.recvSeq += 1n;
    return toArrayBufferBytes(pt);
  }
}

export function encodeWireJSON(v: unknown): Uint8Array<ArrayBuffer> {
  return toArrayBufferBytes(te.encode(JSON.stringify(v)));
}

export function decodeWireJSON<T = unknown>(bytes: Uint8Array): T {
  return JSON.parse(td.decode(bytes)) as T;
}

/** Parses a pairing link (`?pair=...`, `xchat://pair?data=...`) or raw base64url payload. */
export function parsePairInput(raw: string): RemotePairPayload | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  let encoded = trimmed;
  try {
    if (trimmed.includes("://") || trimmed.startsWith("?")) {
      const u = new URL(trimmed.startsWith("?") ? `https://local/${trimmed}` : trimmed);
      encoded = u.searchParams.get("pair") || u.searchParams.get("data") || encoded;
    }
  } catch {
    /* treat as raw base64url */
  }
  try {
    const json = td.decode(b64uDecode(encoded));
    const parsed = JSON.parse(json) as Partial<RemotePairPayload>;
    if (
      parsed &&
      parsed.v === 1 &&
      typeof parsed.deviceId === "string" &&
      typeof parsed.hostPubKey === "string" &&
      typeof parsed.pairCode === "string" &&
      Array.isArray(parsed.endpoints)
    ) {
      return {
        v: 1,
        deviceId: parsed.deviceId,
        deviceName: parsed.deviceName || parsed.deviceId.slice(0, 8),
        hostPubKey: parsed.hostPubKey,
        pairCode: parsed.pairCode,
        endpoints: parsed.endpoints,
      };
    }
  } catch {
    return null;
  }
  return null;
}

const BARE_IPV4_RE = /^\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?(?:\/|$)/;
const BARE_LOCAL_HOST_RE = /^(?:localhost|\[[^\]]+\]|[^/:]+\.local)(?::\d+)?(?:\/|$)/i;

export function normalizeEndpointWSURL(raw: string, defaultPath = "/api/remote/ws"): string {
  const s = raw.trim();
  if (!s) return "";
  try {
    let withProto = s;
    if (!s.includes("://")) {
      const preferPlain = BARE_IPV4_RE.test(s) || BARE_LOCAL_HOST_RE.test(s);
      withProto = `${preferPlain ? "http" : "https"}://${s}`;
    }
    const u = new URL(withProto);
    if (u.protocol === "http:") u.protocol = "ws:";
    else if (u.protocol === "https:") u.protocol = "wss:";
    else if (u.protocol !== "ws:" && u.protocol !== "wss:") return "";
    if (!u.pathname || u.pathname === "/") u.pathname = defaultPath;
    return u.toString();
  } catch {
    return "";
  }
}

export function classifyEndpointKind(wsUrl: string): "lan" | "tailscale" | "cloudflared" | "custom" | "relay" {
  try {
    const u = new URL(wsUrl);
    if (u.pathname.includes("/relay/client/")) return "relay";
    const host = u.hostname.toLowerCase();
    if (host.endsWith(".trycloudflare.com")) return "cloudflared";
    if (host.endsWith(".ts.net") || /^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(host)) return "tailscale";
    if (
      host === "localhost" ||
      host.endsWith(".local") ||
      /^10\./.test(host) ||
      /^192\.168\./.test(host) ||
      /^172\.(1[6-9]|2\d|3[01])\./.test(host)
    ) {
      return "lan";
    }
    return "custom";
  } catch {
    return "custom";
  }
}

/** Converts a direct E2EE WebSocket URL into its HTTP(S) `/api/remote/info` probe URL. */
export function endpointProbeInfoURL(wsUrl: string): { kind: "direct" | "relay"; url: string } | null {
  try {
    const u = new URL(wsUrl);
    if (u.protocol !== "ws:" && u.protocol !== "wss:") return null;
    if (u.pathname.includes("/relay/client/")) {
      const idx = u.pathname.indexOf("/relay/client/");
      const basePath = u.pathname.slice(0, idx);
      const probe = new URL(u.toString());
      probe.protocol = u.protocol === "wss:" ? "https:" : "http:";
      probe.pathname = `${basePath}/health`;
      probe.search = "";
      probe.hash = "";
      return { kind: "relay", url: probe.toString() };
    }
    const probe = new URL(u.toString());
    probe.protocol = u.protocol === "wss:" ? "https:" : "http:";
    probe.pathname = u.pathname.replace(/\/api\/remote\/ws\/?$/, "/api/remote/info");
    if (!probe.pathname.endsWith("/api/remote/info")) {
      probe.pathname = "/api/remote/info";
    }
    probe.search = "";
    probe.hash = "";
    return { kind: "direct", url: probe.toString() };
  } catch {
    return null;
  }
}
