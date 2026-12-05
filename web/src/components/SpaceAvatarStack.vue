<script lang="ts">
export interface SpaceStackAvatar {
  avatar?: string;
  name: string;
}
</script>

<script setup lang="ts">
import { Icon } from "@iconify/vue";
import { computed } from "vue";
import BotAvatar from "./BotAvatar.vue";

const props = withDefaults(
  defineProps<{
    avatars: SpaceStackAvatar[];
    /** Maximum avatars rendered before collapsing the rest into a +N chip. */
    max?: number;
    /** Avatar diameter in px. */
    size?: number;
  }>(),
  {
    max: 3,
    size: 20,
  },
);

const shown = computed(() => props.avatars.slice(0, Math.max(1, props.max)));
const extra = computed(() => Math.max(0, props.avatars.length - shown.value.length));
const glyphSize = computed(() => Math.max(10, Math.round(props.size * 0.55)));
</script>

<template>
  <div class="xc-space-stack" :style="{ '--xc-space-stack-size': `${size}px` }">
    <BotAvatar
      v-for="(a, i) in shown"
      :key="`${a.name}:${i}`"
      :avatar="a.avatar"
      :name="a.name"
      :size="size"
      class="xc-space-stack-item"
      :style="{ zIndex: shown.length - i }"
    />
    <span
      v-if="extra > 0"
      class="xc-space-stack-item xc-space-stack-more"
      :title="`另有 ${extra} 名成员`"
      :style="{ zIndex: 0 }"
    >
      +{{ extra }}
    </span>
    <span
      v-else-if="shown.length === 0"
      class="xc-space-stack-item xc-space-stack-empty"
      aria-hidden="true"
    >
      <Icon icon="lucide:orbit" :width="glyphSize" :height="glyphSize" />
    </span>
  </div>
</template>

<style scoped>
.xc-space-stack {
  display: inline-flex;
  align-items: center;
  flex: none;
}

/* Faces stay legible: a 2px tuck reads as one group without covering eyes. */
.xc-space-stack > * + * {
  margin-left: -2px;
}

.xc-space-stack-item {
  border-radius: 9999px;
  box-shadow:
    0 0 0 1.5px var(--bg),
    0 0 0 2.5px color-mix(in srgb, var(--ink) 12%, transparent);
}

.xc-space-stack-more,
.xc-space-stack-empty {
  width: var(--xc-space-stack-size);
  height: var(--xc-space-stack-size);
  display: inline-grid;
  place-items: center;
  user-select: none;
}

.xc-space-stack-more {
  background: var(--active);
  color: var(--ink-3);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: calc(var(--xc-space-stack-size) * 0.45);
  line-height: 1;
}

.xc-space-stack-empty {
  background: var(--surface-2);
  color: var(--ink-3);
}
</style>
