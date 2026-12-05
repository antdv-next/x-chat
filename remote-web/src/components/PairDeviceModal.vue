<script setup lang="ts">
import { CameraOutlined, LinkOutlined, SafetyCertificateOutlined } from "@antdv-next/icons";
import { Button, Input, Modal, Segmented, Tag, message } from "antdv-next";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { b64uDecode, parsePairInput, remoteFingerprint } from "../../../web/src/remote/crypto";
import type { RemotePairPayload } from "../../../web/src/types";
import { ensureFingerprint, pairFromPayload, pairManual, remoteStore } from "../state";

const props = defineProps<{ open: boolean }>();
const emit = defineEmits<{ "update:open": [boolean] }>();

const InputTextArea = Input.TextArea;

const mode = ref<"payload" | "manual">("payload");
const rawInput = ref("");
const manualAddr = ref("");
const manualCode = ref("");
const manualPubKey = ref("");
const busy = ref(false);
const errorMsg = ref("");
const hostFP = ref("");

// Optional browser camera QR scanning (BarcodeDetector API)
const scanning = ref(false);
const videoEl = ref<HTMLVideoElement | null>(null);
let mediaStream: MediaStream | null = null;
let scanRaf = 0;

const canCameraScan = computed(() => typeof window !== "undefined" && "BarcodeDetector" in window);
const waitingApproval = computed(() => remoteStore.connStatus === "waiting_approval");
const clientFP = computed(() => remoteStore.clientFingerprint);

const parsedPayload = computed<RemotePairPayload | null>(() => {
  if (remoteStore.pendingURLPair && !rawInput.value.trim()) return remoteStore.pendingURLPair;
  return parsePairInput(rawInput.value);
});

watch(
  parsedPayload,
  async (pp) => {
    if (!pp?.hostPubKey) {
      hostFP.value = "";
      return;
    }
    try {
      hostFP.value = await remoteFingerprint(b64uDecode(pp.hostPubKey));
    } catch {
      hostFP.value = "";
    }
  },
  { immediate: true },
);

watch(
  () => props.open,
  (open) => {
    if (open) {
      errorMsg.value = "";
      void ensureFingerprint();
      if (remoteStore.pendingURLPair) mode.value = "payload";
    } else {
      stopCamera();
    }
  },
  { immediate: true },
);

onMounted(() => {
  void ensureFingerprint();
});

onBeforeUnmount(() => {
  stopCamera();
});

function stopCamera() {
  scanning.value = false;
  if (scanRaf) {
    cancelAnimationFrame(scanRaf);
    scanRaf = 0;
  }
  if (mediaStream) {
    for (const t of mediaStream.getTracks()) t.stop();
    mediaStream = null;
  }
}

async function startCameraScan() {
  if (!canCameraScan.value) {
    message.info("当前浏览器不支持网页扫码，请直接用手机系统相机扫桌面二维码或粘贴配对链接");
    return;
  }
  errorMsg.value = "";
  try {
    const BarcodeDetectorCtor = (window as unknown as {
      BarcodeDetector: new (opts: { formats: string[] }) => {
        detect: (src: HTMLVideoElement) => Promise<{ rawValue?: string }[]>;
      };
    }).BarcodeDetector;
    const detector = new BarcodeDetectorCtor({ formats: ["qr_code"] });
    mediaStream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" } });
    scanning.value = true;
    await new Promise((r) => setTimeout(r, 80));
    if (videoEl.value) {
      videoEl.value.srcObject = mediaStream;
      await videoEl.value.play();
    }
    const loop = async () => {
      if (!scanning.value || !videoEl.value) return;
      try {
        const codes = await detector.detect(videoEl.value);
        for (const c of codes) {
          if (c.rawValue && parsePairInput(c.rawValue)) {
            rawInput.value = c.rawValue;
            stopCamera();
            message.success("已识别桌面端配对二维码");
            return;
          }
        }
      } catch {
        /* continue scanning */
      }
      scanRaf = requestAnimationFrame(() => void loop());
    };
    scanRaf = requestAnimationFrame(() => void loop());
  } catch (e) {
    stopCamera();
    errorMsg.value = e instanceof Error ? e.message : "无法打开摄像头";
  }
}

async function submit() {
  stopCamera();
  busy.value = true;
  errorMsg.value = "";
  try {
    if (mode.value === "payload") {
      const pp = parsedPayload.value;
      if (!pp) throw new Error("请扫码或粘贴桌面端生成的配对链接");
      await pairFromPayload(pp);
    } else {
      if (!manualAddr.value.trim() || !manualCode.value.trim()) {
        throw new Error("请填写远程桌面地址和 8 位配对码");
      }
      await pairManual(manualAddr.value, manualCode.value, manualPubKey.value);
    }
    message.success("已通过端到端加密连接到远程桌面");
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
  stopCamera();
  remoteStore.pendingURLPair = null;
  emit("update:open", false);
}
</script>

<template>
  <Modal :open="props.open" :width="480" :footer="null" title="配对远程桌面端（E2EE）" centered @cancel="close">
    <div class="flex flex-col gap-3.5 pt-1">
      <div class="flex items-center justify-between gap-2 flex-wrap">
        <Segmented
          v-model:value="mode"
          size="small"
          :options="[
            { label: '扫码 / 配对链接', value: 'payload' },
            { label: '手动地址 + 配对码', value: 'manual' },
          ]"
        />
        <span v-if="clientFP" class="text-[11px] font-mono text-ink-3">本端指纹 {{ clientFP }}</span>
      </div>

      <template v-if="mode === 'payload'">
        <div v-if="scanning" class="rounded-[10px] overflow-hidden border border-solid border-line bg-modal relative">
          <video ref="videoEl" class="w-full max-h-[240px] object-cover block" playsinline muted />
          <Button size="small" class="!absolute top-2 right-2" @click="stopCamera">停止扫码</Button>
        </div>

        <div v-else-if="!remoteStore.pendingURLPair" class="flex flex-col gap-2">
          <InputTextArea
            v-model:value="rawInput"
            :rows="3"
            placeholder="粘贴桌面端「设置 → 远程控制」复制的配对链接或配对载荷"
          />
          <Button v-if="canCameraScan" size="small" @click="startCameraScan">
            <template #icon><CameraOutlined /></template>
            调用摄像头扫描桌面二维码
          </Button>
        </div>

        <div
          v-if="parsedPayload"
          class="rounded-[10px] border border-solid border-line bg-hover p-3 flex flex-col gap-2"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <SafetyCertificateOutlined class="text-ok text-[15px] flex-none" />
              <span class="text-[13.5px] font-semibold text-ink truncate">{{ parsedPayload.deviceName }}</span>
            </div>
            <Tag color="green" class="!m-0">配对码 {{ parsedPayload.pairCode }}</Tag>
          </div>
          <div class="text-[11.5px] font-mono text-ink-3">主机指纹: {{ hostFP }}</div>
          <div class="flex flex-wrap gap-1.5">
            <Tag v-for="ep in parsedPayload.endpoints" :key="ep.url" class="!m-0">
              {{ ep.label || ep.kind }}
            </Tag>
          </div>
        </div>
      </template>

      <template v-else>
        <label class="flex flex-col gap-1">
          <span class="text-[12px] text-ink-2">远程地址（Cloudflare 隧道 / Tailscale / 自部署 Relay）</span>
          <Input v-model:value="manualAddr" placeholder="例如 https://xxx.trycloudflare.com 或 ws://100.64.x.x:4319" />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[12px] text-ink-2">8 位配对码</span>
          <Input v-model:value="manualCode" placeholder="例如 ABCD-EFGH" />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">主机公钥（可选）</span>
          <Input v-model:value="manualPubKey" placeholder="留空则首次信任并锁定" />
        </label>
      </template>

      <div
        v-if="waitingApproval"
        class="rounded-[10px] border border-solid border-line bg-warn-soft px-3.5 py-2.5 text-[12.5px] text-ink flex flex-col gap-1"
      >
        <div class="font-semibold">等待桌面端确认授权…</div>
        <div class="text-[11.5px] text-ink-2">
          请在目标电脑弹窗中核对本端指纹
          <code class="font-mono font-semibold">{{ clientFP }}</code>
          后点击「批准接入」。
        </div>
      </div>

      <div v-if="errorMsg" class="rounded-[8px] bg-err-soft text-err px-3 py-2 text-[12px]">
        {{ errorMsg }}
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <Button :disabled="busy" @click="close">取消</Button>
        <Button type="primary" :loading="busy" @click="submit">
          <template #icon><LinkOutlined /></template>
          {{ waitingApproval ? "等待桌面批准…" : "配对并连接" }}
        </Button>
      </div>
    </div>
  </Modal>
</template>
