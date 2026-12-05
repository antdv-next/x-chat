<script setup lang="ts">
import {
  CheckCircleOutlined,
  ClockCircleOutlined,
  CloseCircleOutlined,
  DownOutlined,
  FolderOutlined,
  PictureOutlined,
  RightOutlined,
  SafetyCertificateOutlined,
  SendOutlined,
  StopOutlined,
  ToolOutlined,
} from "@antdv-next/icons";
import { Button, Input, Select, Tag, message } from "antdv-next";
import { computed, nextTick, ref, watch } from "vue";
import type { Block, ConfigOption, ConfigSelectOption, ToolCall } from "../../../web/src/types";
import {
  activeLive,
  activeMeta,
  activePendingPermissions,
  activeTranscript,
  cancelTurn,
  remoteStore,
  respondPermission,
  sendMessage,
  setConfig,
  setMode,
} from "../state";
import RemoteTextBlock from "./RemoteTextBlock.vue";

const InputTextArea = Input.TextArea;

const draft = ref("");
const attachments = ref<Block[]>([]);
const sending = ref(false);
const respondingId = ref("");
const scrollEl = ref<HTMLElement | null>(null);
const expandedThoughts = ref<Record<string, boolean>>({});
const expandedTools = ref<Record<string, boolean>>({});
const fileInput = ref<HTMLInputElement | null>(null);

const isRunning = computed(() => activeLive.value.status === "running");

const modelOption = computed<ConfigOption | null>(() => {
  const list = activeLive.value.configOptions ?? [];
  return (
    list.find((o) => o.category === "model") ??
    list.find((o) => o.type === "select" && o.id.includes("model")) ??
    null
  );
});

const modelChoices = computed<{ value: string; label: string }[]>(() => {
  const opt = modelOption.value;
  if (!opt?.options) return [];
  const out: { value: string; label: string }[] = [];
  for (const item of opt.options) {
    if ("options" in item && Array.isArray(item.options)) {
      for (const sub of item.options) out.push({ value: sub.value, label: sub.name });
    } else {
      const s = item as ConfigSelectOption;
      out.push({ value: s.value, label: s.name });
    }
  }
  return out;
});

const modeChoices = computed(() =>
  (activeLive.value.modes?.availableModes ?? []).map((m) => ({ value: m.id, label: m.name })),
);

watch(
  () => [activeTranscript.value?.version, remoteStore.activeConvId] as const,
  async () => {
    await nextTick();
    if (scrollEl.value) {
      scrollEl.value.scrollTop = scrollEl.value.scrollHeight;
    }
  },
);

function toggleThought(id: string) {
  expandedThoughts.value[id] = !expandedThoughts.value[id];
}

function toggleTool(id: string) {
  expandedTools.value[id] = !expandedTools.value[id];
}

function summarizeInput(raw: unknown): string {
  if (raw == null) return "";
  if (typeof raw === "string") return raw.slice(0, 260);
  try {
    return JSON.stringify(raw, null, 2).slice(0, 400);
  } catch {
    return String(raw);
  }
}

function toolDiffs(tc: ToolCall): { path: string; oldText?: string | null; newText: string }[] {
  const out: { path: string; oldText?: string | null; newText: string }[] = [];
  for (const c of tc.content ?? []) {
    if (c.type === "diff") out.push({ path: c.path, oldText: c.oldText, newText: c.newText });
  }
  return out;
}

function onPickImage(e: Event) {
  const input = e.target as HTMLInputElement;
  const files = Array.from(input.files ?? []);
  input.value = "";
  for (const f of files) {
    if (!f.type.startsWith("image/")) continue;
    const reader = new FileReader();
    reader.onload = () => {
      const dataUrl = String(reader.result || "");
      const idx = dataUrl.indexOf(",");
      if (idx > 0) {
        attachments.value.push({
          type: "image",
          mimeType: f.type,
          data: dataUrl.slice(idx + 1),
        });
      }
    };
    reader.readAsDataURL(f);
  }
}

function removeAttachment(i: number) {
  attachments.value.splice(i, 1);
}

async function onSend() {
  const text = draft.value.trim();
  if (!text && attachments.value.length === 0) return;
  const blocks: Block[] = [...attachments.value];
  if (text) blocks.push({ type: "text", text });
  draft.value = "";
  attachments.value = [];
  sending.value = true;
  try {
    await sendMessage(blocks);
  } catch (e) {
    draft.value = text;
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    sending.value = false;
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    void onSend();
  }
}

async function onCancel() {
  try {
    await cancelTurn();
    message.info("已发送中断信号");
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function onRespond(requestId: string, optionId: string) {
  respondingId.value = requestId;
  try {
    await respondPermission(requestId, optionId);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    respondingId.value = "";
  }
}

async function onModeChange(val: string) {
  try {
    await setMode(val);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}

async function onModelChange(val: string) {
  if (!modelOption.value) return;
  try {
    await setConfig(modelOption.value.id, val);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  }
}
</script>

<template>
  <div class="flex-1 min-h-0 flex flex-col">
    <!-- Conversation Meta Subbar -->
    <div
      v-if="activeMeta"
      class="flex-none px-4 py-2 border-0 border-b border-solid border-line bg-surface-2 flex items-center justify-between gap-2 flex-wrap"
    >
      <div class="min-w-0 flex items-center gap-2">
        <span class="text-[13px] font-semibold text-ink truncate">{{ activeMeta.title || "新对话" }}</span>
        <Tag class="!m-0">{{ activeMeta.agentName }}</Tag>
        <span
          v-if="activeMeta.cwd"
          class="hidden sm:inline-flex items-center gap-1 text-[11.5px] text-ink-3 font-mono truncate max-w-[260px]"
        >
          <FolderOutlined class="text-[11px]" />
          {{ activeMeta.cwd }}
        </span>
      </div>
      <div class="flex items-center gap-2 flex-none">
        <Select
          v-if="modeChoices.length > 0 && activeLive.modes"
          size="small"
          class="w-[120px]"
          :value="activeLive.modes.currentModeId"
          :options="modeChoices"
          @change="(v) => onModeChange(String(v))"
        />
        <Select
          v-if="modelChoices.length > 0 && modelOption"
          size="small"
          class="w-[155px]"
          :value="String(modelOption.currentValue)"
          :options="modelChoices"
          @change="(v) => onModelChange(String(v))"
        />
      </div>
    </div>

    <!-- Transcript Feed -->
    <div ref="scrollEl" class="flex-1 min-h-0 overflow-y-auto px-3 sm:px-6 py-4">
      <div v-if="remoteStore.loadingConv" class="text-center text-[13px] text-ink-3 py-12">
        正在通过加密通道加载对话…
      </div>

      <div
        v-else-if="!activeTranscript || activeTranscript.turns.length === 0"
        class="max-w-[680px] mx-auto text-center py-16 flex flex-col items-center gap-2"
      >
        <SafetyCertificateOutlined class="text-[28px] text-ok opacity-80" />
        <div class="text-[14px] font-medium text-ink">已连接远程对话，直接发消息开始操控</div>
        <div class="text-[12px] text-ink-3">所有指令与返回结果均实时端到端加密，并与桌面窗口同步。</div>
      </div>

      <div v-else class="max-w-[820px] mx-auto flex flex-col gap-5">
        <div v-for="(turn, tIdx) in activeTranscript.turns" :key="turn.id" class="flex flex-col gap-3">
          <!-- User Message Bubble -->
          <div v-if="turn.user" class="flex justify-end">
            <div class="max-w-[88%] rounded-[14px] bg-user-bubble border border-solid border-line px-3.5 py-2.5 shadow-card flex flex-col gap-2">
              <template v-for="(blk, bi) in turn.user.blocks" :key="bi">
                <img
                  v-if="blk.type === 'image'"
                  :src="`data:${blk.mimeType};base64,${blk.data}`"
                  alt="附件图片"
                  class="max-w-[240px] max-h-[220px] rounded-[8px] object-contain"
                />
                <div v-else-if="blk.type === 'text'" class="text-[13.5px] leading-relaxed text-ink whitespace-pre-wrap">
                  {{ blk.text }}
                </div>
              </template>
            </div>
          </div>

          <!-- Assistant Segments -->
          <div class="flex flex-col gap-2.5">
            <template v-for="(seg, sIdx) in turn.segments" :key="seg.id">
              <!-- Collapsible Thought -->
              <div
                v-if="seg.kind === 'thought'"
                class="rounded-[10px] border border-solid border-line bg-surface-2 px-3 py-2 text-[12.5px]"
              >
                <button
                  type="button"
                  class="w-full border-0 bg-transparent p-0 flex items-center gap-1.5 text-left text-ink-2 cursor-pointer"
                  @click="toggleThought(seg.id)"
                >
                  <DownOutlined v-if="expandedThoughts[seg.id]" class="text-[10px]" />
                  <RightOutlined v-else class="text-[10px]" />
                  <span>{{ seg.endedAt ? "思考过程" : "正在思考…" }}</span>
                </button>
                <div
                  v-if="expandedThoughts[seg.id]"
                  class="mt-2 pt-2 border-0 border-t border-solid border-line text-ink-2 whitespace-pre-wrap leading-relaxed"
                >
                  {{ seg.text }}
                </div>
              </div>

              <!-- Streaming Markdown Text -->
              <div v-else-if="seg.kind === 'text'" class="px-0.5">
                <RemoteTextBlock
                  :content="seg.text"
                  :streaming="isRunning && tIdx === activeTranscript.turns.length - 1 && sIdx === turn.segments.length - 1"
                />
              </div>

              <!-- Tool Calls -->
              <div v-else-if="seg.kind === 'tools'" class="flex flex-col gap-1.5">
                <div
                  v-for="tc in seg.calls"
                  :key="tc.toolCallId"
                  class="rounded-[10px] border border-solid border-line bg-surface-2 px-3 py-2 text-[12px]"
                >
                  <button
                    type="button"
                    class="w-full border-0 bg-transparent p-0 flex items-center gap-2 text-left cursor-pointer"
                    @click="toggleTool(tc.toolCallId)"
                  >
                    <CheckCircleOutlined v-if="tc.status === 'completed'" class="text-ok flex-none" />
                    <CloseCircleOutlined v-else-if="tc.status === 'failed'" class="text-err flex-none" />
                    <ClockCircleOutlined v-else class="text-warn flex-none" />
                    <ToolOutlined class="text-ink-3 flex-none" />
                    <span class="font-medium text-ink truncate flex-1">{{ tc.title || tc.kind || "工具调用" }}</span>
                    <span class="text-[11px] text-ink-3">{{ tc.status }}</span>
                  </button>

                  <div v-if="expandedTools[tc.toolCallId]" class="mt-2 pt-2 border-0 border-t border-solid border-line flex flex-col gap-2">
                    <pre
                      v-if="tc.rawInput"
                      class="m-0 p-2 rounded-[7px] bg-code font-mono text-[11px] text-ink-2 overflow-x-auto whitespace-pre-wrap"
                    >{{ summarizeInput(tc.rawInput) }}</pre>

                    <div v-for="(d, di) in toolDiffs(tc)" :key="di" class="rounded-[7px] border border-solid border-line overflow-hidden">
                      <div class="px-2.5 py-1 bg-hover text-[11px] font-mono text-ink-2">{{ d.path }}</div>
                      <pre class="m-0 p-2 bg-diff-add text-diff-add-text font-mono text-[11px] overflow-x-auto max-h-[220px]">{{ d.newText }}</pre>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Plan Checklist -->
              <div
                v-else-if="seg.kind === 'plan'"
                class="rounded-[10px] border border-solid border-line bg-surface-2 px-3 py-2.5 flex flex-col gap-1.5"
              >
                <div class="text-[11.5px] font-semibold text-ink-2">执行计划</div>
                <div v-for="(entry, ei) in seg.entries" :key="ei" class="flex items-start gap-2 text-[12.5px]">
                  <Tag
                    class="!m-0 flex-none"
                    :color="entry.status === 'completed' ? 'green' : entry.status === 'in_progress' ? 'blue' : 'default'"
                  >
                    {{ entry.status }}
                  </Tag>
                  <span class="text-ink">{{ entry.content }}</span>
                </div>
              </div>

              <!-- Inline resolved/pending permission marker -->
              <div
                v-else-if="seg.kind === 'permission'"
                class="rounded-[10px] border border-solid border-line px-3 py-2 text-[12px] flex items-center justify-between gap-2"
                :class="seg.resolved ? 'bg-surface-2 text-ink-3' : 'bg-warn-soft text-ink'"
              >
                <span class="truncate">
                  权限请求：<strong>{{ seg.toolCall?.title || seg.toolCall?.kind || "操作确认" }}</strong>
                </span>
                <Tag v-if="seg.resolved" color="green" class="!m-0">
                  {{ seg.resolved.auto ? "已自动批准" : "已处理" }}
                </Tag>
                <Tag v-else color="orange" class="!m-0">请在下方审批</Tag>
              </div>

              <!-- Notice -->
              <div
                v-else-if="seg.kind === 'notice'"
                class="rounded-[9px] px-3 py-2 text-[12px]"
                :class="seg.level === 'error' ? 'bg-err-soft text-err' : 'bg-hover text-ink-2'"
              >
                {{ seg.text }}
              </div>
            </template>

            <div v-if="turn.end?.error" class="rounded-[9px] bg-err-soft text-err px-3 py-2 text-[12.5px]">
              {{ turn.end.error }}
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Sticky Permission Approval Dock (thumb-friendly above composer!) -->
    <div
      v-if="activePendingPermissions.length > 0"
      class="flex-none px-3 sm:px-6 pt-2"
    >
      <div class="max-w-[820px] mx-auto flex flex-col gap-2">
        <div
          v-for="perm in activePendingPermissions"
          :key="perm.requestId"
          class="rounded-[12px] border border-solid border-line-strong bg-modal shadow-card p-3 flex flex-col gap-2"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <Tag color="orange" class="!m-0 flex-none">需要审批</Tag>
              <span class="text-[13px] font-semibold text-ink truncate">{{ perm.toolTitle }}</span>
            </div>
          </div>
          <pre
            v-if="perm.rawInput"
            class="m-0 p-2 rounded-[7px] bg-hover font-mono text-[11px] text-ink-2 overflow-x-auto max-h-[110px] whitespace-pre-wrap"
          >{{ summarizeInput(perm.rawInput) }}</pre>
          <div class="flex flex-wrap gap-2">
            <Button
              v-for="(opt, oi) in perm.options"
              :key="opt.optionId"
              size="small"
              :type="oi === 0 ? 'primary' : 'default'"
              :danger="opt.kind.includes('reject')"
              :loading="respondingId === perm.requestId"
              @click="onRespond(perm.requestId, opt.optionId)"
            >
              {{ opt.name }}
            </Button>
          </div>
        </div>
      </div>
    </div>

    <!-- Mobile-friendly Composer -->
    <div class="flex-none px-3 sm:px-6 pt-2 rc-safe-bottom">
      <div class="max-w-[820px] mx-auto rounded-[14px] border border-solid border-line-strong bg-modal shadow-composer p-2.5 flex flex-col gap-2">
        <div v-if="attachments.length > 0" class="flex flex-wrap gap-2">
          <div
            v-for="(a, ai) in attachments"
            :key="ai"
            class="relative rounded-[8px] overflow-hidden border border-solid border-line"
          >
            <img
              v-if="a.type === 'image'"
              :src="`data:${a.mimeType};base64,${a.data}`"
              alt="待发图片"
              class="w-12 h-12 object-cover block"
            />
            <button
              type="button"
              class="absolute top-0 right-0 w-4 h-4 border-0 bg-err text-white text-[10px] leading-none cursor-pointer"
              @click="removeAttachment(ai)"
            >
              ×
            </button>
          </div>
        </div>

        <InputTextArea
          v-model:value="draft"
          :auto-size="{ minRows: 1, maxRows: 5 }"
          :bordered="false"
          placeholder="输入指令发送给远程桌面端 Agent…（Enter 发送，Shift+Enter 换行）"
          @keydown="onKeydown"
        />

        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1.5">
            <input ref="fileInput" type="file" accept="image/*" multiple class="hidden" @change="onPickImage" />
            <Button size="small" type="text" @click="fileInput?.click()">
              <template #icon><PictureOutlined /></template>
              图片
            </Button>
          </div>

          <div class="flex items-center gap-2">
            <Button v-if="isRunning" size="small" danger @click="onCancel">
              <template #icon><StopOutlined /></template>
              停止
            </Button>
            <Button
              size="small"
              type="primary"
              :loading="sending"
              :disabled="!draft.trim() && attachments.length === 0"
              @click="onSend"
            >
              <template #icon><SendOutlined /></template>
              发送
            </Button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
