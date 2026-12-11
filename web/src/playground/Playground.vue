<script setup lang="ts">
import { ProConfigProvider } from "@antdv-next/pro";
import proZhCN from "@antdv-next/pro/locale/zh_CN";
import { XProvider } from "@antdv-next/x";
import { XProProvider, zhCN as xProZhCN } from "@antdv-next/x-pro";
import { App as AntApp, ConfigProvider, Segmented, Switch } from "antdv-next";
import { computed, ref, watchEffect } from "vue";
import { antdThemeFor } from "../theme";
import { COLUMNS, type Mode } from "./mock";
import PlaygroundSidebar from "./PlaygroundSidebar.vue";
import StickyRepro from "./StickyRepro.vue";
import StickyReproPanels from "./StickyReproPanels.vue";

const MODE_LABEL: Record<Mode, string> = { chat: "对话", bot: "Bot", space: "协作空间" };

const saved = localStorage.getItem("xchat.playground.dark");
const dark = ref(saved === null ? matchMedia("(prefers-color-scheme: dark)").matches : saved === "1");
const solid = ref(false);

watchEffect(() => {
  document.documentElement.dataset.theme = dark.value ? "dark" : "light";
  document.documentElement.dataset.bg = solid.value ? "solid" : "acrylic";
  localStorage.setItem("xchat.playground.dark", dark.value ? "1" : "0");
});

const theme = computed(() => antdThemeFor(dark.value, solid.value));
</script>

<template>
  <ConfigProvider :theme="theme">
    <XProvider :theme="theme">
      <XProProvider :theme="theme" :locale="xProZhCN">
        <ProConfigProvider :locale="proZhCN">
          <AntApp>
            <div class="pg">
              <div v-if="!solid" class="ambient" aria-hidden="true">
                <span class="blob a" />
                <span class="blob b" />
                <span class="blob c" />
              </div>

              <header class="pg-head">
                <div>
                  <h1>侧栏 Playground</h1>
                  <p>dev-only：用真实的 antdv-next / x / x-pro / pro 组件调三个模式，不参与 build。</p>
                </div>
                <div class="pg-controls">
                  <Segmented
                    :value="dark ? 'dark' : 'light'"
                    :options="[
                      { label: '浅色', value: 'light' },
                      { label: '深色', value: 'dark' },
                    ]"
                    @change="(v) => (dark = v === 'dark')"
                  />
                  <label class="solid-toggle">
                    <Switch size="small" :checked="solid" @change="(v) => (solid = Boolean(v))" />
                    <span>纯色背景</span>
                  </label>
                </div>
              </header>

              <div class="stage">
                <div v-for="col in COLUMNS" :key="col.mode" class="col">
                  <h2>{{ col.title }} <span>· {{ MODE_LABEL[col.mode] }}</span></h2>
                  <PlaygroundSidebar :initial-mode="col.mode" />
                </div>

                <div class="col">
                  <h2>吸顶复现 <span>· 项目/文件夹 sticky</span></h2>
                  <StickyRepro />
                </div>

                <div class="col">
                  <h2>吸顶复现 <span>· Bot/协作空间 sticky</span></h2>
                  <StickyReproPanels />
                </div>
              </div>

              <section class="notes">
                <div class="card">
                  <h3>这个 playground 是什么</h3>
                  <ul>
                    <li>入口：<code>pnpm dev:playground</code>（或 <code>pnpm dev:web</code> 后访问 <code>/playground.html</code>）。</li>
                    <li>依赖真组件：<code>CategorySearch</code> 来自 <code>@antdv-next/pro</code>；主题、气泡、弹出层来自 antdv-next / x / x-pro。</li>
                    <li>数据在 <code>web/src/playground/mock.ts</code>，交互在 <code>PlaygroundSidebar.vue</code>，随便改。</li>
                  </ul>
                </div>
                <div class="card">
                  <h3>已知待办</h3>
                  <ul>
                    <li>CategorySearch 会挂载真组件：输入框内是类别标签，浮层默认挂在 body，避免被侧栏 <code>overflow:hidden</code> 裁切。</li>
                    <li>时间维度先没接：需要给 mock 加时间戳，再配 <code>dateRange</code> 维度。</li>
                    <li>归档入口、通知弹层只是占位，还没有真实数据源。</li>
                  </ul>
                </div>
              </section>
            </div>
          </AntApp>
        </ProConfigProvider>
      </XProProvider>
    </XProvider>
  </ConfigProvider>
</template>

<style scoped>
.pg {
  position: relative;
  min-height: 100vh;
  padding: 28px 24px 72px;
  overflow: hidden;
}
.ambient {
  position: fixed;
  inset: 0;
  pointer-events: none;
  z-index: 0;
}
.blob {
  position: absolute;
  border-radius: 50%;
  filter: blur(95px);
}
.blob.a {
  width: 560px;
  height: 560px;
  top: -180px;
  left: -100px;
  background: rgba(125, 179, 255, 0.3);
}
.blob.b {
  width: 520px;
  height: 520px;
  top: 12%;
  right: -140px;
  background: rgba(186, 168, 255, 0.22);
}
.blob.c {
  width: 480px;
  height: 480px;
  bottom: -200px;
  left: 34%;
  background: rgba(125, 224, 212, 0.18);
}
:global([data-theme="dark"]) .blob.a {
  background: rgba(56, 139, 253, 0.13);
}
:global([data-theme="dark"]) .blob.b {
  background: rgba(129, 140, 248, 0.11);
}
:global([data-theme="dark"]) .blob.c {
  background: rgba(20, 184, 166, 0.08);
}

.pg-head {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: flex-end;
  gap: 16px;
  max-width: 1180px;
  margin: 0 auto 22px;
}
.pg-head h1 {
  margin: 0;
  font-size: 19px;
  font-weight: 600;
  letter-spacing: -0.01em;
}
.pg-head p {
  margin: 4px 0 0;
  font-size: 12.5px;
  color: var(--text-3);
}
.pg-controls {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 12px;
}
.solid-toggle {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-2);
  cursor: pointer;
}

.stage {
  position: relative;
  z-index: 1;
  max-width: 1180px;
  margin: 0 auto;
  display: flex;
  gap: 22px;
  align-items: flex-start;
  flex-wrap: wrap;
}
.col {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.col h2 {
  margin: 0;
  font-size: 12px;
  font-weight: 560;
  color: var(--text-3);
  letter-spacing: 0.02em;
}
.col h2 span {
  color: var(--text-2);
}

.notes {
  position: relative;
  z-index: 1;
  max-width: 1180px;
  margin: 34px auto 0;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: 14px;
}
.card {
  padding: 14px 16px;
  border-radius: 12px;
  border: 1px solid var(--border);
  background: var(--surface);
}
.card h3 {
  margin: 0 0 8px;
  font-size: 12.5px;
  font-weight: 600;
}
.card ul {
  margin: 0;
  padding-left: 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-2);
}
.card code {
  font-family: var(--mono);
  font-size: 11px;
  padding: 1px 4px;
  border-radius: 4px;
  background: var(--active);
  color: var(--text);
}
</style>
