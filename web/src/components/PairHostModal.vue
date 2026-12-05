<script setup lang="ts">
import { LinkOutlined, SafetyCertificateOutlined } from "@antdv-next/icons";
import { Button, Input, Modal, Segmented, Tag, message } from "antdv-next";
import { computed, onMounted, ref, watch } from "vue";
import { b64uDecode, parsePairInput, remoteFingerprint } from "../remote/crypto";
import {
  ensureClientFingerprint,
  pairWithManualEndpoint,
  pairWithRemotePayload,
  remoteState,
} from "../remote/hosts";
import { completeRemotePairing } from "../store";
import type { RemotePairPayload } from "../types";

const props = defineProps<{ open: boolean }>();
const emit = defineEmits<{ "update:open": [boolean] }>();
const InputTextArea = Input.TextArea;
const waitingApproval = computed(() => remoteState.connStatus === "waiting_approval");
const clientFP = computed(() => remoteState.clientFingerprint);

const mode = ref<"payload" | "manual">("payload");
const rawInput = ref("");
const manualAddr = ref("");
const manualCode = ref("");
const manualPubKey = ref("");
const busy = ref(false);
const errorMsg = ref("");
const parsedFP = ref("");

const parsedPayload = computed<RemotePairPayload | null>(() => {
  if (remoteState.pendingURLPair && !rawInput.value.trim()) {
    return remoteState.pendingURLPair;
  }
  return parsePairInput(rawInput.value);
});

watch(
  parsedPayload,
  async (pp) => {
    if (!pp?.hostPubKey) {
      parsedFP.value = "";
      return;
    }
    try {
      parsedFP.value = await remoteFingerprint(b64uDecode(pp.hostPubKey));
    } catch {
      parsedFP.value = "";
    }
  },
  { immediate: true },
);

watch(
  () => props.open,
  (open) => {
    if (open) {
      errorMsg.value = "";
      void ensureClientFingerprint();
      if (remoteState.pendingURLPair) {
        mode.value = "payload";
      }
    }
  },
  { immediate: true },
);

onMounted(() => {
  void ensureClientFingerprint();
});

async function submit() {
  busy.value = true;
  errorMsg.value = "";
  try {
    if (mode.value === "payload") {
      const pp = parsedPayload.value;
      if (!pp) {
        throw new Error("请粘贴桌面端生成的配对链接或配对载荷");
      }
      await pairWithRemotePayload(pp);
    } else {
      if (!manualAddr.value.trim() || !manualCode.value.trim()) {
        throw new Error("请填写远程桌面地址和 8 位配对码");
      }
      await pairWithManualEndpoint(manualAddr.value, manualCode.value, manualPubKey.value);
    }
    await completeRemotePairing();
    message.success("配对成功，已建立端到端加密连接");
    rawInput.value = "";
    manualCode.value = "";
    emit("update:open", false);
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}

function close() {
  if (busy.value) return;
  remoteState.pendingURLPair = null;
  emit("update:open", false);
}
</script>

<template>
  <Modal
    :open="props.open"
    :width="480"
    :footer="null"
    title="连接远程桌面端（E2EE）"
    centered
    @cancel="close"
  >
    <div class="flex flex-col gap-3.5 pt-1">
      <div class="flex items-center justify-between gap-2">
        <Segmented
          v-model:value="mode"
          size="small"
          :options="[
            { label: '配对链接 / 扫码载荷', value: 'payload' },
            { label: '手动地址 + 配对码', value: 'manual' },
          ]"
        />
        <span v-if="remoteState.clientFingerprint" class="text-[11px] text-ink-3 font-mono">
          本端指纹 {{ remoteState.clientFingerprint }}
        </span>
      </div>

      <template v-if="mode === 'payload'">
        <InputTextArea
          v-if="!remoteState.pendingURLPair"
          v-model:value="rawInput"
          :rows="3"
          placeholder="粘贴桌面端「设置 → 远程控制」复制的配对链接（?pair=...）或配对载荷"
        />

        <div
          v-if="parsedPayload"
          class="rounded-[10px] border border-solid border-line bg-hover p-3 flex flex-col gap-2"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <SafetyCertificateOutlined class="text-ok text-[15px] flex-none" />
              <span class="text-[13px] font-semibold text-ink truncate">{{ parsedPayload.deviceName }}</span>
            </div>
            <Tag color="green" class="!m-0">配对码 {{ parsedPayload.pairCode }}</Tag>
          </div>
          <div class="text-[11.5px] text-ink-3 font-mono">主机指纹: {{ parsedFP || parsedPayload.hostPubKey.slice(0, 16) }}</div>
          <div class="flex flex-wrap gap-1.5">
            <Tag v-for="ep in parsedPayload.endpoints" :key="ep.url" class="!m-0">
              {{ ep.label || ep.kind }}
            </Tag>
          </div>
        </div>
      </template>

      <template v-else>
        <label class="flex flex-col gap-1">
          <span class="text-[12px] text-ink-2">远程地址（Tailscale / Cloudflare 隧道 / 自部署 Relay）</span>
          <Input
            v-model:value="manualAddr"
            placeholder="例如 https://xxx.trycloudflare.com 或 ws://100.64.x.x:4319"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[12px] text-ink-2">8 位配对码</span>
          <Input v-model:value="manualCode" placeholder="例如 ABCD-EFGH" />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">主机公钥（可选，用于严格锁定防中间人）</span>
          <Input v-model:value="manualPubKey" placeholder="留空则首次信任并锁定" />
        </label>
      </template>

      <div
        v-if="waitingApproval"
        class="rounded-[10px] border border-solid border-line bg-warn-soft px-3.5 py-2.5 text-[12.5px] text-ink flex flex-col gap-1"
      >
        <div class="font-semibold">等待桌面端点击「批准」…</div>
        <div class="text-[11.5px] text-ink-2">
          请在目标电脑上核对本端指纹
          <code class="font-mono font-semibold">{{ clientFP }}</code>
          后确认授权。
        </div>
      </div>

      <div v-if="errorMsg" class="rounded-[8px] bg-err-soft text-err px-3 py-2 text-[12px]">
        {{ errorMsg }}
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <Button :disabled="busy" @click="close">取消</Button>
        <Button type="primary" :loading="busy" @click="submit">
          <template #icon><LinkOutlined /></template>
          {{ waitingApproval ? "等待桌面端确认…" : "配对并连接" }}
        </Button>
      </div>
    </div>
  </Modal>
</template>
