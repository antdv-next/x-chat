// Standalone Web/PWA Remote Control store.
// Reuses the shared E2EE WebSocket client (web/src/remote/client.ts) and
// transcript reducer (web/src/transcript.ts) so remote rendering matches desktop.

import { computed, reactive, ref, watch } from "vue";
import { RemoteConnection, type RemoteConnState } from "../../web/src/remote/client";
import {
  b64uDecode,
  hasWebCrypto,
  loadOrCreateClientIdentity,
  normalizeEndpointWSURL,
  parsePairInput,
  remoteFingerprint,
} from "../../web/src/remote/crypto";
import { apply, emptyTranscript, type Transcript } from "../../web/src/transcript";
import type {
  AgentInfo,
  Block,
  Bootstrap,
  Conversation,
  DirListing,
  LiveState,
  Meta,
  Push,
  RemoteEndpoint,
  RemotePairPayload,
  SavedRemoteHost,
  WorkspaceNode,
} from "../../web/src/types";

const HOSTS_KEY = "x-chat-remote.hosts.v1";
const ACTIVE_KEY = "x-chat-remote.activeHost.v1";
const THEME_KEY = "x-chat-remote.theme";

function loadHosts(): SavedRemoteHost[] {
  try {
    const raw = localStorage.getItem(HOSTS_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as SavedRemoteHost[]) : [];
  } catch {
    return [];
  }
}

function saveHosts(hosts: SavedRemoteHost[]) {
  try {
    localStorage.setItem(HOSTS_KEY, JSON.stringify(hosts));
  } catch {
    /* ignore */
  }
}

function captureURL(): { pair: RemotePairPayload | null; hostId: string; convId: string } {
  const u = new URL(window.location.href);
  const rawPair = u.searchParams.get("pair") || u.searchParams.get("data") || "";
  const pair = rawPair ? parsePairInput(rawPair) : null;
  const hostId = (u.searchParams.get("host") || "").trim();
  const convId = (u.searchParams.get("conv") || "").trim();
  if (rawPair) {
    u.searchParams.delete("pair");
    u.searchParams.delete("data");
    window.history.replaceState(null, "", u.pathname + u.search + u.hash);
  }
  return { pair, hostId, convId };
}

const initialURL = captureURL();

const idleLive = (): LiveState => ({
  status: "idle",
  agentInfo: null,
  capabilities: { loadSession: false, image: false, audio: false, embeddedContext: false },
  modes: null,
  configOptions: [],
  commands: [],
  resumed: false,
});

export const remoteStore = reactive({
  hosts: loadHosts() as SavedRemoteHost[],
  activeHostId: (localStorage.getItem(ACTIVE_KEY) || null) as string | null,
  connStatus: "idle" as RemoteConnState,
  connRoute: "",
  connError: "",
  clientFingerprint: "",

  boot: null as Bootstrap | null,
  agents: [] as AgentInfo[],
  metas: {} as Record<string, Meta>,
  transcripts: {} as Record<string, Transcript>,
  lives: {} as Record<string, LiveState>,
  activeConvId: null as string | null,
  loadingConv: false,

  // Navigation / UI
  view: "chat" as "chat" | "new",
  sidebarOpen: window.innerWidth >= 860,
  filesOpen: false,
  pairModalOpen: Boolean(initialURL.pair),
  pendingURLPair: initialURL.pair as RemotePairPayload | null,
  search: "",
  themeMode: (localStorage.getItem(THEME_KEY) || "system") as "system" | "light" | "dark",
});

// Theme handling
const media = window.matchMedia("(prefers-color-scheme: dark)");
const sysDark = ref(media.matches);
media.addEventListener("change", (e) => (sysDark.value = e.matches));

export const isDark = computed(
  () => remoteStore.themeMode === "dark" || (remoteStore.themeMode === "system" && sysDark.value),
);

watch(
  isDark,
  (dark) => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    document.documentElement.style.colorScheme = dark ? "dark" : "light";
  },
  { immediate: true },
);

export function cycleTheme() {
  remoteStore.themeMode = isDark.value ? "light" : "dark";
  localStorage.setItem(THEME_KEY, remoteStore.themeMode);
}

// Selectors
export const activeHost = computed(
  () => remoteStore.hosts.find((h) => h.deviceId === remoteStore.activeHostId) ?? null,
);

export const sortedMetas = computed(() =>
  Object.values(remoteStore.metas)
    .filter((m) => !m.archived)
    .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt),
);

export const pendingApprovalMetas = computed(() =>
  sortedMetas.value.filter((m) => (m.pending ?? 0) > 0),
);

export const activeMeta = computed(() =>
  remoteStore.activeConvId ? remoteStore.metas[remoteStore.activeConvId] ?? null : null,
);

export const activeTranscript = computed(() =>
  remoteStore.activeConvId ? remoteStore.transcripts[remoteStore.activeConvId] ?? null : null,
);

export const activeLive = computed(() =>
  remoteStore.activeConvId ? remoteStore.lives[remoteStore.activeConvId] ?? idleLive() : idleLive(),
);

export const activePendingPermissions = computed(() => {
  const tr = activeTranscript.value;
  if (!tr) return [];
  const out: {
    requestId: string;
    toolTitle: string;
    toolKind: string;
    rawInput?: unknown;
    options: { optionId: string; name: string; kind: string }[];
  }[] = [];
  for (const turn of tr.turns) {
    for (const seg of turn.segments) {
      if (seg.kind === "permission" && !seg.resolved) {
        out.push({
          requestId: seg.requestId,
          toolTitle: seg.toolCall?.title || seg.toolCall?.kind || "权限请求",
          toolKind: seg.toolCall?.kind || "",
          rawInput: seg.toolCall?.rawInput,
          options: seg.options,
        });
      }
    }
  }
  return out;
});

// Active E2EE WebSocket connection
let conn: RemoteConnection | null = null;

function requireConn(): RemoteConnection {
  if (!conn || remoteStore.connStatus !== "connected") {
    throw new Error("当前未连接到远程桌面端");
  }
  return conn;
}

export async function ensureFingerprint(): Promise<string> {
  if (remoteStore.clientFingerprint) return remoteStore.clientFingerprint;
  if (!hasWebCrypto()) return "";
  try {
    const id = await loadOrCreateClientIdentity();
    remoteStore.clientFingerprint = id.fingerprint;
    return id.fingerprint;
  } catch {
    return "";
  }
}

function resetHostData() {
  remoteStore.boot = null;
  remoteStore.agents = [];
  remoteStore.metas = {};
  remoteStore.transcripts = {};
  remoteStore.lives = {};
  remoteStore.activeConvId = null;
  remoteStore.loadingConv = false;
}

function onPush(p: Push) {
  switch (p.kind) {
    case "events": {
      const tr = remoteStore.transcripts[p.conversationId];
      if (tr) apply(tr, p.events);
      return;
    }
    case "live":
      remoteStore.lives[p.conversationId] = p.live;
      return;
    case "meta":
      remoteStore.metas[p.conversationId] = p.meta;
      return;
    case "removed":
      delete remoteStore.metas[p.conversationId];
      delete remoteStore.transcripts[p.conversationId];
      delete remoteStore.lives[p.conversationId];
      if (remoteStore.activeConvId === p.conversationId) remoteStore.activeConvId = null;
      return;
    case "focus":
      if (p.conversationId && remoteStore.metas[p.conversationId]) {
        void openConversation(p.conversationId);
      }
      return;
  }
}

async function reloadBootstrap(targetConvId = "") {
  const c = requireConn();
  const boot = await c.call<Bootstrap>("Bootstrap", []);
  remoteStore.boot = boot;
  remoteStore.agents = boot.agents ?? [];
  const nextMetas: Record<string, Meta> = {};
  for (const m of boot.conversations ?? []) nextMetas[m.id] = m;
  remoteStore.metas = nextMetas;

  const wantId = targetConvId || remoteStore.activeConvId || sortedMetas.value[0]?.id || "";
  if (wantId && nextMetas[wantId]) {
    await openConversation(wantId);
  } else {
    remoteStore.activeConvId = null;
  }
}

function upsertHost(host: SavedRemoteHost) {
  const idx = remoteStore.hosts.findIndex((h) => h.deviceId === host.deviceId);
  if (idx >= 0) remoteStore.hosts[idx] = { ...remoteStore.hosts[idx], ...host };
  else remoteStore.hosts.unshift(host);
  saveHosts(remoteStore.hosts);
}

export async function connectHost(deviceId: string, targetConvId = "") {
  const host = remoteStore.hosts.find((h) => h.deviceId === deviceId);
  if (!host) throw new Error("未找到该桌面端配置");
  await ensureFingerprint();

  if (conn) {
    conn.close();
    conn = null;
  }
  resetHostData();
  remoteStore.activeHostId = host.deviceId;
  remoteStore.connError = "";
  localStorage.setItem(ACTIVE_KEY, host.deviceId);

  const nextConn = new RemoteConnection({
    endpoints: host.endpoints,
    expectedHostPubKey: host.hostPubKey,
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (conn !== nextConn) return;
      remoteStore.connStatus = state;
      remoteStore.connRoute = route;
      remoteStore.connError = err ?? "";
    },
    onReconnect: () => {
      if (conn !== nextConn) return;
      void reloadBootstrap(remoteStore.activeConvId ?? "").catch(() => {});
    },
  });
  nextConn.onPush((p) => {
    if (conn === nextConn) onPush(p);
  });
  conn = nextConn;

  const info = await nextConn.connect();
  upsertHost({
    ...host,
    deviceName: info.deviceName || host.deviceName,
    lastConnectedAt: Date.now(),
  });
  await reloadBootstrap(targetConvId);
}

export async function reconnectActive() {
  if (!remoteStore.activeHostId) return;
  await connectHost(remoteStore.activeHostId, remoteStore.activeConvId ?? "");
}

export async function pairFromPayload(payload: RemotePairPayload): Promise<SavedRemoteHost> {
  await ensureFingerprint();
  if (conn) {
    conn.close();
    conn = null;
  }
  resetHostData();

  const fp = await remoteFingerprint(b64uDecode(payload.hostPubKey));
  const nextConn = new RemoteConnection({
    endpoints: payload.endpoints,
    expectedHostPubKey: payload.hostPubKey,
    pairCode: payload.pairCode,
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (conn !== nextConn) return;
      remoteStore.connStatus = state;
      remoteStore.connRoute = route;
      remoteStore.connError = err ?? "";
    },
    onReconnect: () => {
      if (conn !== nextConn) return;
      void reloadBootstrap(remoteStore.activeConvId ?? "").catch(() => {});
    },
  });
  nextConn.onPush((p) => {
    if (conn === nextConn) onPush(p);
  });
  conn = nextConn;

  try {
    const info = await nextConn.connect();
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
    remoteStore.activeHostId = saved.deviceId;
    localStorage.setItem(ACTIVE_KEY, saved.deviceId);
    remoteStore.pendingURLPair = null;
    await reloadBootstrap();
    return saved;
  } catch (e) {
    if (conn === nextConn) {
      nextConn.close();
      conn = null;
    }
    throw e;
  }
}

export async function pairManual(address: string, pairCode: string, expectedPubKey = ""): Promise<SavedRemoteHost> {
  const wsUrl = normalizeEndpointWSURL(address, "/api/remote/ws");
  if (!wsUrl) throw new Error("请输入有效的远程地址");
  await ensureFingerprint();
  if (conn) {
    conn.close();
    conn = null;
  }
  resetHostData();

  const endpoints: RemoteEndpoint[] = [
    {
      kind: wsUrl.includes("/relay/client/") ? "relay" : wsUrl.includes(".trycloudflare.com") ? "cloudflared" : "custom",
      label: address.trim(),
      url: wsUrl,
      priority: 10,
    },
  ];
  const nextConn = new RemoteConnection({
    endpoints,
    expectedHostPubKey: expectedPubKey.trim() || undefined,
    pairCode: pairCode.trim(),
    autoReconnect: true,
    onStateChange: (state, route, err) => {
      if (conn !== nextConn) return;
      remoteStore.connStatus = state;
      remoteStore.connRoute = route;
      remoteStore.connError = err ?? "";
    },
    onReconnect: () => {
      if (conn !== nextConn) return;
      void reloadBootstrap(remoteStore.activeConvId ?? "").catch(() => {});
    },
  });
  nextConn.onPush((p) => {
    if (conn === nextConn) onPush(p);
  });
  conn = nextConn;

  try {
    const info = await nextConn.connect();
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
    remoteStore.activeHostId = saved.deviceId;
    localStorage.setItem(ACTIVE_KEY, saved.deviceId);
    await reloadBootstrap();
    return saved;
  } catch (e) {
    if (conn === nextConn) {
      nextConn.close();
      conn = null;
    }
    throw e;
  }
}

export function removeHost(deviceId: string) {
  remoteStore.hosts = remoteStore.hosts.filter((h) => h.deviceId !== deviceId);
  saveHosts(remoteStore.hosts);
  if (remoteStore.activeHostId === deviceId) {
    conn?.close();
    conn = null;
    resetHostData();
    remoteStore.activeHostId = null;
    remoteStore.connStatus = "idle";
    remoteStore.connRoute = "";
    remoteStore.connError = "";
    localStorage.removeItem(ACTIVE_KEY);
  }
}

// Remote conversation actions
export async function openConversation(id: string) {
  const c = requireConn();
  remoteStore.view = "chat";
  remoteStore.activeConvId = id;
  remoteStore.loadingConv = true;
  if (window.innerWidth < 860) remoteStore.sidebarOpen = false;
  try {
    const conv = await c.call<Conversation>("Open", [id]);
    remoteStore.metas[id] = conv.meta;
    remoteStore.lives[id] = conv.live;
    const tr = emptyTranscript();
    if (conv.events?.length) apply(tr, conv.events);
    remoteStore.transcripts[id] = tr;
    // Lazily warm live session so modes & models populate.
    if (conv.live.status === "idle") {
      void c.call<LiveState>("Connect", [id]).then((live) => {
        remoteStore.lives[id] = live;
      }).catch(() => {});
    }
  } finally {
    remoteStore.loadingConv = false;
  }
}

export async function createConversation(agentId: string, cwd: string): Promise<Meta> {
  const c = requireConn();
  const meta = await c.call<Meta>("Create", [agentId, cwd]);
  remoteStore.metas[meta.id] = meta;
  await openConversation(meta.id);
  return meta;
}

export async function sendMessage(blocks: Block[]) {
  const id = remoteStore.activeConvId;
  if (!id) return;
  const c = requireConn();
  await c.call<void>("Send", [id, blocks]);
}

export async function cancelTurn() {
  const id = remoteStore.activeConvId;
  if (!id) return;
  await requireConn().call<void>("Cancel", [id]);
}

export async function respondPermission(requestId: string, optionId: string) {
  const id = remoteStore.activeConvId;
  if (!id) return;
  await requireConn().call<void>("Respond", [id, requestId, optionId]);
}

export async function setMode(modeId: string) {
  const id = remoteStore.activeConvId;
  if (!id) return;
  await requireConn().call<void>("SetMode", [id, modeId]);
}

export async function setConfig(configId: string, value: string | boolean) {
  const id = remoteStore.activeConvId;
  if (!id) return;
  await requireConn().call<void>("SetConfig", [id, configId, value]);
}

export async function deleteConversation(id: string) {
  await requireConn().call<void>("Delete", [id]);
  delete remoteStore.metas[id];
  delete remoteStore.transcripts[id];
  delete remoteStore.lives[id];
  if (remoteStore.activeConvId === id) {
    remoteStore.activeConvId = sortedMetas.value[0]?.id ?? null;
  }
}

export async function remoteListDir(path: string): Promise<DirListing> {
  return requireConn().call<DirListing>("ListDir", [path]);
}

export async function remoteWorkspaceTree(cwd: string): Promise<WorkspaceNode[]> {
  return requireConn().call<WorkspaceNode[]>("WorkspaceTree", [cwd]);
}

export async function remoteWorkspaceReadFile(cwd: string, relPath: string): Promise<string> {
  return requireConn().call<string>("WorkspaceReadFile", [cwd, relPath]);
}

export async function remoteFetchBlob(cwd: string, relPath: string) {
  return requireConn().fetchBlob(cwd, relPath);
}

export async function initRemoteApp() {
  await ensureFingerprint();
  const targetHost = initialURL.hostId || remoteStore.activeHostId;
  if (targetHost && remoteStore.hosts.some((h) => h.deviceId === targetHost)) {
    try {
      await connectHost(targetHost, initialURL.convId);
    } catch {
      /* connError is displayed in UI with one-click retry */
    }
  }
}
