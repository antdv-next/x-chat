<script setup lang="ts">
import {
  CheckOutlined,
  DeleteOutlined,
  DesktopOutlined,
  LaptopOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { Popover, Tooltip, message } from "antdv-next";
import { computed, ref, watch } from "vue";
import { inApp } from "../api";
import {
  activeRemoteHost,
  remoteState,
  removeSavedRemoteHost,
} from "../remote/hosts";
import { store, switchToRemoteHost } from "../store";

const open = ref(false);

const currentHost = computed(() => activeRemoteHost());

const shouldShow = computed(() => !inApp || remoteState.hosts.length > 0 || Boolean(currentHost.value));

const originMachineName = ref("");
watch(
  () => [currentHost.value, store.settings?.remote?.deviceName, store.remoteStatus?.deviceName, store.boot?.hostname] as const,
  ([remote, customName, statusName, bootHost]) => {
    if (remote) return;
    const name = customName?.trim() || statusName?.trim() || bootHost?.trim() || "";
    if (name) originMachineName.value = name;
  },
  { immediate: true },
);

const localMachineName = computed(() => originMachineName.value || "未命名设备");

const activeMachineName = computed(() => currentHost.value?.deviceName || localMachineName.value);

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

const tooltipTitle = computed(() => {
  if (!currentHost.value) return `当前设备：${localMachineName.value}`;
  const stateLabel =
    remoteState.connStatus === "connected"
      ? remoteState.connRoute || "E2EE 已加密"
      : remoteState.connStatus === "reconnecting"
        ? "重连中…"
        : remoteState.connStatus === "connecting"
          ? "加密握手中…"
          : remoteState.connStatus === "error"
            ? "连接失败"
            : "未连接";
  return `${currentHost.value.deviceName} · ${stateLabel}`;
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
  <Popover v-if="shouldShow" v-model:open="open" trigger="click" placement="topRight">
    <Tooltip :title="open ? '' : tooltipTitle" :mouse-enter-delay="0.35">
      <button
        type="button"
        class="relative inline-grid place-items-center w-7 h-7 rounded-[8px] border border-solid border-transparent bg-transparent text-ink-3 cursor-pointer transition-all duration-140 ease-xc hover:bg-hover hover:border-line hover:text-ink active:scale-[0.94] p-0"
        :class="{ 'bg-hover border-line text-ink': open || Boolean(currentHost) }"
        :aria-label="`切换设备 (${activeMachineName})`"
      >
        <DesktopOutlined v-if="currentHost" class="text-[14px]" />
        <LaptopOutlined v-else class="text-[14px]" />
        <span
          class="absolute right-[3px] bottom-[3px] w-[6px] h-[6px] rounded-full ring-1 ring-[var(--modal-bg)]"
          :class="statusDotClass"
        />
      </button>
    </Tooltip>

    <template #content>
      <div class="w-[236px] flex flex-col gap-1">
        <div class="px-2 pt-0.5 pb-1 text-[10.5px] font-medium text-ink-3 uppercase tracking-[0.04em]">
          切换设备
        </div>

        <button
          type="button"
          class="w-full px-2.5 py-2 rounded-[8px] border-0 flex items-center gap-2 text-left cursor-pointer transition-colors"
          :class="!currentHost ? 'bg-active text-ink font-medium' : 'bg-transparent text-ink-2 hover:bg-hover'"
          @click="pickHost(null)"
        >
          <LaptopOutlined class="text-[13.5px] flex-none" />
          <div class="min-w-0 flex-1 leading-tight">
            <div class="text-[12.5px] truncate">{{ localMachineName }}</div>
          </div>
          <CheckOutlined v-if="!currentHost" class="text-[11px] text-ok flex-none" />
        </button>

        <template v-if="remoteState.hosts.length > 0">
          <div class="px-2 pt-1.5 pb-0.5 text-[10.5px] text-ink-3 uppercase tracking-[0.04em] flex items-center gap-1">
            <SafetyCertificateOutlined class="text-[11px]" />
            <span>远程设备</span>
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
            <DesktopOutlined class="text-[13.5px] flex-none" />
            <div class="min-w-0 flex-1 leading-tight">
              <div class="text-[12.5px] truncate">{{ h.deviceName }}</div>
              <div class="text-[10px] font-mono text-ink-3 truncate">{{ h.fingerprint }}</div>
            </div>
            <CheckOutlined v-if="currentHost?.deviceId === h.deviceId" class="text-[11px] text-ok flex-none" />
            <Tooltip title="移除此设备">
              <button
                type="button"
                class="border-0 bg-transparent text-ink-3 hover:text-err cursor-pointer p-1 rounded-[5px]"
                @click="removeHost($event, h.deviceId, h.deviceName)"
              >
                <DeleteOutlined class="text-[11px]" />
              </button>
            </Tooltip>
          </div>
        </template>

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
</template>
