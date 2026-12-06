<script setup lang="ts">
import {
  DeleteOutlined,
  DesktopOutlined,
  DownOutlined,
  LaptopOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { Popover, Tooltip, message } from "antdv-next";
import { computed, ref } from "vue";
import { inApp } from "../api";
import {
  activeRemoteHost,
  remoteState,
  removeSavedRemoteHost,
} from "../remote/hosts";
import { switchToRemoteHost } from "../store";

const open = ref(false);

const currentHost = computed(() => activeRemoteHost());

const shouldShow = computed(() => !inApp || remoteState.hosts.length > 0 || Boolean(currentHost.value));

const statusDotClass = computed(() => {
  if (!currentHost.value) return "bg-ok";
  switch (remoteState.connStatus) {
    case "connected":
      return "bg-ok";
    case "connecting":
    case "reconnecting":
    case "waiting_approval":
      return "bg-warn";
    case "error":
      return "bg-err";
    default:
      return "bg-ink-3 opacity-50";
  }
});

const statusSubtitle = computed(() => {
  if (!currentHost.value) return inApp ? "本机桌面" : "当前服务";
  if (remoteState.connStatus === "connected") return `E2EE · ${remoteState.connRoute || "已加密"}`;
  if (remoteState.connStatus === "reconnecting") return "重连中…";
  if (remoteState.connStatus === "connecting") return "加密握手中…";
  if (remoteState.connStatus === "error") return "连接失败";
  return "未连接";
});

async function pickHost(deviceId: string | null) {
  open.value = false;
  try {
    await switchToRemoteHost(deviceId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

function openPairModal() {
  open.value = false;
  remoteState.pairModalOpen = true;
}

function removeHost(e: Event, deviceId: string, name: string) {
  e.stopPropagation();
  const wasActive = remoteState.activeHostId === deviceId;
  removeSavedRemoteHost(deviceId);
  message.info(`已移除远程主机 ${name}`);
  if (wasActive) {
    void switchToRemoteHost(null);
  }
}
</script>

<template>
  <div v-if="shouldShow" class="px-2.5 pb-1.5">
    <Popover v-model:open="open" trigger="click" placement="bottomLeft">
      <button
        type="button"
        class="w-full h-[36px] px-2.5 rounded-[9px] border border-solid border-line bg-hover hover:bg-active transition-colors flex items-center gap-2 text-left cursor-pointer"
      >
        <span class="w-2 h-2 rounded-full flex-none" :class="statusDotClass" />
        <div class="min-w-0 flex-1 leading-tight">
          <div class="text-[12px] font-medium text-ink truncate flex items-center gap-1">
            <SafetyCertificateOutlined v-if="currentHost" class="text-[11px] text-ok flex-none" />
            <span class="truncate">{{ currentHost ? currentHost.deviceName : inApp ? "本机" : "本地服务" }}</span>
          </div>
          <div class="text-[10.5px] text-ink-3 truncate">{{ statusSubtitle }}</div>
        </div>
        <DownOutlined class="text-[10px] text-ink-3 flex-none" />
      </button>

      <template #content>
        <div class="w-[240px] flex flex-col gap-1">
          <button
            type="button"
            class="w-full px-2.5 py-2 rounded-[8px] border-0 flex items-center gap-2 text-left cursor-pointer transition-colors"
            :class="!currentHost ? 'bg-active text-ink font-medium' : 'bg-transparent text-ink-2 hover:bg-hover'"
            @click="pickHost(null)"
          >
            <LaptopOutlined class="text-[13px] flex-none" />
            <div class="min-w-0 flex-1">
              <div class="text-[12px] truncate">{{ inApp ? "本机桌面" : "当前同源服务" }}</div>
            </div>
          </button>

          <div
            v-if="remoteState.hosts.length > 0"
            class="px-2 pt-1 pb-0.5 text-[10.5px] text-ink-3 uppercase tracking-[0.04em]"
          >
            远程桌面 (E2EE)
          </div>

          <div
            v-for="h in remoteState.hosts"
            :key="h.deviceId"
            class="w-full px-2.5 py-1.5 rounded-[8px] flex items-center gap-2 cursor-pointer transition-colors"
            :class="
              currentHost?.deviceId === h.deviceId
                ? 'bg-active text-ink font-medium'
                : 'text-ink-2 hover:bg-hover'
            "
            @click="pickHost(h.deviceId)"
          >
            <DesktopOutlined class="text-[13px] flex-none" />
            <div class="min-w-0 flex-1 leading-tight">
              <div class="text-[12px] truncate">{{ h.deviceName }}</div>
              <div class="text-[10px] font-mono text-ink-3 truncate">{{ h.fingerprint }}</div>
            </div>
            <Tooltip title="移除此主机">
              <button
                type="button"
                class="border-0 bg-transparent text-ink-3 hover:text-err cursor-pointer p-1 rounded-[5px]"
                @click="removeHost($event, h.deviceId, h.deviceName)"
              >
                <DeleteOutlined class="text-[11px]" />
              </button>
            </Tooltip>
          </div>

          <div class="border-0 border-t border-solid border-line mt-0.5 pt-1">
            <button
              type="button"
              class="w-full px-2.5 py-1.5 rounded-[8px] border-0 bg-transparent hover:bg-hover text-ink text-[12px] flex items-center gap-2 cursor-pointer"
              @click="openPairModal"
            >
              <PlusOutlined class="text-[12px]" />
              <span>配对新的远程桌面…</span>
            </button>
          </div>
        </div>
      </template>
    </Popover>
  </div>
</template>
