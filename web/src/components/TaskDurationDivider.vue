<script setup lang="ts">
import { computed } from "vue";

export type TaskRunStatus = "done" | "cancelled" | "truncated" | "error";

const props = defineProps<{
  status: TaskRunStatus;
  durationMs?: number;
  toolCount?: number;
}>();

function formatDuration(ms: number): string {
  if (ms < 1000) {
    return ms < 100 ? "< 0.1s" : `${(ms / 1000).toFixed(1)}s`;
  }
  const totalSec = Math.round(ms / 1000);
  const h = Math.floor(totalSec / 3600);
  const m = Math.floor((totalSec % 3600) / 60);
  const s = totalSec % 60;
  if (h > 0) return m > 0 ? `${h}h ${m}m ${s}s` : `${h}h ${s}s`;
  if (m > 0) return s > 0 ? `${m}m ${s}s` : `${m}m`;
  return `${s}s`;
}

const durationLabel = computed(() => {
  if (typeof props.durationMs !== "number" || props.durationMs < 0) return "";
  return formatDuration(props.durationMs);
});

const statusLabel = computed(() => {
  switch (props.status) {
    case "cancelled":
      return "已停止";
    case "truncated":
      return "输出截断";
    case "error":
      return "执行中断";
    default:
      return "本次任务用时";
  }
});
</script>

<template>
  <div class="group/dur mt-3 mb-1 flex items-center gap-3.5 select-none" aria-label="本次任务运行状态与耗时">
    <div class="flex-1 h-[1px] bg-gradient-to-r from-transparent via-[var(--border)] to-[var(--border)] opacity-75" />

    <div
      class="inline-flex items-center gap-1.5 text-[11.5px] leading-none text-ink-3 transition-colors duration-160 group-hover/dur:text-ink-2"
    >
      <!-- Subtle status icon -->
      <svg
        v-if="status === 'done'"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2.2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="w-[12px] h-[12px] text-ok opacity-85 flex-none"
      >
        <polyline points="20 6 9 17 4 12" />
      </svg>
      <svg
        v-else-if="status === 'cancelled'"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="w-[12px] h-[12px] text-ink-3 opacity-80 flex-none"
      >
        <circle cx="12" cy="12" r="9" />
        <rect x="9" y="9" width="6" height="6" rx="1" fill="currentColor" stroke="none" />
      </svg>
      <svg
        v-else-if="status === 'truncated'"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="w-[12px] h-[12px] text-warn opacity-90 flex-none"
      >
        <path d="M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z" />
        <line x1="12" y1="9" x2="12" y2="13" />
        <line x1="12" y1="17" x2="12.01" y2="17" />
      </svg>
      <svg
        v-else
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
        class="w-[12px] h-[12px] text-err opacity-90 flex-none"
      >
        <circle cx="12" cy="12" r="9" />
        <line x1="15" y1="9" x2="9" y2="15" />
        <line x1="9" y1="9" x2="15" y2="15" />
      </svg>

      <!-- Label & Duration -->
      <span class="tracking-[0.01em]">{{ statusLabel }}</span>
      <span
        v-if="durationLabel"
        class="font-mono [font-variant-numeric:tabular-nums] text-ink-2 fw-520"
      >
        {{ durationLabel }}
      </span>

      <!-- Tool Call Count -->
      <template v-if="toolCount && toolCount > 0">
        <span class="opacity-45 px-[1px]">·</span>
        <span class="inline-flex items-center gap-1">
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.85"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="w-[11px] h-[11px] opacity-75 flex-none"
          >
            <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76Z" />
          </svg>
          <span class="font-mono [font-variant-numeric:tabular-nums] text-ink-2">{{ toolCount }}</span>
          <span>次工具</span>
        </span>
      </template>
    </div>

    <div class="flex-1 h-[1px] bg-gradient-to-l from-transparent via-[var(--border)] to-[var(--border)] opacity-75" />
  </div>
</template>
