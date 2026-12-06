<script setup lang="ts">
import { XMarkdown } from "@antdv-next/x-markdown";
import { computed } from "vue";

/**
 * Isolated streaming markdown block: finished blocks keep identical string
 * props so Vue skips re-parsing them while newer chunks stream in.
 */
const props = defineProps<{
  content: string;
  streaming: boolean;
}>();

const streamOpt = computed(() =>
  props.streaming
    ? { hasNextChunk: true, enableAnimation: true, tail: false, incompleteMarkdown: "complete" as const }
    : { hasNextChunk: false, enableAnimation: false },
);
</script>

<template>
  <XMarkdown class-name="rc-md" :content="props.content" :streaming="streamOpt" open-links-in-new-tab />
</template>
