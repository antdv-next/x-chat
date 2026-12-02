<script setup lang="ts">
import { DiffOutlined } from "@antdv-next/icons";
import { computed, ref, useId } from "vue";
import { renderFileIcon } from "../fileIcons";
import { openWorkspaceChanges } from "../store";
import type { FileDiffEntry } from "../turnDiffs";

const props = defineProps<{
  turnId: string;
  files: FileDiffEntry[];
}>();

const expanded = ref(false);
const listId = useId();

const totals = computed(() => {
  let added = 0;
  let removed = 0;
  for (const f of props.files) {
    added += f.added;
    removed += f.removed;
  }
  return { added, removed };
});

function formatDir(dir: string): string {
  return dir.replace(/\/+$/, "");
}

function toggleExpanded() {
  expanded.value = !expanded.value;
}

function viewAll() {
  openWorkspaceChanges(props.turnId);
}

function viewFile(path: string) {
  openWorkspaceChanges(props.turnId, path);
}
</script>

<template>
  <div
    v-if="files.length > 0"
    class="mt-3 mb-1.5 rounded-[12px] border border-solid border-line bg-surface-2 overflow-hidden"
  >
    <!-- Compact collapsible summary header -->
    <div class="flex items-center justify-between gap-2 px-3 py-[7px] min-h-[42px]">
      <button
        type="button"
        class="group/toggle flex-1 min-w-0 flex items-center gap-2 py-0.5 border-0 bg-transparent text-left cursor-pointer select-none"
        :aria-expanded="expanded"
        :aria-controls="listId"
        @click="toggleExpanded"
      >
        <span class="text-[13px] fw-540 text-ink leading-[1.3] truncate">
          已变更 {{ files.length }} 个文件
        </span>
        <span
          v-if="totals.added > 0 || totals.removed > 0"
          class="flex-none inline-flex items-center gap-1 text-[12.5px] font-mono [font-variant-numeric:tabular-nums] leading-none"
        >
          <span v-if="totals.added > 0" class="text-diff-add-text">+{{ totals.added }}</span>
          <span v-if="totals.removed > 0" class="text-diff-del-text">-{{ totals.removed }}</span>
        </span>
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          class="w-[13px] h-[13px] flex-none transition-[transform,color] duration-200 ease-xc motion-reduce:transition-none"
          :class="expanded ? 'rotate-90 text-ink-2' : 'text-ink-3 group-hover/toggle:text-ink-2'"
          aria-hidden="true"
        >
          <polyline points="9 18 15 12 9 6" />
        </svg>
      </button>

      <button
        type="button"
        class="flex-none inline-flex items-center gap-1.5 h-[28px] px-2.5 rounded-[7px] border border-solid border-line-strong bg-surface text-[12px] fw-520 text-ink cursor-pointer transition-colors duration-140 hover:bg-hover"
        @click="viewAll"
      >
        <DiffOutlined class="text-[12.5px] text-ink-2" aria-hidden="true" />
        <span>查看变更</span>
      </button>
    </div>

    <!-- Expandable changed file rows -->
    <div
      :id="listId"
      class="collapse-grid motion-reduce:transition-none"
      :class="{ 'collapse-grid-open': expanded }"
      :inert="!expanded"
    >
      <div class="overflow-hidden min-h-0">
        <div class="border-0 border-t border-solid border-line p-1.5 flex flex-col gap-[2px]">
          <button
            v-for="f in files"
            :key="f.path"
            type="button"
            class="group/row w-full flex items-center justify-between gap-3 px-1.5 py-[6px] border-0 rounded-[7px] bg-transparent text-left cursor-pointer transition-colors duration-140 hover:bg-hover active:bg-active"
            :title="`查看 ${f.displayPath} 的改动快照`"
            @click="viewFile(f.path)"
          >
            <span class="min-w-0 flex items-center gap-2">
              <component
                :is="renderFileIcon(f.displayPath, false, false, 15)"
                class="flex-none"
                aria-hidden="true"
              />
              <span class="min-w-0 flex items-baseline gap-1.5">
                <span
                  class="truncate text-[13px] fw-520 text-ink leading-[1.4]"
                  :class="formatDir(f.dir) ? 'flex-none max-w-[65%]' : 'min-w-0'"
                >
                  {{ f.name }}
                </span>
                <span
                  v-if="formatDir(f.dir)"
                  class="min-w-0 truncate text-[12px] text-ink-3 leading-[1.4] group-hover/row:text-ink-2 transition-colors duration-140"
                >
                  {{ formatDir(f.dir) }}
                </span>
              </span>
            </span>
            <span class="flex-none inline-flex items-center gap-1.5 text-[12px] font-mono [font-variant-numeric:tabular-nums]">
              <span v-if="f.added > 0" class="text-diff-add-text">+{{ f.added }}</span>
              <span v-if="f.removed > 0" class="text-diff-del-text">-{{ f.removed }}</span>
            </span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
