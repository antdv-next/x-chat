<script setup lang="ts">
import { computed } from "vue";
import { ForkOutlined } from "@antdv-next/icons";

const props = defineProps<{
  /** Title of the conversation this one was forked from, when it still exists. */
  parentTitle?: string;
  clickable: boolean;
}>();

const emit = defineEmits<{ open: [] }>();

const label = computed(() => `分叉自 ${props.parentTitle || "另一个对话"}`);

function onClick() {
  if (props.clickable) emit("open");
}
</script>

<template>
  <div class="my-3 flex items-center gap-3 select-none" aria-label="分叉来源">
    <div class="flex-1 h-[1px] bg-[var(--border)] opacity-60" />
    <button
      type="button"
      class="inline-flex items-center gap-1.5 h-[22px] rounded-full border border-solid border-line bg-surface px-2.5 text-[11.5px] leading-none text-ink-3 transition-colors duration-160"
      :class="clickable ? 'cursor-pointer hover:bg-hover hover:text-ink-2' : 'cursor-default'"
      :disabled="!clickable"
      :title="clickable ? `回到 ${parentTitle}` : '父对话已删除'"
      @click="onClick"
    >
      <ForkOutlined class="w-[11px] h-[11px] flex-none opacity-80" />
      <span class="truncate max-w-[220px]">{{ label }}</span>
    </button>
    <div class="flex-1 h-[1px] bg-[var(--border)] opacity-60" />
  </div>
</template>
