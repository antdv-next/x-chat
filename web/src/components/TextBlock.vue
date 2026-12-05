<script setup lang="ts">
import { XMarkdown, type MarkedConfig } from "@antdv-next/x-markdown";
import { computed, provide, type Component } from "vue";
import { markdownConfig } from "../markdown";
import { isDark } from "../store";
import { markdownDarkKey, markdownRunIdKey } from "../theme-keys";
import CodeBlock from "./CodeBlock.vue";
import LinkBlock from "./LinkBlock.vue";
import MentionChip from "./MentionChip.vue";

/**
 * One piece of answer text. Split from its parent so that finished text is
 * never re-parsed: `content` is a string, so a parent update with the same
 * text leaves this component untouched.
 */
const props = defineProps<{
  content: string;
  streaming: boolean;
  className?: string;
  config?: MarkedConfig;
  spaceRunId?: string;
}>();

const components: Record<string, Component> = {
  code: CodeBlock,
  a: LinkBlock,
  "xc-mention": MentionChip,
};
const animationConfig = { fadeDuration: 280, easing: "cubic-bezier(0.22, 1, 0.36, 1)" };

const streaming = computed(() =>
  props.streaming
    ? {
        hasNextChunk: true,
        enableAnimation: true,
        tail: false,
        incompleteMarkdown: "complete" as const,
        animationConfig,
      }
    : { hasNextChunk: false, enableAnimation: false },
);

const rootClass = computed(() => (props.className ? `xc-md ${props.className}` : "xc-md"));
const activeConfig = computed(() => props.config ?? markdownConfig);

provide(markdownDarkKey, isDark);
provide(
  markdownRunIdKey,
  computed(() => props.spaceRunId ?? ""),
);
</script>

<template>
  <XMarkdown
    :class-name="rootClass"
    :content="props.content"
    :components="components"
    :config="activeConfig"
    :streaming="streaming"
    open-links-in-new-tab
  />
</template>
