<script setup lang="ts">
import {
  BranchesOutlined,
  BulbOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  CodeOutlined,
  DeleteOutlined,
  EditOutlined,
  FileTextOutlined,
  GlobalOutlined,
  LoadingOutlined,
  SearchOutlined,
  ToolOutlined,
} from "@antdv-next/icons";
import { Think } from "@antdv-next/x";
import { message } from "antdv-next";
import { computed, h, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { api, inApp } from "../api";
import { activeMeta, openWorkspaceChanges, openWorkspaceFile } from "../store";
import { useThinkingPhrase } from "../thinkingPhrases";
import type { Segment } from "../transcript";
import type { PlanEntry, ToolCall } from "../types";
import DiffView from "./DiffView.vue";
import PlanCard from "./PlanCard.vue";
import TextBlock from "./TextBlock.vue";

/**
 * Consolidates a turn's reasoning, tool calls, and plan into a single
 * collapsed-by-default `@antdv-next/x` Think timeline, keeping the final
 * answer prominent while letting users inspect every step on demand.
 */
const props = defineProps<{
  segments: Segment[];
  live: boolean;
  turnId?: string;
}>();

const KIND_META: Record<string, { label: string; activeText: string; icon: () => unknown }> = {
  read: { label: "读取", activeText: "正在读取文件", icon: () => h(FileTextOutlined) },
  edit: { label: "编辑", activeText: "正在编辑代码", icon: () => h(EditOutlined) },
  delete: { label: "删除", activeText: "正在清理文件", icon: () => h(DeleteOutlined) },
  move: { label: "移动", activeText: "正在调整文件", icon: () => h(BranchesOutlined) },
  search: { label: "搜索", activeText: "正在搜索内容", icon: () => h(SearchOutlined) },
  execute: { label: "执行", activeText: "正在执行命令", icon: () => h(CodeOutlined) },
  think: { label: "分析", activeText: "正在深入分析", icon: () => h(BulbOutlined) },
  fetch: { label: "抓取", activeText: "正在获取资料", icon: () => h(GlobalOutlined) },
  switch_mode: { label: "切换模式", activeText: "正在切换模式", icon: () => h(BranchesOutlined) },
};

type TimelineItem =
  | { kind: "thought"; id: string; text: string; live: boolean; durationSec?: number }
  | { kind: "tool"; id: string; call: ToolCall }
  | { kind: "plan"; id: string; entries: PlanEntry[] };

interface FileStat {
  path: string;
  name: string;
  added: number;
  removed: number;
}

const fileName = (p: string) => p.split("/").filter(Boolean).pop() ?? p;

function commandOf(call: ToolCall): string {
  if (call.kind !== "execute" || !call.rawInput) return "";
  const raw = call.rawInput as { command?: unknown; cmd?: unknown };
  if (typeof raw.command === "string") return raw.command.trim();
  if (typeof raw.cmd === "string") return raw.cmd.trim();
  return "";
}

function titleOf(call: ToolCall): string {
  const t = (call.title ?? "").trim();
  if (t) return t;
  const cmd = commandOf(call);
  if (cmd) return cmd;
  return call.kind ? (KIND_META[call.kind]?.label ?? call.kind) : "工具调用";
}

function fileBadgeOf(call: ToolCall): string {
  const first = call.locations?.[0]?.path;
  if (!first) return "";
  const name = fileName(first);
  return titleOf(call).includes(name) ? "" : name;
}

function openLocation(path?: string) {
  if (!path) return;
  const cwd = activeMeta.value?.cwd ?? "";
  if (openWorkspaceFile(path, cwd)) return;
  if (inApp) {
    void api.openLink(path, cwd).catch((err) => message.error(err instanceof Error ? err.message : String(err)));
  }
}

function diffsOf(call: ToolCall) {
  return (call.content ?? []).filter(
    (c): c is Extract<NonNullable<ToolCall["content"]>[number], { type: "diff" }> => c.type === "diff",
  );
}

function textOutputOf(call: ToolCall): string {
  const text: string[] = [];
  for (const c of call.content ?? []) {
    if (c.type === "content" && c.content.type === "text" && c.content.text) {
      text.push(c.content.text);
    }
  }
  return text.join("\n").trim().slice(0, 6000);
}

function hasTextOutput(call: ToolCall): boolean {
  for (const c of call.content ?? []) {
    if (c.type === "content" && c.content.type === "text" && c.content.text && c.content.text.trim()) {
      return true;
    }
  }
  return false;
}

function hasDiff(call: ToolCall): boolean {
  for (const c of call.content ?? []) {
    if (c.type === "diff") return true;
  }
  return false;
}

function rawInputJsonOf(call: ToolCall): string {
  if (call.rawInput == null) return "";
  if (hasDiff(call) || hasTextOutput(call)) return "";
  if (call.kind === "execute" && commandOf(call)) return "";
  try {
    return JSON.stringify(call.rawInput, null, 2).slice(0, 3000);
  } catch {
    return "";
  }
}

function hasDetail(call: ToolCall): boolean {
  if (hasDiff(call) || hasTextOutput(call)) return true;
  if (call.kind === "execute" && (commandOf(call) || titleOf(call).length > 60)) return true;
  if (call.rawInput != null) {
    if (typeof call.rawInput === "object") {
      return Object.keys(call.rawInput as Record<string, unknown>).length > 0;
    }
    return true;
  }
  return false;
}

function normalizeThought(raw: string): string {
  return (raw ?? "")
    .replace(/\r\n/g, "\n")
    .replace(/\*\*\s*\*\*/g, "**\n**")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

function thoughtPreview(raw: string): string {
  const cleaned = (raw ?? "")
    .replace(/[*_`#>~]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (!cleaned) return "思考中";
  return cleaned.length > 72 ? `${cleaned.slice(0, 72)}…` : cleaned;
}

function diffCounts(oldText: string | null | undefined, newText: string): { add: number; del: number } {
  const b = newText.split("\n");
  if (!oldText) return { add: b.length, del: 0 };
  const a = oldText.split("\n");
  let head = 0;
  while (head < a.length && head < b.length && a[head] === b[head]) head++;
  let tail = 0;
  while (tail < a.length - head && tail < b.length - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) tail++;
  return {
    add: Math.max(0, b.length - head - tail),
    del: Math.max(0, a.length - head - tail),
  };
}

const timelineItems = computed<TimelineItem[]>(() => {
  const out: TimelineItem[] = [];
  for (const seg of props.segments) {
    if (seg.kind === "thought") {
      const hasText = Boolean(seg.text && seg.text.trim().length > 0);
      const isLiveThought = props.live && !seg.endedAt;
      if (!hasText && !isLiveThought) continue;
      const durationSec = seg.endedAt ? Math.max(1, Math.round((seg.endedAt - seg.startedAt) / 1000)) : undefined;
      out.push({ kind: "thought", id: seg.id, text: seg.text, live: isLiveThought, durationSec });
    } else if (seg.kind === "tools") {
      for (const call of seg.calls) {
        out.push({ kind: "tool", id: call.toolCallId, call });
      }
    } else if (seg.kind === "plan" && seg.entries.length > 0) {
      out.push({ kind: "plan", id: seg.id, entries: seg.entries });
    }
  }
  return out;
});

const allToolCalls = computed<ToolCall[]>(() => {
  const list: ToolCall[] = [];
  for (const item of timelineItems.value) {
    if (item.kind === "tool") list.push(item.call);
  }
  return list;
});

const thoughtCount = computed(() => timelineItems.value.filter((i) => i.kind === "thought").length);
const totalThoughtSeconds = computed(() => {
  let ms = 0;
  for (const seg of props.segments) {
    if (seg.kind === "thought" && seg.endedAt && seg.endedAt > seg.startedAt) {
      ms += seg.endedAt - seg.startedAt;
    }
  }
  return ms > 0 ? Math.max(1, Math.round(ms / 1000)) : 0;
});

const planEntryCount = computed(() => {
  let count = 0;
  for (const item of timelineItems.value) {
    if (item.kind === "plan") count = item.entries.length;
  }
  return count;
});

const fileStats = computed<FileStat[]>(() => {
  const map = new Map<string, FileStat>();
  for (const call of allToolCalls.value) {
    for (const d of diffsOf(call)) {
      const key = d.path || call.locations?.[0]?.path || "";
      if (!key) continue;
      const { add, del } = diffCounts(d.oldText, d.newText);
      const existing = map.get(key);
      if (existing) {
        existing.added += add;
        existing.removed += del;
      } else {
        map.set(key, { path: key, name: fileName(key), added: add, removed: del });
      }
    }
  }
  return [...map.values()];
});

const activeTool = computed<ToolCall | null>(() => {
  if (!props.live) return null;
  for (let i = allToolCalls.value.length - 1; i >= 0; i--) {
    const c = allToolCalls.value[i];
    if (c.status === "pending" || c.status === "in_progress") return c;
  }
  return null;
});

const activeThought = computed(() =>
  props.live && timelineItems.value.some((item) => item.kind === "thought" && item.live),
);

const isProcessing = computed(() => Boolean(props.live));
// Keep phrase rotation running steadily across the whole turn instead of
// restarting on every brief gap between tool calls.
const thinkingPhrase = useThinkingPhrase(isProcessing, 2600);

const MIN_STATUS_DWELL_MS = 1000;
const INTERLEAVE_TOOL_MS = 3200;
const INTERLEAVE_GENERAL_MS = 2200;

const showGeneralInterleave = ref(false);
const rawStatusText = computed(() => {
  const tool = activeTool.value;
  if (tool && !showGeneralInterleave.value) {
    return (tool.kind && KIND_META[tool.kind]?.activeText) || "正在调用工具";
  }
  return thinkingPhrase.value;
});

const displayedStatusText = ref(rawStatusText.value);
let lastStatusChangeAt = 0;
let dwellTimer: ReturnType<typeof setTimeout> | null = null;
let interleaveTimer: ReturnType<typeof setTimeout> | null = null;

function clearStatusTimers() {
  if (dwellTimer !== null) {
    clearTimeout(dwellTimer);
    dwellTimer = null;
  }
  if (interleaveTimer !== null) {
    clearTimeout(interleaveTimer);
    interleaveTimer = null;
  }
}

function scheduleInterleave() {
  if (interleaveTimer !== null) {
    clearTimeout(interleaveTimer);
    interleaveTimer = null;
  }
  if (!isProcessing.value) {
    showGeneralInterleave.value = false;
    return;
  }
  const delay = showGeneralInterleave.value ? INTERLEAVE_GENERAL_MS : INTERLEAVE_TOOL_MS;
  interleaveTimer = setTimeout(() => {
    interleaveTimer = null;
    if (!isProcessing.value) return;
    if (activeTool.value) {
      showGeneralInterleave.value = !showGeneralInterleave.value;
    } else {
      showGeneralInterleave.value = false;
    }
    scheduleInterleave();
  }, delay);
}

watch(
  isProcessing,
  (live) => {
    clearStatusTimers();
    showGeneralInterleave.value = false;
    if (live) {
      displayedStatusText.value = rawStatusText.value;
      lastStatusChangeAt = Date.now();
      scheduleInterleave();
    }
  },
  { immediate: true },
);

watch(rawStatusText, (nextText) => {
  if (!isProcessing.value || nextText === displayedStatusText.value) return;
  const elapsed = Date.now() - lastStatusChangeAt;
  if (elapsed >= MIN_STATUS_DWELL_MS) {
    if (dwellTimer !== null) {
      clearTimeout(dwellTimer);
      dwellTimer = null;
    }
    displayedStatusText.value = nextText;
    lastStatusChangeAt = Date.now();
    return;
  }
  if (dwellTimer !== null) clearTimeout(dwellTimer);
  dwellTimer = setTimeout(() => {
    dwellTimer = null;
    if (!isProcessing.value) return;
    displayedStatusText.value = rawStatusText.value;
    lastStatusChangeAt = Date.now();
  }, MIN_STATUS_DWELL_MS - elapsed);
});

onBeforeUnmount(clearStatusTimers);

const onlyThought = computed(
  () => thoughtCount.value > 0 && allToolCalls.value.length === 0 && planEntryCount.value === 0,
);

const headerTitle = computed(() => {
  const steps = allToolCalls.value.length;
  const files = fileStats.value.length;

  if (isProcessing.value) {
    const stepSuffix = steps > 1 ? ` · 第 ${steps} 步` : "";
    return `${displayedStatusText.value}${stepSuffix}`;
  }

  if (onlyThought.value) {
    return totalThoughtSeconds.value > 0 ? `已思考 ${totalThoughtSeconds.value} 秒` : "思考过程";
  }

  const parts: string[] = [];
  if (totalThoughtSeconds.value > 0) {
    parts.push(`思考 ${totalThoughtSeconds.value}s`);
  }
  if (steps > 0) {
    parts.push(`${steps} 个步骤`);
  }
  if (files > 0) {
    parts.push(`修改 ${files} 个文件`);
  }
  if (parts.length === 0 && planEntryCount.value > 0) {
    parts.push(`执行计划 (${planEntryCount.value} 项)`);
  }
  return parts.length ? parts.join(" · ") : "执行过程";
});

// Per-step expand state inside the expanded timeline (collapsed by default)
const expandedKeys = ref<Set<string>>(new Set());
const mountedKeys = ref<Set<string>>(new Set());
const pendingExpand = new Set<string>();

function toggleStep(id: string) {
  if (expandedKeys.value.has(id) || pendingExpand.has(id)) {
    pendingExpand.delete(id);
    const next = new Set(expandedKeys.value);
    next.delete(id);
    expandedKeys.value = next;
    return;
  }
  if (!mountedKeys.value.has(id)) {
    const nextMounted = new Set(mountedKeys.value);
    nextMounted.add(id);
    mountedKeys.value = nextMounted;
    pendingExpand.add(id);
    void nextTick(() => {
      requestAnimationFrame(() => {
        requestAnimationFrame(() => {
          if (!pendingExpand.delete(id)) return;
          const next = new Set(expandedKeys.value);
          next.add(id);
          expandedKeys.value = next;
        });
      });
    });
    return;
  }
  const next = new Set(expandedKeys.value);
  next.add(id);
  expandedKeys.value = next;
}
</script>

<template>
  <div v-if="timelineItems.length" class="xc-tool-timeline mb-2">
    <Think
      :title="headerTitle"
      :blink="isProcessing"
      :default-expanded="false"
      :destroy-on-hidden="true"
    >

      <!-- Single pure-thought turn: render thought directly without redundant nested toggle -->
      <div
        v-if="onlyThought && timelineItems.length === 1 && timelineItems[0].kind === 'thought'"
        class="max-h-[280px] overflow-y-auto break-words selectable"
      >
        <TextBlock
          v-if="normalizeThought(timelineItems[0].text)"
          :content="normalizeThought(timelineItems[0].text)"
          :streaming="timelineItems[0].live"
          class-name="xc-md-reasoning"
        />
      </div>

      <!-- Full chronological timeline: thought + plan + tool steps + file change stats -->
      <div v-else class="flex flex-col gap-[2px]">
        <template v-for="(item, idx) in timelineItems" :key="item.id">
          <!-- Plan step -->
          <div v-if="item.kind === 'plan'" class="py-1">
            <PlanCard :entries="item.entries" />
          </div>

          <!-- Thought step -->
          <div v-else-if="item.kind === 'thought'" class="flex items-stretch gap-2 min-w-0">
            <div class="w-[16px] flex-none flex flex-col items-center pt-[5px]">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.9"
                stroke-linecap="round"
                stroke-linejoin="round"
                class="w-[13px] h-[13px] text-[#a78bfa] flex-none"
                :class="{ 'animate-xc-pulse-fast': item.live }"
              >
                <path
                  d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"
                />
              </svg>
              <span
                v-if="idx < timelineItems.length - 1"
                class="flex-1 w-0 min-h-1 mt-[3px] -mb-[3px] border-0 border-l border-dashed border-line-tool"
              />
            </div>

            <div class="flex-1 min-w-0 pb-[2px]">
              <button
                type="button"
                class="group/step flex items-center gap-2 w-full min-h-6 px-1 py-[2px] -ml-1 border-0 rounded-[6px] bg-transparent text-ink-2 text-left cursor-pointer transition-colors duration-140 ease-xc hover:bg-hover/60"
                :aria-expanded="expandedKeys.has(item.id)"
                @click="toggleStep(item.id)"
              >
                <span class="inline-flex items-center h-5 px-[7px] rounded-[6px] bg-hover border border-solid border-line text-[11px] leading-none text-ink-2 flex-none">
                  {{ item.durationSec ? `思考 ${item.durationSec}s` : "思考" }}
                </span>
                <span
                  class="flex-1 min-w-0 text-[12px] text-ink-3 truncate transition-colors group-hover/step:text-ink-2"
                  :class="{ 'shimmer-text': item.live }"
                >
                  {{ thoughtPreview(item.text) }}
                </span>
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  class="w-[12px] h-[12px] flex-none ml-auto transition-[transform,color] duration-200 ease-xc"
                  :class="expandedKeys.has(item.id) ? 'rotate-90 text-ink' : 'text-ink-3 group-hover/step:text-ink'"
                >
                  <polyline points="9 18 15 12 9 6" />
                </svg>
              </button>

              <div
                v-if="mountedKeys.has(item.id)"
                class="collapse-grid"
                :class="{ 'collapse-grid-open': expandedKeys.has(item.id) }"
              >
                <div class="overflow-hidden min-h-0">
                  <div class="mt-1 mb-1 pl-2.5 border-0 border-l border-solid border-line-strong max-h-[240px] overflow-y-auto break-words selectable">
                    <TextBlock
                      v-if="normalizeThought(item.text)"
                      :content="normalizeThought(item.text)"
                      :streaming="item.live"
                      class-name="xc-md-reasoning"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- Tool call step -->
          <div v-else class="flex items-stretch gap-2 min-w-0">
            <div class="w-[16px] flex-none flex flex-col items-center pt-[4px]">
              <span
                class="inline-flex items-center justify-center w-4 h-4 text-[13px] leading-none flex-none"
                :class="
                  item.call.status === 'completed'
                    ? 'text-ok'
                    : item.call.status === 'failed' || !live
                      ? 'text-err'
                      : item.call.status === 'pending' || item.call.status === 'in_progress'
                        ? 'text-ink-2'
                        : 'text-ink-3'
                "
              >
                <CheckCircleOutlined v-if="item.call.status === 'completed'" />
                <CloseCircleOutlined v-else-if="item.call.status === 'failed' || !live" />
                <LoadingOutlined v-else spin />
              </span>
              <span
                v-if="idx < timelineItems.length - 1"
                class="flex-1 w-0 min-h-1 mt-[2px] -mb-[2px] border-0 border-l border-dashed border-line-tool"
              />
            </div>

            <div class="flex-1 min-w-0" :class="idx === timelineItems.length - 1 ? 'pb-0' : 'pb-[2px]'">
              <button
                type="button"
                class="group/tool flex items-center justify-start gap-2 w-full min-h-6 px-1 py-[2px] -ml-1 border-0 rounded-[6px] bg-transparent text-ink-2 text-left transition-colors duration-140 ease-xc"
                :class="hasDetail(item.call) ? 'cursor-pointer hover:bg-hover/60' : 'cursor-default'"
                :disabled="!hasDetail(item.call)"
                :aria-expanded="expandedKeys.has(item.id)"
                @click="hasDetail(item.call) && toggleStep(item.id)"
              >
                <span
                  class="inline-flex items-center gap-1 h-5 px-[7px] rounded-[6px] bg-hover border border-solid text-[11px] leading-none flex-none transition-colors duration-140 ease-xc"
                  :class="
                    expandedKeys.has(item.id) && hasDetail(item.call)
                      ? 'text-ink border-line-strong'
                      : hasDetail(item.call)
                        ? 'text-ink-2 border-line group-hover/tool:text-ink group-hover/tool:border-line-strong'
                        : 'text-ink-2 border-line'
                  "
                >
                  <component
                    :is="
                      item.call.kind && KIND_META[item.call.kind]
                        ? KIND_META[item.call.kind].icon
                        : () => h(ToolOutlined)
                    "
                  />
                  <span>{{ (item.call.kind && KIND_META[item.call.kind]?.label) || "工具" }}</span>
                </span>

                <span
                  class="flex-1 min-w-0 fw-480 text-left truncate transition-colors duration-140 ease-xc"
                  :class="[
                    item.call.kind === 'execute' ? 'font-mono text-[11.5px]' : 'text-[12px]',
                    live && (item.call.status === 'pending' || item.call.status === 'in_progress') ? 'shimmer-text' : '',
                    expandedKeys.has(item.id) && hasDetail(item.call)
                      ? 'text-ink'
                      : hasDetail(item.call)
                        ? 'text-ink-2 group-hover/tool:text-ink'
                        : 'text-ink-2',
                  ]"
                  :title="titleOf(item.call)"
                >
                  {{ titleOf(item.call) }}
                </span>

                <span
                  v-if="fileBadgeOf(item.call)"
                  role="button"
                  tabindex="0"
                  class="flex-none max-w-[150px] text-[11px] text-ink-3 truncate px-[5px] py-[1px] rounded-[5px] cursor-pointer font-mono transition-colors duration-140 ease-xc hover:text-ink hover:bg-hover hover:underline hover:underline-offset-2"
                  :title="`在文件树中打开：${item.call.locations?.[0]?.path}`"
                  @click.stop="openLocation(item.call.locations?.[0]?.path)"
                  @keydown.enter.stop.prevent="openLocation(item.call.locations?.[0]?.path)"
                >
                  {{ fileBadgeOf(item.call) }}
                </span>

                <svg
                  v-if="hasDetail(item.call)"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  class="w-[12px] h-[12px] flex-none ml-auto transition-[transform,color] duration-200 ease-xc"
                  :class="expandedKeys.has(item.id) ? 'rotate-90 text-ink' : 'text-ink-3 group-hover/tool:text-ink'"
                >
                  <polyline points="9 18 15 12 9 6" />
                </svg>
              </button>

              <div
                v-if="mountedKeys.has(item.id)"
                class="collapse-grid"
                :class="{ 'collapse-grid-open': expandedKeys.has(item.id) }"
              >
                <div class="overflow-hidden min-h-0">
                  <div class="flex flex-col gap-[6px] pt-[6px] pb-1 pl-[2px]">
                    <div
                      v-if="item.call.kind === 'execute' && (commandOf(item.call) || titleOf(item.call))"
                      class="flex items-start gap-[7px] px-[10px] py-[7px] rounded-[8px] bg-surface-2 border border-solid border-line text-[11.5px] leading-[1.55] text-ink break-all font-mono selectable"
                    >
                      <span class="text-ink-3 select-none flex-none">$</span>
                      <span class="flex-1 min-w-0 whitespace-pre-wrap">{{ commandOf(item.call) || titleOf(item.call) }}</span>
                    </div>

                    <DiffView
                      v-for="(d, di) in diffsOf(item.call)"
                      :key="di"
                      :old-text="d.oldText"
                      :new-text="d.newText"
                      :path="d.path"
                    />

                    <pre
                      v-if="textOutputOf(item.call)"
                      class="m-0 max-h-[260px] overflow-auto text-[11.5px] leading-[1.55] bg-code-bg border border-solid border-line rounded-[8px] px-[10px] py-2 text-ink-2 whitespace-pre-wrap break-words font-mono selectable"
                    >{{ textOutputOf(item.call) }}</pre>
                    <pre
                      v-else-if="rawInputJsonOf(item.call)"
                      class="m-0 max-h-[260px] overflow-auto text-[11.5px] leading-[1.55] bg-code-bg border border-solid border-line rounded-[8px] px-[10px] py-2 text-ink-2 whitespace-pre-wrap break-words font-mono selectable"
                    >{{ rawInputJsonOf(item.call) }}</pre>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- File-change stats chips (assistant-ui Tool timeline style) -->
        <div
          v-if="fileStats.length > 0"
          class="flex items-center flex-wrap gap-1.5 pt-2 mt-1 border-0 border-t border-dashed border-line"
        >
          <button
            v-for="st in fileStats"
            :key="st.path"
            type="button"
            class="inline-flex items-center gap-1.5 h-[22px] px-2 rounded-[6px] border border-solid border-line bg-surface-2 text-[11px] font-mono text-ink-2 cursor-pointer transition-colors duration-140 hover:border-line-strong hover:text-ink"
            :title="`查看改动快照：${st.path}`"
            @click="openWorkspaceChanges(props.turnId, st.path)"
          >
            <span class="truncate max-w-[160px]">{{ st.name }}</span>
            <span v-if="st.added > 0" class="text-diff-add-text">+{{ st.added }}</span>
            <span v-if="st.removed > 0" class="text-diff-del-text">−{{ st.removed }}</span>
          </button>
        </div>
      </div>
    </Think>
  </div>
</template>
