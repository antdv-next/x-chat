<script setup lang="ts">
import { Conversations } from "@antdv-next/x";
import type { ConversationItemType } from "@antdv-next/x";
import { CategorySearch, type CategorySearchOption, type CategorySearchRef, type CategorySearchValue } from "@antdv-next/pro";
import {
  ArrowLeftOutlined,
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  InboxOutlined,
  PushpinFilled,
  PushpinOutlined,
  SettingOutlined,
} from "@antdv-next/icons";
import { Button, Checkbox, Dropdown, Empty, Input, Modal, Popover, Tooltip, message } from "antdv-next";
import { Icon, addCollection, type IconifyJSON } from "@iconify/vue";
import rawLucide from "virtual:iconify-lucide";
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { inApp } from "../api";
import { activeRemoteHost, remoteState } from "../remote/hosts";
import {
  archiveSpace,
  archiveSpaceSession,
  botById,
  deleteSpace,
  deleteSpaceSession,
  hasTrafficLights,
  isArchived,
  isDark,
  isMac,
  newConversation,
  newConversationInDir,
  newSpaceSession,
  openBotChat,
  openBots,
  openSpaceDialog,
  pin,
  pinSpace,
  remove,
  removeWorktree,
  rename,
  saveSettings,
  select,
  selectSpace,
  selectSpaceSession,
  setArchived,
  setNavMode,
  sortedMetas,
  sortedSpaces,
  spaceOutcomeOf,
  store,
  switchToRemoteHost,
  type NavMode,
} from "../store";
import { stateForLiveStatus } from "../botAvatar";
import type { Meta, Space, SpaceSession } from "../types";
import BotAvatar from "./BotAvatar.vue";
import FolderPicker from "./FolderPicker.vue";
import ProviderIcon from "./ProviderIcon.vue";
import RemoteHostSwitcher from "./RemoteHostSwitcher.vue";
import SpaceAvatarStack, { type SpaceStackAvatar } from "./SpaceAvatarStack.vue";

addCollection(rawLucide as unknown as IconifyJSON);

const lucideIcon = (icon: `lucide:${string}`, size = 14, className?: string) =>
  h(Icon, { icon, width: size, height: size, class: className });

const activeRemote = computed(() => activeRemoteHost());
const canReturnLocal = computed(() => inApp || remoteState.hasLocalHost);
const remoteBannerState = computed(() => {
  switch (remoteState.connStatus) {
    case "connected":
      return { dot: "bg-ok", box: "bg-ok-soft border-[color-mix(in_srgb,var(--ok)_24%,transparent)]", label: remoteState.connRoute || "E2EE 已加密" };
    case "error":
      return { dot: "bg-err", box: "bg-err-soft border-[color-mix(in_srgb,var(--err)_28%,transparent)]", label: "连接断开" };
    default:
      return { dot: "bg-warn animate-pulse", box: "bg-warn-soft border-[color-mix(in_srgb,var(--warn)_28%,transparent)]", label: "重连中…" };
  }
});

async function reconnectCurrentRemote() {
  if (!activeRemote.value) return;
  try {
    await switchToRemoteHost(activeRemote.value.deviceId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function returnToLocalHost() {
  try {
    await switchToRemoteHost(null);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

const renaming = ref<Meta | null>(null);
const newTitle = ref("");
const renameInput = ref<{ focus: () => void } | null>(null);
const toDelete = ref<Meta | null>(null);
const deleteWithWorktree = ref(true);
const deleteWithBranch = ref(false);
const deleteBusy = ref(false);
const showArchived = ref(false);

// Chat toolbar: search row toggle, notification popover, section collapse
const convSearchOpen = ref(false);
const convSearchInput = ref<CategorySearchRef | null>(null);
const convSearchPopupOpen = ref(false);
const convTags = ref<CategorySearchValue>([]);
const bellOpen = ref(false);
const collapsedSections = ref<Set<string>>(new Set());
const projectPickerOpen = ref(false);

function onPickProjectDir(path: string) {
  projectPickerOpen.value = false;
  newConversationInDir(path);
}

// Multi-select state for batch archive / delete
const selecting = ref(false);
const selectedIds = ref<Set<string>>(new Set());
const lastSelectedId = ref<string | null>(null);
const batchArchiveOpen = ref(false);
const batchDeleteOpen = ref(false);
const batchDeleteWithWorktree = ref(true);
const batchDeleteWithBranch = ref(false);
const batchBusy = ref(false);

const convCtx = ref<{ open: boolean; x: number; y: number; meta: Meta | null }>({
  open: false,
  x: 0,
  y: 0,
  meta: null,
});

function closeConvCtx() {
  if (convCtx.value.open) convCtx.value.open = false;
}

function onListContextMenu(e: MouseEvent) {
  if (e.shiftKey) return;
  const target = e.target as HTMLElement | null;
  const itemEl = target?.closest(".antd-conversations-item");
  const id = itemEl?.querySelector<HTMLElement>("[data-conv-id]")?.dataset.convId;
  if (!id) return;
  const m = filtered.value.find((x) => x.id === id) ?? expandedBotMetas.value.find((x) => x.id === id);
  if (!m) return;
  e.preventDefault();
  e.stopPropagation();
  const menuW = 152;
  const menuH = isArchived(m.id) ? 128 : 160;
  convCtx.value = {
    open: true,
    x: Math.min(e.clientX, window.innerWidth - menuW - 8),
    y: Math.min(e.clientY, window.innerHeight - menuH - 8),
    meta: m,
  };
}

function enterSelectMode(initialId?: string) {
  selecting.value = true;
  if (initialId) {
    const next = new Set(selectedIds.value);
    next.add(initialId);
    selectedIds.value = next;
    lastSelectedId.value = initialId;
  }
}

function exitSelectMode() {
  selecting.value = false;
  selectedIds.value = new Set();
  lastSelectedId.value = null;
  batchArchiveOpen.value = false;
  batchDeleteOpen.value = false;
}

function toggleItemSelected(id: string, range = false) {
  const list = visibleMetas.value;
  const next = new Set(selectedIds.value);
  if (range && lastSelectedId.value) {
    const a = list.findIndex((m) => m.id === lastSelectedId.value);
    const b = list.findIndex((m) => m.id === id);
    if (a !== -1 && b !== -1) {
      const [start, end] = a < b ? [a, b] : [b, a];
      for (let i = start; i <= end; i++) next.add(list[i].id);
      selectedIds.value = next;
      lastSelectedId.value = id;
      return;
    }
  }
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedIds.value = next;
  lastSelectedId.value = id;
}

function onListClickCapture(e: MouseEvent) {
  if (e.button !== 0) return;
  const target = e.target as HTMLElement | null;
  if (!selecting.value && target?.closest(".antd-conversations-menu-icon")) return;
  const itemEl = target?.closest(".antd-conversations-item");
  const id = itemEl?.querySelector<HTMLElement>("[data-conv-id]")?.dataset.convId;
  if (!id) return;
  const modKey = isMac.value ? e.metaKey : e.ctrlKey;
  if (selecting.value) {
    e.preventDefault();
    e.stopPropagation();
    toggleItemSelected(id, e.shiftKey);
    return;
  }
  if (modKey || e.shiftKey) {
    e.preventDefault();
    e.stopPropagation();
    selecting.value = true;
    if (e.shiftKey && store.activeId && visibleMetas.value.some((m) => m.id === store.activeId)) {
      lastSelectedId.value = store.activeId;
      toggleItemSelected(id, true);
    } else {
      toggleItemSelected(id, false);
    }
  }
}

function onConvCtxAction(action: "pin" | "rename" | "archive" | "delete" | "select") {
  const m = convCtx.value.meta;
  closeConvCtx();
  if (!m) return;
  if (action === "select") {
    enterSelectMode(m.id);
    return;
  }
  if (action === "pin") void pin(m.id, !m.pinned);
  if (action === "rename") void startRename(m);
  if (action === "archive") void toggleArchive(m);
  if (action === "delete") toDelete.value = m;
}

function onCtxKeydown(e: KeyboardEvent) {
  if (e.key === "Escape") {
    if (convCtx.value.open) {
      closeConvCtx();
    } else if (convSearchPopupOpen.value) {
      convSearchPopupOpen.value = false;
    } else if (
      convSearchOpen.value &&
      !renaming.value &&
      !toDelete.value &&
      !batchArchiveOpen.value &&
      !batchDeleteOpen.value
    ) {
      closeConvSearch();
    } else if (selecting.value && !renaming.value && !toDelete.value && !batchArchiveOpen.value && !batchDeleteOpen.value) {
      exitSelectMode();
    }
    return;
  }
  if (selecting.value && (isMac.value ? e.metaKey : e.ctrlKey) && e.key.toLowerCase() === "a") {
    const tag = (document.activeElement as HTMLElement | null)?.tagName;
    if (tag !== "INPUT" && tag !== "TEXTAREA" && !(document.activeElement as HTMLElement | null)?.isContentEditable) {
      e.preventDefault();
      toggleSelectAll();
    }
  }
}

onMounted(() => {
  window.addEventListener("pointerdown", closeConvCtx);
  window.addEventListener("blur", closeConvCtx);
  window.addEventListener("keydown", onCtxKeydown);
});
onBeforeUnmount(() => {
  window.removeEventListener("pointerdown", closeConvCtx);
  window.removeEventListener("blur", closeConvCtx);
  window.removeEventListener("keydown", onCtxKeydown);
});

const NO_PROJECT_KEY = "__no_project__";
const BOT_GROUP_PREFIX = "__bot__:";
const PROJECT_MORE_PREFIX = "__proj_more__:";
const GROUP_PREVIEW_LIMIT = 6;
const COLLAPSED_PROJECTS_KEY = "x-chat.collapsedProjects";

const expandedAllProjects = ref<Set<string>>(new Set());

function isProjectShowAll(groupKey: string): boolean {
  if (convFiltering.value) return true;
  return expandedAllProjects.value.has(groupKey);
}

function toggleProjectShowAll(groupKey: string) {
  const next = new Set(expandedAllProjects.value);
  if (next.has(groupKey)) next.delete(groupKey);
  else next.add(groupKey);
  expandedAllProjects.value = next;
}

function isSectionCollapsed(key: string) {
  return !convFiltering.value && collapsedSections.value.has(key);
}

function toggleSection(key: string) {
  const next = new Set(collapsedSections.value);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  collapsedSections.value = next;
}

function collapseAllProjects() {
  const next = new Set(collapsedProjects.value);
  for (const k of projectGroupKeys.value) next.add(k);
  persistCollapsedProjects(next);
}

function toggleConvSearch() {
  if (convSearchOpen.value) {
    closeConvSearch();
    return;
  }
  convSearchOpen.value = true;
  void nextTick(() => convSearchInput.value?.focus());
}

function closeConvSearch() {
  store.search = "";
  convTags.value = [];
  convSearchPopupOpen.value = false;
  convSearchOpen.value = false;
}

function clearConvFilters() {
  store.search = "";
  convTags.value = [];
}

interface ConvNotif {
  id: string;
  kind: "need" | "err" | "ok";
  icon: string;
  title: string;
  sub: string;
}

const convNotifs = computed<ConvNotif[]>(() => {
  const out: ConvNotif[] = [];
  for (const m of sortedMetas.value) {
    if (m.botId || isArchived(m.id) || !hasConversationContent(m)) continue;
    const status = store.lives[m.id]?.status ?? m.status;
    const outcome = store.turnOutcome[m.id];
    let kind: ConvNotif["kind"] | null = null;
    if ((m.pending ?? 0) > 0) kind = "need";
    else if (status === "error" || outcome === "error") kind = "err";
    else if (outcome === "unseen") kind = "ok";
    if (!kind) continue;
    out.push({
      id: m.id,
      kind,
      icon: kind === "need" ? "lucide:circle-alert" : kind === "err" ? "lucide:x" : "lucide:check",
      title: `${kind === "need" ? "等待确认" : kind === "err" ? "失败" : "已完成"}：${m.title || "新对话"}`,
      sub: `${shortDir(m.cwd) || "未关联目录"} · ${ago(m.updatedAt)}`,
    });
    if (out.length >= 12) break;
  }
  return out;
});

function openConvNotif(id: string) {
  bellOpen.value = false;
  void select(id);
}

function markAllConvNotifsRead() {
  for (const [id, outcome] of Object.entries(store.turnOutcome)) {
    if (outcome === "unseen") store.turnOutcome[id] = "done";
  }
  bellOpen.value = false;
}

const groupMode = computed<"time" | "project">(() =>
  store.settings?.conversationGroupBy === "project" ? "project" : "time",
);
const isProjectMode = computed(() => !showArchived.value && groupMode.value === "project");

const collapsedProjects = ref<Set<string>>((() => {
  try {
    const raw = JSON.parse(localStorage.getItem(COLLAPSED_PROJECTS_KEY) || "[]") as unknown;
    return new Set(Array.isArray(raw) ? raw.filter((x): x is string => typeof x === "string") : []);
  } catch {
    return new Set<string>();
  }
})());

function persistCollapsedProjects(next: Set<string>) {
  collapsedProjects.value = next;
  try {
    localStorage.setItem(COLLAPSED_PROJECTS_KEY, JSON.stringify([...next]));
  } catch {
    /* ignore storage errors */
  }
}

function normalizeProjectPath(p: string): string {
  const trimmed = p.trim().replace(/\\/g, "/");
  if (!trimmed) return "";
  if (trimmed === "/" || /^[a-zA-Z]:\/?$/.test(trimmed)) {
    return trimmed.replace(/\/?$/, "/");
  }
  return trimmed.replace(/\/+$/, "");
}

function projectPathOf(m: Meta): string {
  return normalizeProjectPath(m.worktreeRepo || m.cwd || "");
}

function projectKeyOf(m: Meta): string {
  if (m.botId) return `${BOT_GROUP_PREFIX}${m.botId}`;
  return projectPathOf(m) || NO_PROJECT_KEY;
}

function formatDisplayPath(p: string): string {
  const norm = normalizeProjectPath(p);
  const home = normalizeProjectPath(store.boot?.home ?? "");
  if (home && norm === home) return "~";
  if (home && norm.startsWith(`${home}/`)) return `~${norm.slice(home.length)}`;
  return norm;
}

const groupRank = (m: Meta) => {
  if (m.pinned) return 0;
  const d = new Date(m.updatedAt);
  const today = new Date();
  const day = 86_400_000;
  const startOfToday = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
  if (d.getTime() >= startOfToday) return 1;
  if (d.getTime() >= startOfToday - day) return 2;
  if (d.getTime() >= startOfToday - 7 * day) return 3;
  return 4;
};
const groupName = (m: Meta) => ["置顶", "今天", "昨天", "近 7 天", "更早"][groupRank(m)];

const archivedCount = computed(() => sortedMetas.value.filter((m) => !m.botId && isArchived(m.id)).length);

function hasConversationContent(m: Meta): boolean {
  if (m.preview) return true;
  const status = store.lives[m.id]?.status ?? m.status;
  if (status === "running") return true;
  if ((store.transcripts[m.id]?.turns.length ?? 0) > 0) return true;
  if (m.title && m.title !== "新对话") return true;
  return false;
}

type ConvStatusKind = "need" | "run" | "err" | "unseen" | "done";

function convStatusKind(m: Meta): ConvStatusKind {
  const status = store.lives[m.id]?.status ?? m.status;
  if ((m.pending ?? 0) > 0) return "need";
  if (status === "running" || status === "connecting") return "run";
  if (status === "error" || store.turnOutcome[m.id] === "error") return "err";
  if (store.turnOutcome[m.id] === "unseen") return "unseen";
  return "done";
}

const STATUS_FILTER_OPTIONS = [
  { value: "need", label: "待确认" },
  { value: "run", label: "运行中" },
  { value: "err", label: "失败" },
  { value: "unseen", label: "已完成未读" },
];

const convDimOptions = computed<CategorySearchOption[]>(() => {
  const projects = new Map<string, string>();
  const agents = new Set<string>();
  for (const m of sortedMetas.value) {
    if (m.botId) continue;
    const key = projectKeyOf(m);
    if (key !== NO_PROJECT_KEY && !projects.has(key)) projects.set(key, shortDir(m.worktreeRepo || m.cwd));
    agents.add(m.agentName);
  }
  return [
    {
      label: "项目",
      value: "project",
      multiple: true,
      children: [...projects].map(([value, label]) => ({ value, label })),
    },
    {
      label: "Agent",
      value: "agent",
      multiple: true,
      children: [...agents].map((value) => ({ value, label: value })),
    },
    { label: "状态", value: "status", multiple: true, children: STATUS_FILTER_OPTIONS },
  ];
});

function matchesConvTags(m: Meta): boolean {
  for (const tag of convTags.value) {
    const values = (Array.isArray(tag.value) ? tag.value : [tag.value]).map(String).filter(Boolean);
    if (!values.length) continue;
    if (tag.key === "project") {
      if (!values.includes(projectKeyOf(m))) return false;
    } else if (tag.key === "agent") {
      if (!values.includes(m.agentName)) return false;
    } else if (tag.key === "status") {
      if (!values.includes(convStatusKind(m))) return false;
    }
  }
  return true;
}

const convFiltering = computed(() => Boolean(store.search.trim() || convTags.value.length));

const filtered = computed(() => {
  const q = store.search.trim().toLowerCase();
  const list = sortedMetas.value
    .filter((m) => !m.botId)
    .filter((m) => (showArchived.value ? isArchived(m.id) : !isArchived(m.id) && hasConversationContent(m)))
    .filter((m) => matchesConvTags(m))
    .filter(
      (m) =>
        !q ||
        m.title.toLowerCase().includes(q) ||
        m.cwd.toLowerCase().includes(q) ||
        (m.worktreeRepo ?? "").toLowerCase().includes(q) ||
        m.agentName.toLowerCase().includes(q),
    );

  if (showArchived.value || groupMode.value === "project") {
    return list.sort((a, b) => b.updatedAt - a.updatedAt);
  }

  return list.sort((a, b) => groupRank(a) - groupRank(b) || b.updatedAt - a.updatedAt);
});

const projectMetaInfo = computed(() => {
  const rawPathByKey = new Map<string, string>();
  for (const m of filtered.value) {
    if (m.botId) continue;
    const raw = (m.worktreeRepo || m.cwd || "").trim();
    const key = normalizeProjectPath(raw);
    if (key && !rawPathByKey.has(key)) {
      rawPathByKey.set(key, raw);
    }
  }
  const keys = [...rawPathByKey.keys()];
  const baseCount = new Map<string, number>();
  for (const k of keys) {
    const base = shortDir(k);
    baseCount.set(base, (baseCount.get(base) ?? 0) + 1);
  }
  const labelByKey = new Map<string, string>();
  const twoSegCount = new Map<string, number>();
  for (const k of keys) {
    const base = shortDir(k);
    if ((baseCount.get(base) ?? 0) <= 1) {
      labelByKey.set(k, base);
    } else {
      const segs = formatDisplayPath(k).split("/").filter(Boolean);
      const two = segs.length >= 2 ? `${segs[segs.length - 2]}/${segs[segs.length - 1]}` : formatDisplayPath(k);
      twoSegCount.set(two, (twoSegCount.get(two) ?? 0) + 1);
      labelByKey.set(k, two);
    }
  }
  for (const k of keys) {
    const lbl = labelByKey.get(k);
    if (lbl && (twoSegCount.get(lbl) ?? 0) > 1) {
      labelByKey.set(k, formatDisplayPath(k));
    }
  }
  return { rawPathByKey, labelByKey };
});

// Project folders: pinned chats stay inside their folder and sort first, like the playground.
const projectBuckets = computed(() => {
  const buckets = new Map<string, Meta[]>();
  if (!isProjectMode.value) return buckets;
  for (const m of filtered.value) {
    const key = projectKeyOf(m);
    let bucket = buckets.get(key);
    if (!bucket) {
      bucket = [];
      buckets.set(key, bucket);
    }
    bucket.push(m);
  }
  for (const bucket of buckets.values()) {
    bucket.sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt);
  }
  return buckets;
});

const projectGroupKeys = computed(() => {
  if (!isProjectMode.value) return [];
  const latest = (list: Meta[]) => list.reduce((n, m) => Math.max(n, m.updatedAt), -1);
  return [...projectBuckets.value.entries()]
    .filter(([key]) => key !== NO_PROJECT_KEY)
    .sort((a, b) => latest(b[1]) - latest(a[1]) || a[0].localeCompare(b[0]))
    .map(([key]) => key);
});

const expandedProjectKeys = computed(() => {
  if (!isProjectMode.value) return [];
  if (convFiltering.value) return projectGroupKeys.value;
  return projectGroupKeys.value.filter((k) => !collapsedProjects.value.has(k));
});

function onProjectExpand(nextExpandedKeys: string[]) {
  if (convFiltering.value) return;
  const expandedSet = new Set(nextExpandedKeys);
  const next = new Set(collapsedProjects.value);
  let showAllChanged = false;
  const nextShowAll = new Set(expandedAllProjects.value);
  for (const k of projectGroupKeys.value) {
    if (expandedSet.has(k)) {
      next.delete(k);
    } else {
      next.add(k);
      if (nextShowAll.delete(k)) showAllChanged = true;
    }
  }
  persistCollapsedProjects(next);
  if (showAllChanged) expandedAllProjects.value = nextShowAll;
}

function startNewInProject(groupKey: string) {
  if (collapsedProjects.value.has(groupKey)) {
    const next = new Set(collapsedProjects.value);
    next.delete(groupKey);
    persistCollapsedProjects(next);
  }
  const dir = projectMetaInfo.value.rawPathByKey.get(groupKey) ?? groupKey;
  newConversationInDir(dir);
}

function renderProjectGroupLabel(group: string) {
  const open = convFiltering.value || !collapsedProjects.value.has(group);
  const displayName = projectMetaInfo.value.labelByKey.get(group) ?? shortDir(group);
  const canAdd = !selecting.value;

  return h("div", { class: ["xc-folder-head", { "is-open": open }], title: formatDisplayPath(group) }, [
    lucideIcon(open ? "lucide:folder-open" : "lucide:folder", 14, "xc-folder-ic"),
    h("span", { class: "xc-folder-name" }, displayName),
    canAdd
      ? h("span", { class: "xc-folder-acts" }, [
          h(
            Tooltip,
            { title: `在 ${displayName} 中新建对话`, mouseEnterDelay: 0.35 },
            {
              default: () =>
                h(
                  "button",
                  {
                    type: "button",
                    class: "xc-conv-mini-btn",
                    "aria-label": `在 ${displayName} 中新建对话`,
                    onClick: (e: MouseEvent) => {
                      e.stopPropagation();
                      e.preventDefault();
                      startNewInProject(group);
                    },
                  },
                  [lucideIcon("lucide:plus", 12.5)],
                ),
            },
          ),
        ])
      : null,
  ]);
}

function renderTimeGroupLabel(group: string) {
  return h("div", { class: "xc-sec-head is-static" }, [
    h("span", { class: "xc-sec-spacer" }),
    h("span", { class: "xc-sec-title" }, group),
  ]);
}

const groupableConfig = computed(() => {
  if (!isProjectMode.value) {
    return {
      label: renderTimeGroupLabel,
      collapsible: false as const,
    };
  }
  return {
    label: renderProjectGroupLabel,
    collapsible: true as const,
    expandedKeys: expandedProjectKeys.value,
    onExpand: onProjectExpand,
  };
});

const items = computed<ConversationItemType[]>(() => {
  if (!isProjectMode.value) {
    return filtered.value.map((m) => ({
      key: m.id,
      label: m.title,
      group: showArchived.value ? "已归档" : groupName(m),
      "data-meta": m,
    }));
  }
  const out: ConversationItemType[] = [];
  const filtering = convFiltering.value;
  for (const key of projectGroupKeys.value) {
    const list = projectBuckets.value.get(key) ?? [];
    const showAll = isProjectShowAll(key);
    const hasMore = list.length > GROUP_PREVIEW_LIMIT;
    const shown = hasMore && !showAll ? list.slice(0, GROUP_PREVIEW_LIMIT) : list;
    for (const m of shown) {
      out.push({
        key: m.id,
        label: m.title,
        group: key,
        "data-meta": m,
      });
    }
    if (hasMore && !filtering) {
      const remaining = list.length - GROUP_PREVIEW_LIMIT;
      out.push({
        key: `${PROJECT_MORE_PREFIX}${key}`,
        label: showAll ? "收起" : `展开全部 (还有 ${remaining} 条)`,
        group: key,
        class: "xc-conv-more-item",
        "data-more-group": key,
        "data-more-expanded": showAll,
        "data-more-remaining": remaining,
      } as ConversationItemType);
    }
  }
  for (const m of projectBuckets.value.get(NO_PROJECT_KEY) ?? []) {
    out.push({
      key: m.id,
      label: m.title,
      group: NO_PROJECT_KEY,
      "data-meta": m,
    });
  }
  return out;
});

function onConvActiveChange(key: string) {
  if (key.startsWith(PROJECT_MORE_PREFIX)) {
    toggleProjectShowAll(key.slice(PROJECT_MORE_PREFIX.length));
    return;
  }
  if (!selecting.value) void select(key);
}

const projectSectionItems = computed(() =>
  items.value.filter((it) => (it as unknown as { group?: string }).group !== NO_PROJECT_KEY),
);

const recentSectionItems = computed(() =>
  items.value
    .filter((it) => (it as unknown as { group?: string }).group === NO_PROJECT_KEY)
    .map((it) => ({ ...it, group: undefined }) as ConversationItemType),
);

const projectSectionCount = computed(() =>
  projectGroupKeys.value.reduce((n, key) => n + (projectBuckets.value.get(key)?.length ?? 0), 0),
);

const recentSectionCount = computed(() => projectBuckets.value.get(NO_PROJECT_KEY)?.length ?? 0);

const visibleMetas = computed(() => {
  if (store.navMode === "bot") {
    return expandedBotMetas.value;
  }
  if (!isProjectMode.value || convFiltering.value) {
    return filtered.value;
  }
  const out: Meta[] = [];
  if (!collapsedSections.value.has("projects")) {
    for (const key of projectGroupKeys.value) {
      if (collapsedProjects.value.has(key)) continue;
      const list = projectBuckets.value.get(key) ?? [];
      out.push(...(expandedAllProjects.value.has(key) ? list : list.slice(0, GROUP_PREVIEW_LIMIT)));
    }
  }
  if (!collapsedSections.value.has("recent")) {
    out.push(...(projectBuckets.value.get(NO_PROJECT_KEY) ?? []));
  }
  return out;
});

const visibleSelectedIds = computed(() =>
  visibleMetas.value.filter((m) => selectedIds.value.has(m.id)).map((m) => m.id),
);
const selectedCount = computed(() => visibleSelectedIds.value.length);
const allVisibleSelected = computed(
  () => visibleMetas.value.length > 0 && selectedCount.value === visibleMetas.value.length,
);
const someVisibleSelected = computed(
  () => selectedCount.value > 0 && selectedCount.value < visibleMetas.value.length,
);
const selectedMetasPreview = computed(() =>
  visibleMetas.value.filter((m) => selectedIds.value.has(m.id)).slice(0, 3),
);
const selectedWorktreeCount = computed(() =>
  visibleMetas.value.filter((m) => selectedIds.value.has(m.id) && m.worktree).length,
);

function toggleSelectAll() {
  if (allVisibleSelected.value) {
    const next = new Set(selectedIds.value);
    for (const m of visibleMetas.value) next.delete(m.id);
    selectedIds.value = next;
  } else {
    const next = new Set(selectedIds.value);
    for (const m of visibleMetas.value) next.add(m.id);
    selectedIds.value = next;
  }
}

watch(showArchived, () => {
  if (selecting.value) exitSelectMode();
});

const activeEligibleMeta = computed(() => {
  const m = store.activeId ? store.metas[store.activeId] : undefined;
  return m && !isArchived(m.id) && hasConversationContent(m) ? m : null;
});

// Rank inside the folder as rendered without filters, so a selection made while
// searching still reveals its row once the filters are cleared.
function rankInProject(key: string, id: string): number {
  const list = sortedMetas.value
    .filter((m) => !m.botId && !isArchived(m.id) && hasConversationContent(m) && projectKeyOf(m) === key)
    .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt);
  return list.findIndex((m) => m.id === id);
}

// Watch group eligibility, not list/rank changes, so manual collapse survives metadata updates.
watch(
  [
    () => store.activeId,
    () => {
      const m = activeEligibleMeta.value;
      return m && !m.botId ? projectKeyOf(m) : null;
    },
    () => store.ready && store.navMode === "chat" && isProjectMode.value,
  ],
  ([id, key, visible]) => {
    if (!id || !key || !visible || key === NO_PROJECT_KEY) return;
    if (collapsedProjects.value.has(key)) {
      const next = new Set(collapsedProjects.value);
      next.delete(key);
      persistCollapsedProjects(next);
    }
    if (rankInProject(key, id) >= GROUP_PREVIEW_LIMIT && !expandedAllProjects.value.has(key)) {
      const next = new Set(expandedAllProjects.value);
      next.add(key);
      expandedAllProjects.value = next;
    }
  },
  { immediate: true },
);

watch(
  () => filtered.value.length,
  (len) => {
    if (len === 0 && selecting.value) exitSelectMode();
  },
);

function ago(t: number) {
  const s = Math.max(1, Math.round((Date.now() - t) / 1000));
  if (s < 60) return "刚刚";
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  if (s < 86400 * 30) return `${Math.floor(s / 86400)}d`;
  return new Date(t).toLocaleDateString("zh-CN", { month: "numeric", day: "numeric" });
}

function shortDir(cwd: string) {
  const norm = normalizeProjectPath(cwd);
  const home = normalizeProjectPath(store.boot?.home ?? "");
  if (home && norm === home) return "~";
  return norm.split("/").filter(Boolean).pop() || norm;
}

async function copyPath(path: string) {
  if (!path) return;
  try {
    await navigator.clipboard.writeText(path);
    message.success("已复制目录路径");
  } catch {
    message.error("复制失败");
  }
}

function statusNodeFor(m: Meta, chat = false) {
  const status = store.lives[m.id]?.status ?? m.status;
  const outcome = store.turnOutcome[m.id];
  const dot = () => h("i", { class: "st-dot" });
  const check = () =>
    h("svg", { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": "2.4", "stroke-linecap": "round", "stroke-linejoin": "round", class: "st-check" }, [
      h("polyline", { points: "20 6 9 17 4 12" }),
    ]);

  // Key each status variant so Vue unmounts the old pill rather than patching
  // the same <span> in place across .st-pill -> .st-done-ic transitions, which
  // leaves stale pill background pixels in WKWebView when shrinking.
  // 1. Need you: waiting for user confirmation (highest priority)
  if ((m.pending ?? 0) > 0) {
    return h("span", { key: "need", class: "st-pill need", title: "需要你的确认" }, [dot(), "待确认"]);
  }
  // 2. Running / connecting
  if (status === "running" || status === "connecting") {
    const label = status === "connecting" ? "连接中" : "运行中";
    return h("span", { key: "run", class: "st-pill run", title: label }, [
      chat ? dot() : h("i", { class: "st-spin" }),
      label,
    ]);
  }
  // 3. Error
  if (status === "error" || outcome === "error") {
    return h("span", { key: "err", class: "st-pill err", title: "执行出错" }, chat ? [dot(), "失败"] : ["失败"]);
  }
  // 4. Newly completed in background (unseen success)
  if (outcome === "unseen") {
    return h("span", { key: "unseen", class: "st-pill ok", title: "任务已完成" }, [chat ? dot() : check(), "已完成"]);
  }
  // 5. Completed / ready conversation with replies (subtle quiet check)
  if (!chat && (outcome === "done" || Boolean(m.preview))) {
    return h("span", { key: "done", class: "st-done-ic", title: "已完成" }, [check()]);
  }
  return null;
}

function renderConvLabel(item: ConversationItemType, inBotGroup = false) {
  const moreInfo = item as unknown as {
    "data-more-group"?: string;
    "data-more-expanded"?: boolean;
    "data-more-remaining"?: number;
  };
  if (moreInfo["data-more-group"]) {
    const expanded = Boolean(moreInfo["data-more-expanded"]);
    const remaining = moreInfo["data-more-remaining"] ?? 0;
    // Wrap text in a child element so antdv-next Typography.Text's getTextByNode does not unwrap the wrapper span.
    return h("div", { class: "xc-conv-more-label" }, [
      h("span", expanded ? "收起" : `展开全部 (还有 ${remaining} 条)`),
    ]);
  }
  const m = (item as unknown as { "data-meta": Meta })["data-meta"];
  const checked = selecting.value && selectedIds.value.has(m.id);
  const bot = !inBotGroup && m.botId ? botById(m.botId) : undefined;
  const leading = selecting.value
    ? h(
        "span",
        {
          class: ["conv-check", { "is-checked": checked }],
          role: "checkbox",
          "aria-checked": checked,
        },
        checked ? [lucideIcon("lucide:check", 11, "conv-check-ic")] : [],
      )
    : !inBotGroup && m.botId
      ? h(BotAvatar, {
          avatar: bot?.avatar,
          name: bot?.name || m.botName || "Bot",
          size: 16,
          state: stateForLiveStatus(store.lives[m.id]?.status ?? m.status),
          class: "rounded-full conv-logo",
        })
      : h(ProviderIcon, { id: m.agentId, name: m.agentName, size: 13, class: "conv-logo" });

  const showDirTag = !m.botId && Boolean(m.cwd) && (!isProjectMode.value || Boolean(m.pinned) || Boolean(m.worktree));

  return h("div", { class: "conv", "data-conv-id": m.id, "data-selected": checked ? "true" : void 0 }, [
    h("div", { class: "conv-row" }, [
      leading,
      h("span", { class: "conv-title" }, [
        // The stored title stays untouched so it can still be renamed; the
        // "Fork ·" marker is purely a display-layer prefix.
        m.forkedFrom ? h("span", { class: "conv-fork-mark" }, "分叉 · ") : null,
        m.title || "新对话",
      ]),
      statusNodeFor(m),
    ]),
    h("div", { class: "conv-meta" }, [
      h("span", { class: "conv-sub" }, [
        !inBotGroup && m.botId
          ? h(
              "span",
              {
                class: "inline-flex items-center px-[4px] h-[14px] rounded-[4px] bg-active text-ink-2 text-[9.5px] fw-560 leading-none flex-none",
                title: `Bot：${m.botName || m.botId}`,
              },
              "BOT",
            )
          : null,
        inBotGroup && m.pinned ? h(PushpinFilled, { class: "text-[10px] text-ink-3 flex-none" }) : null,
        h("span", { class: "conv-agent" }, m.agentName),
        showDirTag ? h("span", { class: "conv-sep" }, "·") : null,
        showDirTag
          ? h(
              "span",
              { class: "conv-dir mono" },
              m.worktree ? `wt:${m.worktreeBranch || shortDir(m.cwd)}` : shortDir(m.cwd),
            )
          : null,
      ]),
      h("span", { class: "conv-time mono" }, ago(m.updatedAt)),
    ]),
  ]);
}

function botLabelRender(item: ConversationItemType) {
  return renderConvLabel(item, true);
}

// Chat rows are single-line: agent icon, title, pin, status pill, time column.
function chatLabelRender(item: ConversationItemType) {
  const moreInfo = item as unknown as {
    "data-more-group"?: string;
    "data-more-expanded"?: boolean;
    "data-more-remaining"?: number;
  };
  if (moreInfo["data-more-group"]) {
    return h("div", { class: "xc-conv-more-label" }, [
      h("span", moreInfo["data-more-expanded"] ? "收起" : `展开全部 (还有 ${moreInfo["data-more-remaining"] ?? 0} 条)`),
    ]);
  }
  const m = (item as unknown as { "data-meta": Meta })["data-meta"];
  const checked = selecting.value && selectedIds.value.has(m.id);
  const dir = m.worktree ? `wt:${m.worktreeBranch || shortDir(m.cwd)}` : shortDir(m.cwd);

  return h(
    "div",
    {
      class: ["conv", "conv-line", { "is-unread": store.turnOutcome[m.id] === "unseen" }],
      "data-conv-id": m.id,
      "data-selected": checked ? "true" : void 0,
      title: [m.agentName, dir, ago(m.updatedAt)].filter(Boolean).join(" · "),
    },
    [
      selecting.value
        ? h(
            "span",
            {
              class: ["conv-check", { "is-checked": checked }],
              role: "checkbox",
              "aria-checked": checked,
            },
            checked ? [lucideIcon("lucide:check", 11, "conv-check-ic")] : [],
          )
        : h(ProviderIcon, { id: m.agentId, name: m.agentName, size: 13, class: "conv-logo" }),
      h("span", { class: "conv-title" }, [
        m.forkedFrom ? h("span", { class: "conv-fork-mark" }, "分叉 · ") : null,
        m.title || "新对话",
      ]),
      m.pinned ? lucideIcon("lucide:pin", 10, "conv-pin") : null,
      statusNodeFor(m, true),
      h("span", { class: "conv-time mono" }, ago(m.updatedAt)),
    ],
  );
}

async function toggleArchive(m: Meta) {
  const next = !isArchived(m.id);
  try {
    await setArchived(m.id, next);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
    return;
  }
  if (next && store.activeId === m.id && !showArchived.value) {
    void select(null);
  }
  if (!next && showArchived.value && archivedCount.value === 0) {
    showArchived.value = false;
  }
  message.success(next ? "已归档" : "已恢复到对话列表");
}

const checkSquareIcon = () => lucideIcon("lucide:square-check", 13);

function menuFor(value: ConversationItemType) {
  const m = (value as unknown as { "data-meta"?: Meta })["data-meta"];
  if (!m) return undefined as never;
  const archived = isArchived(m.id);
  const item = (key: string, icon: () => unknown, label: string, danger = false) => ({
    key,
    danger,
    label: h("span", { class: "menu-item" }, [
      h("span" as never, { class: ["menu-icon", { "menu-icon-danger": danger }] }, [icon() as never]),
      label,
    ]),
  });
  return {
    items: [
      ...(archived ? [] : [item("pin", () => (m.pinned ? h(PushpinFilled) : h(PushpinOutlined)), m.pinned ? "取消置顶" : "置顶")]),
      item("rename", () => h(EditOutlined), "重命名"),
      item("archive", () => lucideIcon(archived ? "lucide:archive-arrow-up" : "lucide:archive-arrow-down", 13), archived ? "取消归档" : "归档"),
      item("select", checkSquareIcon, "多选"),
      { type: "divider" as const },
      item("delete", () => h(DeleteOutlined), "删除对话", true),
    ],
    onClick: ({ key }: { key: string }) => {
      if (key === "select") {
        enterSelectMode(m.id);
        return;
      }
      if (key === "pin") void pin(m.id, !m.pinned);
      if (key === "rename") void startRename(m);
      if (key === "archive") void toggleArchive(m);
      if (key === "delete") toDelete.value = m;
    },
  };
}

async function startRename(m: Meta) {
  renaming.value = m;
  newTitle.value = m.title;
  await nextTick();
  renameInput.value?.focus();
}

async function confirmRename() {
  const m = renaming.value;
  renaming.value = null;
  if (m && newTitle.value.trim() && newTitle.value.trim() !== m.title) {
    await rename(m.id, newTitle.value.trim());
  }
}

watch(toDelete, (m) => {
  if (m) {
    deleteWithWorktree.value = Boolean(m.worktree);
    deleteWithBranch.value = false;
  }
});

watch(batchDeleteOpen, (open) => {
  if (open) {
    batchDeleteWithWorktree.value = selectedWorktreeCount.value > 0;
    batchDeleteWithBranch.value = false;
  }
});

async function confirmDelete() {
  const m = toDelete.value;
  if (!m || deleteBusy.value) return;
  deleteBusy.value = true;
  try {
    if (m.worktree && deleteWithWorktree.value) {
      await removeWorktree(m.id, true, deleteWithBranch.value);
    }
    toDelete.value = null;
    await remove(m.id);
    message.success("已删除");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    deleteBusy.value = false;
  }
}

async function confirmBatchArchive() {
  const ids = [...visibleSelectedIds.value];
  batchArchiveOpen.value = false;
  if (!ids.length || batchBusy.value) return;
  const targetArchived = !showArchived.value;
  batchBusy.value = true;
  try {
    const results = await Promise.allSettled(ids.map((id) => setArchived(id, targetArchived)));
    const okCount = results.filter((r) => r.status === "fulfilled").length;
    const failCount = results.length - okCount;
    if (targetArchived && store.activeId && ids.includes(store.activeId)) {
      void select(null);
    }
    exitSelectMode();
    if (!targetArchived && showArchived.value && archivedCount.value === 0) {
      showArchived.value = false;
    }
    if (failCount === 0) {
      message.success(targetArchived ? `已归档 ${okCount} 个对话` : `已恢复 ${okCount} 个对话`);
    } else {
      message.warning(`已完成 ${okCount} 个，${failCount} 个失败`);
    }
  } finally {
    batchBusy.value = false;
  }
}

async function confirmBatchDelete() {
  const ids = [...visibleSelectedIds.value];
  const removeWts = batchDeleteWithWorktree.value;
  const removeBranches = removeWts && batchDeleteWithBranch.value;
  batchDeleteOpen.value = false;
  if (!ids.length || batchBusy.value) return;
  batchBusy.value = true;
  try {
    const results = await Promise.allSettled(
      ids.map(async (id) => {
        if (removeWts && store.metas[id]?.worktree) {
          await removeWorktree(id, true, removeBranches);
        }
        await remove(id);
      }),
    );
    const okCount = results.filter((r) => r.status === "fulfilled").length;
    const failCount = results.length - okCount;
    exitSelectMode();
    if (showArchived.value && archivedCount.value === 0) {
      showArchived.value = false;
    }
    if (failCount === 0) {
      message.success(`已删除 ${okCount} 个对话`);
    } else {
      message.warning(`已删除 ${okCount} 个，${failCount} 个失败`);
    }
  } finally {
    batchBusy.value = false;
  }
}

function toggleTheme() {
  void saveSettings({ theme: isDark.value ? "light" : "dark" });
}

const needsNode = computed(() => Boolean(store.boot?.nodeError));
const bots = computed(() => store.settings?.bots ?? []);
const expandedBotIds = ref<Set<string>>(new Set());
const botSearch = ref("");
const spaceSearch = ref("");
const showArchivedSpaces = ref(false);
const spaceToDelete = ref<Space | null>(null);

const navTabs: { mode: NavMode; icon: string; label: string }[] = [
  { mode: "chat", icon: "lucide:messages-circle", label: "普通对话" },
  { mode: "bot", icon: "lucide:bot", label: "AI Bot" },
  { mode: "space", icon: "lucide:atom", label: "协作空间" },
];

// Aggregated cross-mode badges for top mode switcher icons
const anyBotsStatus = computed<"need" | "run" | null>(() => {
  let running = false;
  for (const b of bots.value) {
    const badge = botLiveBadge(b.id);
    if (badge === "need") return "need";
    if (badge === "run") running = true;
  }
  return running ? "run" : null;
});

const anySpacesStatus = computed<"need" | "run" | null>(() => {
  let running = false;
  for (const sp of sortedSpaces.value) {
    if (sp.archived) continue;
    if ((sp.pending ?? 0) > 0) return "need";
    if (sp.status === "running") running = true;
  }
  return running ? "run" : null;
});

function modeBadge(mode: NavMode): "need" | "run" | null {
  if (mode === "bot") return anyBotsStatus.value;
  if (mode === "space") return anySpacesStatus.value;
  return null;
}

function switchMode(mode: NavMode) {
  if (selecting.value) exitSelectMode();
  setNavMode(mode);
}

watch(
  () => store.navMode,
  () => {
    if (selecting.value) exitSelectMode();
  },
);

function botMetasOf(botId: string, search = botSearch.value): Meta[] {
  const q = search.trim().toLowerCase();
  return sortedMetas.value
    .filter((m) => !isArchived(m.id) && m.botId === botId && hasConversationContent(m))
    .filter((m) => !q || m.title.toLowerCase().includes(q) || (m.botName ?? "").toLowerCase().includes(q))
    .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt);
}

const filteredBots = computed(() => {
  const q = botSearch.value.trim().toLowerCase();
  if (!q) return bots.value;
  return bots.value.filter(
    (b) =>
      b.name.toLowerCase().includes(q) ||
      (b.description ?? "").toLowerCase().includes(q) ||
      botMetasOf(b.id).length > 0,
  );
});

const expandedAllBotIds = ref<Set<string>>(new Set());

function isBotShowAll(botId: string): boolean {
  if (botSearch.value.trim()) return true;
  return expandedAllBotIds.value.has(botId);
}

function toggleBotShowAll(botId: string) {
  const next = new Set(expandedAllBotIds.value);
  if (next.has(botId)) next.delete(botId);
  else next.add(botId);
  expandedAllBotIds.value = next;
}

function visibleBotMetasOf(botId: string): Meta[] {
  const all = botMetasOf(botId);
  if (all.length <= GROUP_PREVIEW_LIMIT || isBotShowAll(botId)) return all;
  return all.slice(0, GROUP_PREVIEW_LIMIT);
}

function botItemsOf(botId: string): ConversationItemType[] {
  return visibleBotMetasOf(botId).map((m) => ({
    key: m.id,
    label: m.title,
    "data-meta": m,
  }));
}

const expandedBotMetas = computed<Meta[]>(() => {
  const res: Meta[] = [];
  for (const b of filteredBots.value) {
    if (isBotExpanded(b.id)) {
      res.push(...visibleBotMetasOf(b.id));
    }
  }
  return res;
});

function botLiveBadge(botId: string): "need" | "run" | "unseen" | null {
  let hasRun = false;
  let hasUnseen = false;
  for (const m of sortedMetas.value) {
    if (isArchived(m.id) || m.botId !== botId) continue;
    if ((m.pending ?? 0) > 0) return "need";
    const st = store.lives[m.id]?.status ?? m.status;
    if (st === "running" || st === "connecting") hasRun = true;
    if (store.turnOutcome[m.id] === "unseen") hasUnseen = true;
  }
  if (hasRun) return "run";
  if (hasUnseen) return "unseen";
  return null;
}

function botAvatarState(botId: string) {
  const badge = botLiveBadge(botId);
  if (badge === "need") return "notifying";
  if (badge === "run") return "working";
  if (badge === "unseen") return "happy";
  return "idle";
}

function isBotExpanded(botId: string): boolean {
  if (botSearch.value.trim()) return true;
  return expandedBotIds.value.has(botId);
}

function toggleBotRow(botId: string) {
  const next = new Set(expandedBotIds.value);
  if (next.has(botId)) {
    next.delete(botId);
    if (expandedAllBotIds.value.has(botId)) {
      const nextAll = new Set(expandedAllBotIds.value);
      nextAll.delete(botId);
      expandedAllBotIds.value = nextAll;
    }
  } else {
    next.add(botId);
  }
  expandedBotIds.value = next;
}

watch(
  [
    () => store.activeId,
    () => {
      const m = activeEligibleMeta.value;
      return m?.botId && botById(m.botId) ? m.botId : null;
    },
    () => store.ready && store.navMode === "bot",
  ],
  ([id, botId, visible]) => {
    if (!id || !botId || !visible) return;
    if (!expandedBotIds.value.has(botId)) {
      const next = new Set(expandedBotIds.value);
      next.add(botId);
      expandedBotIds.value = next;
    }
    const idx = botMetasOf(botId, "").findIndex((m) => m.id === id);
    if (idx >= GROUP_PREVIEW_LIMIT && !expandedAllBotIds.value.has(botId)) {
      const nextAll = new Set(expandedAllBotIds.value);
      nextAll.add(botId);
      expandedAllBotIds.value = nextAll;
    }
  },
  { immediate: true },
);

watch(
  bots,
  (list) => {
    const valid = new Set(list.map((b) => b.id));
    if (list.length === 0) {
      expandedBotIds.value = new Set();
      return;
    }
    const next = new Set<string>();
    for (const id of expandedBotIds.value) {
      if (valid.has(id)) next.add(id);
    }
    // Auto-expand first bot when nothing is expanded yet so Bot panel immediately feels alive
    if (next.size === 0 && list.length > 0) {
      for (const b of list.slice(0, 3)) next.add(b.id);
    }
    expandedBotIds.value = next;
  },
  { immediate: true },
);

async function startBotConversation(botId: string) {
  try {
    if (!expandedBotIds.value.has(botId)) {
      const next = new Set(expandedBotIds.value);
      next.add(botId);
      expandedBotIds.value = next;
    }
    await openBotChat(botId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

// ------------------------------------------------------ Space (协作空间) sidebar helpers

const archivedSpacesCount = computed(() => sortedSpaces.value.filter((s) => Boolean(s.archived)).length);

const filteredSpaces = computed(() => {
  const q = spaceSearch.value.trim().toLowerCase();
  return sortedSpaces.value
    .filter((sp) => (showArchivedSpaces.value ? Boolean(sp.archived) : !sp.archived))
    .filter(
      (sp) =>
        !q ||
        sp.name.toLowerCase().includes(q) ||
        (sp.description ?? "").toLowerCase().includes(q) ||
        (sp.cwd ?? "").toLowerCase().includes(q) ||
        (sp.preview ?? "").toLowerCase().includes(q) ||
        (sp.memberBotIds ?? []).some((bid) => (botById(bid)?.name ?? "").toLowerCase().includes(q)),
    );
});

const openSpaceMenuId = ref<string | null>(null);

function onSpaceMenuOpenChange(spaceId: string, open: boolean) {
  if (open) {
    openSpaceMenuId.value = spaceId;
  } else if (openSpaceMenuId.value === spaceId) {
    openSpaceMenuId.value = null;
  }
}

function spaceHasStatusDot(sp: Space): boolean {
  return (sp.pending ?? 0) > 0 || sp.status === "running" || spaceOutcomeOf(sp) === "unseen";
}

function spaceStackAvatars(sp: Space): SpaceStackAvatar[] {
  const out: SpaceStackAvatar[] = [];
  if (sp.leaderMode === "agent" || (!sp.leaderMode && Boolean(sp.leaderAgentId))) {
    out.push({ avatar: sp.leaderAvatar, name: sp.leaderName || "Leader" });
  }
  for (const bid of sp.memberBotIds ?? []) {
    const bot = botById(bid);
    out.push({ avatar: bot?.avatar, name: bot?.name || bid });
  }
  return out;
}

function spaceNamePadClass(sp: Space): string {
  if (openSpaceMenuId.value === sp.id) return "!pr-[42px]";
  const hasDot = spaceHasStatusDot(sp);
  if (sp.pinned && hasDot) return "pr-[26px]";
  if (sp.pinned || hasDot) return "pr-[16px]";
  return "";
}

function spaceMenuFor(sp: Space) {
  const item = (key: string, icon: () => unknown, label: string, danger = false) => ({
    key,
    danger,
    label: h("span", { class: "menu-item" }, [
      h("span" as never, { class: ["menu-icon", { "menu-icon-danger": danger }] }, [icon() as never]),
      label,
    ]),
  });
  const archived = Boolean(sp.archived);
  return {
    items: [
      item("settings", () => h(SettingOutlined), "空间设定"),
      ...(archived
        ? []
        : [item("pin", () => (sp.pinned ? h(PushpinFilled) : h(PushpinOutlined)), sp.pinned ? "取消置顶" : "置顶空间")]),
      item("archive", () => lucideIcon(archived ? "lucide:archive-arrow-up" : "lucide:archive-arrow-down", 13), archived ? "取消归档" : "归档空间"),
      { type: "divider" as const },
      item("delete", () => h(DeleteOutlined), "删除协作空间", true),
    ],
    onClick: ({ key }: { key: string }) => {
      if (openSpaceMenuId.value === sp.id) openSpaceMenuId.value = null;
      if (key === "settings") openSpaceDialog(sp.id);
      if (key === "pin") void pinSpace(sp.id, !sp.pinned);
      if (key === "archive") {
        const nextArchived = !sp.archived;
        void archiveSpace(sp.id, nextArchived).then(() => {
          if (nextArchived && store.activeSpaceId === sp.id) void selectSpace(null, false);
          if (!nextArchived && showArchivedSpaces.value && archivedSpacesCount.value === 0) {
            showArchivedSpaces.value = false;
          }
          message.success(nextArchived ? "已归档" : "已恢复");
        });
      }
      if (key === "delete") spaceToDelete.value = sp;
    },
  };
}

const spaceMenus = computed(() => {
  const map: Record<string, ReturnType<typeof spaceMenuFor>> = {};
  for (const sp of filteredSpaces.value) {
    map[sp.id] = spaceMenuFor(sp);
  }
  return map;
});

async function confirmDeleteSpaceItem() {
  const sp = spaceToDelete.value;
  spaceToDelete.value = null;
  if (!sp) return;
  try {
    await deleteSpace(sp.id);
    message.success("已删除协作空间");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

// ------------------------------------------------------------ 空间会话列表（仿 Bot 模式展开）

const expandedSpaceIds = ref<Set<string>>(new Set());
const expandedAllSpaceIds = ref<Set<string>>(new Set());
const expandedArchivedSessionSpaces = ref<Set<string>>(new Set());

function isSpaceExpanded(id: string): boolean {
  if (spaceSearch.value.trim()) return true;
  return expandedSpaceIds.value.has(id);
}

function isSpaceShowAll(spaceId: string): boolean {
  if (spaceSearch.value.trim()) return true;
  return expandedAllSpaceIds.value.has(spaceId);
}

function toggleSpaceShowAll(spaceId: string) {
  const next = new Set(expandedAllSpaceIds.value);
  if (next.has(spaceId)) next.delete(spaceId);
  else next.add(spaceId);
  expandedAllSpaceIds.value = next;
}

function toggleSpaceRow(id: string) {
  const next = new Set(expandedSpaceIds.value);
  if (next.has(id)) {
    next.delete(id);
    if (expandedAllSpaceIds.value.has(id)) {
      const nextAll = new Set(expandedAllSpaceIds.value);
      nextAll.delete(id);
      expandedAllSpaceIds.value = nextAll;
    }
  } else {
    next.add(id);
  }
  expandedSpaceIds.value = next;
}

const DEFAULT_SPACE_SESSION_NAME_RE = /^会话 \d+$/;

function hasSpaceSessionContent(s: SpaceSession): boolean {
  if (s.preview) return true;
  if ((store.spaceTranscripts[s.id]?.items.length ?? 0) > 0) return true;
  if ((store.spaceMembers[s.id] ?? []).some((m) => m.status === "running" || m.status === "connecting")) return true;
  if (s.name && !DEFAULT_SPACE_SESSION_NAME_RE.test(s.name)) return true;
  return false;
}

function rawActiveSpaceSessions(sp: Space) {
  return (sp.sessions ?? []).filter((s) => !s.archived);
}

function activeSpaceSessions(sp: Space) {
  return rawActiveSpaceSessions(sp)
    .filter(hasSpaceSessionContent)
    .sort((a, b) => b.updatedAt - a.updatedAt);
}

function visibleActiveSpaceSessions(sp: Space) {
  const all = activeSpaceSessions(sp);
  if (all.length <= GROUP_PREVIEW_LIMIT || isSpaceShowAll(sp.id)) return all;
  return all.slice(0, GROUP_PREVIEW_LIMIT);
}

function archivedSpaceSessions(sp: Space) {
  return (sp.sessions ?? [])
    .filter((s) => Boolean(s.archived))
    .sort((a, b) => b.updatedAt - a.updatedAt);
}

function toggleArchivedSpaceSessions(spaceId: string) {
  const next = new Set(expandedArchivedSessionSpaces.value);
  if (next.has(spaceId)) next.delete(spaceId);
  else next.add(spaceId);
  expandedArchivedSessionSpaces.value = next;
}


watch(
  [() => store.activeSpaceId, () => store.activeSpaceSessionId],
  ([id, sid]) => {
    if (!id) return;
    if (!expandedSpaceIds.value.has(id)) toggleSpaceRow(id);
    if (!sid) return;
    const sp = store.spaces[id];
    if (!sp) return;
    const idx = activeSpaceSessions(sp).findIndex((s) => s.id === sid);
    if (idx >= GROUP_PREVIEW_LIMIT && !expandedAllSpaceIds.value.has(id)) {
      const nextAll = new Set(expandedAllSpaceIds.value);
      nextAll.add(id);
      expandedAllSpaceIds.value = nextAll;
    }
  },
  { immediate: true },
);

async function onNewSpaceSession(sp: Space) {
  try {
    await newSpaceSession(sp.id);
    await selectSpace(sp.id);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

const spaceSessionToArchive = ref<{ spaceId: string; sessionId: string; name: string } | null>(null);

async function onToggleArchiveSpaceSession(spaceId: string, sessionId: string, nextArchived: boolean) {
  try {
    await archiveSpaceSession(spaceId, sessionId, nextArchived);
    message.success(nextArchived ? "已归档会话" : "已恢复会话");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function confirmArchiveSpaceSession() {
  const target = spaceSessionToArchive.value;
  spaceSessionToArchive.value = null;
  if (!target) return;
  await onToggleArchiveSpaceSession(target.spaceId, target.sessionId, true);
}

const spaceSessionToDelete = ref<{ spaceId: string; sessionId: string; name: string } | null>(null);

async function confirmDeleteSpaceSession() {
  const target = spaceSessionToDelete.value;
  spaceSessionToDelete.value = null;
  if (!target) return;
  try {
    await deleteSpaceSession(target.spaceId, target.sessionId);
    message.success("已删除会话");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}
</script>

<template>
  <aside class="xc-sidebar group w-[272px] h-full flex-none flex flex-col relative min-h-0">
    <!-- Top Titlebar: 3-Mode Icon Switcher (Chat / Bot / Space) + Collapse Sidebar -->
    <div
      class="h-titlebar flex-none flex items-center gap-[2px] pr-[10px] drag"
      :class="hasTrafficLights ? 'pl-[76px]' : 'pl-[10px]'"
    >
      <div class="flex-1 min-w-[8px]" />
      <div
        class="inline-flex items-center gap-[2px] no-drag"
        role="tablist"
        aria-label="工作台模式切换"
      >
        <Tooltip
          v-for="tab in navTabs"
          :key="tab.mode"
          :title="tab.label"
          :mouse-enter-delay="0.35"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="store.navMode === tab.mode"
            :aria-label="tab.label"
            class="relative inline-grid place-items-center w-[28px] h-[26px] border-0 p-0 rounded-[8px] cursor-pointer transition-all duration-150 ease-xc active:scale-[0.94]"
            :class="
              store.navMode === tab.mode
                ? 'bg-active text-ink'
                : 'bg-transparent text-ink-3 hover:text-ink hover:bg-hover'
            "
            @click="switchMode(tab.mode)"
          >
            <Icon :icon="tab.icon" :width="15.5" :height="15.5" class="[&_*]:[stroke-width:1.85]" />
            <span
              v-if="modeBadge(tab.mode)"
              class="absolute top-[3px] right-[3px] w-[5.5px] h-[5.5px] rounded-full border border-solid border-[var(--bg)]"
              :class="modeBadge(tab.mode) === 'need' ? 'bg-warn' : 'bg-ok'"
            />
          </button>
        </Tooltip>
      </div>

      <span class="w-[1px] h-[14px] bg-line mx-[2px] flex-none" aria-hidden="true" />

      <Tooltip :title="`收起侧栏 (${isMac ? '⌘' : 'Ctrl'} B)`" :mouse-enter-delay="0.4">
        <button
          type="button"
          class="inline-grid place-items-center w-[28px] h-[26px] border-0 p-0 rounded-[8px] bg-transparent text-ink-3 cursor-pointer transition-all duration-150 ease-xc hover:bg-hover hover:text-ink active:scale-[0.94] no-drag"
          aria-label="收起侧栏"
          @click="store.sidebarCollapsed = true"
        >
          <Icon icon="lucide:panel-left-close" :width="15.5" :height="15.5" class="[&_*]:[stroke-width:1.85]" />
        </button>
      </Tooltip>
    </div>

    <!-- ==================== MODE 1: CHAT ==================== -->
    <template v-if="store.navMode === 'chat'">
      <div class="flex-none px-[10px] pt-[2px]">
        <Button block class="xc-conv-new" @click="newConversation()">
          <Icon icon="lucide:square-pen" :width="14" :height="14" class="flex-none" />
          <span>新对话</span>
          <span class="kbd">{{ isMac ? "⌘N" : "Ctrl+N" }}</span>
        </Button>
      </div>

      <div class="xc-conv-toolbar">
        <Tooltip title="搜索" :mouse-enter-delay="0.3">
          <Button
            type="text"
            class="xc-conv-tb"
            :class="{ 'is-on': convSearchOpen }"
            aria-label="搜索"
            @click="toggleConvSearch"
          >
            <Icon icon="lucide:search" :width="15" :height="15" />
          </Button>
        </Tooltip>

        <Popover v-model:open="bellOpen" trigger="click" placement="bottomRight" :arrow="false">
          <template #content>
            <div class="xc-notifs">
              <div class="xc-notifs-title">通知</div>
              <div v-if="!convNotifs.length" class="xc-notifs-empty">没有新通知</div>
              <button
                v-for="n in convNotifs"
                :key="n.id"
                type="button"
                class="xc-ntf"
                @click="openConvNotif(n.id)"
              >
                <span class="xc-ntf-ic" :class="n.kind"><Icon :icon="n.icon" :width="13" :height="13" /></span>
                <span class="xc-ntf-body">
                  <span class="xc-ntf-t">{{ n.title }}</span>
                  <span class="xc-ntf-s">{{ n.sub }}</span>
                </span>
              </button>
              <div class="xc-notifs-div" />
              <button type="button" class="xc-notifs-action" @click="markAllConvNotifsRead">全部标为已读</button>
            </div>
          </template>
          <Button type="text" class="xc-conv-tb" aria-label="通知">
            <Icon icon="lucide:bell" :width="15" :height="15" />
            <span v-if="convNotifs.length" class="xc-conv-badge">{{ convNotifs.length }}</span>
          </Button>
        </Popover>

        <Tooltip :title="showArchived ? '返回对话' : '归档'" :mouse-enter-delay="0.3">
          <Button
            type="text"
            class="xc-conv-tb"
            :class="{ 'is-on': showArchived }"
            :aria-label="showArchived ? '返回对话' : '归档'"
            @click="showArchived = !showArchived"
          >
            <Icon icon="lucide:archive" :width="15" :height="15" />
            <span v-if="archivedCount" class="xc-conv-badge is-soft">{{ archivedCount }}</span>
          </Button>
        </Tooltip>
      </div>

      <div class="xc-collapse" :class="{ 'is-open': convSearchOpen }">
        <div class="xc-collapse-inner">
          <div class="xc-conv-search-row">
            <CategorySearch
              id="conv-search"
              ref="convSearchInput"
              v-model:value="convTags"
              v-model:search-value="store.search"
              v-model:open="convSearchPopupOpen"
              class="xc-conv-search"
              :options="convDimOptions"
              placeholder="搜索或添加筛选条件…"
              allow-clear
              @focus="convSearchOpen = true"
            />
          </div>
        </div>
      </div>

      <div v-if="selecting" class="flex-none flex items-center gap-[5px] pl-[18px] pr-[10px] pt-[2px] pb-[6px]">
        <button
          type="button"
          class="inline-flex items-center gap-[7px] border-0 bg-transparent py-[3px] px-[4px] -ml-[4px] rounded-[7px] text-[12px] text-ink-2 cursor-pointer transition-colors duration-130 hover:bg-hover hover:text-ink"
          @click="toggleSelectAll"
        >
          <span
            class="conv-check"
            :class="{ 'is-checked': allVisibleSelected || someVisibleSelected }"
          >
            <Icon v-if="allVisibleSelected" icon="lucide:check" :width="11" :height="11" class="conv-check-ic" />
            <Icon v-else-if="someVisibleSelected" icon="lucide:minus" :width="11" :height="11" class="conv-check-ic" />
          </span>
          <span>{{ allVisibleSelected ? '取消全选' : '全选' }}</span>
        </button>
        <span class="text-[11px] text-ink-3 font-mono">{{ selectedCount }}/{{ visibleMetas.length }}</span>
        <div class="ml-auto inline-flex items-center gap-[2px]">
          <Tooltip :title="showArchived ? `取消归档 (${selectedCount})` : `归档 (${selectedCount})`" :mouse-enter-delay="0.3">
            <button
              type="button"
              class="inline-grid place-items-center w-[24px] h-[24px] border-0 p-0 rounded-[6px] bg-transparent text-ink-2 text-[13px] cursor-pointer transition-colors duration-140 hover:not-disabled:bg-hover hover:not-disabled:text-ink disabled:opacity-35 disabled:cursor-not-allowed"
              :disabled="selectedCount === 0 || batchBusy"
              :aria-label="showArchived ? '取消归档' : '归档'"
              @click="batchArchiveOpen = true"
            >
              <Icon v-if="showArchived" icon="lucide:archive-arrow-up" :width="13.5" :height="13.5" />
              <Icon v-else icon="lucide:archive-arrow-down" :width="13.5" :height="13.5" />
            </button>
          </Tooltip>
          <Tooltip :title="`删除 (${selectedCount})`" :mouse-enter-delay="0.3">
            <button
              type="button"
              class="inline-grid place-items-center w-[24px] h-[24px] border-0 p-0 rounded-[6px] bg-transparent text-err text-[13px] cursor-pointer transition-colors duration-140 hover:not-disabled:bg-err-soft disabled:opacity-35 disabled:cursor-not-allowed"
              :disabled="selectedCount === 0 || batchBusy"
              aria-label="删除"
              @click="batchDeleteOpen = true"
            >
              <DeleteOutlined />
            </button>
          </Tooltip>
          <button
            type="button"
            class="h-[24px] px-2 border-0 rounded-[6px] bg-hover text-ink-2 text-[11px] cursor-pointer transition-colors hover:bg-active hover:text-ink"
            @click="exitSelectMode"
          >
            完成
          </button>
        </div>
      </div>

      <div
        class="xc-sidebar-scroll flex-1 min-h-0 pl-[10px] pr-[3px] pt-[2px] pb-[12px]"
        :class="{ 'flex flex-col': !items.length }"
        @click.capture="onListClickCapture"
        @contextmenu="onListContextMenu"
        @scroll="closeConvCtx"
      >
        <template v-if="isProjectMode && items.length">
          <div v-if="!(convFiltering && projectSectionCount === 0)" class="xc-sec">
            <div class="xc-sec-head is-projects" @click="toggleSection('projects')">
              <Icon
                icon="lucide:chevron-down"
                :width="11"
                :height="11"
                class="xc-chevron flex-none"
                :class="{ 'is-open': !isSectionCollapsed('projects') }"
              />
              <span class="xc-sec-title">项目</span>
              <span class="xc-sec-count">{{ projectSectionCount }}</span>
              <span class="xc-sec-acts" @click.stop>
                <Tooltip title="全部收起" :mouse-enter-delay="0.3">
                  <Button type="text" size="small" class="xc-conv-mini" aria-label="全部收起" @click="collapseAllProjects">
                    <Icon icon="lucide:chevrons-up" :width="13" :height="13" />
                  </Button>
                </Tooltip>
                <Tooltip title="添加项目" :mouse-enter-delay="0.3">
                  <Button type="text" size="small" class="xc-conv-mini" aria-label="添加项目" @click="projectPickerOpen = true">
                    <Icon icon="lucide:plus" :width="13" :height="13" />
                  </Button>
                </Tooltip>
              </span>
            </div>
            <div class="xc-collapse" :class="{ 'is-open': !isSectionCollapsed('projects') }">
              <div class="xc-collapse-inner">
                <Conversations
                  v-if="projectSectionItems.length"
                  :items="projectSectionItems"
                  :active-key="selecting ? undefined : (store.activeId ?? undefined)"
                  :label-render="chatLabelRender"
                  :menu="selecting ? undefined : menuFor"
                  :groupable="groupableConfig"
                  class="xc-convs xc-chat-convs is-project-mode"
                  :class="{ 'is-selecting': selecting }"
                  @active-change="onConvActiveChange"
                />
                <div v-else class="xc-sec-empty">还没有关联目录的对话</div>
              </div>
            </div>
          </div>

          <div v-if="!(convFiltering && recentSectionCount === 0)" class="xc-sec">
            <div class="xc-sec-head" @click="toggleSection('recent')">
              <Icon
                icon="lucide:chevron-down"
                :width="11"
                :height="11"
                class="xc-chevron flex-none"
                :class="{ 'is-open': !isSectionCollapsed('recent') }"
              />
              <span class="xc-sec-title">最近</span>
              <span class="xc-sec-count">{{ recentSectionCount }}</span>
              <span class="xc-sec-acts" @click.stop>
                <Tooltip title="新建对话" :mouse-enter-delay="0.3">
                  <Button
                    type="text"
                    size="small"
                    class="xc-conv-mini"
                    aria-label="新建对话"
                    @click="newConversationInDir('')"
                  >
                    <Icon icon="lucide:plus" :width="13" :height="13" />
                  </Button>
                </Tooltip>
              </span>
            </div>
            <div class="xc-collapse" :class="{ 'is-open': !isSectionCollapsed('recent') }">
              <div class="xc-collapse-inner">
                <Conversations
                  v-if="recentSectionItems.length"
                  :items="recentSectionItems"
                  :active-key="selecting ? undefined : (store.activeId ?? undefined)"
                  :label-render="chatLabelRender"
                  :menu="selecting ? undefined : menuFor"
                  class="xc-convs xc-chat-convs"
                  :class="{ 'is-selecting': selecting }"
                  @active-change="onConvActiveChange"
                />
                <div v-else class="xc-sec-empty">没有未关联项目的对话</div>
              </div>
            </div>
          </div>
        </template>

        <Conversations
          v-else-if="items.length"
          :items="items"
          :active-key="selecting ? undefined : (store.activeId ?? undefined)"
          :label-render="chatLabelRender"
          :menu="selecting ? undefined : menuFor"
          :groupable="groupableConfig"
          class="xc-convs xc-chat-convs"
          :class="{ 'is-selecting': selecting, 'is-project-mode': isProjectMode }"
          @active-change="onConvActiveChange"
        />
        <div
          v-else
          class="flex-1 flex flex-col items-center justify-center gap-2 py-10 px-[14px] text-center"
        >
          <Empty :image="Empty.PRESENTED_IMAGE_SIMPLE" :description="false" class="xc-conv-empty" />
          <div class="text-[12.5px] text-ink-3">
            {{ convFiltering ? "没有匹配的会话" : showArchived ? "还没有归档的对话" : "还没有对话记录" }}
          </div>
          <Button
            v-if="convFiltering"
            size="small"
            class="xc-conv-empty-btn"
            @click="clearConvFilters"
          >
            清空筛选
          </Button>
        </div>
      </div>

      <FolderPicker v-model:open="projectPickerOpen" @pick="onPickProjectDir" />
    </template>

    <!-- ==================== MODE 2: AI BOT PANEL ==================== -->
    <template v-else-if="store.navMode === 'bot'">
      <div class="px-[10px] pt-[2px] pb-2 flex flex-col gap-[6px]">
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            class="flex-1 h-[34px] flex items-center gap-2 px-[10px] rounded-[9px] border border-solid border-transparent bg-[color-mix(in_srgb,var(--ink)_4.5%,transparent)] text-ink text-[13px] fw-530 whitespace-nowrap cursor-pointer transition-all duration-140 ease-xc hover:bg-surface hover:border-line active:scale-[0.99]"
            @click="openBots('create')"
          >
            <Icon icon="lucide:bot" :width="14.5" :height="14.5" class="text-ink-2 flex-none" />
            <span>新建 Bot</span>
            <Icon icon="lucide:plus" :width="13" :height="13" class="ml-auto text-ink-3" />
          </button>
          <Tooltip v-if="bots.length > 0" title="管理全部 Bots" :mouse-enter-delay="0.3">
            <button
              type="button"
              class="inline-grid place-items-center w-[34px] h-[34px] rounded-[9px] border border-solid border-transparent bg-[color-mix(in_srgb,var(--ink)_4.5%,transparent)] text-ink-2 cursor-pointer flex-none transition-all duration-140 hover:bg-surface hover:border-line hover:text-ink p-0"
              aria-label="管理全部 Bots"
              @click="openBots('list')"
            >
              <Icon icon="lucide:sliders-horizontal" :width="14" :height="14" />
            </button>
          </Tooltip>
        </div>

        <label
          class="group/search h-8 flex items-center gap-[7px] px-[9px] rounded-[9px] border border-solid border-transparent bg-[color-mix(in_srgb,var(--ink)_3.8%,transparent)] cursor-text transition-all duration-160 ease-xc hover:bg-surface-2 hover:border-line focus-within:bg-surface focus-within:border-line-strong focus-within:shadow-card"
          for="bot-search"
        >
          <Icon icon="lucide:search" :width="13.5" :height="13.5" class="text-ink-3 flex-none" />
          <input
            id="bot-search"
            v-model="botSearch"
            type="text"
            class="flex-1 min-w-0 border-0 outline-none bg-transparent text-ink text-[12.5px] leading-[18px] p-0 placeholder:text-ink-3 focus-visible:shadow-none"
            placeholder="搜索 Bot 或会话…"
            @keydown.esc="botSearch = ''"
          />
          <button
            v-if="botSearch"
            type="button"
            class="inline-grid place-items-center w-4 h-4 border-0 rounded-full bg-hover text-ink-3 cursor-pointer flex-none p-0 hover:bg-active hover:text-ink"
            aria-label="清空搜索"
            @click.prevent="botSearch = ''"
          >
            <Icon icon="lucide:x" :width="10" :height="10" />
          </button>
        </label>
      </div>

      <div v-if="selecting" class="flex-none flex items-center gap-[5px] pl-[18px] pr-[10px] pt-[2px] pb-[6px]">
        <button
          type="button"
          class="inline-flex items-center gap-[7px] border-0 bg-transparent py-[3px] px-[4px] -ml-[4px] rounded-[7px] text-[12px] text-ink-2 cursor-pointer transition-colors hover:bg-hover hover:text-ink"
          @click="toggleSelectAll"
        >
          <span class="conv-check" :class="{ 'is-checked': allVisibleSelected || someVisibleSelected }">
            <Icon v-if="allVisibleSelected" icon="lucide:check" :width="11" :height="11" class="conv-check-ic" />
            <Icon v-else-if="someVisibleSelected" icon="lucide:minus" :width="11" :height="11" class="conv-check-ic" />
          </span>
          <span>{{ allVisibleSelected ? '取消全选' : '全选' }}</span>
        </button>
        <span class="text-[11px] text-ink-3 font-mono">{{ selectedCount }}/{{ visibleMetas.length }}</span>
        <div class="ml-auto inline-flex items-center gap-[2px]">
          <Tooltip :title="`删除 (${selectedCount})`" :mouse-enter-delay="0.3">
            <button
              type="button"
              class="inline-grid place-items-center w-[24px] h-[24px] border-0 p-0 rounded-[6px] bg-transparent text-err text-[13px] cursor-pointer hover:not-disabled:bg-err-soft disabled:opacity-35"
              :disabled="selectedCount === 0 || batchBusy"
              @click="batchDeleteOpen = true"
            >
              <DeleteOutlined />
            </button>
          </Tooltip>
          <button
            type="button"
            class="h-[24px] px-2 border-0 rounded-[6px] bg-hover text-ink-2 text-[11px] cursor-pointer hover:bg-active hover:text-ink"
            @click="exitSelectMode"
          >
            完成
          </button>
        </div>
      </div>

      <div
        class="xc-sidebar-scroll flex-1 min-h-0 px-2 pb-[10px]"
        :class="{ 'flex flex-col': filteredBots.length === 0 }"
        @click.capture="onListClickCapture"
        @contextmenu="onListContextMenu"
        @scroll="closeConvCtx"
      >
        <div v-if="filteredBots.length > 0" class="flex flex-col gap-1">
          <div v-for="b in filteredBots" :key="b.id">
            <div
              role="button"
              tabindex="0"
              class="group/bothead relative min-h-[36px] px-[7px] py-[5px] rounded-[9px] flex items-center gap-[6px] text-[12.5px] fw-550 text-ink-2 cursor-pointer select-none transition-colors duration-140 hover:bg-hover hover:text-ink"
              :aria-expanded="isBotExpanded(b.id)"
              @click="toggleBotRow(b.id)"
              @keydown.enter.prevent="toggleBotRow(b.id)"
            >
              <span class="w-[14px] h-[14px] inline-grid place-items-center text-ink-3 flex-none">
                <Icon
                  icon="lucide:chevron-down"
                  :width="11"
                  :height="11"
                  class="xc-chevron"
                  :class="{ 'is-open': isBotExpanded(b.id) }"
                />
              </span>
              <div class="relative flex-none">
                <span class="w-[24px] h-[24px] rounded-[7px] bg-surface border border-solid border-line grid place-items-center">
                  <BotAvatar :avatar="b.avatar" :name="b.name" :size="20" :state="botAvatarState(b.id)" :halo="false" />
                </span>
                <span
                  v-if="botLiveBadge(b.id)"
                  class="absolute -right-[2px] -bottom-[2px] w-[7px] h-[7px] rounded-full border border-solid border-[var(--bg)]"
                  :class="botLiveBadge(b.id) === 'need' ? 'bg-warn' : 'bg-ok'"
                />
              </div>
              <div
                class="flex-1 min-w-0 transition-[padding] duration-140 group-hover/bothead:pr-[48px] group-focus-within/bothead:pr-[48px]"
                :class="botMetasOf(b.id).length > 0 ? 'pr-[24px]' : ''"
              >
                <div class="truncate leading-tight" :class="isBotExpanded(b.id) ? 'text-ink' : ''">{{ b.name }}</div>
                <div v-if="b.description" class="text-[10.5px] fw-400 text-ink-3 truncate mt-[1px]">
                  {{ b.description }}
                </div>
              </div>
              <span
                v-if="botMetasOf(b.id).length > 0"
                class="absolute right-[7px] top-1/2 -translate-y-1/2 w-[22px] text-center text-[10.5px] font-mono text-ink-3 opacity-75 pointer-events-none group-hover/bothead:opacity-0 group-focus-within/bothead:opacity-0 transition-opacity duration-140"
              >
                {{ botMetasOf(b.id).length }}
              </span>
              <div class="absolute right-[6px] top-1/2 -translate-y-1/2 flex items-center gap-[1px] opacity-0 pointer-events-none group-hover/bothead:opacity-100 group-hover/bothead:pointer-events-auto group-focus-within/bothead:opacity-100 group-focus-within/bothead:pointer-events-auto transition-opacity duration-140">
                <Tooltip :title="`与「${b.name}」新对话`" :mouse-enter-delay="0.3">
                  <button
                    type="button"
                    class="w-[22px] h-[22px] border-0 p-0 rounded-[6px] bg-transparent text-ink-2 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                    :aria-label="`与 ${b.name} 新对话`"
                    @click.stop="startBotConversation(b.id)"
                  >
                    <Icon icon="lucide:plus" :width="12.5" :height="12.5" />
                  </button>
                </Tooltip>
                <Tooltip :title="`配置「${b.name}」`" :mouse-enter-delay="0.3">
                  <button
                    type="button"
                    class="w-[22px] h-[22px] border-0 p-0 rounded-[6px] bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                    :aria-label="`配置 ${b.name}`"
                    @click.stop="openBots('list', b.id)"
                  >
                    <Icon icon="lucide:sliders-horizontal" :width="12" :height="12" />
                  </button>
                </Tooltip>
              </div>
            </div>

            <div class="xc-collapse" :class="{ 'is-open': isBotExpanded(b.id) }">
              <div class="xc-collapse-inner pt-[4px] pb-[4px]">
                <template v-if="botItemsOf(b.id).length">
                  <Conversations
                    :items="botItemsOf(b.id)"
                    :active-key="selecting ? undefined : (store.activeId ?? undefined)"
                    :label-render="botLabelRender"
                    :menu="selecting ? undefined : menuFor"
                    class="xc-convs xc-bot-convs"
                    :class="{ 'is-selecting': selecting }"
                    @active-change="(key: string) => { if (!selecting) void select(key); }"
                  />
                  <button
                    v-if="!botSearch.trim() && botMetasOf(b.id).length > GROUP_PREVIEW_LIMIT"
                    type="button"
                    class="xc-group-more-btn"
                    @click.stop="toggleBotShowAll(b.id)"
                  >
                    {{
                      isBotShowAll(b.id)
                        ? "收起"
                        : `展开全部 (还有 ${botMetasOf(b.id).length - GROUP_PREVIEW_LIMIT} 条)`
                    }}
                  </button>
                </template>
                <button
                  v-else
                  type="button"
                  class="w-full border-0 bg-transparent pl-[28px] pr-[10px] py-[7px] rounded-[9px] flex items-center gap-2 text-[12px] text-ink-3 text-left cursor-pointer transition-colors duration-140 hover:bg-hover hover:text-ink"
                  @click="startBotConversation(b.id)"
                >
                  <Icon icon="lucide:message-square-plus" :width="13" :height="13" class="flex-none opacity-75" />
                  <span class="truncate">开始新对话…</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <div v-else class="flex-1 flex flex-col items-center justify-center gap-2 py-10 px-[14px] text-center">
          <Icon icon="lucide:bot" :width="22" :height="22" class="text-ink-3 opacity-50" />
          <div class="text-[12.5px] text-ink-3">
            {{ botSearch ? "没有匹配的 Bot" : "还没有创建任何 Bot" }}
          </div>
          <button
            v-if="botSearch"
            class="border border-solid border-line bg-surface text-ink-2 text-[11.5px] rounded-[7px] px-[10px] py-[3px] cursor-pointer hover:text-ink"
            @click="botSearch = ''"
          >
            清空搜索
          </button>
          <button
            v-else
            class="border border-solid border-line bg-surface text-ink-2 text-[11.5px] rounded-[7px] px-[10px] py-[4px] cursor-pointer hover:text-ink hover:border-line-strong"
            @click="openBots('create')"
          >
            + 创建第一个 Bot
          </button>
        </div>
      </div>
    </template>

    <!-- ==================== MODE 3: SPACE (协作空间) PANEL ==================== -->
    <template v-else>
      <div class="px-[10px] pt-[2px] pb-2 flex flex-col gap-[6px]">
        <button
          type="button"
          class="w-full h-[34px] flex items-center gap-2 px-[10px] rounded-[9px] border border-solid border-transparent bg-[color-mix(in_srgb,var(--ink)_4.5%,transparent)] text-ink text-[13px] fw-530 whitespace-nowrap cursor-pointer transition-all duration-140 ease-xc hover:bg-surface hover:border-line active:scale-[0.99]"
          @click="openSpaceDialog(null)"
        >
          <Icon icon="lucide:orbit" :width="14.5" :height="14.5" class="text-ink-2 flex-none" />
          <span>新建协作空间</span>
          <Icon icon="lucide:plus" :width="13" :height="13" class="ml-auto text-ink-3" />
        </button>

        <label
          class="group/search h-8 flex items-center gap-[7px] px-[9px] rounded-[9px] border border-solid border-transparent bg-[color-mix(in_srgb,var(--ink)_3.8%,transparent)] cursor-text transition-all duration-160 ease-xc hover:bg-surface-2 hover:border-line focus-within:bg-surface focus-within:border-line-strong focus-within:shadow-card"
          for="space-search"
        >
          <Icon icon="lucide:search" :width="13.5" :height="13.5" class="text-ink-3 flex-none" />
          <input
            id="space-search"
            v-model="spaceSearch"
            type="text"
            class="flex-1 min-w-0 border-0 outline-none bg-transparent text-ink text-[12.5px] leading-[18px] p-0 placeholder:text-ink-3 focus-visible:shadow-none"
            placeholder="搜索协作空间…"
            @keydown.esc="spaceSearch = ''"
          />
          <button
            v-if="spaceSearch"
            type="button"
            class="inline-grid place-items-center w-4 h-4 border-0 rounded-full bg-hover text-ink-3 cursor-pointer flex-none p-0 hover:bg-active hover:text-ink"
            aria-label="清空搜索"
            @click.prevent="spaceSearch = ''"
          >
            <Icon icon="lucide:x" :width="10" :height="10" />
          </button>
        </label>
      </div>

      <div v-if="showArchivedSpaces" class="flex-none flex items-center justify-between px-[10px] pt-1 pb-[6px]">
        <button
          class="inline-flex items-center gap-[6px] border-0 bg-transparent text-ink-2 text-[12px] fw-520 px-[6px] py-[3px] rounded-[7px] cursor-pointer transition-colors hover:bg-hover hover:text-ink"
          @click="showArchivedSpaces = false"
        >
          <ArrowLeftOutlined />
          <span>返回协作空间</span>
        </button>
        <span class="ml-auto text-[11px] text-ink-3 px-[6px] leading-[17px] rounded-full bg-hover font-mono">{{ archivedSpacesCount }}</span>
      </div>

      <div
        class="xc-sidebar-scroll flex-1 min-h-0 px-2 pb-[10px]"
        :class="{ 'flex flex-col': filteredSpaces.length === 0 }"
      >
        <div v-if="filteredSpaces.length > 0" class="flex flex-col gap-1.5">
          <div v-for="sp in filteredSpaces" :key="sp.id" class="flex flex-col gap-[2px]">
            <!-- Space Group Header: Stacked Bot Avatars + Name (full row toggles collapse) -->
            <div
              role="button"
              tabindex="0"
              class="group/sp relative min-h-[34px] px-2 py-1.5 rounded-[9px] flex items-center gap-1.5 cursor-pointer select-none transition-colors duration-140"
              :class="
                store.activeSpaceId === sp.id || openSpaceMenuId === sp.id
                  ? 'bg-hover/90 text-ink'
                  : 'bg-transparent text-ink-2 hover:bg-hover hover:text-ink'
              "
              :aria-expanded="isSpaceExpanded(sp.id)"
              @click="toggleSpaceRow(sp.id)"
              @keydown.enter.prevent="toggleSpaceRow(sp.id)"
            >
              <span class="w-[14px] h-[14px] inline-grid place-items-center text-ink-3 flex-none">
                <Icon
                  icon="lucide:chevron-down"
                  :width="11"
                  :height="11"
                  class="xc-chevron"
                  :class="{ 'is-open': isSpaceExpanded(sp.id) }"
                />
              </span>

              <SpaceAvatarStack :avatars="spaceStackAvatars(sp)" :max="3" :size="20" />

              <div
                class="flex-1 min-w-0 flex flex-col group-hover/sp:pr-[42px] group-focus-within/sp:pr-[42px]"
                :class="spaceNamePadClass(sp)"
              >
                <span
                  class="truncate text-[12.5px] fw-600 leading-[1.3]"
                  :class="store.activeSpaceId === sp.id ? 'text-ink' : ''"
                >
                  {{ sp.name }}
                </span>
                <span
                  v-if="sp.cwd"
                  class="truncate text-[10px] font-mono text-ink-3 leading-[1.25] mt-[1px]"
                  :title="`工作目录：${sp.cwd}`"
                >
                  {{ shortDir(sp.cwd) }}
                </span>
              </div>

              <!-- Compact Pin & Status Indicator (fades out on hover / open menu; never uses display:none) -->
              <div
                v-if="sp.pinned || spaceHasStatusDot(sp)"
                class="absolute right-2 top-1/2 -translate-y-1/2 flex items-center gap-1 pointer-events-none transition-opacity duration-140 group-hover/sp:opacity-0 group-focus-within/sp:opacity-0"
                :class="{ 'opacity-0': openSpaceMenuId === sp.id }"
              >
                <PushpinFilled v-if="sp.pinned" class="text-[10px] text-ink-3 flex-none" />
                <span
                  v-if="(sp.pending ?? 0) > 0"
                  class="w-[7px] h-[7px] rounded-full bg-warn animate-xc-pulse flex-none"
                  title="有成员等待确认"
                />
                <span
                  v-else-if="sp.status === 'running'"
                  class="w-[7px] h-[7px] rounded-full bg-ok animate-xc-pulse flex-none"
                  title="协作进行中"
                />
                <span
                  v-else-if="spaceOutcomeOf(sp) === 'unseen'"
                  class="w-[7px] h-[7px] rounded-full bg-ok flex-none"
                  title="有新回复"
                />
              </div>

              <!-- Hover Actions: always mounted in layout so Tooltip & Dropdown anchors never collapse to (0,0) -->
              <div
                class="absolute right-[6px] top-1/2 -translate-y-1/2 flex items-center gap-[1px] transition-opacity duration-140"
                :class="
                  openSpaceMenuId === sp.id
                    ? 'opacity-100 pointer-events-auto'
                    : 'opacity-0 pointer-events-none group-hover/sp:opacity-100 group-hover/sp:pointer-events-auto group-focus-within/sp:opacity-100 group-focus-within/sp:pointer-events-auto'
                "
              >
                <Tooltip title="新建会话" :mouse-enter-delay="0.3">
                  <button
                    type="button"
                    class="w-5 h-5 rounded-[5px] border-0 p-0 bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                    aria-label="新建会话"
                    @click.stop="onNewSpaceSession(sp)"
                  >
                    <Icon icon="lucide:plus" :width="13" :height="13" />
                  </button>
                </Tooltip>
                <Dropdown
                  :menu="spaceMenus[sp.id]"
                  :trigger="['click']"
                  placement="bottomRight"
                  destroy-on-hidden
                  @open-change="(open: boolean) => onSpaceMenuOpenChange(sp.id, open)"
                >
                  <button
                    type="button"
                    class="w-5 h-5 rounded-[5px] border-0 p-0 bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                    :class="{ 'bg-active text-ink': openSpaceMenuId === sp.id }"
                    aria-label="空间操作"
                    @click.stop
                  >
                    <Icon icon="lucide:ellipsis" :width="13" :height="13" />
                  </button>
                </Dropdown>
              </div>
            </div>

            <!-- Space Sessions List -->
            <div class="xc-collapse" :class="{ 'is-open': isSpaceExpanded(sp.id) }">
              <div class="xc-collapse-inner pl-2.5 pt-[2px] pb-[2px] flex flex-col gap-[1px]">
                <template v-if="activeSpaceSessions(sp).length > 0">
                  <div
                    v-for="s in visibleActiveSpaceSessions(sp)"
                    :key="s.id"
                    role="button"
                    tabindex="0"
                    class="group/ss ss-row has-actions relative w-full border-0 pl-2.5 pr-2 py-[6px] rounded-[8px] flex flex-col gap-[1px] text-left cursor-pointer transition-colors duration-130"
                    :class="
                      store.activeSpaceId === sp.id && store.activeSpaceSessionId === s.id
                        ? 'bg-surface text-ink shadow-card border border-solid border-line'
                        : 'bg-transparent text-ink-2 hover:bg-hover hover:text-ink border border-solid border-transparent'
                    "
                    @click.stop="selectSpaceSession(sp.id, s.id)"
                  >
                    <div class="relative flex items-center gap-1.5 min-w-0">
                      <Icon
                        icon="lucide:hash"
                        :width="12"
                        :height="12"
                        class="flex-none"
                        :class="store.activeSpaceId === sp.id && store.activeSpaceSessionId === s.id ? 'text-ink-2' : 'text-ink-3/75'"
                      />
                      <span
                        class="ss-title flex-1 min-w-0 truncate text-[12.5px]"
                        :class="store.activeSpaceId === sp.id && store.activeSpaceSessionId === s.id ? 'text-ink fw-580' : 'text-ink-2'"
                      >
                        {{ s.name }}
                      </span>
                      <span
                        class="font-mono text-[10px] text-ink-3 flex-none transition-opacity duration-120 group-hover/ss:opacity-0"
                      >
                        {{ ago(s.updatedAt) }}
                      </span>
                      <div
                        class="absolute right-0 top-1/2 -translate-y-1/2 flex items-center gap-[1px] opacity-0 pointer-events-none group-hover/ss:opacity-100 group-hover/ss:pointer-events-auto transition-opacity"
                      >
                        <Tooltip title="归档会话" :mouse-enter-delay="0.3">
                          <button
                            type="button"
                            class="w-[20px] h-[20px] border-0 p-0 rounded-[5px] bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                            aria-label="归档会话"
                            @click.stop="spaceSessionToArchive = { spaceId: sp.id, sessionId: s.id, name: s.name }"
                          >
                            <Icon icon="lucide:archive" :width="11.5" :height="11.5" />
                          </button>
                        </Tooltip>
                        <Tooltip title="删除会话" :mouse-enter-delay="0.3">
                          <button
                            type="button"
                            class="w-[20px] h-[20px] border-0 p-0 rounded-[5px] bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-err-soft hover:text-err"
                            aria-label="删除会话"
                            @click.stop="spaceSessionToDelete = { spaceId: sp.id, sessionId: s.id, name: s.name }"
                          >
                            <Icon icon="lucide:trash-2" :width="11.5" :height="11.5" />
                          </button>
                        </Tooltip>
                      </div>
                    </div>
                    <span v-if="s.preview" class="ss-preview pl-[18px] text-[10.5px] text-ink-3 truncate">{{
                      s.preview
                    }}</span>
                  </div>
                  <button
                    v-if="!spaceSearch.trim() && activeSpaceSessions(sp).length > GROUP_PREVIEW_LIMIT"
                    type="button"
                    class="xc-group-more-btn"
                    @click.stop="toggleSpaceShowAll(sp.id)"
                  >
                    {{
                      isSpaceShowAll(sp.id)
                        ? "收起"
                        : `展开全部 (还有 ${activeSpaceSessions(sp).length - GROUP_PREVIEW_LIMIT} 条)`
                    }}
                  </button>
                </template>
                <button
                  v-else
                  type="button"
                  class="w-full border-0 bg-transparent pl-2.5 pr-2 py-[6px] rounded-[8px] flex items-center gap-2 text-[12px] text-ink-3 text-left cursor-pointer transition-colors duration-140 hover:bg-hover hover:text-ink"
                  @click.stop="onNewSpaceSession(sp)"
                >
                  <Icon icon="lucide:message-square-plus" :width="13" :height="13" class="flex-none opacity-75" />
                  <span class="truncate">开始新对话…</span>
                </button>

                <!-- Collapsible Archived Sessions for this Space -->
                <div v-if="archivedSpaceSessions(sp).length > 0" class="mt-0.5">
                  <button
                    type="button"
                    class="w-full border-0 bg-transparent pl-2 pr-2 py-[4px] rounded-[7px] flex items-center gap-1.5 text-[11px] text-ink-3 cursor-pointer transition-colors hover:bg-hover hover:text-ink-2"
                    @click.stop="toggleArchivedSpaceSessions(sp.id)"
                  >
                    <Icon
                      icon="lucide:chevron-down"
                      :width="10.5"
                      :height="10.5"
                      class="xc-chevron flex-none"
                      :class="{ 'is-open': expandedArchivedSessionSpaces.has(sp.id) }"
                    />
                    <Icon icon="lucide:archive" :width="11" :height="11" class="flex-none opacity-75" />
                    <span>已归档</span>
                    <span class="ml-auto font-mono text-[10px] opacity-75">{{ archivedSpaceSessions(sp).length }}</span>
                  </button>

                  <div v-if="expandedArchivedSessionSpaces.has(sp.id)" class="flex flex-col gap-[1px] mt-[1px]">
                    <div
                      v-for="s in archivedSpaceSessions(sp)"
                      :key="s.id"
                      role="button"
                      tabindex="0"
                      class="group/ss ss-row has-actions relative w-full border-0 pl-3 pr-2 py-[5px] rounded-[8px] flex flex-col gap-[1px] text-left cursor-pointer transition-[color,background-color,border-color,opacity] duration-130 opacity-75 hover:opacity-100"
                      :class="
                        store.activeSpaceId === sp.id && store.activeSpaceSessionId === s.id
                          ? 'bg-surface text-ink shadow-card border border-solid border-line opacity-100'
                          : 'bg-transparent text-ink-3 hover:bg-hover hover:text-ink border border-solid border-transparent'
                      "
                      @click.stop="selectSpaceSession(sp.id, s.id)"
                    >
                      <div class="relative flex items-center gap-1.5 min-w-0">
                        <Icon icon="lucide:archive" :width="11" :height="11" class="flex-none text-ink-3/70" />
                        <span class="ss-title flex-1 min-w-0 truncate text-[12px]">{{ s.name }}</span>
                        <span class="font-mono text-[10px] text-ink-3 flex-none transition-opacity duration-120 group-hover/ss:opacity-0">
                          {{ ago(s.updatedAt) }}
                        </span>
                        <div class="absolute right-0 top-1/2 -translate-y-1/2 flex items-center gap-[1px] opacity-0 pointer-events-none group-hover/ss:opacity-100 group-hover/ss:pointer-events-auto transition-opacity">
                          <Tooltip title="恢复会话" :mouse-enter-delay="0.3">
                            <button
                              type="button"
                              class="w-[20px] h-[20px] border-0 p-0 rounded-[5px] bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-active hover:text-ink"
                              aria-label="恢复会话"
                              @click.stop="onToggleArchiveSpaceSession(sp.id, s.id, false)"
                            >
                              <Icon icon="lucide:archive-restore" :width="11.5" :height="11.5" />
                            </button>
                          </Tooltip>
                          <Tooltip title="删除会话" :mouse-enter-delay="0.3">
                            <button
                              type="button"
                              class="w-[20px] h-[20px] border-0 p-0 rounded-[5px] bg-transparent text-ink-3 inline-grid place-items-center cursor-pointer transition-colors hover:bg-err-soft hover:text-err"
                              aria-label="删除会话"
                              @click.stop="spaceSessionToDelete = { spaceId: sp.id, sessionId: s.id, name: s.name }"
                            >
                              <Icon icon="lucide:trash-2" :width="11.5" :height="11.5" />
                            </button>
                          </Tooltip>
                        </div>
                      </div>
                      <span v-if="s.preview" class="ss-preview pl-[17px] text-[10px] text-ink-3 truncate">{{
                        s.preview
                      }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div v-else class="flex-1 flex flex-col items-center justify-center gap-2 py-10 px-[14px] text-center">
          <Icon icon="lucide:orbit" :width="22" :height="22" class="text-ink-3 opacity-50" />
          <div class="text-[12.5px] text-ink-3">
            {{ spaceSearch ? "没有匹配的协作空间" : showArchivedSpaces ? "还没有归档的协作空间" : "还没有协作空间" }}
          </div>
          <button
            v-if="spaceSearch"
            class="border border-solid border-line bg-surface text-ink-2 text-[11.5px] rounded-[7px] px-[10px] py-[3px] cursor-pointer hover:text-ink"
            @click="spaceSearch = ''"
          >
            清空搜索
          </button>
          <button
            v-else-if="!showArchivedSpaces"
            class="border border-solid border-line bg-surface text-ink-2 text-[11.5px] rounded-[7px] px-[10px] py-[4px] cursor-pointer hover:text-ink hover:border-line-strong"
            @click="openSpaceDialog(null)"
          >
            + 创建协作空间
          </button>
        </div>
      </div>

      <div v-if="!showArchivedSpaces && archivedSpacesCount > 0" class="flex-none px-[10px] pt-1 pb-[6px]">
        <button
          class="w-full h-[30px] flex items-center gap-[7px] px-[9px] border border-solid border-transparent rounded-[8px] bg-transparent text-ink-3 text-[12px] cursor-pointer transition-colors duration-140 hover:bg-hover hover:border-line hover:text-ink"
          @click="showArchivedSpaces = true"
        >
          <InboxOutlined class="text-[13px]" />
          <span>已归档</span>
          <span class="ml-auto text-[11px] text-ink-3 px-[6px] leading-[17px] rounded-full bg-hover font-mono">{{ archivedSpacesCount }}</span>
        </button>
      </div>
    </template>

    <div class="flex-none px-[10px] pt-2 pb-[10px] border-0 border-t border-solid border-line flex flex-col gap-[6px]">
      <div
        v-if="activeRemote"
        role="status"
        aria-live="polite"
        class="rounded-[9px] border border-solid px-[9px] py-[6px] flex items-center gap-2 min-w-0"
        :class="remoteBannerState.box"
      >
        <span class="w-[6px] h-[6px] rounded-full flex-none" :class="remoteBannerState.dot" />
        <div class="min-w-0 flex-1 leading-tight">
          <div class="text-[11.5px] font-medium text-ink truncate">远程 · {{ activeRemote.deviceName }}</div>
          <div class="text-[10px] text-ink-3 truncate">{{ remoteBannerState.label }}</div>
        </div>
        <div class="flex items-center gap-1 flex-none">
          <button
            v-if="remoteState.connStatus === 'error'"
            type="button"
            class="px-1.5 h-[22px] rounded-[6px] border border-solid border-line bg-surface text-ink text-[10.5px] cursor-pointer hover:bg-hover"
            @click="reconnectCurrentRemote"
          >
            重连
          </button>
          <button
            v-if="canReturnLocal"
            type="button"
            class="px-1.5 h-[22px] rounded-[6px] border border-solid border-line bg-surface text-ink-2 hover:text-ink text-[10.5px] cursor-pointer hover:bg-hover"
            @click="returnToLocalHost"
          >
            本机
          </button>
        </div>
      </div>

      <button
        v-if="needsNode"
        class="flex items-center gap-2 border border-solid border-[color-mix(in_srgb,var(--err)_30%,transparent)] bg-err-soft text-err rounded-[9px] px-[9px] py-[6px] text-[12px] cursor-pointer text-left"
        @click="store.settingsOpen = true"
      >
        <span class="w-[6px] h-[6px] rounded-full flex-none bg-err" />
        <span>未检测到 Node.js</span>
      </button>
      <div class="flex items-center justify-end gap-[5px]">
        <RemoteHostSwitcher />

        <Tooltip
          :title="
            !remoteState.activeHostId && (store.remoteStatus?.pendingPairs?.length ?? 0) > 0
              ? `设置 · 有 ${store.remoteStatus?.pendingPairs?.length} 个待确认配对`
              : `设置 (${isMac ? '⌘' : 'Ctrl'} ,)`
          "
          :mouse-enter-delay="0.35"
        >
          <button
            class="relative inline-grid place-items-center w-7 h-7 rounded-[8px] border border-solid border-transparent bg-transparent text-ink-3 cursor-pointer transition-all duration-140 ease-xc hover:bg-hover hover:border-line hover:text-ink active:scale-[0.94] p-0"
            aria-label="设置"
            @click="store.settingsOpen = true"
          >
            <!-- Lucide Settings -->
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.85"
              stroke-linecap="round"
              stroke-linejoin="round"
              class="w-[15px] h-[15px] block"
            >
              <circle cx="12" cy="12" r="3" />
              <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
            </svg>
            <span
              v-if="!remoteState.activeHostId && (store.remoteStatus?.pendingPairs?.length ?? 0) > 0"
              class="absolute top-[3px] right-[3px] w-[7px] h-[7px] rounded-full bg-warn ring-[1.5px] ring-[var(--bg-sidebar)]"
              aria-hidden="true"
            />
          </button>
        </Tooltip>

        <Tooltip :title="isDark ? '切换到浅色模式' : '切换到深色模式'" :mouse-enter-delay="0.35">
          <button
            class="inline-grid place-items-center w-7 h-7 rounded-[8px] border border-solid border-transparent bg-transparent text-ink-3 cursor-pointer transition-all duration-140 ease-xc hover:bg-hover hover:border-line hover:text-ink active:scale-[0.94] p-0"
            aria-label="切换主题"
            @click="toggleTheme"
          >
            <!-- Lucide Sun (shown in dark mode) -->
            <svg
              v-if="isDark"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.85"
              stroke-linecap="round"
              stroke-linejoin="round"
              class="w-[15px] h-[15px] block"
            >
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v2" />
              <path d="M12 20v2" />
              <path d="m4.93 4.93 1.41 1.41" />
              <path d="m17.66 17.66 1.41 1.41" />
              <path d="M2 12h2" />
              <path d="M20 12h2" />
              <path d="m6.34 17.66-1.41 1.41" />
              <path d="m19.07 4.93-1.41 1.41" />
            </svg>
            <!-- Lucide Moon (shown in light mode) -->
            <svg
              v-else
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.85"
              stroke-linecap="round"
              stroke-linejoin="round"
              class="w-[15px] h-[15px] block"
            >
              <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
            </svg>
          </button>
        </Tooltip>
      </div>
    </div>

    <Modal
      :open="Boolean(renaming)"
      title="重命名对话"
      :width="380"
      centered
      ok-text="保存"
      cancel-text="取消"
      @ok="confirmRename"
      @cancel="renaming = null"
    >
      <Input ref="renameInput" v-model:value="newTitle" :maxlength="120" @press-enter="confirmRename" />
    </Modal>
    <Modal
      :open="Boolean(toDelete)"
      title="删除这个对话？"
      :width="400"
      centered
      ok-text="删除"
      ok-type="primary"
      :ok-button-props="{ danger: true }"
      cancel-text="取消"
      :confirm-loading="deleteBusy"
      @ok="confirmDelete"
      @cancel="toDelete = null"
    >
      <div class="flex flex-col gap-3 pt-1">
        <p class="text-[12.5px] text-ink-2 leading-[1.55] m-0">
          「{{ toDelete?.title }}」的记录会从本机删除，无法恢复。agent 那边的会话不受影响。
        </p>
        <div
          v-if="toDelete?.worktree"
          class="rounded-[10px] bg-surface-2 border border-solid border-line px-3 py-2.5 flex flex-col gap-2"
        >
          <Checkbox v-model:checked="deleteWithWorktree">
            <span class="text-[12.5px] text-ink">同时删除关联的 Worktree 目录</span>
          </Checkbox>
          <div v-if="deleteWithWorktree" class="pl-6 flex flex-col gap-1.5">
            <Checkbox v-if="toDelete.worktreeBranch" v-model:checked="deleteWithBranch">
              <span class="text-[12px] text-ink-2">
                同时删除分支 <code class="font-mono text-ink">{{ toDelete.worktreeBranch }}</code>
              </span>
            </Checkbox>
            <div class="flex items-start gap-1.5">
              <span class="font-mono text-[11px] text-ink-3 break-all leading-[1.45] flex-1">
                {{ toDelete.cwd }}
              </span>
              <Tooltip title="复制目录路径" :mouse-enter-delay="0.3">
                <button
                  type="button"
                  class="inline-grid place-items-center w-5 h-5 border-0 p-0 rounded-[5px] bg-transparent text-ink-3 cursor-pointer flex-none transition-colors duration-120 hover:bg-hover hover:text-ink"
                  aria-label="复制目录路径"
                  @click="copyPath(toDelete.cwd)"
                >
                  <CopyOutlined class="text-[11px]" />
                </button>
              </Tooltip>
            </div>
            <div class="text-[11px] text-ink-3 leading-[1.4]">
              若该目录存在未提交的代码改动，删除后将无法恢复。
            </div>
          </div>
        </div>
      </div>
    </Modal>
    <Modal
      :open="batchArchiveOpen"
      :title="showArchived ? `取消归档选中的 ${selectedCount} 个对话？` : `归档选中的 ${selectedCount} 个对话？`"
      :width="380"
      centered
      :ok-text="showArchived ? '取消归档' : '归档'"
      cancel-text="取消"
      :confirm-loading="batchBusy"
      @ok="confirmBatchArchive"
      @cancel="batchArchiveOpen = false"
    >
      <div class="flex flex-col gap-2">
        <p class="text-ink-2 m-0">
          {{ showArchived ? '这些对话会恢复到主对话列表。' : '归档后会从主对话列表隐藏，可随时在「已归档」中恢复。' }}
        </p>
        <ul v-if="selectedMetasPreview.length" class="m-0 pl-4 text-[12px] text-ink-3 flex flex-col gap-[3px]">
          <li v-for="m in selectedMetasPreview" :key="m.id" class="truncate">{{ m.title || '新对话' }}</li>
          <li v-if="selectedCount > selectedMetasPreview.length" class="list-none -ml-4 text-ink-3">等共 {{ selectedCount }} 个对话</li>
        </ul>
      </div>
    </Modal>
    <Modal
      :open="batchDeleteOpen"
      :title="`删除选中的 ${selectedCount} 个对话？`"
      :width="400"
      centered
      ok-text="删除"
      ok-type="primary"
      :ok-button-props="{ danger: true }"
      cancel-text="取消"
      :confirm-loading="batchBusy"
      @ok="confirmBatchDelete"
      @cancel="batchDeleteOpen = false"
    >
      <div class="flex flex-col gap-3 pt-1">
        <p class="text-[12.5px] text-ink-2 leading-[1.55] m-0">
          这些对话的记录会从本机永久删除，无法恢复。agent 那边的会话不受影响。
        </p>
        <ul v-if="selectedMetasPreview.length" class="m-0 pl-4 text-[12px] text-ink-3 flex flex-col gap-[3px]">
          <li v-for="m in selectedMetasPreview" :key="m.id" class="truncate">{{ m.title || '新对话' }}</li>
          <li v-if="selectedCount > selectedMetasPreview.length" class="list-none -ml-4 text-ink-3">等共 {{ selectedCount }} 个对话</li>
        </ul>
        <div
          v-if="selectedWorktreeCount > 0"
          class="rounded-[10px] bg-surface-2 border border-solid border-line px-3 py-2.5 flex flex-col gap-1.5"
        >
          <Checkbox v-model:checked="batchDeleteWithWorktree">
            <span class="text-[12.5px] text-ink">同时删除关联的 {{ selectedWorktreeCount }} 个 Worktree 目录</span>
          </Checkbox>
          <Checkbox v-if="batchDeleteWithWorktree" v-model:checked="batchDeleteWithBranch" class="pl-6">
            <span class="text-[12px] text-ink-2">同时删除关联分支</span>
          </Checkbox>
        </div>
      </div>
    </Modal>

    <Modal
      :open="Boolean(spaceToDelete)"
      title="删除这个协作空间？"
      :width="380"
      centered
      ok-text="删除"
      cancel-text="取消"
      :ok-button-props="{ danger: true }"
      @ok="confirmDeleteSpaceItem"
      @cancel="spaceToDelete = null"
    >
      <p class="m-0 text-[13px] text-ink-2">
        将删除「{{ spaceToDelete?.name }}」的聊天记录与空间资料目录（SOUL.md / MEMORY.md / ROSTER.md）<template v-if="!spaceToDelete?.cwd">，以及空间独立工作区（workspace/）中的全部文件</template>，各个 Bot 本身不受影响。
      </p>
      <p v-if="spaceToDelete?.cwd" class="m-0 mt-2 text-[12px] text-ink-3">
        已绑定的项目目录 <code class="font-mono text-ink-2">{{ spaceToDelete.cwd }}</code> 不会被删除。
      </p>
    </Modal>

    <Modal
      :open="Boolean(spaceSessionToArchive)"
      title="归档这个会话？"
      :width="380"
      centered
      ok-text="归档"
      cancel-text="取消"
      @ok="confirmArchiveSpaceSession"
      @cancel="spaceSessionToArchive = null"
    >
      <p class="m-0 text-[13px] text-ink-2">
        归档后「{{ spaceSessionToArchive?.name }}」将从活跃列表隐藏，可随时在「已归档」中查看或恢复。
      </p>
    </Modal>

    <Modal
      :open="Boolean(spaceSessionToDelete)"
      title="删除这个会话？"
      :width="380"
      centered
      ok-text="删除"
      cancel-text="取消"
      :ok-button-props="{ danger: true }"
      @ok="confirmDeleteSpaceSession"
      @cancel="spaceSessionToDelete = null"
    >
      <p class="m-0 text-[13px] text-ink-2">
        将删除会话「{{ spaceSessionToDelete?.name }}」及其全部聊天记录，空间成员与共享记忆（MEMORY.md）不受影响。
      </p>
    </Modal>

    <Teleport to="body">
      <div
        v-if="convCtx.open && convCtx.meta"
        class="fixed z-[2100] min-w-[146px] p-[5px] rounded-[11px] bg-modal border border-solid border-line-strong shadow-pop flex flex-col gap-[2px] select-none"
        :style="{ left: `${convCtx.x}px`, top: `${convCtx.y}px` }"
        @pointerdown.stop
        @contextmenu.prevent
      >
        <button
          v-if="!isArchived(convCtx.meta.id)"
          class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
          @click="onConvCtxAction('pin')"
        >
          <PushpinFilled v-if="convCtx.meta.pinned" class="text-[13px] text-ink-3" />
          <PushpinOutlined v-else class="text-[13px] text-ink-3" />
          <span>{{ convCtx.meta.pinned ? '取消置顶' : '置顶' }}</span>
        </button>
        <button
          class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
          @click="onConvCtxAction('rename')"
        >
          <EditOutlined class="text-[13px] text-ink-3" />
          <span>重命名</span>
        </button>
        <button
          class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
          @click="onConvCtxAction('archive')"
        >
          <Icon v-if="isArchived(convCtx.meta.id)" icon="lucide:archive-arrow-up" :width="13" :height="13" class="text-ink-3" />
          <Icon v-else icon="lucide:archive-arrow-down" :width="13" :height="13" class="text-ink-3" />
          <span>{{ isArchived(convCtx.meta.id) ? '取消归档' : '归档' }}</span>
        </button>
        <button
          class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
          @click="onConvCtxAction('select')"
        >
          <Icon icon="lucide:square-check" :width="13" :height="13" class="text-ink-3" />
          <span>多选</span>
        </button>
        <div class="h-[1px] bg-line my-[3px] mx-[6px]" />
        <button
          class="w-full border-0 bg-transparent text-err text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-err-soft"
          @click="onConvCtxAction('delete')"
        >
          <DeleteOutlined class="text-[13px] text-err" />
          <span>删除对话</span>
        </button>
      </div>
    </Teleport>
  </aside>
</template>
