<script setup lang="ts">
import {
  CheckOutlined,
  CloseOutlined,
  DesktopOutlined,
  EditOutlined,
  LaptopOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { App as AntApp, Button, ConfigProvider, message } from "antdv-next";
import { XProvider } from "@antdv-next/x";
import { XProProvider, zhCN as xProZhCN } from "@antdv-next/x-pro";
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { defineSkeletonAsyncComponent } from "./asyncComponent";
import AppSidebar from "./components/AppSidebar.vue";
import ChatView from "./components/ChatView.vue";
import NewChat from "./components/NewChat.vue";
import { api, inApp } from "./api";
import { openEditRemoteHost, remoteState } from "./remote/hosts";
import {
  activeSpace,
  activeWorkspaceCwd,
  dispose,
  init,
  initEditorWindow,
  isDark,
  isMobile,
  newConversation,
  openWorkspaceFile,
  openWorkspaceSearch,
  resolveWorkspaceRelPath,
  refreshRemoteStatus,
  store,
  switchToRemoteHost,
  themeBackground,
} from "./store";
import { antdThemeFor } from "./theme";
import { editorDisplayMode, isDetachedEditorWindow, useNativeEditorWindow } from "./workspaceEditor";

const BotsDialog = defineSkeletonAsyncComponent(() => import("./components/BotsDialog.vue"), "modal");
const BotWelcome = defineSkeletonAsyncComponent(() => import("./components/BotWelcome.vue"), "view");
const EditHostModal = defineSkeletonAsyncComponent(() => import("./components/EditHostModal.vue"), "modal");
const PairHostModal = defineSkeletonAsyncComponent(() => import("./components/PairHostModal.vue"), "modal");
const SettingsDialog = defineSkeletonAsyncComponent(() => import("./components/SettingsDialog.vue"), "modal");
const SpaceDialog = defineSkeletonAsyncComponent(() => import("./components/SpaceDialog.vue"), "modal");
const SpaceView = defineSkeletonAsyncComponent(() => import("./components/SpaceView.vue"), "view");
const SpaceWelcome = defineSkeletonAsyncComponent(() => import("./components/SpaceWelcome.vue"), "view");
const FloatingCodeWindow = defineAsyncComponent(() => import("./components/FloatingCodeWindow.vue"));
const WorkspacePanel = defineSkeletonAsyncComponent(() => import("./components/WorkspacePanel.vue"), "panel");

const settingsMounted = ref(store.settingsOpen);
const botsMounted = ref(store.botsOpen);
const spaceDialogMounted = ref(store.spaceDialogOpen);
const workspaceMounted = ref(store.workspaceOpen);
const pairModalMounted = ref(remoteState.pairModalOpen);
const editHostModalMounted = ref(Boolean(remoteState.editingHostId));
watch(() => store.settingsOpen, (open) => { if (open) settingsMounted.value = true; });
watch(() => store.botsOpen, (open) => { if (open) botsMounted.value = true; });
watch(() => store.spaceDialogOpen, (open) => { if (open) spaceDialogMounted.value = true; });
watch(() => store.workspaceOpen, (open) => { if (open) workspaceMounted.value = true; });
watch(() => remoteState.pairModalOpen, (open) => { if (open) pairModalMounted.value = true; });
watch(() => remoteState.editingHostId, (id) => { if (id) editHostModalMounted.value = true; });

async function approvePendingPair(id: string) {
  try {
    await api.remoteApprovePair(id);
    message.success("已批准远程设备配对");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function rejectPendingPair(id: string) {
  try {
    await api.remoteRejectPair(id);
    message.info("已拒绝配对请求");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

const theme = computed(() => antdThemeFor(isDark.value, themeBackground.value === "solid"));
const textAreaConfig = { changeOnComposing: true };

const mod = navigator.platform.includes("Mac") ? (e: KeyboardEvent) => e.metaKey : (e: KeyboardEvent) => e.ctrlKey;

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape" && isMobile.value && !store.sidebarCollapsed) {
    e.preventDefault();
    store.sidebarCollapsed = true;
    return;
  }
  if (!mod(e)) return;
  const key = e.key.toLowerCase();
  if (key === "n") {
    e.preventDefault();
    newConversation();
  } else if (key === "k") {
    e.preventDefault();
    store.sidebarCollapsed = false;
    requestAnimationFrame(() => {
      const id = store.navMode === "bot" ? "bot-search" : store.navMode === "space" ? "space-search" : "conv-search";
      document.getElementById(id)?.focus();
    });
  } else if (key === "b") {
    e.preventDefault();
    store.sidebarCollapsed = !store.sidebarCollapsed;
  } else if (key === "j") {
    e.preventDefault();
    store.workspaceOpen = !store.workspaceOpen;
  } else if (key === "f" && e.shiftKey) {
    e.preventDefault();
    openWorkspaceSearch();
  } else if (key === ",") {
    e.preventDefault();
    store.settingsOpen = true;
  }
}

// Custom acrylic context menu (prevents raw WKWebView Reload / Inspect Element menu;
// hold Shift + Right-Click anytime to open native Inspect Element).
const ctxMenu = ref<{
  open: boolean;
  x: number;
  y: number;
  selectedText: string;
  target: HTMLInputElement | HTMLTextAreaElement | null;
}>({ open: false, x: 0, y: 0, selectedText: "", target: null });

function closeCtxMenu() {
  if (ctxMenu.value.open) ctxMenu.value.open = false;
}

function onContextMenu(e: MouseEvent) {
  if (e.shiftKey) return;
  e.preventDefault();
  const targetEl = e.target as HTMLElement | null;
  const editable =
    targetEl instanceof HTMLInputElement || targetEl instanceof HTMLTextAreaElement ? targetEl : null;
  const selectedText = window.getSelection()?.toString() ?? "";
  if (!selectedText && !editable) {
    closeCtxMenu();
    return;
  }
  const menuW = 148;
  const menuH = editable ? 116 : 44;
  const x = Math.min(e.clientX, window.innerWidth - menuW - 8);
  const y = Math.min(e.clientY, window.innerHeight - menuH - 8);
  ctxMenu.value = { open: true, x, y, selectedText, target: editable };
}

async function ctxCopy() {
  const txt = ctxMenu.value.selectedText;
  closeCtxMenu();
  if (!txt) return;
  try {
    await navigator.clipboard.writeText(txt);
    message.success("已复制");
  } catch {
    document.execCommand("copy");
  }
}

async function ctxPaste() {
  const el = ctxMenu.value.target;
  closeCtxMenu();
  if (!el) return;
  try {
    const clip = await navigator.clipboard.readText();
    if (!clip) return;
    el.focus();
    const start = el.selectionStart ?? el.value.length;
    const end = el.selectionEnd ?? el.value.length;
    el.setRangeText(clip, start, end, "end");
    el.dispatchEvent(new Event("input", { bubbles: true }));
  } catch {
    document.execCommand("paste");
  }
}

function ctxSelectAll() {
  const el = ctxMenu.value.target;
  closeCtxMenu();
  if (el) {
    el.focus();
    el.select();
  }
}

async function openSpaceLink(href: string, cwd: string, spaceDir: string) {
  const rel = cwd ? resolveWorkspaceRelPath(href, cwd) : null;
  const metaRel = spaceDir ? resolveWorkspaceRelPath(href, spaceDir) : null;
  if (rel && metaRel && rel === metaRel) {
    // Relative link in space mode: prefer the active working directory, but fall
    // back to spaceDir when the file only exists there (e.g. legacy outputs/).
    try {
      await api.workspaceFileInfo(cwd, rel);
      if (openWorkspaceFile(href, cwd)) {
        store.spaceFileScope = "workspace";
        return;
      }
    } catch {
      try {
        await api.workspaceFileInfo(spaceDir, metaRel);
        if (openWorkspaceFile(href, spaceDir)) {
          store.spaceFileScope = "meta";
          return;
        }
      } catch {
        // Neither exists on disk; fall back to opening against the working dir.
      }
    }
  }
  if (rel && openWorkspaceFile(href, cwd)) {
    store.spaceFileScope = "workspace";
    return;
  }
  if (metaRel && openWorkspaceFile(href, spaceDir)) {
    store.spaceFileScope = "meta";
  }
}

// Links in the transcript (and anywhere else): files inside the active
// workspace open directly in the right-hand file tree; web links and external
// paths go through the host (browser / file manager).
function onLinkClick(e: MouseEvent) {
  const anchor = e.target instanceof Element ? e.target.closest("a[href]") : null;
  const href = anchor?.getAttribute("href") ?? "";
  if (!href || href.startsWith("#")) return;
  const cwd = activeWorkspaceCwd.value;
  const spaceDir = store.navMode === "space" ? activeSpace.value?.dir || "" : "";
  if (spaceDir && spaceDir !== cwd) {
    const rel = cwd ? resolveWorkspaceRelPath(href, cwd) : null;
    const metaRel = resolveWorkspaceRelPath(href, spaceDir);
    if (rel || metaRel) {
      e.preventDefault();
      e.stopPropagation();
      void openSpaceLink(href, cwd, spaceDir);
      return;
    }
  } else if (cwd && openWorkspaceFile(href, cwd)) {
    e.preventDefault();
    e.stopPropagation();
    return;
  }
  if (!inApp) return;
  e.preventDefault();
  e.stopPropagation();
  void api
    .openLink(href, cwd)
    .catch((err) => message.error(err instanceof Error ? err.message : String(err)));
}

onMounted(() => {
  if (isDetachedEditorWindow) {
    window.addEventListener("pointerdown", closeCtxMenu);
    window.addEventListener("blur", closeCtxMenu);
    void initEditorWindow();
    return;
  }
  window.addEventListener("keydown", onKey);
  window.addEventListener("click", onLinkClick, true);
  window.addEventListener("pointerdown", closeCtxMenu);
  window.addEventListener("blur", closeCtxMenu);
  void init();
});
onBeforeUnmount(() => {
  if (!isDetachedEditorWindow) {
    window.removeEventListener("keydown", onKey);
    window.removeEventListener("click", onLinkClick, true);
  }
  window.removeEventListener("pointerdown", closeCtxMenu);
  window.removeEventListener("blur", closeCtxMenu);
  dispose();
});
</script>

<template>
  <ConfigProvider :theme="theme" :text-area="textAreaConfig">
    <XProvider :theme="theme">
      <XProProvider :theme="theme" :locale="xProZhCN">
        <AntApp>
          <div class="flex h-100dvh overflow-hidden relative bg-bg" @contextmenu="onContextMenu">
            <FloatingCodeWindow v-if="isDetachedEditorWindow" standalone />
            <template v-else>
              <!-- Subtle Beacon-style ambient light layer refracted through acrylic panels -->
              <div v-if="themeBackground !== 'solid'" class="fixed inset-0 pointer-events-none overflow-hidden z-0" aria-hidden="true">
                <span
                  class="absolute rounded-full blur-[95px] will-change-transform w-[560px] h-[560px] -top-[180px] -left-[100px]"
                  :class="isDark ? 'bg-[rgba(56,139,253,0.14)]' : 'bg-[rgba(125,179,255,0.32)]'"
                />
                <span
                  class="absolute rounded-full blur-[95px] will-change-transform w-[520px] h-[520px] top-[12%] -right-[140px]"
                  :class="isDark ? 'bg-[rgba(129,140,248,0.12)]' : 'bg-[rgba(186,168,255,0.24)]'"
                />
                <span
                  class="absolute rounded-full blur-[95px] will-change-transform w-[480px] h-[480px] -bottom-[200px] left-[34%]"
                  :class="isDark ? 'bg-[rgba(20,184,166,0.085)]' : 'bg-[rgba(125,224,212,0.2)]'"
                />
              </div>

              <div v-if="!store.ready && store.remoteStandby" class="flex-1 relative z-1 grid place-content-center justify-items-center px-4">
                <div class="w-full max-w-[440px] rounded-[16px] bg-modal border border-solid border-line shadow-card p-6 flex flex-col gap-4">
                  <div class="flex items-center gap-2.5">
                    <div class="w-9 h-9 rounded-[10px] grid place-items-center bg-hover border border-solid border-line text-ink">
                      <SafetyCertificateOutlined class="text-[18px]" />
                    </div>
                    <div>
                      <div class="text-[15px] font-semibold text-ink">x-chat 多机工作台</div>
                      <div class="text-[12px] text-ink-3">端到端加密（X25519 + AES-256-GCM），零中心服务器</div>
                    </div>
                  </div>

                  <p v-if="store.bootError" role="alert" class="m-0 rounded-[8px] bg-err-soft text-err px-3 py-2 text-[12px]">
                    {{ store.bootError }}
                  </p>

                  <Button
                    v-if="inApp || remoteState.hasLocalHost"
                    block
                    @click="switchToRemoteHost(null)"
                  >
                    <template #icon><LaptopOutlined /></template>
                    返回本机工作台{{ remoteState.localDeviceName ? `（${remoteState.localDeviceName}）` : "" }}
                  </Button>

                  <div v-if="remoteState.hosts.length > 0" class="flex flex-col gap-2">
                    <div class="text-[11.5px] text-ink-3">选择已配对的远程机器：</div>
                    <div
                      v-for="h in remoteState.hosts"
                      :key="h.deviceId"
                      class="w-full rounded-[10px] border border-solid border-line bg-hover hover:bg-active flex items-center gap-1 pr-2 transition-colors"
                    >
                      <button
                        type="button"
                        class="flex-1 min-w-0 border-0 bg-transparent px-3.5 py-2.5 flex items-center gap-2.5 text-left cursor-pointer"
                        @click="switchToRemoteHost(h.deviceId)"
                      >
                        <DesktopOutlined class="text-[15px] text-ink flex-none" />
                        <div class="min-w-0 flex-1">
                          <div class="text-[13px] font-medium text-ink truncate">{{ h.deviceName }}</div>
                          <div class="text-[11px] font-mono text-ink-3 truncate">
                            {{ h.endpoints[0]?.url || h.fingerprint }}
                          </div>
                        </div>
                      </button>
                      <button
                        type="button"
                        class="inline-grid place-items-center w-7 h-7 rounded-[7px] border-0 bg-transparent text-ink-3 hover:bg-surface hover:text-ink cursor-pointer p-0 flex-none"
                        :aria-label="`编辑 ${h.deviceName}`"
                        @click="openEditRemoteHost(h.deviceId)"
                      >
                        <EditOutlined class="text-[12.5px]" />
                      </button>
                    </div>
                  </div>

                  <Button type="primary" block @click="remoteState.pairModalOpen = true">
                    <template #icon><PlusOutlined /></template>
                    配对新的远程机器
                  </Button>
                </div>
              </div>
              <div v-else-if="!store.ready" class="flex-1 relative z-1 grid place-content-center justify-items-center gap-3">
                <div
                  class="w-[42px] h-[42px] rounded-[12px] grid place-items-center bg-surface glass border border-solid border-line-strong shadow-card text-ink animate-xc-pulse"
                  aria-hidden="true"
                >
                  <svg viewBox="0 0 24 24" fill="none" class="w-5 h-5">
                    <rect x="3" y="4" width="18" height="14" rx="4" stroke="currentColor" stroke-width="2" />
                    <path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
                    <path d="M9 18l-2 3v-3" fill="currentColor" />
                  </svg>
                </div>
                <p v-if="store.bootError" class="max-w-[460px] text-[13px] text-err text-center m-0 selectable">{{ store.bootError }}</p>
                <p v-else class="text-ink-3 text-[13px] m-0">正在准备你的工作台…</p>
                <Button v-if="store.bootError && !inApp" size="small" @click="remoteState.pairModalOpen = true">
                  连接其他远程桌面端
                </Button>
              </div>
              <template v-else>
                <div
                  v-if="isMobile && !store.sidebarCollapsed"
                  class="fixed inset-0 z-39 bg-[var(--avatar-mask)] backdrop-blur-[2px] transition-opacity duration-200"
                  aria-hidden="true"
                  @click="store.sidebarCollapsed = true"
                />
                <div
                  class="xc-sidebar-slot flex-none h-full overflow-hidden relative z-2 glass border-0 border-r border-solid transition-[width,background-color,border-color] ease-xc"
                  :role="isMobile && !store.sidebarCollapsed ? 'dialog' : undefined"
                  :aria-modal="isMobile && !store.sidebarCollapsed ? 'true' : undefined"
                  :aria-label="isMobile && !store.sidebarCollapsed ? '导航侧栏' : undefined"
                  :class="
                    store.sidebarCollapsed
                      ? 'is-collapsed w-0 bg-transparent border-r-transparent pointer-events-none duration-220'
                      : 'w-[262px] bg-sidebar border-r-line duration-240'
                  "
                >
                  <AppSidebar />
                </div>
                <main
                  class="flex-1 min-w-0 flex relative z-1 bg-transparent"
                  :inert="isMobile && !store.sidebarCollapsed"
                >
                  <div class="flex-1 min-w-0 flex flex-col h-full min-h-0">
                    <template v-if="store.navMode === 'space'">
                      <SpaceView v-if="store.activeSpaceId && store.spaces[store.activeSpaceId]" />
                      <SpaceWelcome v-else />
                    </template>
                    <template v-else-if="store.navMode === 'bot'">
                      <ChatView v-if="store.activeId && store.metas[store.activeId]?.botId" />
                      <BotWelcome v-else />
                    </template>
                    <template v-else>
                      <ChatView v-if="store.activeId && store.metas[store.activeId] && !store.metas[store.activeId].botId" />
                      <NewChat v-else />
                    </template>
                  </div>
                  <WorkspacePanel
                    v-if="workspaceMounted"
                    :open="store.workspaceOpen"
                    :cwd="activeWorkspaceCwd"
                    @close="store.workspaceOpen = false"
                  />
                </main>
                <SettingsDialog v-if="settingsMounted" v-model:open="store.settingsOpen" />
                <BotsDialog v-if="botsMounted" v-model:open="store.botsOpen" />
                <SpaceDialog v-if="spaceDialogMounted" v-model:open="store.spaceDialogOpen" />
                <FloatingCodeWindow v-if="editorDisplayMode === 'floating' && !useNativeEditorWindow" />
              </template>

              <PairHostModal v-if="pairModalMounted" v-model:open="remoteState.pairModalOpen" />
              <EditHostModal v-if="editHostModalMounted" />

              <!-- Global floating approval card for incoming remote pairing requests -->
              <div
                v-if="!remoteState.activeHostId && (store.remoteStatus?.pendingPairs?.length ?? 0) > 0"
                class="fixed top-3 right-3 z-[1500] w-[320px] flex flex-col gap-2"
              >
                <div
                  v-for="p in store.remoteStatus?.pendingPairs ?? []"
                  :key="p.id"
                  class="rounded-[12px] bg-modal glass border border-solid border-line-strong shadow-pop p-3 flex flex-col gap-2"
                >
                  <div class="flex items-center gap-2 text-[12.5px] font-semibold text-ink">
                    <SafetyCertificateOutlined class="text-warn" />
                    <span>新的远程设备请求配对</span>
                  </div>
                  <div class="text-[12px] text-ink-2">
                    <div class="font-medium text-ink truncate">{{ p.name }}</div>
                    <div class="mt-1.5 inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[7px] bg-warn-soft font-mono text-[12.5px] font-semibold tracking-[0.06em] text-ink">
                      指纹 {{ p.fingerprint }}
                    </div>
                    <div class="text-[11px] text-ink-3 mt-1">请与手机端显示的指纹核对一致后再批准</div>
                  </div>
                  <div class="flex items-center justify-end gap-1.5">
                    <Button size="small" danger @click="rejectPendingPair(p.id)">
                      <template #icon><CloseOutlined /></template>
                      拒绝
                    </Button>
                    <Button size="small" type="primary" @click="approvePendingPair(p.id)">
                      <template #icon><CheckOutlined /></template>
                      批准接入
                    </Button>
                  </div>
                </div>
              </div>
            </template>

            <div
              v-if="ctxMenu.open"
              class="fixed z-[2000] min-w-[132px] p-[5px] rounded-[11px] bg-surface-strong glass border border-solid border-line-strong shadow-pop flex flex-col gap-[2px]"
              :style="{ left: `${ctxMenu.x}px`, top: `${ctxMenu.y}px` }"
              @pointerdown.stop
            >
              <button
                v-if="ctxMenu.selectedText"
                class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer transition-colors duration-120 hover:bg-hover"
                @click="ctxCopy"
              >
                复制
              </button>
              <button
                v-if="ctxMenu.target"
                class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer transition-colors duration-120 hover:bg-hover"
                @click="ctxPaste"
              >
                粘贴
              </button>
              <button
                v-if="ctxMenu.target"
                class="w-full border-0 bg-transparent text-ink text-[12.5px] text-left px-[10px] py-[6px] rounded-[7px] cursor-pointer transition-colors duration-120 hover:bg-hover"
                @click="ctxSelectAll"
              >
                全选
              </button>
            </div>
          </div>
        </AntApp>
      </XProProvider>
    </XProvider>
  </ConfigProvider>
</template>
