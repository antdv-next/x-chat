// End-to-end encryption primitives for x-chat-remote/v1 (WebCrypto).
// Byte-for-byte compatible with internal/host/remote_crypto.go.

import type { RemotePairPayload } from "../types";

export const REMOTE_PROTOCOL = "x-chat-remote/v1";

const te = new TextEncoder();
const td = new TextDecoder();

export function hasWebCrypto(): boolean {
  return typeof globalThis.crypto !== "undefined" && typeof globalThis.crypto.subtle !== "undefined";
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

export function randomBytes(len: number): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(new ArrayBuffer(len));
  crypto.getRandomValues(out);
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

export async function remoteFingerprint(pubRaw: Uint8Array<ArrayBuffer>): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", pubRaw));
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
  return new Uint8Array(await crypto.subtle.digest("SHA-256", buf));
}

export async function signTranscript(
  privateKey: CryptoKey,
  role: "client" | "server",
  transcript: Uint8Array,
): Promise<Uint8Array<ArrayBuffer>> {
  const msg = concatBytes(te.encode(`${role}:`), transcript);
  const sig = await crypto.subtle.sign("Ed25519", privateKey, msg);
  return new Uint8Array(sig);
}

export async function verifyTranscript(
  pubRaw: Uint8Array<ArrayBuffer>,
  role: "client" | "server",
  transcript: Uint8Array,
  sig: Uint8Array<ArrayBuffer>,
): Promise<boolean> {
  if (pubRaw.byteLength !== 32 || sig.byteLength !== 64) return false;
  const key = await crypto.subtle.importKey("raw", pubRaw, "Ed25519", false, ["verify"]);
  const msg = concatBytes(te.encode(`${role}:`), transcript);
  return crypto.subtle.verify("Ed25519", key, sig, msg);
}

export async function generateEphemeralX25519(): Promise<{
  privateKey: CryptoKey;
  publicKeyRaw: Uint8Array<ArrayBuffer>;
}> {
  const kp = (await crypto.subtle.generateKey("X25519", true, ["deriveBits"])) as CryptoKeyPair;
  const pubRaw = new Uint8Array(await crypto.subtle.exportKey("raw", kp.publicKey));
  return { privateKey: kp.privateKey, publicKeyRaw: pubRaw };
}

export interface ClientIdentity {
  privateKey: CryptoKey;
  publicKey: CryptoKey;
  pubRaw: Uint8Array<ArrayBuffer>;
  pubB64: string;
  fingerprint: string;
}

export async function generateClientIdentity(extractable = false): Promise<ClientIdentity> {
  const kp = (await crypto.subtle.generateKey("Ed25519", extractable, ["sign", "verify"])) as CryptoKeyPair;
  const pubRaw = new Uint8Array(await crypto.subtle.exportKey("raw", kp.publicKey));
  const fingerprint = await remoteFingerprint(pubRaw);
  return {
    privateKey: kp.privateKey,
    publicKey: kp.publicKey,
    pubRaw,
    pubB64: b64uEncode(pubRaw),
    fingerprint,
  };
}

const IDB_NAME = "x-chat-remote-e2ee";
const IDB_STORE = "identity";
const IDB_KEY = "client-ed25519-v1";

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

/** Loads the persistent non-extractable Ed25519 client identity from IndexedDB (or generates one). */
export async function loadOrCreateClientIdentity(): Promise<ClientIdentity> {
  if (cachedIdentity) return cachedIdentity;
  if (!hasWebCrypto()) {
    throw new Error("当前页面不是安全上下文（需要 HTTPS 或 localhost），无法启用端到端加密");
  }
  const db = await openIdentityDB();
  if (db) {
    try {
      const saved = await new Promise<{ privateKey: CryptoKey; publicKey: CryptoKey } | undefined>((resolve) => {
        const tx = db.transaction(IDB_STORE, "readonly");
        const req = tx.objectStore(IDB_STORE).get(IDB_KEY);
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => resolve(undefined);
      });
      if (saved?.privateKey && saved?.publicKey) {
        const pubRaw = new Uint8Array(await crypto.subtle.exportKey("raw", saved.publicKey));
        const fingerprint = await remoteFingerprint(pubRaw);
        cachedIdentity = {
          privateKey: saved.privateKey,
          publicKey: saved.publicKey,
          pubRaw,
          pubB64: b64uEncode(pubRaw),
          fingerprint,
        };
        db.close();
        return cachedIdentity;
      }
    } catch {
      /* regenerate below */
    }
  }

  const id = await generateClientIdentity(false);
  if (db) {
    try {
      await new Promise<void>((resolve) => {
        const tx = db.transaction(IDB_STORE, "readwrite");
        tx.objectStore(IDB_STORE).put({ privateKey: id.privateKey, publicKey: id.publicKey }, IDB_KEY);
        tx.oncomplete = () => resolve();
        tx.onerror = () => resolve();
      });
    } catch {
      /* ignore persistence errors */
    }
    db.close();
  }
  cachedIdentity = id;
  return id;
}

export interface SessionCipherKeys {
  sendKey: CryptoKey;
  sendIvBase: Uint8Array<ArrayBuffer>;
  recvKey: CryptoKey;
  recvIvBase: Uint8Array<ArrayBuffer>;
}

async function hkdfExpand(
  ikm: CryptoKey,
  salt: Uint8Array<ArrayBuffer>,
  info: string,
  lengthBytes: number,
): Promise<Uint8Array<ArrayBuffer>> {
  const bits = await crypto.subtle.deriveBits(
    { name: "HKDF", hash: "SHA-256", salt, info: te.encode(info) },
    ikm,
    lengthBytes * 8,
  );
  return new Uint8Array(bits);
}

export async function deriveClientSessionKeys(
  myEphPriv: CryptoKey,
  peerEphRaw: Uint8Array<ArrayBuffer>,
  transcript: Uint8Array<ArrayBuffer>,
): Promise<SessionCipherKeys> {
  const peerKey = await crypto.subtle.importKey("raw", peerEphRaw, "X25519", false, []);
  const sharedBits = await crypto.subtle.deriveBits({ name: "X25519", public: peerKey }, myEphPriv, 256);
  const ikm = await crypto.subtle.importKey("raw", sharedBits, "HKDF", false, ["deriveBits"]);

  const [c2sRaw, s2cRaw, c2sIv, s2cIv] = await Promise.all([
    hkdfExpand(ikm, transcript, `${REMOTE_PROTOCOL}/c2s`, 32),
    hkdfExpand(ikm, transcript, `${REMOTE_PROTOCOL}/s2c`, 32),
    hkdfExpand(ikm, transcript, `${REMOTE_PROTOCOL}/c2s-iv`, 12),
    hkdfExpand(ikm, transcript, `${REMOTE_PROTOCOL}/s2c-iv`, 12),
  ]);
  const [sendKey, recvKey] = await Promise.all([
    crypto.subtle.importKey("raw", c2sRaw, { name: "AES-GCM" }, false, ["encrypt"]),
    crypto.subtle.importKey("raw", s2cRaw, { name: "AES-GCM" }, false, ["decrypt"]),
  ]);
  return { sendKey, sendIvBase: c2sIv, recvKey, recvIvBase: s2cIv };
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

  async seal(plaintext: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
    const seq = this.sendSeq;
    this.sendSeq += 1n;
    const aad = new Uint8Array(new ArrayBuffer(8));
    new DataView(aad.buffer).setBigUint64(0, seq, false);
    const nonce = makeFrameNonce(this.keys.sendIvBase, seq);
    const ct = new Uint8Array(
      await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce, additionalData: aad }, this.keys.sendKey, plaintext),
    );
    const out = new Uint8Array(new ArrayBuffer(8 + ct.byteLength));
    out.set(aad, 0);
    out.set(ct, 8);
    return out;
  }

  async open(frame: Uint8Array<ArrayBuffer>): Promise<Uint8Array<ArrayBuffer>> {
    if (frame.byteLength < 24) {
      throw new Error("Encrypted frame too short");
    }
    const view = new DataView(frame.buffer, frame.byteOffset, 8);
    const seq = view.getBigUint64(0, false);
    if (seq !== this.recvSeq) {
      throw new Error(`Unexpected frame sequence: got ${seq}, want ${this.recvSeq}`);
    }
    const aad = frame.slice(0, 8);
    const ct = frame.slice(8);
    const nonce = makeFrameNonce(this.keys.recvIvBase, seq);
    const pt = new Uint8Array(
      await crypto.subtle.decrypt({ name: "AES-GCM", iv: nonce, additionalData: aad }, this.keys.recvKey, ct),
    );
    this.recvSeq += 1n;
    return pt;
  }
}

export function encodeWireJSON(v: unknown): Uint8Array<ArrayBuffer> {
  const bytes = te.encode(JSON.stringify(v));
  const out = new Uint8Array(new ArrayBuffer(bytes.byteLength));
  out.set(bytes);
  return out;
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

export function normalizeEndpointWSURL(raw: string, defaultPath = "/api/remote/ws"): string {
  const s = raw.trim();
  if (!s) return "";
  try {
    const withProto = s.includes("://") ? s : `https://${s}`;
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
