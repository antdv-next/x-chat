<script setup lang="ts">
import { Conversations } from "@antdv-next/x";
import { Icon } from "@iconify/vue";
import { h, nextTick, onMounted, ref } from "vue";

// Faithful copy of the chat-list sticky structure from AppSidebar.vue:
// scroller > .xc-sec > .xc-sec-head.is-sticky + .xc-collapse > .xc-collapse-inner
// > Conversations.is-sticky-groups, with the same refreshStuckHeads logic.
const chatScrollEl = ref<HTMLElement | null>(null);
const STICKY_SECTION_H = 28;
let stuckFrame = 0;

function refreshStuckHeads() {
  const scroller = chatScrollEl.value;
  if (!scroller) return;
  // A sticky head sits above its own containing block once pinned, which is a
  // cheaper and more exact test than comparing against the scrollport top.
  const isStuck = (el: HTMLElement) => {
    const box = el.parentElement;
    if (!box) return false;
    const style = getComputedStyle(box);
    const restTop =
      box.getBoundingClientRect().top +
      (parseFloat(style.borderTopWidth) || 0) +
      (parseFloat(style.paddingTop) || 0);
    return el.getBoundingClientRect().top > restTop + 0.5;
  };
  for (const head of scroller.querySelectorAll<HTMLElement>(".xc-sec-head.is-sticky")) {
    head.classList.toggle("is-stuck", isStuck(head));
  }
  for (const title of scroller.querySelectorAll<HTMLElement>(
    ".xc-convs.is-sticky-groups .antd-conversations-group-title",
  )) {
    title.classList.toggle("is-stuck", isStuck(title));
  }
}

function onChatListScroll() {
  if (stuckFrame) return;
  stuckFrame = requestAnimationFrame(() => {
    stuckFrame = 0;
    refreshStuckHeads();
  });
}

const lucideIcon = (icon: `lucide:${string}`, size = 14, cls = "") =>
  h(Icon, { icon, width: size, height: size, class: cls });

const GROUPS = [
  { key: "x-chat", name: "x-chat", n: 7 },
  { key: "acp-hub", name: "acp-hub", n: 5 },
  { key: "notes", name: "notes", n: 4 },
  { key: "dotfiles", name: "dotfiles", n: 4 },
];
const RECENT_N = 6;

const expanded = ref(new Set(GROUPS.map((g) => g.key)));
const projOpen = ref(true);
const recentOpen = ref(true);

function renderFolderLabel(group: string) {
  const open = expanded.value.has(group);
  return h("div", { class: ["xc-folder-head", { "is-open": open }] }, [
    lucideIcon(open ? "lucide:folder-open" : "lucide:folder", 14, "xc-folder-ic"),
    h("span", { class: "xc-folder-name" }, group),
  ]);
}

const groupable = {
  label: renderFolderLabel,
  collapsible: true as const,
  expandedKeys: [...expanded.value],
  onExpand: (keys: string[]) => {
    expanded.value = new Set(keys);
  },
};

const projectItems = GROUPS.flatMap((g) =>
  Array.from({ length: g.n }, (_, i) => ({
    key: `${g.key}-${i}`,
    label: `${g.name} 里的对话 ${i + 1}`,
    group: g.key,
  })),
);
const recentItems = Array.from({ length: RECENT_N }, (_, i) => ({
  key: `r-${i}`,
  label: `未关联项目的对话 ${i + 1}`,
}));

onMounted(() => nextTick(refreshStuckHeads));
</script>

<template>
  <div class="sticky-repro">
    <div
      ref="chatScrollEl"
      class="xc-sidebar-scroll repro-scroll"
      @scroll="onChatListScroll"
    >
      <div class="xc-sec">
        <div class="xc-sec-head is-projects is-sticky" @click="projOpen = !projOpen">
          <Icon
            icon="lucide:chevron-down"
            :width="11"
            :height="11"
            class="xc-chevron flex-none"
            :class="{ 'is-open': projOpen }"
          />
          <span class="xc-sec-title">项目</span>
          <span class="xc-sec-count">20</span>
          <span class="xc-sec-acts">
            <span class="xc-conv-mini-btn" aria-hidden="true">
              <Icon icon="lucide:plus" :width="13" :height="13" />
            </span>
          </span>
        </div>
        <div class="xc-collapse" :class="{ 'is-open': projOpen }">
          <div class="xc-collapse-inner">
            <Conversations
              :items="projectItems"
              :groupable="groupable"
              class="xc-convs xc-chat-convs is-project-mode is-sticky-groups"
            />
          </div>
        </div>
      </div>

      <div class="xc-sec">
        <div class="xc-sec-head is-sticky" @click="recentOpen = !recentOpen">
          <Icon
            icon="lucide:chevron-down"
            :width="11"
            :height="11"
            class="xc-chevron flex-none"
            :class="{ 'is-open': recentOpen }"
          />
          <span class="xc-sec-title">最近</span>
          <span class="xc-sec-count">6</span>
          <span class="xc-sec-acts">
            <span class="xc-conv-mini-btn" aria-hidden="true">
              <Icon icon="lucide:plus" :width="13" :height="13" />
            </span>
          </span>
        </div>
        <div class="xc-collapse" :class="{ 'is-open': recentOpen }">
          <div class="xc-collapse-inner">
            <Conversations :items="recentItems" class="xc-convs xc-chat-convs" />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sticky-repro {
  width: 264px;
  height: 420px;
  display: flex;
  flex-direction: column;
  background: var(--bg-sidebar);
  border: 1px solid var(--border);
  border-radius: 12px;
  overflow: hidden;
}
.repro-scroll {
  flex: 1;
  min-height: 0;
  padding: 0 3px 12px 10px;
}
/* Mirrors .xc-chat-scroll in overrides.css: no top padding so pinned heads sit
   flush against the scrollport edge, resting 2px offset on the first block. */
.repro-scroll > :first-child {
  margin-top: 2px;
}
</style>
