<script setup lang="ts">
import { Skeleton } from "antdv-next";

export type AsyncSkeletonVariant = "view" | "panel" | "editor" | "modal" | "chat";

withDefaults(
  defineProps<{
    variant?: AsyncSkeletonVariant;
  }>(),
  { variant: "panel" },
);
</script>

<template>
  <!-- Modal loading skeleton -->
  <div
    v-if="variant === 'modal'"
    class="fixed inset-0 z-[1000] grid place-items-center bg-[var(--avatar-mask)] px-4 pointer-events-none"
    aria-busy="true"
  >
    <div
      class="w-full max-w-[680px] rounded-[16px] bg-modal border border-solid border-line shadow-card p-6 flex flex-col gap-5"
    >
      <Skeleton active :title="{ width: '34%' }" :paragraph="{ rows: 1, width: '58%' }" />
      <div class="grid grid-cols-[160px_1fr] gap-5 pt-2 border-0 border-t border-solid border-line">
        <Skeleton active :title="false" :paragraph="{ rows: 4, width: ['85%', '72%', '90%', '64%'] }" />
        <div class="flex flex-col gap-4">
          <Skeleton active :title="{ width: '42%' }" :paragraph="{ rows: 3 }" />
          <Skeleton active :title="false" :paragraph="{ rows: 2, width: ['90%', '70%'] }" />
        </div>
      </div>
    </div>
  </div>

  <!-- Full-view loading skeleton (SpaceView / Welcome) -->
  <div
    v-else-if="variant === 'view'"
    class="flex-1 min-h-0 flex flex-col px-6 py-5 gap-6 max-w-[820px] w-full mx-auto"
    aria-busy="true"
  >
    <Skeleton active avatar :title="{ width: '32%' }" :paragraph="{ rows: 2, width: ['76%', '52%'] }" />
    <Skeleton active :title="false" :paragraph="{ rows: 4, width: ['92%', '86%', '95%', '60%'] }" />
    <Skeleton active avatar :title="{ width: '28%' }" :paragraph="{ rows: 3, width: ['84%', '72%', '46%'] }" />
  </div>

  <!-- Conversation / channel history skeleton -->
  <div
    v-else-if="variant === 'chat'"
    class="w-full max-w-[780px] mx-auto px-5 py-6 flex flex-col gap-6"
    aria-busy="true"
  >
    <div class="flex justify-end">
      <div class="w-[56%] max-w-[360px] rounded-[14px] bg-surface border border-solid border-line px-4 py-3">
        <Skeleton active :title="false" :paragraph="{ rows: 2, width: ['92%', '64%'] }" />
      </div>
    </div>
    <div class="rounded-[14px] bg-surface border border-solid border-line px-4 py-3.5">
      <Skeleton active avatar :title="{ width: '26%' }" :paragraph="{ rows: 3, width: ['96%', '88%', '62%'] }" />
    </div>
    <div class="flex justify-end">
      <div class="w-[44%] max-w-[280px] rounded-[14px] bg-surface border border-solid border-line px-4 py-3">
        <Skeleton active :title="false" :paragraph="{ rows: 1, width: ['86%'] }" />
      </div>
    </div>
    <div class="rounded-[14px] bg-surface border border-solid border-line px-4 py-3.5">
      <Skeleton active avatar :title="{ width: '22%' }" :paragraph="{ rows: 2, width: ['90%', '72%'] }" />
    </div>
  </div>

  <!-- Code editor / preview loading skeleton -->
  <div
    v-else-if="variant === 'editor'"
    class="flex-1 min-h-0 flex flex-col gap-3 p-5 overflow-hidden"
    aria-busy="true"
  >
    <Skeleton active :title="{ width: '28%' }" :paragraph="{ rows: 8, width: ['62%', '84%', '70%', '92%', '48%', '76%', '88%', '54%'] }" />
  </div>

  <!-- Side panel / sub-pane loading skeleton -->
  <div
    v-else
    class="flex-1 min-h-0 flex flex-col gap-4 p-4 overflow-hidden"
    aria-busy="true"
  >
    <Skeleton active :title="{ width: '48%' }" :paragraph="{ rows: 3, width: ['90%', '74%', '82%'] }" />
    <Skeleton active :title="false" :paragraph="{ rows: 4, width: ['86%', '68%', '92%', '56%'] }" />
  </div>
</template>
