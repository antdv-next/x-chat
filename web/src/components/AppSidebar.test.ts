import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRenderer, nextTick, ssrContextKey } from "vue";
import type { ConversationItemType } from "@antdv-next/x";
import type { Bot, Meta, Space, SpaceSession } from "../types";

vi.mock("../store", async () => {
  const { computed, reactive } = await import("vue");
  const store = reactive({
    ready: true,
    activeId: null as string | null,
    navMode: "chat" as "chat" | "bot" | "space",
    search: "",
    settings: { conversationGroupBy: "project", bots: [] as Bot[] },
    metas: {} as Record<string, Meta>,
    lives: {}, transcripts: {}, turnOutcome: {},
    activeSpaceId: null as string | null,
    activeSpaceSessionId: null as string | null,
    spaces: {} as Record<string, Space>,
    spaceTranscripts: {}, spaceMembers: {},
  });
  return {
    store,
    sortedMetas: computed(() => Object.values(store.metas).sort((a, b) => b.updatedAt - a.updatedAt)),
    sortedSpaces: computed(() => Object.values(store.spaces)),
    isArchived: (id: string) => Boolean(store.metas[id]?.archived),
    botById: (id: string) => store.settings.bots.find((b) => b.id === id),
    select: vi.fn(async (id: string | null) => { store.activeId = id; }),
    setNavMode: vi.fn((mode: "chat" | "bot" | "space") => { store.navMode = mode; }),
    hasTrafficLights: computed(() => false), isDark: computed(() => false), isMac: computed(() => false),
    archiveSpace: vi.fn(), archiveSpaceSession: vi.fn(), deleteSpace: vi.fn(), deleteSpaceSession: vi.fn(),
    newConversation: vi.fn(), newConversationInDir: vi.fn(), newSpaceSession: vi.fn(), openBotChat: vi.fn(),
    openBots: vi.fn(), openSpaceDialog: vi.fn(), pin: vi.fn(), pinSpace: vi.fn(), remove: vi.fn(),
    removeWorktree: vi.fn(), rename: vi.fn(), saveSettings: vi.fn(), selectSpace: vi.fn(), selectSpaceSession: vi.fn(),
    setArchived: vi.fn(), setUserAvatar: vi.fn(), spaceOutcomeOf: vi.fn(), switchToRemoteHost: vi.fn(),
  };
});
vi.mock("../api", () => ({ inApp: true }));
vi.mock("../remote/hosts", () => ({ activeRemoteHost: () => null, remoteState: { hasLocalHost: true } }));
vi.mock("../botAvatar", () => ({ stateForLiveStatus: () => "idle" }));
vi.mock("@antdv-next/x", () => ({ Conversations: {} }));
vi.mock("@antdv-next/icons", () => ({
  ArrowLeftOutlined: {}, CopyOutlined: {}, DeleteOutlined: {}, EditOutlined: {}, InboxOutlined: {},
  InfoCircleOutlined: {}, MessageOutlined: {}, PushpinFilled: {}, PushpinOutlined: {}, SettingOutlined: {},
}));
vi.mock("antdv-next", () => ({
  Checkbox: {}, Dropdown: {}, Input: {}, Modal: {}, Tooltip: {},
  message: { error: vi.fn(), success: vi.fn(), warning: vi.fn() },
}));
vi.mock("@iconify/vue", () => ({ Icon: {}, addCollection: vi.fn() }));
vi.mock("virtual:iconify-lucide", () => ({ default: {} }));
vi.mock("./BotAvatar.vue", () => ({ default: {} }));
vi.mock("./ProviderIcon.vue", () => ({ default: {} }));
vi.mock("./RemoteHostSwitcher.vue", () => ({ default: {} }));
vi.mock("./SpaceAvatarStack.vue", () => ({ default: {} }));

import { remove, select, store } from "../store";
import AppSidebar from "./AppSidebar.vue";

type Panel = "project" | "bot";
type Sidebar = {
  items: ConversationItemType[];
  visibleMetas: Meta[];
  visibleSelectedIds: string[];
  selectedIds: Set<string>;
  selectedCount: number;
  botSearch: string;
  spaceSearch: string;
  showArchived: boolean;
  expandedAllProjects: Set<string>;
  expandedAllBotIds: Set<string>;
  expandedProjectKeys: string[];
  isBotExpanded: (id: string) => boolean;
  botItemsOf: (id: string) => ConversationItemType[];
  onConvActiveChange: (key: string) => void;
  onProjectExpand: (keys: string[]) => void;
  toggleBotRow: (id: string) => void;
  toggleBotShowAll: (id: string) => void;
  enterSelectMode: () => void;
  toggleSelectAll: () => void;
  toggleItemSelected: (id: string, range?: boolean) => void;
  confirmBatchDelete: () => Promise<void>;
  activeSpaceSessions: (sp: Space) => SpaceSession[];
  visibleActiveSpaceSessions: (sp: Space) => SpaceSession[];
  toggleSpaceShowAll: (id: string) => void;
  renderConvLabel: (item: ConversationItemType, inBotGroup?: boolean) => any;
  renderProjectGroupLabel: (group: string, info: { groupInfo: { data: unknown[] } }) => any;
};
const renderer = createRenderer<object, object>({
  patchProp() {}, insert() {}, remove() {}, createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
  setText() {}, setElementText() {}, parentNode: () => null, nextSibling: () => null,
});
const unmounts: (() => void)[] = [];
const storage = new Map<string, string>();
function mountSidebar(): Sidebar {
  const app = renderer.createApp({ ...AppSidebar, render: () => null });
  app.provide(ssrContextKey, {});
  const vm = app.mount({});
  unmounts.push(() => app.unmount());
  return (vm.$ as unknown as { setupState: Sidebar }).setupState;
}
const bot = (id = "bot"): Bot => ({ id, name: id, agentId: "agent", enabled: true });
const meta = (id: string, extra: Partial<Meta> = {}): Meta => ({
  id, title: id, agentId: "agent", agentName: "Agent", cwd: "/project",
  createdAt: 0, updatedAt: 100, status: "idle", ...extra,
});
function seed(panel: Panel, count = 8): Meta[] {
  store.navMode = panel === "project" ? "chat" : "bot";
  const list = Array.from({ length: count }, (_, i) => meta(`${panel}-${i + 1}`, {
    title: `Chat ${i + 1}`, updatedAt: 100 - i, ...(panel === "bot" ? { botId: "bot" } : {}),
  }));
  store.metas = Object.fromEntries(list.map((m) => [m.id, m]));
  return list;
}
function search(vm: Sidebar, panel: Panel, query: string) {
  if (panel === "project") store.search = query;
  else vm.botSearch = query;
}
function toggleShowAll(vm: Sidebar, panel: Panel) {
  if (panel === "project") vm.onConvActiveChange("__proj_more__:/project");
  else vm.toggleBotShowAll("bot");
}
function showingAll(vm: Sidebar, panel: Panel): boolean {
  return panel === "project" ? vm.expandedAllProjects.has("/project") : vm.expandedAllBotIds.has("bot");
}
function collapseRow(vm: Sidebar, panel: Panel) {
  if (panel === "project") vm.onProjectExpand([]);
  else vm.toggleBotRow("bot");
}
function expandRow(vm: Sidebar, panel: Panel) {
  if (panel === "project") vm.onProjectExpand(["/project"]);
  else vm.toggleBotRow("bot");
}
const ids = (list: Meta[]) => list.map((m) => m.id);

beforeEach(() => {
  vi.clearAllMocks();
  storage.clear();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
  });
  vi.stubGlobal("window", { addEventListener() {}, removeEventListener() {} });
  store.ready = true;
  store.activeId = null;
  store.navMode = "chat";
  store.search = "";
  store.settings = {
    theme: "system", sendKey: "enter", autoAllow: false, notifyNeedYou: true,
    notifyTurnDone: true, notifySound: false, defaultAgent: "agent", recentDirs: [], agents: {}, customAgents: [],
    conversationGroupBy: "project", bots: [bot()],
  };
  store.metas = {};
  store.lives = {};
  store.transcripts = {};
  store.turnOutcome = {};
  store.activeSpaceId = null;
  store.activeSpaceSessionId = null;
  store.spaces = {};
  store.spaceTranscripts = {};
  store.spaceMembers = {};
});
afterEach(() => {
  for (const unmount of unmounts.splice(0)) unmount();
  vi.unstubAllGlobals();
});

describe("fork marker", () => {
  const item = (m: Meta): ConversationItemType =>
    ({ key: m.id, label: m.title, "data-meta": m }) as unknown as ConversationItemType;
  const titleNode = (vnode: any) => {
    const row = vnode.children.find((c: any) => c?.props?.class === "conv-row");
    return row.children.find((c: any) => c?.props?.class === "conv-title");
  };
  const forkMark = (vnode: any) =>
    titleNode(vnode).children.find((c: any) => c?.props?.class === "conv-fork-mark");

  it("prefixes forked chats without rewriting the stored title", () => {
    const child = meta("child", { title: "Chat 1", forkedFrom: "parent", forkedFromTurnId: "u1" });
    store.metas[child.id] = child;
    const vm = mountSidebar();
    const vnode = vm.renderConvLabel(item(child));
    expect(forkMark(vnode)?.children).toBe("分叉 · ");
    expect(titleNode(vnode).children).toContain("Chat 1");
    expect(store.metas[child.id].title).toBe("Chat 1");
  });

  it("leaves ordinary chats unmarked", () => {
    const plain = meta("plain", { title: "Chat 2" });
    store.metas[plain.id] = plain;
    const vm = mountSidebar();
    expect(forkMark(vm.renderConvLabel(item(plain)))).toBeUndefined();
  });
});

describe("sidebar polish", () => {
  it("renders expand-all and collapse labels as centered text without leading icons", () => {
    const vm = mountSidebar();
    const moreItem = {
      key: "__proj_more__:/project",
      "data-more-group": "/project",
      "data-more-expanded": false,
      "data-more-remaining": 2,
    } as unknown as ConversationItemType;
    const expanded = vm.renderConvLabel(moreItem);
    expect(expanded.props.class).toBe("xc-conv-more-label");
    expect(expanded.children).toHaveLength(1);
    expect(expanded.children[0].type).toBe("span");
    expect(expanded.children[0].children).toBe("展开全部 (还有 2 条)");

    const collapseItem = { ...moreItem, "data-more-expanded": true } as unknown as ConversationItemType;
    const collapsed = vm.renderConvLabel(collapseItem);
    expect(collapsed.props.class).toBe("xc-conv-more-label");
    expect(collapsed.children).toHaveLength(1);
    expect(collapsed.children[0].type).toBe("span");
    expect(collapsed.children[0].children).toBe("收起");
  });

  it("uses the same folder icon for unlinked directory and project directory groups", () => {
    const vm = mountSidebar();
    const noProj = vm.renderProjectGroupLabel("__no_project__", { groupInfo: { data: [] } });
    const proj = vm.renderProjectGroupLabel("/project", { groupInfo: { data: [] } });
    expect(noProj.children[0].props.icon).toBe("lucide:folder");
    expect(proj.children[0].props.icon).toBe("lucide:folder");
  });

  it("assigns distinct keys to status badge variants so Vue unmounts pills on transition", () => {
    const vm = mountSidebar();
    const statusOf = (m: Meta) => {
      const vnode = vm.renderConvLabel({ key: m.id, label: m.title, "data-meta": m } as unknown as ConversationItemType);
      const row = vnode.children.find((c: any) => c?.props?.class === "conv-row");
      return row.children[2];
    };

    const m = meta("s1", { title: "Chat", preview: "Reply" });
    store.metas[m.id] = m;

    const need = statusOf({ ...m, pending: 1 });
    store.lives[m.id] = { status: "running" } as any;
    const run = statusOf(m);
    store.lives[m.id] = { status: "error" } as any;
    const err = statusOf(m);
    store.lives[m.id] = { status: "ready" } as any;
    store.turnOutcome[m.id] = "unseen";
    const unseen = statusOf(m);
    store.turnOutcome[m.id] = "done";
    const done = statusOf(m);

    const keys = [need, run, err, unseen, done].map((n) => n?.key);
    expect(keys).toEqual(["need", "run", "err", "unseen", "done"]);
    expect(new Set(keys).size).toBe(5);
  });
});

describe.each<Panel>(["project", "bot"])("%s preview visibility", (panel) => {
  it.each([7, 8])("keeps a selected search result at rank %i visible after clearing search", async (rank) => {
    const list = seed(panel);
    store.activeId = list[0].id;
    const vm = mountSidebar();
    expect(vm.visibleMetas).toHaveLength(6);
    search(vm, panel, `Chat ${rank}`);
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual([list[rank - 1].id]);
    if (panel === "project") vm.onConvActiveChange(list[rank - 1].id);
    else await select(list[rank - 1].id);
    await nextTick();
    search(vm, panel, "");
    await nextTick();
    expect(showingAll(vm, panel)).toBe(true);
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
  });

  it("reveals a current id restored before mount, including a closed group", () => {
    const list = seed(panel);
    storage.set("x-chat.collapsedProjects", JSON.stringify(["/project"]));
    store.settings!.bots = [bot("first"), bot("second"), bot("third"), bot()];
    store.activeId = list[6].id;
    const vm = mountSidebar();
    expect(showingAll(vm, panel)).toBe(true);
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
    if (panel === "project") expect(vm.expandedProjectKeys).toContain("/project");
    else expect(vm.isBotExpanded("bot")).toBe(true);
  });

  it("reveals the current id when its metadata arrives after mount", async () => {
    const list = seed(panel);
    delete store.metas[list[6].id];
    store.activeId = list[6].id;
    const vm = mountSidebar();
    expect(showingAll(vm, panel)).toBe(false);
    store.metas[list[6].id] = list[6];
    await nextTick();
    expect(showingAll(vm, panel)).toBe(true);
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
  });

  it("waits for content eligibility and then reveals the current id", async () => {
    const list = seed(panel);
    store.metas[list[6].id].title = "新对话";
    store.activeId = list[6].id;
    const vm = mountSidebar();
    expect(showingAll(vm, panel)).toBe(false);
    store.metas[list[6].id].preview = "Ready";
    await nextTick();
    expect(showingAll(vm, panel)).toBe(true);
    expect(ids(vm.visibleMetas)).toContain(list[6].id);
  });

  it("uses the completed list when initial data becomes ready", async () => {
    const list = seed(panel);
    store.ready = false;
    store.activeId = list[6].id;
    store.metas = { [list[6].id]: list[6] };
    const vm = mountSidebar();
    store.metas = Object.fromEntries(list.map((m) => [m.id, m]));
    await nextTick();
    expect(showingAll(vm, panel)).toBe(false);
    store.ready = true;
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
  });

  it("reveals an existing selection on entry to the relevant navigation mode", async () => {
    const list = seed(panel);
    store.activeId = list[6].id;
    store.navMode = "space";
    const vm = mountSidebar();
    expect(showingAll(vm, panel)).toBe(false);
    store.navMode = panel === "project" ? "chat" : "bot";
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
    toggleShowAll(vm, panel);
    store.navMode = "space";
    await nextTick();
    store.navMode = panel === "project" ? "chat" : "bot";
    await nextTick();
    expect(showingAll(vm, panel)).toBe(true);
  });

  it("keeps six-item previews, unrestricted search, and repeated expand/collapse", async () => {
    const list = seed(panel);
    const vm = mountSidebar();
    for (let i = 0; i < 3; i++) {
      expect(ids(vm.visibleMetas)).toEqual(ids(list.slice(0, 6)));
      toggleShowAll(vm, panel);
      await nextTick();
      expect(ids(vm.visibleMetas)).toEqual(ids(list));
      toggleShowAll(vm, panel);
      await nextTick();
    }
    search(vm, panel, "Chat");
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
    if (panel === "project") expect(vm.items).toHaveLength(8);
    else expect(vm.botItemsOf("bot")).toHaveLength(8);
    search(vm, panel, "");
    await nextTick();
    expect(showingAll(vm, panel)).toBe(false);
    expect(vm.visibleMetas).toHaveLength(6);
  });

  it("preserves manual collapse across metadata/rank/search changes and same-id selection", async () => {
    const list = seed(panel);
    store.activeId = list[6].id;
    const vm = mountSidebar();
    toggleShowAll(vm, panel);
    await nextTick();
    store.metas[list[6].id] = { ...store.metas[list[6].id], title: "Renamed", preview: "Updated", updatedAt: 1 };
    store.metas.extra = meta("extra", { updatedAt: 200, ...(panel === "bot" ? { botId: "bot" } : {}) });
    store.settings!.bots = store.settings!.bots!.map((b) => ({ ...b, description: "Updated" }));
    await nextTick();
    expect(showingAll(vm, panel)).toBe(false);
    search(vm, panel, "Renamed");
    await select(list[6].id);
    await nextTick();
    search(vm, panel, "");
    await nextTick();
    expect(showingAll(vm, panel)).toBe(false);
    expect(vm.visibleMetas).toHaveLength(6);
    await select(list[0].id);
    await nextTick();
    await select(list[6].id);
    await nextTick();
    expect(showingAll(vm, panel)).toBe(true);
  });

  it("preserves a closed group on unrelated metadata updates and resets its preview", async () => {
    const list = seed(panel);
    store.activeId = list[6].id;
    const vm = mountSidebar();
    for (let i = 0; i < 2; i++) {
      collapseRow(vm, panel);
      store.metas[list[0].id] = { ...store.metas[list[0].id], preview: `Update ${i}` };
      await nextTick();
      expect(vm.visibleMetas).toHaveLength(0);
      expect(showingAll(vm, panel)).toBe(false);
      expandRow(vm, panel);
      await nextTick();
      expect(vm.visibleMetas).toHaveLength(6);
      toggleShowAll(vm, panel);
      await nextTick();
      expect(vm.visibleMetas).toHaveLength(8);
    }
  });

  it("limits bulk and range selection to visible items, including pinned items", async () => {
    const list = seed(panel);
    store.metas[list[7].id].pinned = true;
    const vm = mountSidebar();
    const previewIds = ids(vm.visibleMetas);
    expect(previewIds).toEqual([list[7].id, ...ids(list.slice(0, panel === "project" ? 6 : 5))]);
    vm.enterSelectMode();
    vm.toggleItemSelected(previewIds[0]);
    vm.toggleItemSelected(previewIds[previewIds.length - 1], true);
    expect(vm.visibleSelectedIds).toEqual(previewIds);
    toggleShowAll(vm, panel);
    vm.toggleSelectAll();
    expect(vm.selectedCount).toBe(8);
    toggleShowAll(vm, panel);
    await nextTick();
    expect(vm.visibleSelectedIds).toEqual(previewIds);
    vm.toggleSelectAll();
    expect(vm.selectedCount).toBe(0);
    expect(vm.selectedIds.size).toBe(8 - previewIds.length);
    toggleShowAll(vm, panel);
    vm.toggleSelectAll();
    toggleShowAll(vm, panel);
    await vm.confirmBatchDelete();
    expect(vi.mocked(remove).mock.calls.map(([id]) => id)).toEqual(previewIds);
  });
});

describe("group eligibility and mode transitions", () => {
  it("reveals an existing seventh selection when switching from time to project grouping", async () => {
    const list = seed("project");
    store.settings!.conversationGroupBy = "time";
    store.activeId = list[6].id;
    const vm = mountSidebar();
    expect(vm.expandedAllProjects.size).toBe(0);
    store.settings!.conversationGroupBy = "project";
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
    toggleShowAll(vm, "project");
    vm.showArchived = true;
    await nextTick();
    vm.showArchived = false;
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
  });

  it("reveals a Bot selection when its Bot definition arrives late", async () => {
    const list = seed("bot");
    store.settings!.bots = [];
    store.activeId = list[6].id;
    const vm = mountSidebar();
    expect(vm.expandedAllBotIds.size).toBe(0);
    store.settings!.bots = [bot()];
    await nextTick();
    expect(ids(vm.visibleMetas)).toEqual(ids(list));
  });

  it("excludes project pins, archived, empty, Bot, and other-project items from rank", async () => {
    const list = seed("project");
    for (const m of [
      meta("pinned", { pinned: true }), meta("archived", { archived: true }),
      meta("empty", { title: "新对话" }), meta("bot-chat", { botId: "bot" }),
      meta("other", { cwd: "/other" }),
    ]) store.metas[m.id] = m;
    store.activeId = list[5].id;
    const vm = mountSidebar();
    expect(vm.expandedAllProjects.size).toBe(0);
    expect(ids(vm.visibleMetas)).toEqual(["pinned", "other", ...ids(list.slice(0, 6))]);
    await select("pinned");
    await nextTick();
    expect(vm.expandedAllProjects.size).toBe(0);
    await select(list[6].id);
    await nextTick();
    expect(vm.expandedAllProjects.has("/project")).toBe(true);
  });

  it("counts Bot pins first but excludes archived, empty, and other-Bot items", async () => {
    const list = seed("bot", 6);
    store.metas.pinned = meta("pinned", { botId: "bot", pinned: true, updatedAt: 1 });
    store.metas.archived = meta("archived", { botId: "bot", archived: true });
    store.metas.empty = meta("empty", { botId: "bot", title: "新对话" });
    store.metas.other = meta("other", { botId: "other" });
    store.activeId = list[4].id;
    const vm = mountSidebar();
    expect(vm.expandedAllBotIds.size).toBe(0);
    expect(ids(vm.visibleMetas)).toEqual(["pinned", ...ids(list.slice(0, 5))]);
    await select(list[5].id);
    await nextTick();
    expect(vm.expandedAllBotIds.has("bot")).toBe(true);
    expect(ids(vm.visibleMetas)).toEqual(["pinned", ...ids(list)]);
  });

  it.each<Panel>(["project", "bot"])("does not reveal an archived active item in %s", (panel) => {
    const list = seed(panel);
    store.activeId = list[6].id;
    store.metas[list[6].id].archived = true;
    const vm = mountSidebar();
    expect(showingAll(vm, panel)).toBe(false);
    expect(ids(vm.visibleMetas)).not.toContain(list[6].id);
  });

  it("preserves Space session eligibility, newest-first order, and preview toggles", () => {
    const sessions = Array.from({ length: 8 }, (_, i) => ({ id: `session-${i}`, name: `Topic ${i}`, createdAt: 0, updatedAt: i }));
    const sp: Space = {
      id: "space", name: "Space", memberBotIds: [], createdAt: 0, updatedAt: 0, status: "idle",
      sessions: [...sessions, { id: "empty", name: "会话 9", createdAt: 0, updatedAt: 99 },
        { id: "archived", name: "Archived", archived: true, createdAt: 0, updatedAt: 100 }],
    };
    const vm = mountSidebar();
    const ordered = [...sessions].reverse();
    expect(vm.activeSpaceSessions(sp)).toEqual(ordered);
    for (let i = 0; i < 2; i++) {
      expect(vm.visibleActiveSpaceSessions(sp)).toEqual(ordered.slice(0, 6));
      vm.toggleSpaceShowAll(sp.id);
      expect(vm.visibleActiveSpaceSessions(sp)).toEqual(ordered);
      vm.toggleSpaceShowAll(sp.id);
    }
    vm.spaceSearch = "Topic";
    expect(vm.visibleActiveSpaceSessions(sp)).toEqual(ordered);
  });
});
