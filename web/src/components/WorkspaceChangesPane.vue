<script setup lang="ts">
import {
  CloseOutlined,
  DiffOutlined,
  FileTextOutlined,
} from "@antdv-next/icons";
import { Tooltip } from "antdv-next";
import { computed, nextTick, ref, watch } from "vue";
import { renderFileIcon } from "../fileIcons";
import { activeTranscript, openWorkspaceFile, store } from "../store";
import {
  buildUnifiedFileDiff,
  extractConversationDiffSnapshots,
  type FileDiffEntry,
  type TurnDiffSnapshot,
} from "../turnDiffs";

const props = defineProps<{
  cwd: string;
}>();

interface OpenedDiffTab {
  key: string; // `${turnId}::${displayPath}`
  turnId: string;
  displayPath: string;
}

const tabStripRef = ref<HTMLElement | null>(null);
const openedTabs = ref<OpenedDiffTab[]>([]);
const activeTabKey = ref<string | null>(null);

const snapshots = computed<TurnDiffSnapshot[]>(() => {
  const turns = activeTranscript.value?.turns ?? [];
  return extractConversationDiffSnapshots(turns, props.cwd);
});

const snapshotByTurn = computed(() => {
  const map = new Map<string, TurnDiffSnapshot>();
  for (const s of snapshots.value) map.set(s.turnId, s);
  return map;
});

function resolveEntry(tab: OpenedDiffTab): FileDiffEntry | null {
  const snap = snapshotByTurn.value.get(tab.turnId);
  if (!snap) return null;
  return snap.files.find((f) => f.displayPath === tab.displayPath) ?? null;
}

const resolvedTabs = computed(() => {
  const list: Array<{ key: string; turnId: string; entry: FileDiffEntry }> = [];
  for (const t of openedTabs.value) {
    const entry = resolveEntry(t);
    if (entry) list.push({ key: t.key, turnId: t.turnId, entry });
  }
  return list;
});

const activeTab = computed(() => {
  if (!activeTabKey.value) return null;
  return resolvedTabs.value.find((t) => t.key === activeTabKey.value) ?? null;
});

const activeUnifiedDiff = computed(() => {
  if (!activeTab.value) return null;
  return buildUnifiedFileDiff(activeTab.value.entry.patches, 3);
});

function scrollActiveTabIntoView() {
  void nextTick(() => {
    const strip = tabStripRef.value;
    const key = activeTabKey.value;
    if (!strip || !key) return;
    const el = strip.querySelector<HTMLElement>(`[data-diff-tab="${CSS.escape(key)}"]`);
    el?.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
}

function addOrFocusTab(turnId: string, displayPath: string) {
  const key = `${turnId}::${displayPath}`;
  if (!openedTabs.value.some((t) => t.key === key)) {
    openedTabs.value = [...openedTabs.value, { key, turnId, displayPath }];
  }
  activeTabKey.value = key;
  scrollActiveTabIntoView();
}

function closeDiffTab(key: string) {
  const idx = openedTabs.value.findIndex((t) => t.key === key);
  if (idx < 0) return;
  const next = openedTabs.value.filter((t) => t.key !== key);
  openedTabs.value = next;
  if (activeTabKey.value === key) {
    activeTabKey.value = next[idx]?.key ?? next[idx - 1]?.key ?? null;
  }
}

// Only open tabs explicitly requested by user clicks (from TurnDiffCard / ToolTimeline)
watch(
  () => store.workspaceChangeTarget,
  (target) => {
    if (!target) return;
    const snap =
      (target.turnId ? snapshotByTurn.value.get(target.turnId) : null) ??
      snapshots.value[snapshots.value.length - 1] ??
      null;
    if (!snap || snap.files.length === 0) return;

    if (target.filePath) {
      const matched = snap.files.find(
        (f) => f.path === target.filePath || f.displayPath === target.filePath,
      );
      if (matched) {
        addOrFocusTab(snap.turnId, matched.displayPath);
      }
      return;
    }

    // User clicked "查看变更" on a turn card: open all files of that turn and focus the first.
    let firstKey: string | null = null;
    const next = [...openedTabs.value];
    for (const f of snap.files) {
      const key = `${snap.turnId}::${f.displayPath}`;
      if (!firstKey) firstKey = key;
      if (!next.some((t) => t.key === key)) {
        next.push({ key, turnId: snap.turnId, displayPath: f.displayPath });
      }
    }
    openedTabs.value = next;
    if (firstKey) {
      activeTabKey.value = firstKey;
      scrollActiveTabIntoView();
    }
  },
  { immediate: true },
);

// Clear tabs when switching conversations
watch(
  () => store.activeId,
  () => {
    openedTabs.value = [];
    activeTabKey.value = null;
  },
);

function onTabStripWheel(e: WheelEvent) {
  const strip = tabStripRef.value;
  if (!strip || strip.scrollWidth <= strip.clientWidth) return;
  if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
    e.preventDefault();
    strip.scrollLeft += e.deltaY;
  }
}

function openOriginalFile(path: string) {
  openWorkspaceFile(path, props.cwd);
}
</script>

<template>
  <div class="flex-1 min-h-0 flex flex-col overflow-hidden">
    <!-- Empty state when user hasn't opened any diff tab (or closed all tabs) -->
    <div
      v-if="resolvedTabs.length === 0"
      class="flex-1 flex flex-col items-center justify-center gap-2 text-[12.5px] text-ink-3 p-6 text-center"
    >
      <DiffOutlined class="text-[22px] opacity-40" />
      <span>暂无打开的变更对比</span>
      <span class="text-[11.5px] opacity-75">点击对话中的文件改动卡片或标签，在此查看 Diff 快照</span>
    </div>

    <template v-else>
      <!-- Closable Diff Tabs Bar (exact 38px height to match editor tab bar) -->
      <div
        ref="tabStripRef"
        class="xc-float-tabs flex-none h-[38px] flex items-stretch overflow-x-auto overflow-y-hidden border-0 border-b border-solid border-line bg-surface-2 select-none"
        role="tablist"
        aria-label="已打开的变更文件标签"
        @wheel="onTabStripWheel"
      >
        <div
          v-for="tab in resolvedTabs"
          :key="tab.key"
          :data-diff-tab="tab.key"
          role="tab"
          :aria-selected="tab.key === activeTabKey"
          class="group/tab relative flex-none max-w-[220px] min-w-[96px] flex items-center gap-[6px] pl-[10px] pr-[6px] border-0 border-r border-solid border-line text-[12px] cursor-pointer transition-colors duration-120"
          :class="
            tab.key === activeTabKey
              ? 'bg-modal text-ink font-medium'
              : 'bg-transparent text-ink-3 hover:bg-hover hover:text-ink-2'
          "
          :title="tab.entry.displayPath"
          @click="activeTabKey = tab.key"
          @auxclick.middle.prevent.stop="closeDiffTab(tab.key)"
        >
          <component :is="renderFileIcon(tab.entry.displayPath, false, false, 13)" class="flex-none" />
          <span class="truncate leading-[18px]">{{ tab.entry.name }}</span>
          <span class="flex-none inline-flex items-center gap-1 text-[10.5px] font-mono ml-0.5">
            <span v-if="tab.entry.added > 0" class="text-diff-add-text">+{{ tab.entry.added }}</span>
            <span v-if="tab.entry.removed > 0" class="text-diff-del-text">-{{ tab.entry.removed }}</span>
          </span>
          <button
            type="button"
            class="ml-auto flex-none w-[17px] h-[17px] inline-grid place-items-center border-0 p-0 rounded-[4px] bg-transparent text-ink-3 cursor-pointer transition-colors duration-120 hover:bg-active hover:text-ink"
            :class="tab.key === activeTabKey ? 'opacity-70 hover:opacity-100' : 'opacity-0 group-hover/tab:opacity-100'"
            title="关闭标签"
            @click.stop="closeDiffTab(tab.key)"
          >
            <CloseOutlined class="text-[9px]" />
          </button>
          <span
            v-if="tab.key === activeTabKey"
            class="pointer-events-none absolute left-0 right-0 bottom-0 h-[2px] bg-ink rounded-t-[1px]"
          />
        </div>
      </div>

      <!-- Active File Unified Diff Body -->
      <div v-if="activeTab && activeUnifiedDiff" class="flex-1 min-h-0 flex flex-col overflow-hidden bg-modal">
        <!-- File Path Sub-header -->
        <div class="flex-none h-[34px] flex items-center justify-between gap-2 px-3 border-0 border-b border-solid border-line bg-modal">
          <div class="min-w-0 truncate text-[11.5px] font-mono" :title="activeTab.entry.displayPath">
            <span v-if="activeTab.entry.dir" class="text-ink-3">{{ activeTab.entry.dir }}</span>
            <span class="text-ink-2 font-medium">{{ activeTab.entry.name }}</span>
          </div>
          <div class="flex-none inline-flex items-center gap-2">
            <span class="text-[11px] font-mono inline-flex items-center gap-1.5">
              <span v-if="activeUnifiedDiff.added > 0" class="text-diff-add-text">+{{ activeUnifiedDiff.added }}</span>
              <span v-if="activeUnifiedDiff.removed > 0" class="text-diff-del-text">-{{ activeUnifiedDiff.removed }}</span>
            </span>
            <Tooltip title="打开原文件" :mouse-enter-delay="0.35">
              <button
                type="button"
                class="inline-flex items-center gap-1 h-[22px] px-2 rounded-[5px] border border-solid border-line bg-surface-2 text-[11px] text-ink-2 cursor-pointer transition-colors duration-120 hover:bg-hover hover:text-ink"
                @click="openOriginalFile(activeTab.entry.path)"
              >
                <FileTextOutlined class="text-[11px]" />
                <span>打开文件</span>
              </button>
            </Tooltip>
          </div>
        </div>

        <!-- Unified Scrollable Diff Lines -->
        <div class="flex-1 min-h-0 overflow-auto bg-code-bg py-1.5 font-mono text-[12px] leading-[1.55] selectable">
          <div
            v-for="(row, i) in activeUnifiedDiff.rows"
            :key="i"
            class="flex items-stretch min-w-max"
            :class="
              row.kind === 'hunk'
                ? 'bg-surface-2/85 text-ink-3 text-[11px] py-[3px] px-3 my-1 border-0 border-y border-solid border-line select-none'
                : row.kind === 'add'
                  ? 'bg-diff-add text-diff-add-text'
                  : row.kind === 'del'
                    ? 'bg-diff-del text-diff-del-text'
                    : 'text-ink-2'
            "
          >
            <template v-if="row.kind === 'hunk'">
              <span>{{ row.text }}</span>
            </template>
            <template v-else>
              <span class="flex-none w-[30px] pr-1.5 text-right text-[11px] text-ink-3/65 select-none">
                {{ row.oldNo ?? "" }}
              </span>
              <span class="flex-none w-[30px] pr-1.5 text-right text-[11px] text-ink-3/65 select-none">
                {{ row.newNo ?? "" }}
              </span>
              <span class="flex-none w-[16px] text-center opacity-75 select-none">
                {{ row.kind === "add" ? "+" : row.kind === "del" ? "-" : " " }}
              </span>
              <span class="flex-1 pr-4 whitespace-pre">{{ row.text || " " }}</span>
            </template>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
