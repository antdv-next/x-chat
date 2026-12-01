<script setup lang="ts">
import { currentWindow } from "mygo-runtime";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { inApp } from "../api";
import { isMac } from "../store";

/** Minimize / maximize / close, drawn for Windows and Linux (macOS keeps its traffic lights). */
const show = computed(() => inApp && !isMac.value);

/** Lucide's window glyphs on their 24-unit grid, at the 16px size the desktop chrome uses. */
const iconClass = "w-[16px] h-[16px] fill-none stroke-current";

const maximized = ref(false);

function syncMaximized() {
  if (!show.value) return;
  void currentWindow
    .isMaximized()
    .then((value) => {
      maximized.value = value;
    })
    .catch(() => {});
}

async function toggleMaximize() {
  await currentWindow.toggleMaximize();
  syncMaximized();
}

onMounted(() => {
  syncMaximized();
  window.addEventListener("resize", syncMaximized);
});

onBeforeUnmount(() => window.removeEventListener("resize", syncMaximized));
</script>

<template>
  <div v-if="show" class="flex items-center ml-1 no-drag">
    <button
      class="w-[30px] h-[26px] border-0 p-0 bg-transparent rounded-[6px] grid place-items-center cursor-pointer text-ink-2 transition-colors duration-130 hover:bg-hover hover:text-ink"
      title="最小化"
      @click="currentWindow.minimize()"
    >
      <svg viewBox="0 0 24 24" :class="iconClass" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
        <path d="M5 12h14" />
      </svg>
    </button>
    <button
      class="w-[30px] h-[26px] border-0 p-0 bg-transparent rounded-[6px] grid place-items-center cursor-pointer text-ink-2 transition-colors duration-130 hover:bg-hover hover:text-ink"
      :title="maximized ? '还原' : '最大化'"
      @click="toggleMaximize()"
    >
      <svg viewBox="0 0 24 24" :class="iconClass" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
        <template v-if="maximized">
          <path d="m14 10 7-7" />
          <path d="M20 10h-6V4" />
          <path d="m3 21 7-7" />
          <path d="M4 14h6v6" />
        </template>
        <template v-else>
          <path d="M15 3h6v6" />
          <path d="m21 3-7 7" />
          <path d="m3 21 7-7" />
          <path d="M9 21H3v-6" />
        </template>
      </svg>
    </button>
    <button
      class="w-[30px] h-[26px] border-0 p-0 bg-transparent rounded-[6px] grid place-items-center cursor-pointer text-ink-2 transition-colors duration-130 hover:bg-[#e5484d] hover:text-white"
      title="关闭"
      @click="currentWindow.close()"
    >
      <svg viewBox="0 0 24 24" :class="iconClass" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
        <path d="M18 6 6 18" />
        <path d="m6 6 12 12" />
      </svg>
    </button>
  </div>
</template>
