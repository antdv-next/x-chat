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
import { ThinkingOrb } from "@antdv-next/x-pro";
import type { ThinkingOrbActivity } from "@antdv-next/x-pro";
import { message } from "antdv-next";
import { computed, h, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { api, inApp, spaceArtifactUrl } from "../api";
import { activeMeta, activeSpace, openWorkspaceFile } from "../store";
import { useThinkingPhrase } from "../thinkingPhrases";
import type { Segment } from "../transcript";
import type { SpaceToolDetail, ToolCall } from "../types";
import DiffView from "./DiffView.vue";
import TextBlock from "./TextBlock.vue";

/**
 * Consolidates a turn's reasoning and tool calls into a single
 * collapsed-by-default `@antdv-next/x` Think timeline, keeping the final
 * answer and execution plan prominent while letting users inspect steps on demand.
 */
const props = defineProps<{
  segments: Segment[];
  live: boolean;
  /**
   * `expand` (default): inline collapsible Think timeline (Chat & Bot detail dialog).
   * `open`: compact clickable status row that emits `open` instead of expanding inline (Space main feed).
   */
  clickMode?: "expand" | "open";
  spaceId?: string;
  sessionId?: string;
}>();

const emit = defineEmits<{
  open: [];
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

const KIND_ACTIVITY: Record<string, ThinkingOrbActivity> = {
  read: "searching",
  search: "searching",
  fetch: "searching",
  execute: "working",
  edit: "working",
  move: "working",
  delete: "working",
  switch_mode: "working",
  think: "thinking",
};

type TimelineItem =
  | { kind: "thought"; id: string; text: string; live: boolean; durationSec?: number }
  | { kind: "tool"; id: string; call: ToolCall };

const fileName = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() ?? p;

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
  const cwd = activeMeta.value?.cwd || activeSpace.value?.cwd || "";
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
    if (c.type === "content" && c.content.type === "text") {
      const artifactId = c.content.artifactRef?.artifactId;
      const fullText = artifactId ? artifactTexts.value[artifactKey(artifactId)] : undefined;
      const value = fullText ?? c.content.text;
      if (value) text.push(value);
    }
  }
  return text.join("\n").trim().slice(0, 6000);
}

function hasTextOutput(call: ToolCall): boolean {
  for (const c of call.content ?? []) {
    if (c.type === "content" && c.content.type === "text" && c.content.text?.trim()) {
      return true;
    }
  }
  return false;
}

function artifactStateOf(call: ToolCall): "loading" | "error" | undefined {
  for (const content of call.content ?? []) {
    if (content.type !== "content" || content.content.type !== "text") continue;
    const artifactId = content.content.artifactRef?.artifactId;
    if (artifactId && artifactStates.value[artifactKey(artifactId)]) {
      return artifactStates.value[artifactKey(artifactId)];
    }
  }
  return undefined;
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
  if (call.detailRef || hasDiff(call) || hasTextOutput(call)) return true;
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

const changedFileCount = computed(() => {
  const seen = new Set<string>();
  for (const call of allToolCalls.value) {
    for (const d of diffsOf(call)) {
      const key = (d.path || call.locations?.[0]?.path || "").trim();
      if (key) seen.add(key);
    }
  }
  return seen.size;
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
const rawStatus = computed<{ text: string; activity: ThinkingOrbActivity }>(() => {
  const tool = activeTool.value;
  if (tool && !showGeneralInterleave.value) {
    return {
      text: (tool.kind && KIND_META[tool.kind]?.activeText) || "正在调用工具",
      activity: (tool.kind && KIND_ACTIVITY[tool.kind]) || "working",
    };
  }
  return { text: thinkingPhrase.value, activity: "thinking" };
});

const displayedStatus = ref(rawStatus.value);
const statusActivity = computed<ThinkingOrbActivity>(() =>
  isProcessing.value ? displayedStatus.value.activity : "thinking",
);
const statusOrb = computed(() =>
  h(ThinkingOrb, { size: 16, activity: statusActivity.value, paused: !isProcessing.value, "aria-hidden": "true" }),
);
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
      displayedStatus.value = rawStatus.value;
      lastStatusChangeAt = Date.now();
      scheduleInterleave();
    }
  },
  { immediate: true },
);

watch(rawStatus, (next) => {
  if (!isProcessing.value || next.text === displayedStatus.value.text) return;
  const elapsed = Date.now() - lastStatusChangeAt;
  if (elapsed >= MIN_STATUS_DWELL_MS) {
    if (dwellTimer !== null) {
      clearTimeout(dwellTimer);
      dwellTimer = null;
    }
    displayedStatus.value = next;
    lastStatusChangeAt = Date.now();
    return;
  }
  if (dwellTimer !== null) clearTimeout(dwellTimer);
  dwellTimer = setTimeout(() => {
    dwellTimer = null;
    if (!isProcessing.value) return;
    displayedStatus.value = rawStatus.value;
    lastStatusChangeAt = Date.now();
  }, MIN_STATUS_DWELL_MS - elapsed);
});

onBeforeUnmount(clearStatusTimers);

const onlyThought = computed(
  () => thoughtCount.value > 0 && allToolCalls.value.length === 0,
);

const headerTitle = computed(() => {
  const steps = allToolCalls.value.length;
  const files = changedFileCount.value;

  if (isProcessing.value) {
    const stepSuffix = steps > 1 ? ` · 第 ${steps} 步` : "";
    return `${displayedStatus.value.text}${stepSuffix}`;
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
  return parts.length ? parts.join(" · ") : "执行过程";
});

// Per-step expand state inside the expanded timeline (collapsed by default)
const expandedKeys = ref<Set<string>>(new Set());
const mountedKeys = ref<Set<string>>(new Set());
const pendingExpand = new Set<string>();
const artifactTexts = ref<Record<string, string>>({});
const artifactStates = ref<Record<string, "loading" | "error">>({});
const artifactPending = new Set<string>();
const toolDetails = ref<Record<string, SpaceToolDetail["data"]>>({});
const toolDetailStates = ref<Record<string, "loading" | "error">>({});
const toolDetailPending = new Set<string>();

function artifactKey(artifactId: string) {
  return `${props.spaceId ?? ""}/${props.sessionId ?? ""}/${artifactId}`;
}

function loadToolArtifacts(call: ToolCall) {
  if (!props.spaceId || !props.sessionId) return;
  for (const content of call.content ?? []) {
    if (content.type !== "content" || content.content.type !== "text") continue;
    const artifactId = content.content.artifactRef?.artifactId;
    if (!artifactId) continue;
    const key = artifactKey(artifactId);
    if (key in artifactTexts.value || key in artifactStates.value || artifactPending.has(key)) continue;
    artifactPending.add(key);
    artifactStates.value = { ...artifactStates.value, [key]: "loading" };
    const request = inApp
      ? api.getSpaceArtifact(props.spaceId, props.sessionId, artifactId).then((artifact) => {
          const bytes = Uint8Array.from(atob(artifact.data), (char) => char.charCodeAt(0));
          return new TextDecoder().decode(bytes);
        })
      : fetch(spaceArtifactUrl(props.spaceId, props.sessionId, artifactId)).then((response) => {
          if (!response.ok) throw new Error(`HTTP ${response.status}`);
          return response.text();
        });
    void request
      .then((text) => {
        artifactTexts.value = { ...artifactTexts.value, [key]: text };
        const states = { ...artifactStates.value };
        delete states[key];
        artifactStates.value = states;
      })
      .catch(() => {
        artifactStates.value = { ...artifactStates.value, [key]: "error" };
      })
      .finally(() => artifactPending.delete(key));
  }
}

function toolDetailKey(toolCallId: string) {
  return `${props.spaceId ?? ""}/${props.sessionId ?? ""}/${toolCallId}`;
}

function toolDetailStateOf(call: ToolCall): "loading" | "error" | undefined {
  return toolDetailStates.value[toolDetailKey(call.toolCallId)];
}

function loadToolDetail(call: ToolCall) {
  if (!call.detailRef || !props.spaceId || !props.sessionId) return;
  const id = call.toolCallId;
  const key = toolDetailKey(id);
  if (key in toolDetails.value || key in toolDetailStates.value || toolDetailPending.has(key)) return;
  toolDetailPending.add(key);
  toolDetailStates.value = { ...toolDetailStates.value, [key]: "loading" };
  void api.getSpaceToolDetail(props.spaceId, props.sessionId, id)
    .then((detail) => {
      toolDetails.value = { ...toolDetails.value, [key]: detail.data };
      const states = { ...toolDetailStates.value };
      delete states[key];
      toolDetailStates.value = states;
    })
    .catch(() => {
      toolDetailStates.value = { ...toolDetailStates.value, [key]: "error" };
    })
    .finally(() => {
      toolDetailPending.delete(key);
    });
}

function toolDetailOutput(call: ToolCall): string {
  const detail = toolDetails.value[toolDetailKey(call.toolCallId)];
  if (!detail) return "";
  if (typeof detail.rawOutput === "string" && detail.rawOutput) return detail.rawOutput;
  if (Array.isArray(detail.content)) {
    const texts = detail.content
      .map((entry) => {
        if (typeof entry === "string") return entry;
        if (entry && typeof entry === "object" && typeof (entry as { text?: unknown }).text === "string") {
          return (entry as { text: string }).text;
        }
        return "";
      })
      .filter(Boolean);
    if (texts.length) return texts.join("\n");
  } else if (typeof detail.content === "string" && detail.content) {
    return detail.content;
  }
  const value = detail.rawOutput ?? detail.content ?? detail.rawInput;
  if (typeof value === "string") return value;
  if (value == null) return "";
  try { return JSON.stringify(value, null, 2); } catch { return String(value); }
}

function loadExpandedArtifacts() {
  for (const item of timelineItems.value) {
    if (item.kind === "tool" && expandedKeys.value.has(item.id)) {
      loadToolArtifacts(item.call);
      loadToolDetail(item.call);
    }
  }
}

watch([expandedKeys, allToolCalls, () => props.spaceId, () => props.sessionId], loadExpandedArtifacts);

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
    <button
      v-if="props.clickMode === 'open'"
      type="button"
      class="inline-flex items-center gap-[6px] max-w-full py-[3px] px-2 -ml-2 rounded-[8px] border-0 bg-transparent text-[12.5px] font-medium leading-[20px] text-ink-2 cursor-pointer transition-colors duration-140 ease-xc hover:bg-hover hover:text-ink"
      title="点击查看执行过程"
      @click="emit('open')"
    >
      <ThinkingOrb :size="16" :activity="statusActivity" :paused="!isProcessing" aria-hidden="true" class="flex-none" />
      <span class="min-w-0 truncate" :class="{ 'shimmer-text': isProcessing }">{{ headerTitle }}</span>
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2.2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="w-[11px] h-[11px] text-ink-3 flex-none"
        aria-hidden="true"
      >
        <polyline points="9 18 15 12 9 6" />
      </svg>
    </button>
    <Think
      v-else
      :title="headerTitle"
      :icon="statusOrb"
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

      <!-- Full chronological timeline: thought + tool steps + file change stats -->
      <div v-else class="flex flex-col gap-[2px]">
        <template v-for="(item, idx) in timelineItems" :key="item.id">
          <!-- Thought step -->
          <div v-if="item.kind === 'thought'" class="flex items-stretch gap-2 min-w-0">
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
                  class="flex-1 min-w-0 text-[12.5px] text-ink-3 truncate transition-colors group-hover/step:text-ink-2"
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
                    item.call.kind === 'execute' ? 'font-mono text-[11.5px]' : 'text-[12.5px]',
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

                    <div
                      v-if="artifactStateOf(item.call) || toolDetailStateOf(item.call)"
                      class="text-[11px] text-ink-3 px-[10px]"
                    >
                      {{ (artifactStateOf(item.call) || toolDetailStateOf(item.call)) === "loading" ? "正在加载完整输出…" : "完整输出加载失败，当前显示预览" }}
                    </div>
                    <pre
                      v-if="toolDetailOutput(item.call)"
                      class="m-0 max-h-[260px] overflow-auto text-[11.5px] leading-[1.55] bg-code-bg border border-solid border-line rounded-[8px] px-[10px] py-2 text-ink-2 whitespace-pre-wrap break-words font-mono selectable"
                    >{{ toolDetailOutput(item.call) }}</pre>
                    <pre
                      v-else-if="textOutputOf(item.call)"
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
      </div>
    </Think>
  </div>
</template>
