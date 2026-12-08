<script setup lang="ts">
import {
  CheckOutlined,
  CloseOutlined,
  DesktopOutlined,
  SafetyCertificateOutlined,
} from "@antdv-next/icons";
import { Button, message } from "antdv-next";
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { api } from "../api";
import { remoteState } from "../remote/hosts";
import {
  formatPairRemaining,
  formatPairSource,
  pairRemainingRatio,
} from "../remote/pairFormat";
import { refreshRemoteStatus, store } from "../store";

const supportsPopover =
  typeof HTMLElement !== "undefined" && Object.hasOwn(HTMLElement.prototype, "popover");

const layerEl = ref<HTMLElement | null>(null);
const dismissedIds = ref<Set<string>>(new Set());
const busyId = ref<string | null>(null);
const busyAction = ref<"approve" | "reject" | null>(null);
const nowMs = ref(Date.now());
const liveAnnouncement = ref("");

let tickTimer: ReturnType<typeof setInterval> | null = null;
const announcedIds = new Set<string>();

const rawPendingPairs = computed(() => {
  if (remoteState.activeHostId) return [];
  return store.remoteStatus?.pendingPairs ?? [];
});

/** Suppress the floating card when Settings -> 远程控制 is already open (inline card is shown there). */
const isViewingRemoteSettings = computed(
  () => store.settingsOpen && (store.settingsActiveTab === "remote" || store.settingsTab === "remote"),
);

const visiblePairs = computed(() => {
  if (isViewingRemoteSettings.value) return [];
  return rawPendingPairs.value.filter((p) => !dismissedIds.value.has(p.id));
});

function syncPopoverOpen(shouldOpen: boolean) {
  if (!supportsPopover) return;
  const el = layerEl.value;
  if (!el) return;
  try {
    const isOpen = el.matches(":popover-open");
    if (shouldOpen && !isOpen) {
      el.showPopover();
    } else if (!shouldOpen && isOpen) {
      el.hidePopover();
    }
  } catch {
    // Ignore transient DOM detachment errors during unmount.
  }
}

function announceNewPair(name: string, fingerprint: string) {
  const text = `新的远程设备请求配对：${name}，安全指纹 ${fingerprint}。可进行批准或拒绝操作。`;
  const doc = document as Document & { ariaNotify?: (msg: string, opts?: { priority?: string }) => void };
  if (typeof doc.ariaNotify === "function") {
    try {
      doc.ariaNotify(text, { priority: "high" });
      return;
    } catch {
      // Fall through to live region fallback.
    }
  }
  liveAnnouncement.value = "";
  void nextTick(() => {
    liveAnnouncement.value = text;
  });
}

// Prune dismissed/announced caches when requests expire or resolve.
watch(
  rawPendingPairs,
  (pairs) => {
    const activeIds = new Set(pairs.map((p) => p.id));
    if (dismissedIds.value.size > 0) {
      const next = new Set<string>();
      for (const id of dismissedIds.value) {
        if (activeIds.has(id)) next.add(id);
      }
      if (next.size !== dismissedIds.value.size) {
        dismissedIds.value = next;
      }
    }
    for (const id of Array.from(announcedIds)) {
      if (!activeIds.has(id)) announcedIds.delete(id);
    }
  },
  { immediate: true },
);

// Announce each pairing card when it actually becomes visible in the floating layer.
watch(
  visiblePairs,
  (pairs) => {
    for (const p of pairs) {
      if (!announcedIds.has(p.id)) {
        announcedIds.add(p.id);
        announceNewPair(p.name, p.fingerprint);
      }
    }
  },
  { immediate: true },
);

// Manage countdown ticker + popover top-layer promotion only while cards are visible.
watch(
  () => visiblePairs.value.length > 0,
  (hasVisible) => {
    if (hasVisible) {
      nowMs.value = Date.now();
      if (tickTimer === null) {
        tickTimer = setInterval(() => {
          nowMs.value = Date.now();
        }, 1000);
      }
      void nextTick(() => syncPopoverOpen(true));
    } else {
      if (tickTimer !== null) {
        clearInterval(tickTimer);
        tickTimer = null;
      }
      // If reduced motion is active or no cards are leaving, hide immediately;
      // otherwise onAfterLeave hides the popover once the exit transition finishes.
      if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
        syncPopoverOpen(false);
      }
    }
  },
  { immediate: true },
);

function onAfterLeave() {
  if (visiblePairs.value.length === 0) {
    syncPopoverOpen(false);
  }
}

function dismiss(id: string) {
  const next = new Set(dismissedIds.value);
  next.add(id);
  dismissedIds.value = next;
  // Move focus to the next remaining card's dismiss button if keyboard-focused.
  void nextTick(() => {
    const el = layerEl.value;
    if (!el || visiblePairs.value.length === 0) return;
    const nextBtn = el.querySelector<HTMLButtonElement>("[data-pair-dismiss]");
    nextBtn?.focus();
  });
}

async function approve(id: string) {
  if (busyId.value) return;
  busyId.value = id;
  busyAction.value = "approve";
  try {
    await api.remoteApprovePair(id);
    message.success("已批准远程设备配对");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busyId.value = null;
    busyAction.value = null;
  }
}

async function reject(id: string) {
  if (busyId.value) return;
  busyId.value = id;
  busyAction.value = "reject";
  try {
    await api.remoteRejectPair(id);
    message.info("已拒绝配对请求");
    await refreshRemoteStatus();
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busyId.value = null;
    busyAction.value = null;
  }
}

onMounted(() => {
  if (visiblePairs.value.length > 0) {
    syncPopoverOpen(true);
  }
});

onBeforeUnmount(() => {
  if (tickTimer !== null) {
    clearInterval(tickTimer);
    tickTimer = null;
  }
  syncPopoverOpen(false);
});
</script>

<template>
  <!-- Pre-mounted live region fallback for screen readers without ariaNotify() -->
  <div class="sr-only" aria-live="assertive" aria-atomic="true">
    {{ liveAnnouncement }}
  </div>

  <div
    ref="layerEl"
    role="region"
    aria-label="远程设备配对请求"
    :popover="supportsPopover ? 'manual' : undefined"
    class="xc-pair-toast-layer"
    :class="!supportsPopover && visiblePairs.length === 0 ? 'hidden' : ''"
  >
    <TransitionGroup
      name="xc-pair-card"
      tag="div"
      class="flex flex-col-reverse gap-2.5 pointer-events-none"
      @after-leave="onAfterLeave"
    >
      <article
        v-for="p in visiblePairs"
        :key="p.id"
        class="xc-pair-card pointer-events-auto relative overflow-hidden rounded-[14px] bg-surface-strong glass border border-solid border-line-strong shadow-pop flex flex-col"
      >
        <div class="p-3.5 flex flex-col gap-2.5">
          <!-- Header -->
          <div class="flex items-start gap-2.5">
            <span
              class="w-8 h-8 rounded-[9px] bg-warn-soft border border-solid border-[color-mix(in_srgb,var(--warn)_24%,transparent)] text-warn grid place-items-center flex-none mt-0.5"
              aria-hidden="true"
            >
              <SafetyCertificateOutlined class="text-[15px]" />
            </span>
            <div class="min-w-0 flex-1">
              <div class="text-[13px] font-semibold text-ink leading-snug">新的远程设备请求配对</div>
              <div class="text-[11px] text-ink-3 mt-0.5 flex items-center gap-1.5 flex-wrap">
                <span class="font-mono tabular-nums text-warn">{{ formatPairRemaining(p.createdAt, nowMs) }}</span>
                <span>后超时</span>
                <template v-if="formatPairSource(p.remoteAddr)">
                  <span class="opacity-40" aria-hidden="true">·</span>
                  <span class="truncate">{{ formatPairSource(p.remoteAddr) }}</span>
                </template>
              </div>
            </div>
            <button
              type="button"
              data-pair-dismiss
              class="icon-btn !w-6 !h-6 flex-none -mr-1 -mt-0.5"
              title="收起提醒（稍后可在设置 → 远程控制中处理）"
              aria-label="收起配对提醒"
              @click="dismiss(p.id)"
            >
              <CloseOutlined class="text-[11px]" />
            </button>
          </div>

          <!-- Device & Fingerprint Verification Box -->
          <div class="rounded-[10px] bg-hover border border-solid border-line px-3 py-2.5 flex flex-col gap-2">
            <div class="flex items-center gap-1.5 min-w-0">
              <DesktopOutlined class="text-[12.5px] text-ink-3 flex-none" />
              <span class="text-[12.5px] font-medium text-ink truncate" :title="p.name">{{ p.name }}</span>
            </div>
            <div class="flex flex-col gap-1">
              <div class="flex items-center justify-between gap-2 text-[11px] text-ink-3">
                <span>安全指纹</span>
                <span>请核对对方设备一致</span>
              </div>
              <div
                class="rounded-[8px] bg-warn-soft border border-solid border-[color-mix(in_srgb,var(--warn)_24%,transparent)] px-3 py-1.5 text-center font-mono text-[14px] font-semibold tracking-[0.12em] text-ink selectable"
              >
                {{ p.fingerprint }}
              </div>
            </div>
          </div>

          <!-- Footer Actions -->
          <div class="grid grid-cols-2 gap-2 pt-0.5">
            <Button
              danger
              :loading="busyId === p.id && busyAction === 'reject'"
              :disabled="busyId === p.id"
              @click="reject(p.id)"
            >
              <template #icon><CloseOutlined /></template>
              拒绝
            </Button>
            <Button
              type="primary"
              :loading="busyId === p.id && busyAction === 'approve'"
              :disabled="busyId === p.id"
              @click="approve(p.id)"
            >
              <template #icon><CheckOutlined /></template>
              批准接入
            </Button>
          </div>
        </div>

        <!-- Subtle remaining-time progress hairline -->
        <div class="h-[2px] w-full bg-line overflow-hidden" aria-hidden="true">
          <div
            class="h-full bg-warn transition-[width] duration-1000 linear"
            :style="{ width: `${Math.round(pairRemainingRatio(p.createdAt, nowMs) * 100)}%` }"
          />
        </div>
      </article>
    </TransitionGroup>
  </div>
</template>
