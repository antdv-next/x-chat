// Multi-host registry and active E2EE remote connection coordinator.

import { reactive } from "vue";
import type { Push, RemoteEndpoint, RemotePairPayload, SavedRemoteHost } from "../types";
import { RemoteConnection, type RemoteConnState } from "./client";
import {
  b64uDecode,
  hasWebCrypto,
  loadOrCreateClientIdentity,
  normalizeEndpointWSURL,
  parsePairInput,
  remoteFingerprint,
} from "./crypto";

const HOSTS_STORAGE_KEY = "x-chat.remoteHosts.v1";
const ACTIVE_HOST_KEY = "x-chat.activeRemoteHost.v1";

function safeStorageGet(key: string): string | null {
  try {
    return typeof localStorage !== "undefined" ? localStorage.getItem(key) : null;
  } catch {
    return null;
  }
}

function safeStorageSet(key: string, val: string) {
  try {
    if (typeof localStorage !== "undefined") localStorage.setItem(key, val);
  } catch {
    /* ignore storage quota errors */
  }
}

function safeStorageRemove(key: string) {
  try {
    if (typeof localStorage !== "undefined") localStorage.removeItem(key);
  } catch {
    /* ignore */
  }
}

function loadSavedHosts(): SavedRemoteHost[] {
  try {
    const raw = safeStorageGet(HOSTS_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as SavedRemoteHost[]) : [];
  } catch {
    return [];
  }
}

function persistSavedHosts(hosts: SavedRemoteHost[]) {
  safeStorageSet(HOSTS_STORAGE_KEY, JSON.stringify(hosts));
}

function captureInitialURLParams(): {
  pairPayload: RemotePairPayload | null;
  targetHostId: string;
  targetConvId: string;
} {
  if (typeof window === "undefined") {
    return { pairPayload: null, targetHostId: "", targetConvId: "" };
  }
  const u = new URL(window.location.href);
  const pairParam = u.searchParams.get("pair") || u.searchParams.get("data") || "";
  const pairPayload = pairParam ? parsePairInput(pairParam) : null;
  const targetHostId = (u.searchParams.get("host") || "").trim();
  const targetConvId = (u.searchParams.get("conv") || "").trim();
  if (pairParam) {
    u.searchParams.delete("pair");
    u.searchParams.delete("data");
    window.history.replaceState(null, "", u.pathname + u.search + u.hash);
  }
  return { pairPayload, targetHostId, targetConvId };
}

const initialParams = captureInitialURLParams();

export const remoteState = reactive({
  hosts: loadSavedHosts() as SavedRemoteHost[],
  activeHostId: (safeStorageGet(ACTIVE_HOST_KEY) || null) as string | null,
  connStatus: "idle" as RemoteConnState,
  connRoute: "",
  connError: "",
  clientFingerprint: "",
  pendingURLPair: initialParams.pairPayload as RemotePairPayload | null,
  deepLinkHostId: initialParams.targetHostId,
  deepLinkConvId: initialParams.targetConvId,
  pairModalOpen: Boolean(initialParams.pairPayload),
});

let activeConn: RemoteConnection | null = null;
let reconnectCallback: (() => void) | null = null;
const pushSubscribers = new Set<(p: Push) => void>();
const blobUrlCache: { key: string; url: string }[] = [];

export function getActiveRemoteConnection(): RemoteConnection | null {
  return activeConn;
}

export function isRemoteActive(): boolean {
  return Boolean(remoteState.activeHostId && activeConn);
}

export function activeRemoteHost(): SavedRemoteHost | null {
  if (!remoteState.activeHostId) return null;
  return remoteState.hosts.find((h) => h.deviceId === remoteState.activeHostId) ?? null;
}

export async function ensureClientFingerprint(): Promise<string> {
  if (remoteState.clientFingerprint) return remoteState.clientFingerprint;
  if (!hasWebCrypto()) return "";
  try {
    const id = await loadOrCreateClientIdentity();
    remoteState.clientFingerprint = id.fingerprint;
    return id.fingerprint;
  } catch {
    return "";
  }
}

export function subscribeRemotePush(listener: (p: Push) => void, onReconnect: () => void): () => void {
  pushSubscribers.add(listener);
  reconnectCallback = onReconnect;
  return () => {
    pushSubscribers.delete(listener);
    if (reconnectCallback === onReconnect) reconnectCallback = null;
  };
}

export async function fetchEncryptedWorkspaceBlobURL(cwd: string, relPath: string, modTime: number): Promise<string> {
  if (!activeConn) throw new Error("远程桌面未连接");
  const cacheKey = `${remoteState.activeHostId}:${cwd}:${relPath}:${modTime}`;
  const hit = blobUrlCache.find((e) => e.key === cacheKey);
  if (hit) return hit.url;
  const { blob } = await activeConn.fetchBlob(cwd, relPath);
  const url = URL.createObjectURL(blob);
  blobUrlCache.push({ key: cacheKey, url });
  if (blobUrlCache.length > 24) {
    const old = blobUrlCache.shift();
    if (old) URL.revokeObjectURL(old.url);
  }
  return url;
}

function revokeAllBlobURLs() {
  while (blobUrlCache.length > 0) {
    const old = blobUrlCache.shift();
    if (old) URL.revokeObjectURL(old.url);
  }
}

function upsertHost(host: SavedRemoteHost) {
  const idx = remoteState.hosts.findIndex((h) => h.deviceId === host.deviceId);
  if (idx >= 0) {
    remoteState.hosts[idx] = { ...remoteState.hosts[idx], ...host };
  } else {
    remoteState.hosts.unshift(host);
  }
  persistSavedHosts(remoteState.hosts);
}

export function removeSavedRemoteHost(deviceId: string) {
  remoteState.hosts = remoteState.hosts.filter((h) => h.deviceId !== deviceId);
  persistSavedHosts(remoteState.hosts);
  if (remoteState.activeHostId === deviceId) {
    disconnectRemote();
  }
}

export function disconnectRemote() {
  if (activeConn) {
    activeConn.close();
    activeConn = null;
  }
  revokeAllBlobURLs();
  remoteState.activeHostId = null;
  remoteState.connStatus = "idle";
  remoteState.connRoute = "";
  remoteState.connError = "";
  safeStorageRemove(ACTIVE_HOST_KEY);
}

export async function connectSavedHost(deviceId: string): Promise<SavedRemoteHost> {
  const host = remoteState.hosts.find((h) => h.deviceId === deviceId);
  if (!host) throw new Error("未找到该远程桌面配置");
  await ensureClientFingerprint();

  if (activeConn) {
    activeConn.close();
    activeConn = null;
  }
  revokeAllBlobURLs();

  remoteState.activeHostId = host.deviceId;
  remoteState.connError = "";
  safeStorageSet(ACTIVE_HOST_KEY, host.deviceId);

  const conn = new RemoteConnection({
    endpoints: host.endpoints,
    expectedHostPubKey: host.hostPubKey,
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (activeConn !== conn) return;
      remoteState.connStatus = state;
      remoteState.connRoute = route;
      remoteState.connError = err ?? "";
    },
    onReconnect: () => {
      if (activeConn !== conn) return;
      reconnectCallback?.();
    },
  });
  conn.onPush((p) => {
    if (activeConn !== conn) return;
    for (const fn of pushSubscribers) fn(p);
  });
  activeConn = conn;

  try {
    const info = await conn.connect();
    const updated: SavedRemoteHost = {
      ...host,
      deviceName: info.deviceName || host.deviceName,
      lastConnectedAt: Date.now(),
    };
    upsertHost(updated);
    return updated;
  } catch (e) {
    if (activeConn === conn) {
      remoteState.connStatus = "error";
      remoteState.connError = e instanceof Error ? e.message : String(e);
    }
    throw e;
  }
}

export async function pairWithRemotePayload(payload: RemotePairPayload): Promise<SavedRemoteHost> {
  await ensureClientFingerprint();
  if (activeConn) {
    activeConn.close();
    activeConn = null;
  }
  revokeAllBlobURLs();

  const fp = await remoteFingerprint(b64uDecode(payload.hostPubKey));
  const conn = new RemoteConnection({
    endpoints: payload.endpoints,
    expectedHostPubKey: payload.hostPubKey,
    pairCode: payload.pairCode,
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (activeConn !== conn) return;
      remoteState.connStatus = state;
      remoteState.connRoute = route;
      remoteState.connError = err ?? "";
    },
    onReconnect: () => {
      if (activeConn !== conn) return;
      reconnectCallback?.();
    },
  });
  conn.onPush((p) => {
    if (activeConn !== conn) return;
    for (const fn of pushSubscribers) fn(p);
  });
  activeConn = conn;
  remoteState.activeHostId = payload.deviceId;

  try {
    const info = await conn.connect();
    const saved: SavedRemoteHost = {
      deviceId: info.deviceId || payload.deviceId,
      deviceName: info.deviceName || payload.deviceName,
      hostPubKey: info.hostPubKey || payload.hostPubKey,
      fingerprint: fp,
      endpoints: payload.endpoints,
      addedAt: Date.now(),
      lastConnectedAt: Date.now(),
    };
    upsertHost(saved);
    remoteState.activeHostId = saved.deviceId;
    safeStorageSet(ACTIVE_HOST_KEY, saved.deviceId);
    remoteState.pendingURLPair = null;
    return saved;
  } catch (e) {
    if (activeConn === conn) {
      conn.close();
      activeConn = null;
      remoteState.activeHostId = null;
      safeStorageRemove(ACTIVE_HOST_KEY);
    }
    throw e;
  }
}

export async function pairWithManualEndpoint(
  address: string,
  pairCode: string,
  expectedPubKey = "",
): Promise<SavedRemoteHost> {
  const wsUrl = normalizeEndpointWSURL(address, "/api/remote/ws");
  if (!wsUrl) throw new Error("请输入有效的远程地址（如 https://xxx.trycloudflare.com 或 ws://100.x.x.x:4319）");
  await ensureClientFingerprint();

  if (activeConn) {
    activeConn.close();
    activeConn = null;
  }
  revokeAllBlobURLs();

  const endpoints: RemoteEndpoint[] = [
    {
      kind: wsUrl.includes("/relay/client/") ? "relay" : wsUrl.includes(".trycloudflare.com") ? "cloudflared" : "custom",
      label: address.trim(),
      url: wsUrl,
      priority: 10,
    },
  ];

  const conn = new RemoteConnection({
    endpoints,
    expectedHostPubKey: expectedPubKey.trim() || undefined,
    pairCode: pairCode.trim(),
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (activeConn !== conn) return;
      remoteState.connStatus = state;
      remoteState.connRoute = route;
      remoteState.connError = err ?? "";
    },
    onReconnect: () => {
      if (activeConn !== conn) return;
      reconnectCallback?.();
    },
  });
  conn.onPush((p) => {
    if (activeConn !== conn) return;
    for (const fn of pushSubscribers) fn(p);
  });
  activeConn = conn;

  try {
    const info = await conn.connect();
    const fp = await remoteFingerprint(b64uDecode(info.hostPubKey));
    const saved: SavedRemoteHost = {
      deviceId: info.deviceId,
      deviceName: info.deviceName || info.deviceId.slice(0, 8),
      hostPubKey: info.hostPubKey,
      fingerprint: fp,
      endpoints,
      addedAt: Date.now(),
      lastConnectedAt: Date.now(),
    };
    upsertHost(saved);
    remoteState.activeHostId = saved.deviceId;
    safeStorageSet(ACTIVE_HOST_KEY, saved.deviceId);
    return saved;
  } catch (e) {
    if (activeConn === conn) {
      conn.close();
      activeConn = null;
      remoteState.activeHostId = null;
      safeStorageRemove(ACTIVE_HOST_KEY);
    }
    throw e;
  }
}
