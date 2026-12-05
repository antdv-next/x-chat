<script setup lang="ts">
import {
  DeleteOutlined,
  DesktopOutlined,
  MessageOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
  SearchOutlined,
} from "@antdv-next/icons";
import { Button, Input, Tag, Tooltip, message } from "antdv-next";
import { computed } from "vue";
import type { Meta } from "../../../web/src/types";
import {
  activeHost,
  connectHost,
  deleteConversation,
  openConversation,
  remoteStore,
  removeHost,
  sortedMetas,
} from "../state";

const filteredMetas = computed(() => {
  const q = remoteStore.search.trim().toLowerCase();
  if (!q) return sortedMetas.value;
  return sortedMetas.value.filter(
    (m) =>
      m.title.toLowerCase().includes(q) ||
      m.agentName.toLowerCase().includes(q) ||
      (m.cwd || "").toLowerCase().includes(q),
  );
});

function shortDir(cwd: string): string {
  if (!cwd) return "";
  return cwd.split("/").filter(Boolean).pop() || cwd;
}

function statusDot(m: Meta): string {
  if ((m.pending ?? 0) > 0) return "bg-warn";
  if (m.status === "running" || m.status === "connecting") return "bg-ok animate-pulse";
  if (m.status === "error") return "bg-err";
  return "bg-ink-3 opacity-35";
}

function ago(ts: number): string {
  const s = Math.max(1, Math.round((Date.now() - ts) / 1000));
  if (s < 60) return "刚刚";
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

async function selectHost(deviceId: string) {
  try {
    await connectHost(deviceId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

function onRemoveHost(e: Event, deviceId: string, name: string) {
  e.stopPropagation();
  removeHost(deviceId);
  message.info(`已移除 ${name}`);
}

async function onDeleteConv(e: Event, m: Meta) {
  e.stopPropagation();
  try {
    await deleteConversation(m.id);
    message.success("已删除远程对话");
  } catch (err) {
    message.error(err instanceof Error ? err.message : String(err));
  }
}

function openNewChat() {
  remoteStore.view = "new";
  if (window.innerWidth < 860) remoteStore.sidebarOpen = false;
}
</script>

<template>
  <aside class="w-[280px] h-full flex flex-col bg-sidebar rc-glass border-0 border-r border-solid border-line select-none">
    <!-- Fleet / Devices Section -->
    <div class="p-3 border-0 border-b border-solid border-line flex flex-col gap-2">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5 text-[12px] font-semibold text-ink">
          <SafetyCertificateOutlined class="text-ok" />
          <span>远程桌面 ({{ remoteStore.hosts.length }})</span>
        </div>
        <Button size="small" type="primary" @click="remoteStore.pairModalOpen = true">
          <template #icon><PlusOutlined /></template>
          配对
        </Button>
      </div>

      <div v-if="remoteStore.hosts.length === 0" class="text-[11.5px] text-ink-3 py-1">
        尚未配对电脑，点击右上角「配对」扫码接入。
      </div>

      <div v-else class="flex flex-col gap-1 max-h-[168px] overflow-y-auto">
        <div
          v-for="h in remoteStore.hosts"
          :key="h.deviceId"
          class="group rounded-[9px] px-2.5 py-2 flex items-center gap-2 cursor-pointer transition-colors"
          :class="
            activeHost?.deviceId === h.deviceId
              ? 'bg-active text-ink font-medium'
              : 'bg-transparent text-ink-2 hover:bg-hover'
          "
          @click="selectHost(h.deviceId)"
        >
          <span
            class="w-2 h-2 rounded-full flex-none"
            :class="
              activeHost?.deviceId === h.deviceId
                ? remoteStore.connStatus === 'connected'
                  ? 'bg-ok'
                  : remoteStore.connStatus === 'error'
                    ? 'bg-err'
                    : 'bg-warn'
                : 'bg-ink-3 opacity-35'
            "
          />
          <DesktopOutlined class="text-[13px] flex-none" />
          <div class="min-w-0 flex-1 leading-tight">
            <div class="text-[12.5px] truncate">{{ h.deviceName }}</div>
            <div class="text-[10.5px] text-ink-3 truncate">
              <span v-if="activeHost?.deviceId === h.deviceId && remoteStore.connRoute">
                {{ remoteStore.connRoute }}
              </span>
              <span v-else class="font-mono">{{ h.fingerprint }}</span>
            </div>
          </div>
          <Tooltip title="移除设备">
            <button
              type="button"
              class="opacity-0 group-hover:opacity-100 border-0 bg-transparent text-ink-3 hover:text-err cursor-pointer p-1 rounded-[6px]"
              @click="onRemoveHost($event, h.deviceId, h.deviceName)"
            >
              <DeleteOutlined class="text-[11px]" />
            </button>
          </Tooltip>
        </div>
      </div>
    </div>

    <!-- Active Host Conversations -->
    <div class="p-3 pb-2 flex flex-col gap-2">
      <Button
        block
        :disabled="remoteStore.connStatus !== 'connected'"
        @click="openNewChat"
      >
        <template #icon><PlusOutlined /></template>
        新建远程对话
      </Button>
      <Input
        v-model:value="remoteStore.search"
        size="small"
        allow-clear
        placeholder="搜索对话、Agent 或目录…"
      >
        <template #prefix><SearchOutlined class="text-ink-3" /></template>
      </Input>
    </div>

    <div class="flex-1 min-h-0 overflow-y-auto px-2.5 pb-3 flex flex-col gap-1">
      <div
        v-if="remoteStore.connStatus !== 'connected'"
        class="text-center text-[12px] text-ink-3 py-8 px-3"
      >
        {{ activeHost ? "等待连接到该桌面端…" : "请先选择或配对一台远程桌面" }}
      </div>
      <div
        v-else-if="filteredMetas.length === 0"
        class="text-center text-[12px] text-ink-3 py-8 px-3"
      >
        暂无对话，点击上方新建远程对话
      </div>

      <div
        v-for="m in filteredMetas"
        :key="m.id"
        class="group rounded-[9px] px-2.5 py-2 flex items-start gap-2 cursor-pointer transition-colors"
        :class="
          remoteStore.view === 'chat' && remoteStore.activeConvId === m.id
            ? 'bg-active text-ink'
            : 'text-ink-2 hover:bg-hover'
        "
        @click="openConversation(m.id)"
      >
        <span class="w-2 h-2 rounded-full mt-1.5 flex-none" :class="statusDot(m)" />
        <div class="min-w-0 flex-1">
          <div class="flex items-center justify-between gap-1.5">
            <span class="text-[12.5px] font-medium text-ink truncate">{{ m.title || "新对话" }}</span>
            <span class="text-[10.5px] text-ink-3 flex-none">{{ ago(m.updatedAt) }}</span>
          </div>
          <div class="flex items-center gap-1.5 mt-0.5 text-[11px] text-ink-3 truncate">
            <MessageOutlined class="text-[10px] flex-none" />
            <span class="truncate">{{ m.agentName }}</span>
            <span v-if="m.cwd" class="truncate opacity-80">· {{ shortDir(m.cwd) }}</span>
          </div>
          <div v-if="(m.pending ?? 0) > 0" class="mt-1">
            <Tag color="orange" class="!m-0 !text-[10.5px] !leading-[16px]">
              {{ m.pending }} 条待审批权限
            </Tag>
          </div>
        </div>
        <button
          type="button"
          class="opacity-0 group-hover:opacity-100 border-0 bg-transparent text-ink-3 hover:text-err cursor-pointer p-1 rounded-[6px] flex-none"
          title="删除对话"
          @click="onDeleteConv($event, m)"
        >
          <DeleteOutlined class="text-[11px]" />
        </button>
      </div>
    </div>
  </aside>
</template>
