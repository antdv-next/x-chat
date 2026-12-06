<script setup lang="ts">
import {
  CheckOutlined,
  CloseOutlined,
  CopyOutlined,
  DeleteOutlined,
  LinkOutlined,
  PlusOutlined,
  QrcodeOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SendOutlined,
} from "@antdv-next/icons";
import { Button, Input, Select, Switch, Tag, message } from "antdv-next";
import QRCode from "qrcode";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { api } from "../api";
import { isRemoteActive } from "../remote/hosts";
import { refreshRemoteStatus, saveSettings, store } from "../store";
import type { RemoteSettings, RemoteWebhook, RemoteWebhookPreset, Settings } from "../types";

const props = defineProps<{ local: Settings }>();
const InputPassword = Input.Password;

const busyPair = ref(false);
const busyTunnel = ref(false);
const busyToggle = ref(false);
const testingWebhookId = ref("");
const qrDataUrl = ref("");
const nowMs = ref(Date.now());
let tick: number | null = null;

const isViewingRemote = computed(() => isRemoteActive());
const status = computed(() => store.remoteStatus);

function ensureRemote(): RemoteSettings {
  if (!props.local.remote) {
    props.local.remote = {
      enabled: false,
      deviceName: "",
      listenAddr: "0.0.0.0:4319",
      customUrl: "",
      relayUrl: "",
      relayToken: "",
      cloudflaredEnabled: false,
      webAppUrl: "",
      webhooks: [],
    };
  }
  if (!props.local.remote.webhooks) {
    props.local.remote.webhooks = [];
  }
  return props.local.remote;
}

const remote = computed(() => ensureRemote());

const activePair = computed(() => status.value?.activePair ?? null);
const hasSecureEndpoint = computed(() =>
  (status.value?.endpoints ?? []).some((ep) => ep.url.startsWith("wss://")),
);
const pairRemainSec = computed(() => {
  if (!activePair.value) return 0;
  return Math.max(0, Math.ceil((activePair.value.expiresAt - nowMs.value) / 1000));
});

watch(
  () => activePair.value?.shareUrl || activePair.value?.payload || "",
  async (val) => {
    if (!val) {
      qrDataUrl.value = "";
      return;
    }
    try {
      qrDataUrl.value = await QRCode.toDataURL(val, {
        width: 280,
        margin: 3,
        errorCorrectionLevel: "L",
        color: { dark: "#000000", light: "#ffffff" },
      });
    } catch {
      qrDataUrl.value = "";
    }
  },
  { immediate: true },
);

onMounted(() => {
  void refreshRemoteStatus();
  tick = window.setInterval(() => {
    nowMs.value = Date.now();
  }, 1000);
});

onBeforeUnmount(() => {
  if (tick !== null) clearInterval(tick);
});

async function applyRemoteNow(patch?: Partial<RemoteSettings>) {
  if (patch) Object.assign(remote.value, patch);
  busyToggle.value = true;
  try {
    await saveSettings({ ...props.local, bots: store.settings?.bots ?? [] });
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busyToggle.value = false;
  }
}

async function onToggleEnabled(v: boolean) {
  await applyRemoteNow({ enabled: v });
  message.success(v ? "已开启端到端加密远程控制" : "已关闭远程控制");
}

async function startPair() {
  busyPair.value = true;
  try {
    if (!status.value?.running) {
      await applyRemoteNow({ enabled: true });
    }
    await api.remoteStartPair();
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busyPair.value = false;
  }
}

async function cancelPair() {
  try {
    await api.remoteCancelPair();
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function approvePair(id: string) {
  try {
    await api.remoteApprovePair(id);
    message.success("已批准该设备远程访问");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function rejectPair(id: string) {
  try {
    await api.remoteRejectPair(id);
    message.info("已拒绝配对请求");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function revokeClient(pubKey: string, name: string) {
  try {
    await api.remoteRevokeClient(pubKey);
    message.success(`已吊销 ${name} 的访问权限`);
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function toggleTunnel() {
  busyTunnel.value = true;
  try {
    if (status.value?.tunnelStatus === "running" || status.value?.tunnelStatus === "starting") {
      await api.remoteStopTunnel();
      message.info("已停止 Cloudflare 临时隧道");
    } else {
      if (!status.value?.running) {
        await applyRemoteNow({ enabled: true });
      }
      await api.remoteStartTunnel();
      message.success("正在启动 Cloudflare 临时公网隧道…");
    }
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busyTunnel.value = false;
  }
}

async function copyText(text: string, label = "已复制") {
  try {
    await navigator.clipboard.writeText(text);
    message.success(label);
  } catch {
    message.error("复制失败");
  }
}

const WEBHOOK_PRESETS: { value: RemoteWebhookPreset; label: string; placeholder: string; secretHint?: string }[] = [
  { value: "bark", label: "Bark (iOS)", placeholder: "https://api.day.app/<your-key>/" },
  { value: "ntfy", label: "ntfy", placeholder: "https://ntfy.sh/<your-topic>", secretHint: "可选 Bearer Token" },
  { value: "feishu", label: "飞书机器人", placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/..." },
  { value: "dingtalk", label: "钉钉机器人", placeholder: "https://oapi.dingtalk.com/robot/send?access_token=..." },
  { value: "wecom", label: "企业微信", placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..." },
  {
    value: "telegram",
    label: "Telegram Bot",
    placeholder: "https://api.telegram.org/bot<TOKEN>/sendMessage",
    secretHint: "填写 chat_id",
  },
  { value: "custom", label: "自定义 JSON", placeholder: "https://example.com/webhook", secretHint: "可选 Bearer Token" },
];
const webhookPresetOptions = WEBHOOK_PRESETS.map((p) => ({ value: p.value, label: p.label }));

function presetMeta(preset: RemoteWebhookPreset) {
  return WEBHOOK_PRESETS.find((p) => p.value === preset) ?? WEBHOOK_PRESETS[0];
}

function addWebhook() {
  const list = remote.value.webhooks ?? [];
  list.push({
    id: `wh-${Date.now().toString(36)}`,
    name: "我的手机通知",
    preset: "bark",
    url: "",
    secret: "",
    enabled: true,
    onNeedYou: true,
    onTurnDone: true,
    includeDetails: false,
  });
  remote.value.webhooks = list;
}

function removeWebhook(idx: number) {
  remote.value.webhooks?.splice(idx, 1);
}

async function testWebhook(wh: RemoteWebhook) {
  testingWebhookId.value = wh.id;
  try {
    await api.remoteTestWebhook(wh);
    message.success("测试通知已发送");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    testingWebhookId.value = "";
  }
}

function formatTime(ms?: number): string {
  if (!ms) return "";
  return new Date(ms).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div
      v-if="isViewingRemote"
      class="rounded-[10px] border border-solid border-line bg-hover px-3.5 py-3 text-[12.5px] text-ink-2"
    >
      当前正在远程控制该桌面端。出于安全原因，远程控制开关、设备配对审批、隧道、Relay 与 Webhook 管理均仅允许在本地桌面端操作。
    </div>

    <div
      v-else
      class="rounded-[10px] border border-solid border-line bg-warn-soft px-3.5 py-2.5 text-[12px] text-ink"
    >
      <strong>安全提示：</strong>已批准的远程设备可执行终端命令、读写工作区文件并批准 Agent 权限，等价于<strong>完全控制本机</strong>。请仅配对你本人信任的设备，审批时务必核对双端指纹。
    </div>

    <!-- Master toggle & host identity -->
    <section class="rounded-[12px] border border-solid border-line bg-hover p-3.5 flex flex-col gap-3">
      <div class="flex items-center justify-between gap-3">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <SafetyCertificateOutlined class="text-[14px] text-ink" />
            <span class="text-[13px] font-semibold text-ink">允许远程端到端加密控制</span>
            <Tag v-if="status?.running" color="green">运行中 · E2EE</Tag>
            <Tag v-else-if="remote.enabled && status?.error" color="red">监听异常</Tag>
            <Tag v-else>已关闭</Tag>
          </div>
          <div class="text-[11.5px] text-ink-3 mt-0.5">
            零服务器架构：与本地桌面窗口共存，所有 RPC、流式事件与文件预览均经 X25519 + AES-256-GCM 端到端加密。
          </div>
        </div>
        <Switch
          :checked="remote.enabled"
          :loading="busyToggle"
          :disabled="isViewingRemote"
          @change="(v) => onToggleEnabled(Boolean(v))"
        />
      </div>

      <div v-if="status?.error" class="text-[12px] text-err bg-err-soft rounded-[8px] px-2.5 py-1.5">
        {{ status.error }}
      </div>

      <div v-if="status" class="grid grid-cols-2 gap-2 text-[11.5px] pt-1 border-0 border-t border-solid border-line">
        <div class="flex items-center gap-1.5 min-w-0">
          <span class="text-ink-3 flex-none">本机指纹:</span>
          <code class="font-mono text-ink truncate">{{ status.fingerprint }}</code>
          <button
            type="button"
            class="border-0 bg-transparent text-ink-3 hover:text-ink cursor-pointer p-0.5"
            title="复制主机指纹"
            @click="copyText(status.fingerprint, '已复制本机指纹')"
          >
            <CopyOutlined />
          </button>
        </div>
        <div class="flex items-center justify-end gap-2 text-ink-3">
          <span>在线控制端: <strong class="text-ink">{{ status.connectedClients }}</strong></span>
          <button
            type="button"
            class="border-0 bg-transparent text-ink-3 hover:text-ink cursor-pointer p-0.5"
            title="刷新状态"
            @click="refreshRemoteStatus()"
          >
            <ReloadOutlined />
          </button>
        </div>
      </div>

      <div class="grid grid-cols-2 gap-2.5">
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">设备显示名称</span>
          <Input v-model:value="remote.deviceName" size="small" :placeholder="status?.deviceName || '我的 MacBook'" />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">本地监听地址</span>
          <Input v-model:value="remote.listenAddr" size="small" placeholder="0.0.0.0:4319" />
        </label>
      </div>
    </section>

    <!-- Pending pairing approvals -->
    <section
      v-if="status?.pendingPairs?.length"
      class="rounded-[12px] border border-solid border-line bg-warn-soft p-3.5 flex flex-col gap-2.5"
    >
      <div class="text-[12.5px] font-semibold text-ink">待确认的远程配对请求</div>
      <div
        v-for="p in status.pendingPairs"
        :key="p.id"
        class="rounded-[9px] bg-modal border border-solid border-line px-3 py-2 flex items-center justify-between gap-3"
      >
        <div class="min-w-0">
          <div class="text-[12.5px] font-medium text-ink truncate">{{ p.name }}</div>
          <div class="flex items-center gap-2 mt-1 flex-wrap">
            <span class="px-2 py-0.5 rounded-[6px] bg-warn-soft font-mono text-[12px] font-semibold tracking-[0.06em] text-ink">
              指纹 {{ p.fingerprint }}
            </span>
            <span class="text-[11px] text-ink-3 font-mono">{{ p.remoteAddr || "remote" }}</span>
          </div>
        </div>
        <div class="flex items-center gap-1.5 flex-none">
          <Button size="small" type="primary" :disabled="isViewingRemote" @click="approvePair(p.id)">
            <template #icon><CheckOutlined /></template>
            批准
          </Button>
          <Button size="small" danger :disabled="isViewingRemote" @click="rejectPair(p.id)">
            <template #icon><CloseOutlined /></template>
            拒绝
          </Button>
        </div>
      </div>
    </section>

    <!-- Pairing QR & code -->
    <section
      v-if="!isViewingRemote"
      class="rounded-[12px] border border-solid border-line bg-hover p-3.5 flex flex-col gap-3"
    >
      <div class="flex items-center justify-between gap-2">
        <div>
          <div class="text-[13px] font-semibold text-ink">配对新设备（Web / PWA / 手机）</div>
          <div class="text-[11.5px] text-ink-3">生成一次性配对码与二维码，手机扫码后仍需在本机点一次“批准”。</div>
        </div>
        <div class="flex items-center gap-1.5">
          <Button v-if="activePair" size="small" @click="cancelPair">失效配对码</Button>
          <Button size="small" type="primary" :loading="busyPair" @click="startPair">
            <template #icon><QrcodeOutlined /></template>
            {{ activePair ? "刷新配对码" : "生成配对码" }}
          </Button>
        </div>
      </div>

      <div
        v-if="!hasSecureEndpoint"
        class="rounded-[9px] border border-solid border-line bg-warn-soft px-3 py-2 text-[12px] text-ink flex items-center justify-between gap-2 flex-wrap"
      >
        <div class="min-w-0 flex-1">
          <strong>需要先开启 HTTPS / WSS 通道：</strong>线上控制端为 HTTPS 网页，浏览器禁止连接明文局域网 <code class="font-mono">ws://</code>。请先开启下方临时公网隧道、Tailscale Serve HTTPS 或自部署 Relay 后再扫码。
        </div>
        <Button size="small" type="primary" :loading="busyTunnel" @click="toggleTunnel">
          一键开启临时公网
        </Button>
      </div>

      <div v-if="activePair && pairRemainSec > 0" class="flex flex-wrap items-center gap-4 pt-1">
        <div
          v-if="qrDataUrl"
          class="p-2 rounded-[10px] border border-solid border-line flex-none"
          style="background: #ffffff"
        >
          <img :src="qrDataUrl" alt="配对二维码" class="block w-[196px] h-[196px]" />
        </div>
        <div class="flex-1 min-w-[200px] flex flex-col gap-2">
          <div class="flex items-center gap-2">
            <span class="text-[11.5px] text-ink-3">配对码</span>
            <code class="text-[18px] font-mono font-bold tracking-[0.08em] text-ink">{{ activePair.code }}</code>
            <Tag>{{ Math.floor(pairRemainSec / 60) }}:{{ String(pairRemainSec % 60).padStart(2, "0") }}</Tag>
          </div>
          <div class="text-[11.5px] text-ink-3">
            已包含 {{ status?.endpoints?.length ?? 0 }} 条候选路由（优先局域网 / Tailscale，自动回退隧道或中继）。
          </div>
          <div class="flex flex-wrap gap-2">
            <Button size="small" @click="copyText(activePair.shareUrl || activePair.payload, '已复制配对链接')">
              <template #icon><LinkOutlined /></template>
              复制配对链接
            </Button>
            <Button size="small" @click="copyText(activePair.payload, '已复制配对载荷')">
              <template #icon><CopyOutlined /></template>
              复制配对载荷
            </Button>
          </div>
        </div>
      </div>
    </section>

    <!-- Network channels (LAN / Tailscale / cloudflared / custom / self-hosted relay) -->
    <section class="rounded-[12px] border border-solid border-line bg-hover p-3.5 flex flex-col gap-3">
      <div class="flex items-center justify-between gap-2">
        <div>
          <div class="text-[13px] font-semibold text-ink">零成本穿透与网络通道</div>
          <div class="text-[11.5px] text-ink-3">
            自动识别局域网与 Tailscale；无公网 IP 时可一键启用免费 Cloudflare 临时隧道或填自部署 Relay。
          </div>
        </div>
        <Button
          size="small"
          :type="status?.tunnelStatus === 'running' ? 'default' : 'primary'"
          :loading="busyTunnel"
          :disabled="isViewingRemote"
          @click="toggleTunnel"
        >
          {{
            status?.tunnelStatus === "running" || status?.tunnelStatus === "starting"
              ? "停止临时隧道"
              : "一键开启临时公网"
          }}
        </Button>
      </div>

      <div v-if="status?.tunnelStatus && status.tunnelStatus !== 'off'" class="text-[12px] flex items-center gap-2 flex-wrap">
        <Tag :color="status.tunnelStatus === 'running' ? 'green' : status.tunnelStatus === 'error' ? 'red' : 'blue'">
          Cloudflare 隧道: {{ status.tunnelStatus === "running" ? "已就绪" : status.tunnelStatus === "starting" ? "启动中…" : "错误" }}
        </Tag>
        <code v-if="status.tunnelUrl" class="font-mono text-ink text-[11.5px]">{{ status.tunnelUrl }}</code>
        <button
          v-if="status.tunnelUrl"
          type="button"
          class="border-0 bg-transparent text-ink-3 hover:text-ink cursor-pointer p-0.5"
          @click="copyText(status.tunnelUrl, '已复制临时公网地址')"
        >
          <CopyOutlined />
        </button>
        <span v-if="status.tunnelError" class="text-err text-[11.5px]">{{ status.tunnelError }}</span>
      </div>

      <div v-if="status?.endpoints?.length" class="flex flex-col gap-1">
        <div class="text-[11px] text-ink-3">当前可用连接路由（控制端将按顺序自动探测与回退）：</div>
        <div
          v-for="ep in status.endpoints"
          :key="ep.url"
          class="flex items-center justify-between gap-2 rounded-[7px] bg-modal border border-solid border-line px-2.5 py-1.5 text-[11.5px]"
        >
          <div class="flex items-center gap-2 min-w-0">
            <Tag class="!m-0">{{ ep.kind }}</Tag>
            <span class="text-ink truncate">{{ ep.label }}</span>
          </div>
          <code class="font-mono text-ink-3 truncate max-w-[260px]">{{ ep.url }}</code>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-2.5 pt-1 border-0 border-t border-solid border-line">
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">托管 Web/PWA 控制端地址（留空默认 https://antdv-next.github.io/x-chat）</span>
          <Input v-model:value="remote.webAppUrl" size="small" placeholder="https://antdv-next.github.io/x-chat" />
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[11.5px] text-ink-3">自定义固定公网地址（可选，如 Cloudflare Named Tunnel / frp / Tailscale Serve）</span>
          <Input v-model:value="remote.customUrl" size="small" placeholder="https://mac.example.com" />
        </label>
        <div class="grid grid-cols-2 gap-2.5">
          <label class="flex flex-col gap-1">
            <span class="text-[11.5px] text-ink-3">
              自部署盲转 Relay 地址（可选）
              <Tag v-if="status?.relayStatus && status.relayStatus !== 'off'" class="!ml-1">
                {{ status.relayStatus }}
              </Tag>
            </span>
            <Input v-model:value="remote.relayUrl" size="small" placeholder="wss://x-chat-relay.yourname.workers.dev" />
          </label>
          <label class="flex flex-col gap-1">
            <span class="text-[11.5px] text-ink-3">Relay 访问令牌（可选）</span>
            <InputPassword v-model:value="remote.relayToken" size="small" placeholder="RELAY_TOKEN" />
          </label>
        </div>
        <div v-if="status?.relayError" class="text-[11.5px] text-err">Relay 错误：{{ status.relayError }}</div>
      </div>
    </section>

    <!-- Authorized devices -->
    <section class="rounded-[12px] border border-solid border-line bg-hover p-3.5 flex flex-col gap-2.5">
      <div class="text-[13px] font-semibold text-ink">已授权远程设备 ({{ status?.authorizedClients?.length ?? 0 }})</div>
      <div v-if="!status?.authorizedClients?.length" class="text-[12px] text-ink-3">
        暂无已授权设备。生成配对码后使用手机或浏览器扫码即可配对。
      </div>
      <div
        v-for="c in status?.authorizedClients ?? []"
        :key="c.pubKey"
        class="rounded-[9px] bg-modal border border-solid border-line px-3 py-2 flex items-center justify-between gap-2"
      >
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <span class="w-2 h-2 rounded-full flex-none" :class="c.online ? 'bg-ok' : 'bg-ink-3 opacity-40'" />
            <span class="text-[12.5px] font-medium text-ink truncate">{{ c.name }}</span>
            <code class="text-[11px] font-mono text-ink-3">{{ c.fingerprint }}</code>
          </div>
          <div class="text-[11px] text-ink-3 mt-0.5">
            配对于 {{ formatTime(c.pairedAt) }}
            <span v-if="c.lastSeenAt"> · 最近活跃 {{ formatTime(c.lastSeenAt) }}</span>
          </div>
        </div>
        <Button size="small" danger :disabled="isViewingRemote" @click="revokeClient(c.pubKey, c.name)">
          吊销
        </Button>
      </div>
    </section>

    <!-- Zero-server approval webhooks -->
    <section class="rounded-[12px] border border-solid border-line bg-hover p-3.5 flex flex-col gap-2.5">
      <div class="flex items-center justify-between gap-2">
        <div>
          <div class="text-[13px] font-semibold text-ink">手机审批通知 Webhook（零服务器）</div>
          <div class="text-[11.5px] text-ink-3">
            Agent 等待权限确认或任务完成时，桌面端直接推到你的 Bark / 飞书 / Telegram / ntfy，默认脱敏不发命令原文。
          </div>
        </div>
        <Button size="small" @click="addWebhook">
          <template #icon><PlusOutlined /></template>
          添加通道
        </Button>
      </div>

      <div
        v-for="(wh, idx) in remote.webhooks ?? []"
        :key="wh.id"
        class="rounded-[9px] bg-modal border border-solid border-line p-3 flex flex-col gap-2"
      >
        <div class="flex items-center gap-2">
          <Select
            v-model:value="wh.preset"
            size="small"
            class="w-[140px] flex-none"
            :options="webhookPresetOptions"
          />
          <Input v-model:value="wh.name" size="small" class="flex-1" placeholder="备注名称" />
          <Switch v-model:checked="wh.enabled" size="small" />
          <Button
            size="small"
            :loading="testingWebhookId === wh.id"
            :disabled="!wh.url"
            @click="testWebhook(wh)"
          >
            <template #icon><SendOutlined /></template>
            测试
          </Button>
          <Button size="small" danger type="text" @click="removeWebhook(idx)">
            <template #icon><DeleteOutlined /></template>
          </Button>
        </div>
        <Input
          v-model:value="wh.url"
          size="small"
          :placeholder="presetMeta(wh.preset).placeholder"
        />
        <Input
          v-if="presetMeta(wh.preset).secretHint"
          v-model:value="wh.secret"
          size="small"
          :placeholder="presetMeta(wh.preset).secretHint"
        />
        <div class="flex flex-wrap items-center gap-4 text-[11.5px] text-ink-2 pt-0.5">
          <label class="flex items-center gap-1.5 cursor-pointer">
            <Switch v-model:checked="wh.onNeedYou" size="small" />
            <span>等待权限审批</span>
          </label>
          <label class="flex items-center gap-1.5 cursor-pointer">
            <Switch v-model:checked="wh.onTurnDone" size="small" />
            <span>任务完成</span>
          </label>
          <label class="flex items-center gap-1.5 cursor-pointer">
            <Switch v-model:checked="wh.includeDetails" size="small" />
            <span>包含会话与操作摘要（默认脱敏）</span>
          </label>
        </div>
      </div>
    </section>
  </div>
</template>
