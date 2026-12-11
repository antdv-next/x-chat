<script setup lang="ts">
import { Conversations } from "@antdv-next/x";
import { Icon } from "@iconify/vue";
import { h, nextTick, onMounted, ref } from "vue";

// Faithful copy of the bot / space list structure from AppSidebar.vue so the
// sticky group heads can be scrolled and measured without the real app data.
const rootEl = ref<HTMLElement | null>(null);
let frame = 0;

function isStuck(el: HTMLElement) {
  const box = el.parentElement;
  if (!box) return false;
  const style = getComputedStyle(box);
  const restTop =
    box.getBoundingClientRect().top +
    (parseFloat(style.borderTopWidth) || 0) +
    (parseFloat(style.paddingTop) || 0);
  return el.getBoundingClientRect().top > restTop + 0.5;
}

function refresh() {
  const root = rootEl.value;
  if (!root) return;
  for (const scroller of root.querySelectorAll<HTMLElement>(".repro-scroll")) {
    for (const title of scroller.querySelectorAll<HTMLElement>(
      ".xc-convs.is-sticky-bots .antd-conversations-group-title",
    )) {
      title.classList.toggle("is-stuck", isStuck(title));
    }
    for (const head of scroller.querySelectorAll<HTMLElement>(".xc-space-head")) {
      head.classList.toggle("is-stuck", isStuck(head));
    }
  }
}

function onScroll() {
  if (frame) return;
  frame = requestAnimationFrame(() => {
    frame = 0;
    refresh();
  });
}

const BOTS = [
  { key: "reviewer", name: "Reviewer" },
  { key: "planner", name: "Planner" },
  { key: "coder", name: "Coder" },
];

const botItems = BOTS.flatMap((bot) =>
  Array.from({ length: 7 }, (_, i) => ({
    key: `${bot.key}-${i}`,
    label: `${bot.name} 的会话 ${i + 1}`,
    group: bot.key,
  })),
);

const botGroupable = {
  label: (group: string) => {
    const name = BOTS.find((bot) => bot.key === group)?.name ?? group;
    return h("div", { class: ["xc-folder-head", "xc-bot-head", { "is-open": true }] }, [
      h("span", { class: "xc-bot-ava" }, [h("span", { class: "repro-ava" }, name.slice(0, 1))]),
      h("span", { class: "xc-folder-name" }, name),
      h(Icon, { icon: "lucide:chevron-down", width: 11, height: 11, class: "xc-chevron is-open" }),
    ]);
  },
  collapsible: true as const,
  expandedKeys: BOTS.map((bot) => bot.key),
};

const SPACES = [
  { id: "fe", name: "前端重构", sessions: 7 },
  { id: "be", name: "后端接入", sessions: 6 },
  { id: "design", name: "设计走查", sessions: 6 },
];

onMounted(() => nextTick(refresh));
</script>

<template>
  <div ref="rootEl" class="panels">
    <div class="panel">
      <h3>Bot</h3>
      <div class="xc-sidebar-scroll repro-scroll" @scroll="onScroll">
        <Conversations
          :items="botItems"
          :groupable="botGroupable"
          class="xc-convs xc-chat-convs is-project-mode is-sticky-bots"
        />
      </div>
    </div>

    <div class="panel">
      <h3>协作空间</h3>
      <div class="xc-sidebar-scroll repro-scroll" @scroll="onScroll">
        <div class="xc-sec">
          <div class="flex flex-col gap-1.5">
            <div v-for="(sp, i) in SPACES" :key="sp.id" class="flex flex-col gap-[2px]">
              <div
                class="xc-space-head group/sp min-h-[34px] px-2 py-1.5 rounded-[9px] flex items-center gap-1.5 cursor-pointer select-none"
                :class="[
                  i === 0 ? 'bg-hover/90 text-ink' : 'bg-transparent text-ink-2 hover:bg-hover hover:text-ink',
                  { 'is-active': i === 0 },
                ]"
              >
                <span class="repro-stack">
                  <span class="repro-ava">A</span>
                  <span class="repro-ava is-b">B</span>
                </span>
                <div class="flex-1 min-w-0 flex flex-col">
                  <span class="truncate text-[12.5px] fw-600 leading-[1.3]">{{ sp.name }}</span>
                  <span class="truncate text-[10px] font-mono text-ink-3 leading-[1.25] mt-[1px]">~/dev/{{ sp.id }}</span>
                </div>
                <span class="w-[14px] h-[14px] inline-grid place-items-center text-ink-3 flex-none">
                  <Icon icon="lucide:chevron-down" :width="11" :height="11" class="xc-chevron is-open" />
                </span>
              </div>
              <div class="xc-collapse is-open">
                <div class="xc-collapse-inner pl-2.5 pt-[2px] pb-[2px] flex flex-col gap-[1px]">
                  <div
                    v-for="n in sp.sessions"
                    :key="n"
                    class="ss-row relative w-full border border-solid border-transparent pl-2.5 pr-2 h-[26px] rounded-[8px] flex items-center gap-1.5 text-ink-2"
                  >
                    <Icon icon="lucide:hash" :width="12" :height="12" class="flex-none text-ink-3/75" />
                    <span class="ss-title flex-1 min-w-0 truncate text-[12.5px]">{{ sp.name }} 会话 {{ n }}</span>
                    <span class="font-mono text-[10px] text-ink-3 flex-none">2h</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.panels {
  display: flex;
  gap: 16px;
  align-items: flex-start;
}
.panel {
  width: 264px;
}
.panel h3 {
  margin: 0 0 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-2);
}
.repro-scroll {
  height: 420px;
  padding: 0 3px 12px 10px;
  background: var(--bg-sidebar);
  border: 1px solid var(--border);
  border-radius: 12px;
  overflow-y: auto;
}
.repro-ava {
  width: 20px;
  height: 20px;
  border-radius: 6px;
  background: var(--surface);
  border: 1px solid var(--border);
  display: inline-grid;
  place-items: center;
  font-size: 9px;
  color: var(--text-2);
}
.repro-stack {
  display: flex;
  flex: none;
}
.repro-stack .repro-ava + .repro-ava {
  margin-left: -6px;
}
</style>
