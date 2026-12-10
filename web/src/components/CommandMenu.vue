<script lang="ts">
import type { Component } from "vue";

export interface CommandMenuItem {
  value: string;
  label: string;
  description?: string;
  /** Lucide icon name, used when iconComponent is absent. */
  icon?: string;
  iconComponent?: Component;
  iconProps?: Record<string, unknown>;
  /** Rendered as key caps at the trailing edge, e.g. "⌘N" or ["⌘", "N"]. */
  shortcut?: string | string[];
  /** Plain trailing text, e.g. a relative time. */
  trailing?: string;
  keywords?: string[];
  group?: string;
  disabled?: boolean;
  onSelect?: () => void;
}
</script>

<script setup lang="ts">
import { Icon } from "@iconify/vue";
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";

const props = withDefaults(
  defineProps<{
    open: boolean;
    items: CommandMenuItem[];
    tabs?: { value: string; label: string }[];
    tab?: string;
    suggestions?: string[];
    suggestionsLabel?: string;
    placeholder?: string;
    emptyText?: string;
    title?: string;
  }>(),
  {
    tabs: () => [],
    tab: "",
    suggestions: () => [],
    suggestionsLabel: "最近",
    placeholder: "搜索会话或输入命令…",
    emptyText: "没有匹配的结果",
    title: "命令面板",
  },
);

const emit = defineEmits<{
  (e: "update:open", open: boolean): void;
  (e: "update:tab", tab: string): void;
}>();

const query = ref("");
const activeValue = ref("");
const inputEl = ref<HTMLInputElement | null>(null);
const listEl = ref<HTMLElement | null>(null);

const visible = computed(() => {
  const q = query.value.trim().toLowerCase();
  const matched = props.items.filter((it) => {
    if (!q) return true;
    const hay = [it.label, it.description ?? "", ...(it.keywords ?? [])].join("\n").toLowerCase();
    return q.split(/\s+/).every((word) => hay.includes(word));
  });
  const suggested = q
    ? []
    : props.suggestions
        .map((value) => matched.find((it) => it.value === value))
        .filter((it): it is CommandMenuItem => Boolean(it));
  const suggestedValues = new Set(suggested.map((it) => it.value));
  return { suggested, rest: matched.filter((it) => !suggestedValues.has(it.value)) };
});

const sections = computed(() => {
  const out: { key: string; label: string; items: CommandMenuItem[] }[] = [];
  if (visible.value.suggested.length) {
    out.push({ key: "__suggestions__", label: props.suggestionsLabel, items: visible.value.suggested });
  }
  const byGroup = new Map<string, CommandMenuItem[]>();
  for (const it of visible.value.rest) {
    const key = it.group ?? "";
    const list = byGroup.get(key);
    if (list) list.push(it);
    else byGroup.set(key, [it]);
  }
  for (const [key, items] of byGroup) out.push({ key: key || "__ungrouped__", label: key, items });
  return out;
});

const flat = computed(() => sections.value.flatMap((sec) => sec.items));

watch(
  flat,
  (list) => {
    if (list.some((it) => it.value === activeValue.value && !it.disabled)) return;
    activeValue.value = list.find((it) => !it.disabled)?.value ?? "";
  },
  { immediate: true },
);

watch(activeValue, (value) => {
  void nextTick(() => {
    for (const row of listEl.value?.querySelectorAll<HTMLElement>(".cm-row") ?? []) {
      if (row.dataset.value === value) row.scrollIntoView({ block: "nearest" });
    }
  });
});

function close() {
  emit("update:open", false);
}

function run(item: CommandMenuItem) {
  if (item.disabled) return;
  item.onSelect?.();
  close();
}

function move(delta: number) {
  const enabled = flat.value.filter((it) => !it.disabled);
  if (!enabled.length) return;
  const idx = enabled.findIndex((it) => it.value === activeValue.value);
  const next = idx < 0 ? (delta > 0 ? enabled[0] : enabled[enabled.length - 1]) : enabled[(idx + delta + enabled.length) % enabled.length];
  activeValue.value = next.value;
}

function cycleTab(delta: number) {
  if (!props.tabs.length) return;
  const idx = props.tabs.findIndex((t) => t.value === props.tab);
  const next = props.tabs[(idx + delta + props.tabs.length) % props.tabs.length];
  emit("update:tab", next.value);
}

function shortcutKeys(shortcut?: string | string[]): string[] {
  if (!shortcut) return [];
  if (Array.isArray(shortcut)) return shortcut;
  return shortcut.includes("+") || shortcut.includes(" ") ? shortcut.split(/[+\s]+/).filter(Boolean) : Array.from(shortcut);
}

function onKeydown(e: KeyboardEvent) {
  if (!props.open) return;
  if (e.key === "Escape") {
    e.preventDefault();
    e.stopPropagation();
    close();
  } else if (e.key === "ArrowDown") {
    e.preventDefault();
    e.stopPropagation();
    move(1);
  } else if (e.key === "ArrowUp") {
    e.preventDefault();
    e.stopPropagation();
    move(-1);
  } else if (e.key === "Enter" && !e.isComposing) {
    const item = flat.value.find((it) => it.value === activeValue.value);
    if (!item) return;
    e.preventDefault();
    e.stopPropagation();
    run(item);
  } else if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && props.tabs.length && !query.value) {
    e.preventDefault();
    e.stopPropagation();
    cycleTab(e.key === "ArrowRight" ? 1 : -1);
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      query.value = "";
      void nextTick(() => inputEl.value?.focus());
      window.addEventListener("keydown", onKeydown, true);
    } else {
      window.removeEventListener("keydown", onKeydown, true);
    }
  },
  { immediate: true },
);

onBeforeUnmount(() => window.removeEventListener("keydown", onKeydown, true));
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="cm-root" @mousedown.self="close">
      <div class="cm-panel" role="dialog" aria-modal="true" :aria-label="title">
        <div class="cm-field">
          <Icon icon="lucide:search" :width="15" :height="15" class="cm-field-ic" />
          <input
            ref="inputEl"
            v-model="query"
            class="cm-input"
            :placeholder="placeholder"
            role="combobox"
            aria-expanded="true"
            :aria-activedescendant="activeValue ? `cm-row-${activeValue}` : undefined"
          />
        </div>

        <div v-if="tabs.length" class="cm-tabs" role="tablist">
          <button
            v-for="t in tabs"
            :key="t.value"
            type="button"
            role="tab"
            class="cm-tab"
            :class="{ 'is-active': t.value === tab }"
            :aria-selected="t.value === tab"
            @click="emit('update:tab', t.value)"
          >
            {{ t.label }}
          </button>
        </div>

        <div ref="listEl" class="cm-list" role="listbox">
          <div v-for="sec in sections" :key="sec.key" class="cm-sec">
            <div v-if="sec.label" class="cm-sec-title">{{ sec.label }}</div>
            <button
              v-for="item in sec.items"
              :id="`cm-row-${item.value}`"
              :key="item.value"
              type="button"
              role="option"
              class="cm-row"
              :class="{ 'is-active': item.value === activeValue, 'is-disabled': item.disabled }"
              :aria-selected="item.value === activeValue"
              :aria-disabled="item.disabled || undefined"
              :data-value="item.value"
              @mousemove="activeValue = item.value"
              @click="run(item)"
            >
              <span class="cm-row-ic">
                <component :is="item.iconComponent" v-if="item.iconComponent" v-bind="item.iconProps" />
                <Icon v-else-if="item.icon" :icon="item.icon" :width="15" :height="15" />
              </span>
              <span class="cm-row-label">{{ item.label }}</span>
              <span v-if="item.description" class="cm-row-desc">{{ item.description }}</span>
              <span v-if="item.shortcut" class="cm-row-keys">
                <kbd v-for="key in shortcutKeys(item.shortcut)" :key="key" class="cm-key">{{ key }}</kbd>
              </span>
              <span v-else-if="item.trailing" class="cm-row-trailing">{{ item.trailing }}</span>
            </button>
          </div>
          <div v-if="!sections.length" class="cm-empty">{{ emptyText }}</div>
        </div>

        <div class="cm-footer">
          <span class="cm-hint">选择 <kbd class="cm-key">↑</kbd><kbd class="cm-key">↓</kbd></span>
          <span class="cm-hint">打开 <kbd class="cm-key">↵</kbd></span>
          <span v-if="tabs.length" class="cm-hint">切换 <kbd class="cm-key">←</kbd><kbd class="cm-key">→</kbd></span>
          <span class="cm-hint">关闭 <kbd class="cm-key">Esc</kbd></span>
        </div>
      </div>
    </div>
  </Teleport>
</template>
