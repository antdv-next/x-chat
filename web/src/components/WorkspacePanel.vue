<script setup lang="ts">
import {
  CheckOutlined,
  CloseOutlined,
  CodeOutlined,
  DeleteOutlined,
  DiffOutlined,
  DownOutlined,
  EditOutlined,
  ExportOutlined,
  FileAddOutlined,
  FileTextOutlined,
  FolderAddOutlined,
  FolderOpenOutlined,
  FolderOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
} from "@antdv-next/icons";
import { App, Dropdown, Input, Modal, Spin, Tooltip, Tree, message } from "antdv-next";
import { computed, defineAsyncComponent, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import type { VNodeChild } from "vue";
import { api, inApp } from "../api";
import { defineSkeletonAsyncComponent } from "../asyncComponent";
import { renderFileIcon } from "../fileIcons";
import { activeSpace, fileViewerMode, store } from "../store";
import type { WorkspaceNode } from "../types";
import {
  hasDirtyTabUnder,
  onEditorFileSaved,
  openEditorFile,
  reloadActiveCleanTab,
  syncEditorCwd,
  syncEditorDelete,
  syncEditorRename,
  useNativeEditorWindow,
  workspaceEditor,
} from "../workspaceEditor";

const FloatingCodeWindow = defineAsyncComponent(() => import("./FloatingCodeWindow.vue"));
const SpaceBotList = defineSkeletonAsyncComponent(() => import("./SpaceBotList.vue"), "panel");
const TerminalPane = defineSkeletonAsyncComponent(() => import("./TerminalPane.vue"), "panel");
const WorkspaceChangesPane = defineSkeletonAsyncComponent(() => import("./WorkspaceChangesPane.vue"), "panel");
const WorkspaceSearchPane = defineSkeletonAsyncComponent(() => import("./WorkspaceSearchPane.vue"), "panel");

const DirectoryTree = Tree.DirectoryTree;

interface TreeNodeItem {
  key: string;
  title: VNodeChild;
  isLeaf: boolean;
  icon: (props: { expanded?: boolean }) => VNodeChild;
  children?: TreeNodeItem[];
}

const props = defineProps<{
  open: boolean;
  cwd: string;
}>();

const emit = defineEmits<{ close: [] }>();

const { modal } = App.useApp();
const termPaneRef = ref<{ createTerminal: () => Promise<void> } | null>(null);
const treeContainerRef = ref<HTMLElement | null>(null);
const tree = ref<WorkspaceNode[]>([]);
const loadingTree = ref(false);
const treeError = ref("");
const filterText = ref("");
const selectedKeys = ref<string[]>([]);
const expandedKeys = ref<string[]>([]);

const activeEditorPath = computed(() =>
  useNativeEditorWindow.value ? workspaceEditor.remoteActivePath : workspaceEditor.activePath,
);

const isDockedMode = computed(() => fileViewerMode.value === "docked");
const showDockedEditor = computed(
  () => isDockedMode.value && store.workspaceTab === "files" && workspaceEditor.open && workspaceEditor.tabs.length > 0,
);
const isDockedSplit = showDockedEditor;

/** In docked split mode, allows collapsing/resizing the left Explorer/Search pane alongside the code editor. */
const dockedExplorerCollapsed = ref(false);
const dockedExplorerWidth = ref(
  Math.min(320, Math.max(144, Number(localStorage.getItem("x-chat.dockedExplorerWidth.v2")) || 180)),
);
const effectiveDockedExplorerWidth = computed(() => {
  const maxW = Math.min(320, Math.max(144, Math.floor(effectiveWidth.value * 0.44)));
  return Math.min(dockedExplorerWidth.value, maxW);
});
const resizingExplorer = ref(false);
let explorerStartX = 0;
let explorerStartW = 0;

function onExplorerResizeStart(e: PointerEvent) {
  e.preventDefault();
  resizingExplorer.value = true;
  explorerStartX = e.clientX;
  explorerStartW = effectiveDockedExplorerWidth.value;
  window.addEventListener("pointermove", onExplorerResizeMove);
  window.addEventListener("pointerup", onExplorerResizeEnd);
}

function onExplorerResizeMove(e: PointerEvent) {
  const delta = e.clientX - explorerStartX;
  const maxW = Math.min(320, Math.max(144, Math.floor(effectiveWidth.value * 0.44)));
  dockedExplorerWidth.value = Math.min(maxW, Math.max(144, Math.round(explorerStartW + delta)));
}

function onExplorerResizeEnd() {
  resizingExplorer.value = false;
  window.removeEventListener("pointermove", onExplorerResizeMove);
  window.removeEventListener("pointerup", onExplorerResizeEnd);
  try {
    localStorage.setItem("x-chat.dockedExplorerWidth.v2", String(dockedExplorerWidth.value));
  } catch {
    /* ignore quota errors */
  }
}

watch(activeEditorPath, (activePath) => {
  if (activePath) {
    selectedKeys.value = [activePath];
  }
});

const SPACE_META_HIDDEN = new Set(["sessions", "sessions.json", "transcript.json", "state.json", "workspace"]);

const canSwitchSpaceScope = computed(() => store.navMode === "space" && Boolean(activeSpace.value?.dir));
const isSpaceMetaScope = computed(() => canSwitchSpaceScope.value && store.spaceFileScope === "meta");
const filesCwd = computed(() => (isSpaceMetaScope.value ? activeSpace.value?.dir || "" : props.cwd));

const workspaceScopeLabel = computed(() => {
  if (store.navMode === "space" && activeSpace.value && !activeSpace.value.cwd) {
    return "独立工作区";
  }
  const parts = props.cwd.replace(/\\/g, "/").split("/").filter(Boolean);
  return parts[parts.length - 1] || props.cwd || "~";
});

const shortFolder = computed(() => (isSpaceMetaScope.value ? "空间资料" : workspaceScopeLabel.value));

const spaceScopeMenu = computed(() => {
  const cur = isSpaceMetaScope.value ? "meta" : "workspace";
  const makeLabel = (title: string, desc: string, active: boolean) =>
    h("div", { class: "flex items-center justify-between gap-3 min-w-[176px] py-[1px]" }, [
      h("div", { class: "flex flex-col min-w-0" }, [
        h("span", { class: ["text-[12px] leading-[1.3] truncate", active ? "text-ink fw-580" : "text-ink-2"] }, title),
        h("span", { class: "text-[10.5px] text-ink-3 font-mono truncate" }, desc),
      ]),
      active ? h(CheckOutlined, { class: "text-[11px] text-ink flex-none" }) : h("span", { class: "w-[11px] flex-none" }),
    ]);
  const wsTitle = activeSpace.value?.cwd ? "项目工作空间" : "空间独立工作区";
  const wsDesc = activeSpace.value?.cwd ? workspaceScopeLabel.value : "workspace/";
  return {
    items: [
      {
        key: "workspace",
        icon: h(FolderOutlined),
        label: makeLabel(wsTitle, wsDesc, cur === "workspace"),
      },
      {
        key: "meta",
        icon: h(FileTextOutlined),
        label: makeLabel("空间资料", "SOUL / MEMORY / outputs", cur === "meta"),
      },
    ],
    onClick: ({ key }: { key: string }) => {
      if (key === "workspace" || key === "meta") {
        store.spaceFileScope = key;
      }
    },
  };
});

const viewportWidth = ref(typeof window !== "undefined" ? window.innerWidth : 1200);
const availableMainWidth = computed(() => Math.max(320, viewportWidth.value - (store.sidebarCollapsed ? 0 : 262)));
const maxWorkspaceWidth = computed(() => {
  const avail = availableMainWidth.value;
  const minChat = Math.min(320, Math.floor(avail * 0.36));
  return Math.max(220, avail - minChat);
});
const effectiveWidth = computed(() => {
  const desired = isDockedSplit.value ? store.workspaceDockedWidth : store.workspaceWidth;
  return Math.min(desired, maxWorkspaceWidth.value);
});

function filterNodes(nodes: WorkspaceNode[], q: string): WorkspaceNode[] {
  const out: WorkspaceNode[] = [];
  for (const n of nodes) {
    const matchSelf = n.title.toLowerCase().includes(q);
    if (n.children) {
      const sub = matchSelf ? n.children : filterNodes(n.children, q);
      if (matchSelf || sub.length > 0) {
        out.push({ ...n, children: sub });
      }
    } else if (matchSelf) {
      out.push(n);
    }
  }
  return out;
}

function collectDirKeys(nodes: WorkspaceNode[], parentPath = "", out: string[] = []): string[] {
  for (const n of nodes) {
    const relPath = parentPath ? `${parentPath}/${n.path}` : n.path;
    if (Array.isArray(n.children)) {
      out.push(relPath);
      collectDirKeys(n.children, relPath, out);
    }
  }
  return out;
}

function decorateTreeNodes(nodes: WorkspaceNode[], parentPath = ""): TreeNodeItem[] {
  return nodes.map((n) => {
    const isDir = Array.isArray(n.children);
    const relPath = parentPath ? `${parentPath}/${n.path}` : n.path;
    const status = n.gitStatus;
    const title: VNodeChild = h(
      "span",
      {
        class: status ? ["ws-tree-label", `is-git-${status.toLowerCase()}`] : "ws-tree-label",
        title: relPath,
        "data-ws-path": relPath,
        "data-ws-dir": isDir ? "1" : undefined,
      },
      [
        h("span", { class: "ws-tree-name" }, n.title),
        status && !isDir ? h("span", { class: "ws-tree-git-tag" }, status) : null,
      ],
    );
    return {
      key: relPath,
      title,
      isLeaf: !isDir,
      icon: (nodeProps: { expanded?: boolean }) => renderFileIcon(relPath, isDir, Boolean(nodeProps?.expanded), 15),
      children: n.children ? decorateTreeNodes(n.children, relPath) : undefined,
    };
  });
}

const filteredRawTree = computed<WorkspaceNode[]>(() => {
  const q = filterText.value.trim().toLowerCase();
  return q ? filterNodes(tree.value, q) : tree.value;
});

const treeData = computed<TreeNodeItem[]>(() => decorateTreeNodes(filteredRawTree.value));

const effectiveExpandedKeys = computed<string[]>(() => {
  if (filterText.value.trim()) {
    return collectDirKeys(filteredRawTree.value);
  }
  return expandedKeys.value;
});

function onTreeExpand(keys: (string | number)[]) {
  if (filterText.value.trim()) return;
  expandedKeys.value = keys.map(String);
}

function onTreeNodeClick(_e: MouseEvent, node: { key?: string | number; isLeaf?: boolean }) {
  const relPath = String(node.key ?? "");
  if (!relPath || !node.isLeaf || !filesCwd.value) return;
  selectedKeys.value = [relPath];
  openEditorFile(filesCwd.value, relPath, { pin: false });
}

function onTreeNodeDblClick(_e: MouseEvent, node: { key?: string | number; isLeaf?: boolean }) {
  const relPath = String(node.key ?? "");
  if (!relPath || !node.isLeaf || !filesCwd.value) return;
  selectedKeys.value = [relPath];
  openEditorFile(filesCwd.value, relPath, { pin: true });
}

async function loadTree() {
  const targetCwd = filesCwd.value;
  const metaScope = isSpaceMetaScope.value;
  if (!targetCwd) {
    tree.value = [];
    return;
  }
  loadingTree.value = true;
  treeError.value = "";
  try {
    const nodes = await api.workspaceTree(targetCwd);
    if (filesCwd.value !== targetCwd) return;
    tree.value = metaScope ? nodes.filter((n) => !SPACE_META_HIDDEN.has(n.title)) : nodes;
  } catch (e) {
    if (filesCwd.value !== targetCwd) return;
    treeError.value = e instanceof Error ? e.message : String(e);
    tree.value = [];
  } finally {
    loadingTree.value = false;
  }
}

function treeHasPath(nodes: WorkspaceNode[], segments: string[]): boolean {
  let list: WorkspaceNode[] | undefined = nodes;
  for (let i = 0; i < segments.length; i++) {
    const hit: WorkspaceNode | undefined = list?.find((n) => n.path === segments[i] || n.title === segments[i]);
    if (!hit) return false;
    if (i === segments.length - 1) return true;
    list = hit.children;
  }
  return false;
}

function parentDirOf(relPath: string): string {
  const idx = relPath.lastIndexOf("/");
  return idx >= 0 ? relPath.slice(0, idx) : "";
}

function expandAncestors(relPath: string, includeSelf = false) {
  const segs = relPath.split("/").filter(Boolean);
  const limit = includeSelf ? segs.length : segs.length - 1;
  if (limit <= 0) return;
  const merged = new Set(expandedKeys.value);
  for (let i = 0; i < limit; i++) {
    merged.add(segs.slice(0, i + 1).join("/"));
  }
  expandedKeys.value = Array.from(merged);
}

async function revealInTree(segments: string[]) {
  if (!segments.length) return;
  filterText.value = "";
  const rel = segments.join("/");
  expandAncestors(rel, false);
  selectedKeys.value = [rel];
  if (filesCwd.value && !loadingTree.value && !treeHasPath(tree.value, segments)) {
    await loadTree();
  }
  await nextTick();
  const el = treeContainerRef.value?.querySelector<HTMLElement>(`[data-ws-path="${CSS.escape(rel)}"]`);
  el?.scrollIntoView({ block: "nearest" });
}

watch(
  () => store.workspaceReveal,
  (req) => {
    if (!req?.path.length) return;
    const segments = req.path;
    store.workspaceReveal = null;
    void revealInTree(segments);
  },
  { immediate: true },
);

watch(
  () => [props.open, filesCwd.value, store.workspaceTab] as const,
  ([open, cwd, tab], prev) => {
    const cwdChanged = prev && prev[1] !== cwd;
    if (cwdChanged) {
      closeFileCtx();
      syncEditorCwd(cwd);
      selectedKeys.value = [];
      expandedKeys.value = [];
      filterText.value = "";
      tree.value = [];
    }
    if (open && tab === "files" && (cwdChanged || tree.value.length === 0)) {
      void loadTree();
    }
  },
  { immediate: true },
);

// Context menu & file mutations
type FileCtxAction =
  | "newFile"
  | "newFolder"
  | "rename"
  | "delete"
  | "copyPath"
  | "copyName"
  | "reveal"
  | "openExternal"
  | "refresh";

const fileCtx = ref<{ open: boolean; x: number; y: number; relPath: string; isDir: boolean }>({
  open: false,
  x: 0,
  y: 0,
  relPath: "",
  isDir: false,
});

type EntryModalMode = "newFile" | "newFolder" | "rename";
const entryModal = ref<{
  open: boolean;
  mode: EntryModalMode;
  parentDir: string;
  targetRelPath: string;
  targetIsDir: boolean;
  value: string;
  submitting: boolean;
}>({
  open: false,
  mode: "newFile",
  parentDir: "",
  targetRelPath: "",
  targetIsDir: false,
  value: "",
  submitting: false,
});
const entryInputRef = ref<{ focus?: () => void; input?: HTMLInputElement } | null>(null);

const entryModalTitle = computed(() => {
  if (entryModal.value.mode === "newFile") return "新建文件";
  if (entryModal.value.mode === "newFolder") return "新建文件夹";
  return entryModal.value.targetIsDir ? "重命名文件夹" : "重命名文件";
});

const entryModalPlaceholder = computed(() => {
  if (entryModal.value.mode === "newFile") return "例如 index.ts 或 sub/file.ts";
  if (entryModal.value.mode === "newFolder") return "例如 components 或 a/b";
  return "输入新名称";
});

function openEntryModal(mode: EntryModalMode, relPath: string, isDir: boolean) {
  const parentDir = mode === "rename" ? parentDirOf(relPath) : isDir ? relPath : parentDirOf(relPath);
  const initial = mode === "rename" ? relPath.split("/").pop() || relPath : "";
  entryModal.value = {
    open: true,
    mode,
    parentDir,
    targetRelPath: relPath,
    targetIsDir: isDir,
    value: initial,
    submitting: false,
  };
  void nextTick(() => {
    const el = entryInputRef.value?.input;
    if (el) {
      el.focus();
      if (mode === "rename") {
        const dot = !isDir ? initial.lastIndexOf(".") : -1;
        el.setSelectionRange(0, dot > 0 ? dot : initial.length);
      }
    } else {
      entryInputRef.value?.focus?.();
    }
  });
}

function normalizeEntryInput(raw: string, allowNested: boolean): string | null {
  const cleaned = raw.trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
  if (!cleaned) {
    message.warning("名称不能为空");
    return null;
  }
  const segs = cleaned.split("/");
  if (!allowNested && segs.length > 1) {
    message.warning("名称不能包含路径分隔符 /");
    return null;
  }
  for (const seg of segs) {
    if (!seg || seg === "." || seg === "..") {
      message.warning("名称包含无效路径段");
      return null;
    }
    if (seg === ".git") {
      message.warning("不允许使用 .git 作为名称");
      return null;
    }
  }
  return segs.join("/");
}

async function submitEntryModal() {
  const m = entryModal.value;
  const cwd = filesCwd.value;
  if (!m.open || m.submitting || !cwd) return;
  const allowNested = m.mode !== "rename";
  const normInput = normalizeEntryInput(m.value, allowNested);
  if (!normInput) return;

  const nextRel = m.parentDir ? `${m.parentDir}/${normInput}` : normInput;
  if (m.mode === "rename" && nextRel === m.targetRelPath) {
    m.open = false;
    return;
  }

  m.submitting = true;
  try {
    if (m.mode === "newFile" || m.mode === "newFolder") {
      const isDir = m.mode === "newFolder";
      await api.workspaceCreate(cwd, nextRel, isDir);
      m.open = false;
      if (filesCwd.value !== cwd) return;
      await loadTree();
      if (filesCwd.value !== cwd) return;
      expandAncestors(nextRel, isDir);
      if (!isDir) {
        selectedKeys.value = [nextRel];
        openEditorFile(cwd, nextRel, { pin: true });
      }
      message.success(isDir ? `已新建文件夹 ${normInput}` : `已新建文件 ${normInput}`);
      return;
    }

    // Rename
    const oldRel = m.targetRelPath;
    if (hasDirtyTabUnder(oldRel)) {
      message.warning("请先保存已打开文件的更改再重命名");
      return;
    }
    await api.workspaceRename(cwd, oldRel, nextRel);
    m.open = false;
    if (filesCwd.value !== cwd) return;

    const oldPrefix = `${oldRel}/`;
    expandedKeys.value = expandedKeys.value.map((p) => {
      if (p === oldRel) return nextRel;
      if (p.startsWith(oldPrefix)) return `${nextRel}/${p.slice(oldPrefix.length)}`;
      return p;
    });
    selectedKeys.value = selectedKeys.value.map((p) => {
      if (p === oldRel) return nextRel;
      if (p.startsWith(oldPrefix)) return `${nextRel}/${p.slice(oldPrefix.length)}`;
      return p;
    });
    syncEditorRename(oldRel, nextRel);

    await loadTree();
    message.success(`已重命名为 ${normInput}`);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    m.submitting = false;
  }
}

function confirmDeleteEntry(relPath: string, isDir: boolean) {
  const cwd = filesCwd.value;
  if (!cwd || !relPath) return;
  modal.confirm({
    centered: true,
    title: isDir ? "删除文件夹？" : "删除文件？",
    content: isDir
      ? `确定永久删除文件夹「${relPath}」及其所有子文件吗？此操作无法撤销。`
      : `确定永久删除文件「${relPath}」吗？此操作无法撤销。`,
    okText: "删除",
    cancelText: "取消",
    okButtonProps: { danger: true },
    onOk: async () => {
      try {
        await api.workspaceDelete(cwd, relPath);
        if (filesCwd.value !== cwd) return;
        const prefix = `${relPath}/`;
        selectedKeys.value = selectedKeys.value.filter((p) => p !== relPath && !p.startsWith(prefix));
        expandedKeys.value = expandedKeys.value.filter((p) => p !== relPath && !p.startsWith(prefix));
        syncEditorDelete(relPath);
        await loadTree();
        message.success(`已删除 ${relPath.split("/").pop() || relPath}`);
      } catch (e) {
        message.error(e instanceof Error ? e.message : String(e));
      }
    },
  });
}

function closeFileCtx() {
  if (fileCtx.value.open) fileCtx.value.open = false;
}

function findWorkspaceNode(relPath: string): WorkspaceNode | null {
  let list: WorkspaceNode[] | undefined = tree.value;
  let found: WorkspaceNode | undefined;
  for (const seg of relPath.split("/").filter(Boolean)) {
    found = list?.find((n) => n.path === seg || n.title === seg);
    if (!found) return null;
    list = found.children;
  }
  return found ?? null;
}

function onTreeContextMenu(e: MouseEvent) {
  if (e.shiftKey) return;
  const target = e.target as HTMLElement | null;
  const row = target?.closest<HTMLElement>(".ant-tree-treenode, [role='treeitem']");
  const pathEl =
    target?.closest<HTMLElement>("[data-ws-path]") ??
    row?.querySelector<HTMLElement>("[data-ws-path]");
  const relPath = pathEl?.dataset.wsPath ?? "";
  e.preventDefault();
  e.stopPropagation();
  const isDir = !relPath || pathEl?.dataset.wsDir === "1" || Boolean(findWorkspaceNode(relPath)?.children);
  const actionCount = relPath ? 7 + (inApp ? 1 : 0) + (isDir ? 0 : 1) : 3;
  fileCtx.value = {
    open: true,
    x: Math.max(8, Math.min(e.clientX, window.innerWidth - 168 - 8)),
    y: Math.max(8, Math.min(e.clientY, window.innerHeight - (actionCount * 32 + 32) - 8)),
    relPath,
    isDir,
  };
}

function onFileCtxKeydown(e: KeyboardEvent) {
  if (e.key === "Escape") closeFileCtx();
}

async function onFileCtxAction(action: FileCtxAction) {
  const { relPath, isDir } = fileCtx.value;
  closeFileCtx();

  if (action === "newFile" || action === "newFolder") {
    openEntryModal(action, relPath, isDir);
    return;
  }

  if (action === "refresh") {
    void refreshFiles();
    return;
  }

  if (!relPath) return;

  if (action === "rename") {
    if (hasDirtyTabUnder(relPath)) {
      message.warning("请先保存已打开文件的更改再重命名");
      return;
    }
    openEntryModal("rename", relPath, isDir);
    return;
  }

  if (action === "delete") {
    confirmDeleteEntry(relPath, isDir);
    return;
  }

  if (action === "copyPath" || action === "copyName") {
    const text = action === "copyPath" ? relPath : relPath.split("/").pop() || relPath;
    try {
      await navigator.clipboard.writeText(text);
      message.success(action === "copyPath" ? "已复制相对路径" : "已复制文件名");
    } catch {
      message.error("复制失败");
    }
    return;
  }

  if (action === "reveal") {
    const base = filesCwd.value.replace(/\\/g, "/").replace(/\/+$/, "");
    const abs = base ? `${base}/${relPath}` : relPath;
    try {
      await api.reveal(abs);
    } catch (e) {
      message.error(e instanceof Error ? e.message : String(e));
    }
    return;
  }

  if (action === "openExternal") {
    try {
      if (inApp) {
        await api.openLink(relPath, filesCwd.value);
      } else {
        const info = await api.workspaceFileInfo(filesCwd.value, relPath);
        if (info.url) window.open(info.url, "_blank", "noopener");
      }
    } catch (e) {
      message.error(e instanceof Error ? e.message : String(e));
    }
  }
}

async function onNewTerminal() {
  store.workspaceTab = "terminal";
  await termPaneRef.value?.createTerminal();
}

// Only animate width/opacity during explicit open/close or compact<->split toggles — never while dragging or resizing window.
const animating = ref(false);
const openCloseAnimating = ref(false);
let animTimer: ReturnType<typeof setTimeout> | null = null;

function triggerWidthAnimation(isOpenClose: boolean) {
  if (resizing.value) return;
  animating.value = true;
  if (isOpenClose) openCloseAnimating.value = true;
  if (animTimer) clearTimeout(animTimer);
  animTimer = setTimeout(() => {
    animating.value = false;
    openCloseAnimating.value = false;
    animTimer = null;
  }, 260);
}

watch(
  () => props.open,
  () => triggerWidthAnimation(true),
);

watch(isDockedSplit, () => {
  if (!props.open) return;
  triggerWidthAnimation(false);
});

// Drag-to-resize left edge
const resizing = ref(false);
let startX = 0;
let startW = 0;

function onResizeStart(e: PointerEvent) {
  e.preventDefault();
  if (animTimer) {
    clearTimeout(animTimer);
    animTimer = null;
  }
  animating.value = false;
  openCloseAnimating.value = false;
  resizing.value = true;
  startX = e.clientX;
  startW = effectiveWidth.value;
  window.addEventListener("pointermove", onResizeMove);
  window.addEventListener("pointerup", onResizeEnd);
}

function onResizeMove(e: PointerEvent) {
  const delta = startX - e.clientX;
  const maxW = Math.min(1100, maxWorkspaceWidth.value);
  const minW = Math.min(isDockedSplit.value ? 360 : 220, maxW);
  const next = Math.min(maxW, Math.max(minW, startW + delta));
  if (isDockedSplit.value) {
    store.workspaceDockedWidth = next;
  } else {
    store.workspaceWidth = next;
  }
}

function onResizeEnd() {
  resizing.value = false;
  window.removeEventListener("pointermove", onResizeMove);
  window.removeEventListener("pointerup", onResizeEnd);
}

function onWindowResize() {
  viewportWidth.value = window.innerWidth;
}

let unsubSaved: (() => void) | null = null;

onMounted(() => {
  window.addEventListener("resize", onWindowResize);
  window.addEventListener("pointerdown", closeFileCtx);
  window.addEventListener("blur", closeFileCtx);
  window.addEventListener("keydown", onFileCtxKeydown);
  unsubSaved = onEditorFileSaved((savedCwd) => {
    if (savedCwd === filesCwd.value && props.open && store.workspaceTab === "files") {
      void loadTree();
    }
  });
});

onBeforeUnmount(() => {
  if (animTimer) clearTimeout(animTimer);
  unsubSaved?.();
  window.removeEventListener("resize", onWindowResize);
  window.removeEventListener("pointermove", onResizeMove);
  window.removeEventListener("pointerup", onResizeEnd);
  window.removeEventListener("pointermove", onExplorerResizeMove);
  window.removeEventListener("pointerup", onExplorerResizeEnd);
  window.removeEventListener("pointerdown", closeFileCtx);
  window.removeEventListener("blur", closeFileCtx);
  window.removeEventListener("keydown", onFileCtxKeydown);
});

async function refreshFiles() {
  await loadTree();
  reloadActiveCleanTab();
  if (!treeError.value) message.success("已刷新文件列表");
}
</script>

<template>
  <aside
    class="xc-workspace-slot flex-none h-full min-h-0 relative overflow-hidden glass border-0 border-l border-solid z-8"
    :class="[
      resizing ? 'select-none transition-none' : '',
      animating
        ? props.open
          ? 'transition-[width,background-color,border-color,opacity] ease-xc duration-240'
          : 'transition-[width,background-color,border-color,opacity] ease-xc duration-220'
        : 'transition-none',
      props.open
        ? 'is-open bg-sidebar border-l-line opacity-100'
        : 'bg-transparent border-l-transparent opacity-0 pointer-events-none',
    ]"
    :style="{ width: props.open ? `${effectiveWidth}px` : '0px' }"
  >
    <div
      class="xc-workspace-inner w-full h-full min-h-0 flex flex-col relative"
      :style="openCloseAnimating || !props.open ? { width: `${effectiveWidth}px` } : undefined"
    >
      <div
        v-if="props.open"
        class="hidden md:block group/resizer absolute top-0 bottom-0 -left-[3px] w-[6px] cursor-col-resize z-20"
        title="拖动调整宽度"
        @pointerdown="onResizeStart"
      >
        <span
          class="absolute top-0 bottom-0 left-[2px] w-[2px] transition-colors duration-140"
          :class="resizing ? 'bg-line-strong' : 'bg-transparent group-hover/resizer:bg-line-strong'"
        />
      </div>

      <header class="flex-none h-titlebar flex items-center justify-between gap-1.5 pl-3 pr-2 border-0 border-b border-solid border-line">
        <div class="inline-flex items-stretch gap-2.5 h-full flex-none" role="tablist" aria-label="工作区视图">
          <button
            v-if="store.navMode === 'space'"
            type="button"
            role="tab"
            class="relative inline-flex items-center gap-1 h-full px-[2px] border-0 bg-transparent text-[12px] whitespace-nowrap cursor-pointer transition-colors duration-160 ease-xc"
            :class="store.workspaceTab === 'bots' ? 'text-ink fw-580' : 'text-ink-3 font-medium hover:text-ink-2'"
            :aria-selected="store.workspaceTab === 'bots'"
            @click="store.workspaceTab = 'bots'"
          >
            <RobotOutlined />
            <span>Bot</span>
            <span
              class="absolute left-0 right-0 -bottom-[1px] h-[2px] rounded-t-[2px] bg-ink transition-all duration-160 ease-xc"
              :class="store.workspaceTab === 'bots' ? 'opacity-100 scale-x-100' : 'opacity-0 scale-x-50'"
            />
          </button>
          <button
            type="button"
            role="tab"
            class="relative inline-flex items-center gap-1 h-full px-[2px] border-0 bg-transparent text-[12px] whitespace-nowrap cursor-pointer transition-colors duration-160 ease-xc"
            :class="store.workspaceTab === 'files' ? 'text-ink fw-580' : 'text-ink-3 font-medium hover:text-ink-2'"
            :aria-selected="store.workspaceTab === 'files'"
            @click="store.workspaceTab = 'files'"
          >
            <FolderOutlined />
            <span>文件</span>
            <span
              class="absolute left-0 right-0 -bottom-[1px] h-[2px] rounded-t-[2px] bg-ink transition-all duration-160 ease-xc"
              :class="store.workspaceTab === 'files' ? 'opacity-100 scale-x-100' : 'opacity-0 scale-x-50'"
            />
          </button>
          <button
            type="button"
            role="tab"
            class="relative inline-flex items-center gap-1 h-full px-[2px] border-0 bg-transparent text-[12px] whitespace-nowrap cursor-pointer transition-colors duration-160 ease-xc"
            :class="store.workspaceTab === 'changes' ? 'text-ink fw-580' : 'text-ink-3 font-medium hover:text-ink-2'"
            :aria-selected="store.workspaceTab === 'changes'"
            @click="store.workspaceTab = 'changes'"
          >
            <DiffOutlined />
            <span>变更</span>
            <span
              class="absolute left-0 right-0 -bottom-[1px] h-[2px] rounded-t-[2px] bg-ink transition-all duration-160 ease-xc"
              :class="store.workspaceTab === 'changes' ? 'opacity-100 scale-x-100' : 'opacity-0 scale-x-50'"
            />
          </button>
          <button
            type="button"
            role="tab"
            class="relative inline-flex items-center gap-1 h-full px-[2px] border-0 bg-transparent text-[12px] whitespace-nowrap cursor-pointer transition-colors duration-160 ease-xc"
            :class="store.workspaceTab === 'terminal' ? 'text-ink fw-580' : 'text-ink-3 font-medium hover:text-ink-2'"
            :aria-selected="store.workspaceTab === 'terminal'"
            @click="store.workspaceTab = 'terminal'"
          >
            <CodeOutlined />
            <span>终端</span>
            <span
              class="absolute left-0 right-0 -bottom-[1px] h-[2px] rounded-t-[2px] bg-ink transition-all duration-160 ease-xc"
              :class="store.workspaceTab === 'terminal' ? 'opacity-100 scale-x-100' : 'opacity-0 scale-x-50'"
            />
          </button>
        </div>

        <div class="inline-flex items-center gap-[2px] flex-none">
          <Tooltip v-if="store.workspaceTab === 'files'" title="刷新目录" :mouse-enter-delay="0.35">
            <button
              type="button"
              class="inline-grid place-items-center w-[26px] h-[26px] border-0 p-0 rounded-[7px] bg-transparent text-ink-3 cursor-pointer text-[13px] transition-colors duration-120 hover:not-disabled:bg-hover hover:not-disabled:text-ink disabled:opacity-45 disabled:cursor-not-allowed"
              :disabled="loadingTree || !filesCwd"
              @click="refreshFiles"
            >
              <ReloadOutlined :spin="loadingTree" />
            </button>
          </Tooltip>
          <Tooltip v-else-if="store.workspaceTab === 'terminal'" title="新建终端" :mouse-enter-delay="0.35">
            <button
              type="button"
              class="inline-grid place-items-center w-[26px] h-[26px] border-0 p-0 rounded-[7px] bg-transparent text-ink-3 cursor-pointer text-[13px] transition-colors duration-120 hover:bg-hover hover:text-ink"
              @click="onNewTerminal"
            >
              <PlusOutlined />
            </button>
          </Tooltip>
          <Tooltip title="收起面板" :mouse-enter-delay="0.35">
            <button
              type="button"
              class="inline-grid place-items-center w-[26px] h-[26px] border-0 p-0 rounded-[7px] bg-transparent text-ink-3 cursor-pointer text-[13px] transition-colors duration-120 hover:bg-hover hover:text-ink"
              @click="emit('close')"
            >
              <CloseOutlined />
            </button>
          </Tooltip>
        </div>
      </header>

      <div class="flex-1 min-h-0 flex flex-col">
        <!-- Bots Tab (space mode only) -->
        <div v-show="store.navMode === 'space' && store.workspaceTab === 'bots'" class="flex-1 min-h-0 flex flex-col">
          <SpaceBotList />
        </div>

        <!-- Files Tab (Split layout in docked mode: Explorer/Search sidebar + Code Editor / Empty state side-by-side) -->
        <div v-show="store.workspaceTab === 'files'" class="flex-1 min-h-0 flex flex-col">
          <div
            v-if="!filesCwd"
            class="flex-1 flex flex-col items-center justify-center gap-2 text-[12.5px] text-ink-3 p-6 text-center"
          >
            <FolderOutlined class="text-[20px] opacity-45" />
            <span>当前对话未指定工作目录</span>
          </div>
          <div v-else class="flex-1 min-h-0 flex flex-row overflow-hidden">
            <!-- Left Explorer & Content Search Column -->
            <div
              v-show="!isDockedSplit || !dockedExplorerCollapsed"
              class="min-h-0 flex flex-col overflow-hidden relative"
              :class="
                isDockedSplit
                  ? 'flex-none border-0 border-r border-solid border-line bg-surface-2/35'
                  : 'flex-1 min-w-0'
              "
              :style="isDockedSplit ? { width: `${effectiveDockedExplorerWidth}px` } : undefined"
            >
              <!-- Exact 38px Header aligned with Editor Tab Bar: Left-aligned Icon-only Mode Switcher -->
              <div class="flex-none h-[38px] flex items-center justify-between gap-2 px-2 border-0 border-b border-solid border-line bg-surface-2">
                <div class="inline-flex items-center gap-1 flex-none" role="tablist" aria-label="文件面板模式">
                  <Tooltip title="文件树" :mouse-enter-delay="0.35">
                    <button
                      type="button"
                      role="tab"
                      :aria-selected="store.workspaceFileMode === 'tree'"
                      class="inline-grid place-items-center w-[26px] h-[26px] border-0 p-0 rounded-[6px] text-[13px] cursor-pointer transition-colors duration-140"
                      :class="
                        store.workspaceFileMode === 'tree'
                          ? 'bg-active text-ink'
                          : 'bg-transparent text-ink-3 hover:bg-hover hover:text-ink'
                      "
                      @click="store.workspaceFileMode = 'tree'"
                    >
                      <FolderOutlined />
                    </button>
                  </Tooltip>
                  <Tooltip title="内容查找 (⇧⌘F)" :mouse-enter-delay="0.35">
                    <button
                      type="button"
                      role="tab"
                      :aria-selected="store.workspaceFileMode === 'search'"
                      class="inline-grid place-items-center w-[26px] h-[26px] border-0 p-0 rounded-[6px] text-[13px] cursor-pointer transition-colors duration-140"
                      :class="
                        store.workspaceFileMode === 'search'
                          ? 'bg-active text-ink'
                          : 'bg-transparent text-ink-3 hover:bg-hover hover:text-ink'
                      "
                      @click="store.workspaceFileMode = 'search'"
                    >
                      <SearchOutlined />
                    </button>
                  </Tooltip>
                </div>
                <Dropdown
                  v-if="canSwitchSpaceScope"
                  :menu="spaceScopeMenu"
                  :trigger="['click']"
                  placement="bottomRight"
                >
                  <Tooltip :title="filesCwd" :mouse-enter-delay="0.35">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 min-w-0 max-w-[140px] h-[24px] px-1.5 rounded-[6px] border-0 bg-transparent text-[11px] font-mono text-ink-2 cursor-pointer transition-colors duration-140 hover:bg-hover hover:text-ink"
                      aria-label="切换文件目录视角"
                    >
                      <span class="truncate">{{ shortFolder }}</span>
                      <DownOutlined class="text-[9px] text-ink-3 flex-none" />
                    </button>
                  </Tooltip>
                </Dropdown>
                <Tooltip v-else-if="filesCwd" :title="filesCwd" :mouse-enter-delay="0.35">
                  <span class="min-w-0 truncate text-[11px] font-mono text-ink-3 px-1">
                    {{ shortFolder }}
                  </span>
                </Tooltip>
              </div>

              <!-- Explorer Tree Sub-view -->
              <div v-show="store.workspaceFileMode === 'tree'" class="flex-1 min-h-0 flex flex-col overflow-hidden">
                <div class="flex-none h-[34px] flex items-center gap-[6px] px-2.5 border-0 border-b border-solid border-line bg-modal">
                  <SearchOutlined class="text-[11.5px] text-ink-3 flex-none" />
                  <input
                    v-model="filterText"
                    type="text"
                    class="flex-1 min-w-0 border-0 outline-none bg-transparent text-ink text-[12px] leading-[18px] placeholder:text-ink-3 focus-visible:shadow-none"
                    placeholder="过滤文件名…"
                    @keydown.esc="filterText = ''"
                  />
                  <button
                    v-if="filterText"
                    type="button"
                    class="inline-grid place-items-center w-4 h-4 border-0 p-0 rounded-full bg-hover text-ink-3 text-[9px] cursor-pointer hover:bg-active hover:text-ink"
                    @click="filterText = ''"
                  >
                    <CloseOutlined />
                  </button>
                </div>

                <div v-if="treeError" class="flex-1 flex flex-col items-center justify-center gap-2 text-[12.5px] text-err p-6 text-center">
                  {{ treeError }}
                </div>
                <div v-else-if="loadingTree && tree.length === 0" class="flex-1 flex flex-col items-center justify-center gap-2 text-[12.5px] text-ink-3 p-6 text-center">
                  <Spin size="small" />
                  <span>正在读取项目文件…</span>
                </div>
                <div
                  v-else-if="treeData.length === 0"
                  class="flex-1 flex flex-col items-center justify-center gap-2 text-[12px] text-ink-3 p-6 text-center"
                >
                  <span>{{ filterText.trim() ? "没有匹配的文件名" : "当前目录为空" }}</span>
                </div>
                <div
                  v-else
                  ref="treeContainerRef"
                  class="xc-ws-tree flex-1 min-h-0 overflow-y-auto overflow-x-hidden"
                  @contextmenu="onTreeContextMenu"
                >
                  <DirectoryTree
                    :tree-data="treeData"
                    :expanded-keys="effectiveExpandedKeys"
                    :selected-keys="selectedKeys"
                    :show-icon="true"
                    :block-node="true"
                    expand-action="click"
                    @expand="onTreeExpand"
                    @click="onTreeNodeClick"
                    @dblclick="onTreeNodeDblClick"
                  />
                </div>
              </div>

              <!-- Content Search Sub-view (kept mounted with v-show so query & results persist) -->
              <div v-show="store.workspaceFileMode === 'search'" class="flex-1 min-h-0 flex flex-col overflow-hidden">
                <WorkspaceSearchPane
                  :cwd="filesCwd"
                  :active="props.open && store.workspaceTab === 'files' && store.workspaceFileMode === 'search' && (!isDockedSplit || !dockedExplorerCollapsed)"
                />
              </div>

              <!-- Inner Drag Handle between Explorer and Docked Editor -->
              <div
                v-if="isDockedSplit"
                class="group/exrz absolute top-0 bottom-0 -right-[3px] w-[6px] cursor-col-resize z-20"
                title="拖动调整文件树宽度"
                @pointerdown="onExplorerResizeStart"
              >
                <span
                  class="absolute top-0 bottom-0 left-[2px] w-[2px] transition-colors duration-140"
                  :class="resizingExplorer ? 'bg-line-strong' : 'bg-transparent group-hover/exrz:bg-line-strong'"
                />
              </div>
            </div>

            <!-- Right Docked Code Editor Column (only mounted when a file is open in docked mode) -->
            <div
              v-if="showDockedEditor"
              class="flex-1 min-w-0 min-h-0 flex flex-col overflow-hidden bg-modal"
              :class="{ 'pointer-events-none select-none': resizingExplorer }"
            >
              <FloatingCodeWindow
                docked
                :explorer-collapsed="dockedExplorerCollapsed"
                @toggle-explorer="dockedExplorerCollapsed = !dockedExplorerCollapsed"
              />
            </div>
          </div>
        </div>

        <!-- Changes Tab (Turn Diff Snapshots) -->
        <div v-show="store.workspaceTab === 'changes'" class="flex-1 min-h-0 flex flex-col">
          <WorkspaceChangesPane :cwd="props.cwd" />
        </div>

        <!-- Terminal Tab (kept mounted with v-show so running processes stay alive) -->
        <div v-show="store.workspaceTab === 'terminal'" class="flex-1 min-h-0 flex flex-col">
          <TerminalPane
            ref="termPaneRef"
            :cwd="props.cwd"
            :visible="props.open && store.workspaceTab === 'terminal'"
          />
        </div>
      </div>

      <Teleport to="body">
        <div
          v-if="fileCtx.open"
          class="fixed z-[2100] min-w-[156px] p-[5px] rounded-[11px] bg-surface-strong glass border border-solid border-line-strong shadow-pop flex flex-col gap-[2px] select-none"
          :style="{ left: `${fileCtx.x}px`, top: `${fileCtx.y}px` }"
          @pointerdown.stop
          @contextmenu.prevent.stop
        >
          <button
            type="button"
            class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
            @click="onFileCtxAction('newFile')"
          >
            <FileAddOutlined class="text-[13px] text-ink-3" />
            <span>新建文件</span>
          </button>
          <button
            type="button"
            class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
            @click="onFileCtxAction('newFolder')"
          >
            <FolderAddOutlined class="text-[13px] text-ink-3" />
            <span>新建文件夹</span>
          </button>
          <template v-if="fileCtx.relPath">
            <div class="h-[1px] bg-line my-[3px] mx-[6px]" />
            <button
              type="button"
              class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
              @click="onFileCtxAction('rename')"
            >
              <EditOutlined class="text-[13px] text-ink-3" />
              <span>重命名</span>
            </button>
            <button
              type="button"
              class="w-full border-0 bg-transparent text-err text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-err-soft"
              @click="onFileCtxAction('delete')"
            >
              <DeleteOutlined class="text-[13px]" />
              <span>删除</span>
            </button>
            <div class="h-[1px] bg-line my-[3px] mx-[6px]" />
            <button
              type="button"
              class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
              @click="onFileCtxAction('copyPath')"
            >
              <LinkOutlined class="text-[13px] text-ink-3" />
              <span>复制相对路径</span>
            </button>
            <button
              type="button"
              class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
              @click="onFileCtxAction('copyName')"
            >
              <FileTextOutlined class="text-[13px] text-ink-3" />
              <span>复制文件名</span>
            </button>
            <button
              v-if="inApp"
              type="button"
              class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
              @click="onFileCtxAction('reveal')"
            >
              <FolderOpenOutlined class="text-[13px] text-ink-3" />
              <span>在访达中显示</span>
            </button>
            <button
              v-if="!fileCtx.isDir"
              type="button"
              class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
              @click="onFileCtxAction('openExternal')"
            >
              <ExportOutlined class="text-[13px] text-ink-3" />
              <span>{{ inApp ? "用默认程序打开" : "在新标签页打开" }}</span>
            </button>
          </template>
          <div class="h-[1px] bg-line my-[3px] mx-[6px]" />
          <button
            type="button"
            class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer inline-flex items-center gap-2 transition-colors duration-120 hover:bg-hover"
            @click="onFileCtxAction('refresh')"
          >
            <ReloadOutlined class="text-[13px] text-ink-3" />
            <span>刷新目录</span>
          </button>
        </div>
      </Teleport>

      <Modal
        :open="entryModal.open"
        :title="entryModalTitle"
        :width="380"
        :confirm-loading="entryModal.submitting"
        ok-text="确定"
        cancel-text="取消"
        centered
        @ok="submitEntryModal"
        @cancel="entryModal.open = false"
      >
        <div class="flex flex-col gap-2 pt-1">
          <div class="text-[11.5px] text-ink-3 font-mono truncate" :title="entryModal.parentDir || shortFolder">
            位置：{{ entryModal.parentDir ? `${shortFolder}/${entryModal.parentDir}` : shortFolder }}
          </div>
          <Input
            ref="entryInputRef"
            v-model:value="entryModal.value"
            :placeholder="entryModalPlaceholder"
            :disabled="entryModal.submitting"
            @press-enter="submitEntryModal"
          />
        </div>
      </Modal>
    </div>
  </aside>
</template>
