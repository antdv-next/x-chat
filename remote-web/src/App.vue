<script setup lang="ts">
import {
  BellOutlined,
  BulbOutlined,
  DesktopOutlined,
  FolderOpenOutlined,
  MenuOutlined,
  PlusOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { App as AntApp, Badge, Button, ConfigProvider, Tag, Tooltip, message } from "antdv-next";
import { computed, onMounted } from "vue";
import { antdThemeFor } from "../../web/src/theme";
import FleetSidebar from "./components/FleetSidebar.vue";
import NewRemoteChat from "./components/NewRemoteChat.vue";
import PairDeviceModal from "./components/PairDeviceModal.vue";
import RemoteChatView from "./components/RemoteChatView.vue";
import RemoteFilesDrawer from "./components/RemoteFilesDrawer.vue";
import {
  activeHost,
  activeMeta,
  connectHost,
  cycleTheme,
  initRemoteApp,
  isDark,
  openConversation,
  pendingApprovalMetas,
  reconnectActive,
  remoteStore,
} from "./state";

const theme = computed(() => antdThemeFor(isDark.value, false));

const connBadge = computed(() => {
  switch (remoteStore.connStatus) {
    case "connected":
      return { color: "green", text: `E2EE · ${remoteStore.connRoute || "已加密"}` };
    case "connecting":
    case "reconnecting":
      return { color: "blue", text: "连接中…" };
    case "waiting_approval":
      return { color: "orange", text: "等待桌面批准…" };
    case "error":
      return { color: "red", text: "连接断开" };
    default:
      return { color: "default", text: "未连接" };
  }
});

async function jumpToPending() {
  const first = pendingApprovalMetas.value[0];
  if (!first) return;
  await openConversation(first.id);
}

async function onRetry() {
  try {
    await reconnectActive();
    message.success("已重新连接");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function quickConnect(deviceId: string) {
  try {
    await connectHost(deviceId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

onMounted(() => {
  void initRemoteApp();
});
</script>

<template>
  <ConfigProvider :theme="theme">
    <AntApp>
      <div class="flex h-100dvh w-full overflow-hidden relative bg-bg">
        <!-- Mobile backdrop when sidebar drawer is open -->
        <div
          v-if="remoteStore.sidebarOpen"
          class="fixed inset-0 z-50 bg-black/35 md:hidden"
          @click="remoteStore.sidebarOpen = false"
        />

        <!-- Left Fleet & Conversation Sidebar -->
        <div
          v-show="remoteStore.sidebarOpen"
          class="rc-sidebar-wrap flex-none h-full"
        >
          <FleetSidebar />
        </div>

        <!-- Main Remote Control Surface -->
        <div class="flex-1 min-w-0 flex flex-col h-full">
          <!-- Top Control Bar -->
          <header class="flex-none h-[50px] px-3 sm:px-4 border-0 border-b border-solid border-line bg-surface rc-glass flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <Button
                size="small"
                type="text"
                aria-label="切换设备与会话侧栏"
                @click="remoteStore.sidebarOpen = !remoteStore.sidebarOpen"
              >
                <template #icon><MenuOutlined /></template>
              </Button>

              <div class="flex items-center gap-2 min-w-0">
                <SafetyCertificateOutlined
                  class="text-[15px] flex-none"
                  :class="remoteStore.connStatus === 'connected' ? 'text-ok' : 'text-ink-3'"
                />
                <span class="text-[13.5px] font-semibold text-ink truncate">
                  {{ activeHost ? activeHost.deviceName : "x-chat Remote" }}
                </span>
                <Tag v-if="activeHost" :color="connBadge.color" class="!m-0 hidden xs:inline-flex">
                  {{ connBadge.text }}
                </Tag>
              </div>
            </div>

            <div class="flex items-center gap-1.5 flex-none">
              <Tooltip v-if="pendingApprovalMetas.length > 0" title="跳转到待审批权限请求">
                <Badge :count="pendingApprovalMetas.length" size="small">
                  <Button size="small" type="primary" @click="jumpToPending">
                    <template #icon><BellOutlined /></template>
                    <span class="hidden sm:inline">待审批</span>
                  </Button>
                </Badge>
              </Tooltip>

              <Tooltip v-if="remoteStore.connStatus === 'connected' && activeMeta?.cwd" title="远程工作区文件">
                <Button size="small" type="text" @click="remoteStore.filesOpen = true">
                  <template #icon><FolderOpenOutlined /></template>
                </Button>
              </Tooltip>

              <Tooltip v-if="activeHost && remoteStore.connStatus !== 'connected'" title="重新连接">
                <Button size="small" type="text" @click="onRetry">
                  <template #icon><ReloadOutlined /></template>
                </Button>
              </Tooltip>

              <Tooltip title="切换浅色 / 深色主题">
                <Button size="small" type="text" @click="cycleTheme">
                  <template #icon><BulbOutlined /></template>
                </Button>
              </Tooltip>
            </div>
          </header>

          <!-- Main Body -->
          <template v-if="remoteStore.connStatus === 'connected'">
            <NewRemoteChat v-if="remoteStore.view === 'new'" />
            <RemoteChatView v-else-if="remoteStore.activeConvId" />
            <div v-else class="flex-1 grid place-content-center justify-items-center gap-3 p-6 text-center">
              <DesktopOutlined class="text-[32px] text-ink-3" />
              <div class="text-[14.5px] font-medium text-ink">已连接到 {{ activeHost?.deviceName }}</div>
              <div class="text-[12.5px] text-ink-3 max-w-[360px]">
                从左侧选择一个已有对话继续操控，或直接在这台桌面端新建一个 Agent 会话。
              </div>
              <Button type="primary" @click="remoteStore.view = 'new'">
                <template #icon><PlusOutlined /></template>
                新建远程对话
              </Button>
            </div>
          </template>

          <!-- Disconnected / Connecting / Onboarding Landing -->
          <div v-else class="flex-1 overflow-y-auto grid place-content-center p-4">
            <div class="w-full max-w-[440px] rounded-[16px] border border-solid border-line bg-modal shadow-card p-6 flex flex-col gap-4">
              <div class="flex items-center gap-3">
                <div class="w-10 h-10 rounded-[12px] grid place-items-center bg-hover border border-solid border-line text-ink">
                  <SafetyCertificateOutlined class="text-[20px] text-ok" />
                </div>
                <div>
                  <div class="text-[15.5px] font-semibold text-ink">x-chat Remote 控制台</div>
                  <div class="text-[12px] text-ink-3">零服务器 · X25519 + AES-256-GCM 端到端加密</div>
                </div>
              </div>

              <div
                v-if="remoteStore.connStatus === 'connecting' || remoteStore.connStatus === 'reconnecting'"
                class="rounded-[10px] bg-hover px-3.5 py-3 text-[12.5px] text-ink-2"
              >
                正在通过 <strong>{{ remoteStore.connRoute || "候选路由" }}</strong> 建立端到端加密连接…
              </div>

              <div v-else-if="remoteStore.connError" class="rounded-[10px] bg-err-soft text-err px-3.5 py-2.5 text-[12.5px] flex flex-col gap-2">
                <div>{{ remoteStore.connError }}</div>
                <div class="flex gap-2">
                  <Button v-if="activeHost" size="small" type="primary" @click="onRetry">重试连接</Button>
                  <Button size="small" @click="remoteStore.pairModalOpen = true">重新配对</Button>
                </div>
              </div>

              <div v-if="remoteStore.hosts.length > 0" class="flex flex-col gap-2">
                <div class="text-[11.5px] text-ink-3">已配对的桌面端：</div>
                <button
                  v-for="h in remoteStore.hosts"
                  :key="h.deviceId"
                  type="button"
                  class="w-full rounded-[10px] border border-solid border-line bg-hover hover:bg-active px-3.5 py-2.5 flex items-center gap-2.5 text-left cursor-pointer transition-colors"
                  @click="quickConnect(h.deviceId)"
                >
                  <DesktopOutlined class="text-[15px] text-ink flex-none" />
                  <div class="min-w-0 flex-1">
                    <div class="text-[13px] font-medium text-ink truncate">{{ h.deviceName }}</div>
                    <div class="text-[11px] font-mono text-ink-3 truncate">指纹 {{ h.fingerprint }}</div>
                  </div>
                </button>
              </div>

              <Button type="primary" block @click="remoteStore.pairModalOpen = true">
                <template #icon><PlusOutlined /></template>
                扫码 / 输入配对码连接桌面端
              </Button>
            </div>
          </div>
        </div>

        <RemoteFilesDrawer v-model:open="remoteStore.filesOpen" />
        <PairDeviceModal v-model:open="remoteStore.pairModalOpen" />
      </div>
    </AntApp>
  </ConfigProvider>
</template>
