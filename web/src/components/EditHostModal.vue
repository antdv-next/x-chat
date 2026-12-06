<script setup lang="ts">
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  DeleteOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { Button, Input, Modal, message } from "antdv-next";
import { computed, ref, watch } from "vue";
import { classifyEndpointKind, normalizeEndpointWSURL } from "../remote/crypto";
import { probeRemoteHost, remoteState, updateSavedRemoteHost } from "../remote/hosts";
import { switchToRemoteHost } from "../store";
import type { RemoteEndpoint } from "../types";

const host = computed(() =>
  remoteState.editingHostId
    ? remoteState.hosts.find((h) => h.deviceId === remoteState.editingHostId) ?? null
    : null,
);
const open = computed(() => Boolean(host.value));

interface DraftRoute {
  key: string;
  label: string;
  url: string;
  kind: RemoteEndpoint["kind"];
}

const deviceName = ref("");
const routes = ref<DraftRoute[]>([]);
const newRouteInput = ref("");
const errorMsg = ref("");
const saving = ref(false);

let routeSeq = 0;

function kindLabel(kind: RemoteEndpoint["kind"]): string {
  switch (kind) {
    case "lan":
      return "局域网";
    case "tailscale":
      return "Tailscale";
    case "cloudflared":
      return "Cloudflare";
    case "relay":
      return "Relay";
    default:
      return "自定义";
  }
}

watch(
  host,
  (h) => {
    errorMsg.value = "";
    newRouteInput.value = "";
    if (!h) {
      deviceName.value = "";
      routes.value = [];
      return;
    }
    deviceName.value = h.deviceName;
    routes.value = [...h.endpoints]
      .sort((a, b) => a.priority - b.priority)
      .map((ep) => ({
        key: `r-${++routeSeq}`,
        label: ep.label || "",
        url: ep.url,
        kind: ep.kind,
      }));
  },
  { immediate: true },
);

function addRoute() {
  const raw = newRouteInput.value.trim();
  if (!raw) return;
  const wsUrl = normalizeEndpointWSURL(raw, "/api/remote/ws");
  if (!wsUrl) {
    errorMsg.value = "请输入有效地址（如 192.168.1.50:4319、100.64.x.x:4319、https://xxx.ts.net 或 Relay 地址）";
    return;
  }
  if (routes.value.some((r) => r.url === wsUrl)) {
    errorMsg.value = "该连接地址已存在";
    return;
  }
  errorMsg.value = "";
  routes.value.push({
    key: `r-${++routeSeq}`,
    label: raw,
    url: wsUrl,
    kind: classifyEndpointKind(wsUrl),
  });
  newRouteInput.value = "";
}

function moveRoute(idx: number, delta: -1 | 1) {
  const target = idx + delta;
  if (target < 0 || target >= routes.value.length) return;
  const copy = [...routes.value];
  const [item] = copy.splice(idx, 1);
  copy.splice(target, 0, item);
  routes.value = copy;
}

function removeRoute(idx: number) {
  routes.value.splice(idx, 1);
}

function close() {
  if (saving.value) return;
  remoteState.editingHostId = null;
}

async function save() {
  const h = host.value;
  if (!h) return;
  if (newRouteInput.value.trim()) {
    addRoute();
    if (errorMsg.value) return;
  }
  const normalized: RemoteEndpoint[] = [];
  const seen = new Set<string>();
  for (const r of routes.value) {
    const wsUrl = normalizeEndpointWSURL(r.url, "/api/remote/ws");
    if (!wsUrl) {
      errorMsg.value = `无效的连接地址：${r.url}`;
      return;
    }
    if (seen.has(wsUrl)) continue;
    seen.add(wsUrl);
    normalized.push({
      kind: classifyEndpointKind(wsUrl),
      label: r.label.trim() || r.url.trim(),
      url: wsUrl,
      priority: (normalized.length + 1) * 10,
    });
  }
  if (normalized.length === 0) {
    errorMsg.value = "至少保留一个远程连接地址";
    return;
  }

  saving.value = true;
  errorMsg.value = "";
  try {
    const prevUrls = h.endpoints.map((e) => e.url).join("|");
    const nextUrls = normalized.map((e) => e.url).join("|");
    const updated = updateSavedRemoteHost(h.deviceId, {
      deviceName: deviceName.value,
      endpoints: normalized,
    });
    const wasActive = remoteState.activeHostId === updated.deviceId;
    remoteState.editingHostId = null;
    message.success("已更新远程机器配置");
    if (wasActive && prevUrls !== nextUrls) {
      await switchToRemoteHost(updated.deviceId);
    } else {
      void probeRemoteHost(updated.deviceId);
    }
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Modal
    :open="open"
    :width="520"
    :footer="null"
    title="编辑远程机器"
    centered
    @cancel="close"
  >
    <div v-if="host" class="flex flex-col gap-3.5 pt-1">
      <div class="rounded-[10px] border border-solid border-line bg-hover px-3 py-2 flex items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <SafetyCertificateOutlined class="text-ok text-[14px] flex-none" />
          <span class="text-[12px] text-ink-2">已锁定公钥指纹</span>
        </div>
        <code class="font-mono text-[12px] text-ink">{{ host.fingerprint }}</code>
      </div>

      <div class="flex flex-col gap-1">
        <label for="edit-host-name" class="text-[12px] font-medium text-ink-2">机器名称（备注）</label>
        <Input
          id="edit-host-name"
          v-model:value="deviceName"
          placeholder="例如：公司 Mac / Linux GPU 节点"
          @press-enter="save"
        />
      </div>

      <div class="flex flex-col gap-2">
        <div class="flex items-center justify-between gap-2">
          <span class="text-[12px] font-medium text-ink-2">连接地址（按顺序自动回退）</span>
          <span class="text-[11px] text-ink-3">{{ routes.length }} 条路由</span>
        </div>

        <div class="flex flex-col gap-1.5 max-h-[220px] overflow-y-auto">
          <div
            v-for="(r, idx) in routes"
            :key="r.key"
            class="rounded-[9px] border border-solid border-line bg-hover px-2.5 py-2 flex items-center gap-2"
          >
            <span
              class="inline-flex items-center justify-center w-[68px] h-[24px] rounded-[6px] bg-surface border border-solid border-line text-[11px] font-medium text-ink-2 flex-none"
            >
              {{ kindLabel(r.kind) }}
            </span>
            <Input
              v-model:value="r.url"
              size="small"
              class="flex-1 font-mono text-[11.5px]"
              :aria-label="`第 ${idx + 1} 条连接地址`"
              @blur="r.kind = classifyEndpointKind(normalizeEndpointWSURL(r.url) || r.url)"
            />
            <div class="flex items-center gap-0.5 flex-none">
              <button
                type="button"
                class="inline-grid place-items-center w-6 h-6 rounded-[6px] border-0 bg-transparent text-ink-3 hover:bg-active hover:text-ink disabled:opacity-30 cursor-pointer p-0 transition-colors"
                :disabled="idx === 0"
                :aria-label="`上移第 ${idx + 1} 条地址`"
                @click="moveRoute(idx, -1)"
              >
                <ArrowUpOutlined class="text-[11px]" />
              </button>
              <button
                type="button"
                class="inline-grid place-items-center w-6 h-6 rounded-[6px] border-0 bg-transparent text-ink-3 hover:bg-active hover:text-ink disabled:opacity-30 cursor-pointer p-0 transition-colors"
                :disabled="idx === routes.length - 1"
                :aria-label="`下移第 ${idx + 1} 条地址`"
                @click="moveRoute(idx, 1)"
              >
                <ArrowDownOutlined class="text-[11px]" />
              </button>
              <button
                type="button"
                class="inline-grid place-items-center w-6 h-6 rounded-[6px] border-0 bg-transparent text-ink-3 hover:bg-err-soft hover:text-err disabled:opacity-30 cursor-pointer p-0 transition-colors"
                :disabled="routes.length <= 1"
                :aria-label="`删除第 ${idx + 1} 条地址`"
                @click="removeRoute(idx)"
              >
                <DeleteOutlined class="text-[11px]" />
              </button>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-2 pt-0.5">
          <Input
            v-model:value="newRouteInput"
            class="flex-1 font-mono text-[12px]"
            aria-label="新增备用连接地址"
            placeholder="192.168.1.50:4319 / https://box.ts.net / wss://relay..."
            @press-enter="addRoute"
          />
          <Button @click="addRoute">
            <template #icon><PlusOutlined /></template>
            添加
          </Button>
        </div>
        <div class="text-[11px] text-ink-3">
          可同时保留局域网、Tailscale 与公网 Relay 地址，外出或切换网络时会自动按顺序回退。
        </div>
      </div>

      <div v-if="errorMsg" role="alert" class="rounded-[8px] bg-err-soft text-err px-3 py-2 text-[12px]">
        {{ errorMsg }}
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <Button :disabled="saving" @click="close">取消</Button>
        <Button type="primary" :loading="saving" @click="save">保存</Button>
      </div>
    </div>
  </Modal>
</template>
