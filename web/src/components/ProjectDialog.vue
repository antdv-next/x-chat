<script setup lang="ts">
import { DeleteOutlined, FolderOutlined, PlusOutlined } from "@antdv-next/icons";
import { Button, Modal, Spin, Tooltip, message } from "antdv-next";
import { computed, ref, watch } from "vue";
import { api } from "../api";
import { addProjectDir, removeProjectDir, store } from "../store";
import type { GitInfo } from "../types";
import FolderBrowser from "./FolderBrowser.vue";

const props = defineProps<{ open: boolean; value?: string }>();
const emit = defineEmits<{ "update:open": [boolean]; pick: [path: string] }>();

const browser = ref<InstanceType<typeof FolderBrowser> | null>(null);
const selected = ref("");
const adding = ref(false);
const git = ref<GitInfo | null>(null);
const gitLoading = ref(false);
const busy = ref(false);

function normalize(p: string): string {
  const trimmed = p.trim().replace(/\\/g, "/");
  if (!trimmed) return "";
  if (trimmed === "/" || /^[a-zA-Z]:\/?$/.test(trimmed)) return trimmed.replace(/\/?$/, "/");
  return trimmed.replace(/\/+$/, "");
}

const projects = computed(() => {
  const seen = new Set<string>();
  const list: string[] = [];
  for (const raw of store.settings?.recentDirs ?? []) {
    const dir = normalize(raw);
    if (!dir || seen.has(dir)) continue;
    seen.add(dir);
    list.push(dir);
  }
  return list;
});

const current = computed(() => projects.value.find((p) => p === selected.value) ?? "");

function projectName(p: string): string {
  const parts = p.split("/").filter(Boolean);
  return parts[parts.length - 1] || p;
}

function displayPath(p: string): string {
  const home = normalize(store.boot?.home ?? "");
  if (home && p === home) return "~";
  if (home && p.startsWith(`${home}/`)) return `~${p.slice(home.length)}`;
  return p;
}

const conversationCount = computed(() => {
  if (!current.value) return 0;
  let n = 0;
  for (const m of Object.values(store.metas)) {
    if (m.botId) continue;
    if (normalize(m.worktreeRepo || m.cwd || "") === current.value) n += 1;
  }
  return n;
});

async function loadGit(path: string) {
  git.value = null;
  if (!path) return;
  gitLoading.value = true;
  try {
    const info = await api.gitInfo(path);
    if (current.value === path) git.value = info;
  } catch {
    if (current.value === path) git.value = null;
  } finally {
    if (current.value === path) gitLoading.value = false;
  }
}

watch(current, (path) => void loadGit(path), { immediate: true });

watch(
  () => props.open,
  (open) => {
    if (!open) return;
    adding.value = false;
    const wanted = normalize(props.value ?? "");
    selected.value = projects.value.includes(wanted) ? wanted : (projects.value[0] ?? "");
  },
  { immediate: true },
);

function close() {
  emit("update:open", false);
}

function select(path: string) {
  selected.value = path;
  adding.value = false;
}

function use(path: string) {
  if (!path) return;
  emit("pick", path);
  close();
}

async function addProject(path: string) {
  const dir = normalize(path);
  if (!dir || busy.value) return;
  busy.value = true;
  try {
    await addProjectDir(dir);
    selected.value = dir;
    adding.value = false;
    message.success(`已添加项目 ${projectName(dir)}`);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busy.value = false;
  }
}

async function remove(path: string) {
  if (busy.value) return;
  busy.value = true;
  try {
    await removeProjectDir(path);
    if (selected.value === path) selected.value = projects.value[0] ?? "";
    message.success(`已从列表移除 ${projectName(path)}`);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Modal :open="props.open" :width="760" centered title="项目" :footer="null" @cancel="close">
    <div class="flex gap-3 min-h-0 max-h-[min(440px,70vh)]">
      <!-- Left: added projects -->
      <div class="w-[260px] flex-none flex flex-col min-h-0 border border-solid border-line rounded-[12px] bg-surface-2 overflow-hidden">
        <div class="flex items-center gap-2 px-3 h-9 flex-none border-0 border-b border-solid border-line">
          <span class="text-[12px] fw-560 text-ink-2">已添加的项目</span>
          <span class="text-[11px] text-ink-3">{{ projects.length }}</span>
          <span class="flex-1" />
          <Tooltip title="添加项目" :mouse-enter-delay="0.3">
            <Button
              type="text"
              size="small"
              class="xc-conv-mini"
              aria-label="添加项目"
              :disabled="busy"
              @click="adding = true"
            >
              <template #icon><PlusOutlined /></template>
            </Button>
          </Tooltip>
        </div>

        <div class="flex-1 min-h-0 overflow-y-auto p-1">
          <div
            v-for="p in projects"
            :key="p"
            class="group/proj flex items-center gap-1 rounded-[8px] transition-colors duration-120"
            :class="p === current && !adding ? 'bg-active' : 'hover:bg-hover'"
          >
            <button
              type="button"
              class="flex-1 min-w-0 flex flex-col gap-[1px] px-2 py-[6px] border-0 bg-transparent text-left cursor-pointer"
              :title="p"
              @click="select(p)"
            >
              <span class="flex items-center gap-[6px] min-w-0">
                <FolderOutlined class="text-ink-3 text-[12.5px] flex-none" />
                <span class="truncate text-[12.5px] text-ink">{{ projectName(p) }}</span>
              </span>
              <span class="truncate text-[11px] font-mono text-ink-3">{{ displayPath(p) }}</span>
            </button>
            <Tooltip title="从列表移除" :mouse-enter-delay="0.3">
              <button
                type="button"
                class="inline-grid place-items-center w-6 h-6 mr-1 border-0 p-0 rounded-[5px] bg-transparent text-ink-3 opacity-0 cursor-pointer flex-none transition-all duration-120 group-hover/proj:opacity-70 hover:!opacity-100 hover:bg-err-soft hover:text-err focus-visible:opacity-100"
                :aria-label="`移除 ${projectName(p)}`"
                :disabled="busy"
                @click.stop="remove(p)"
              >
                <DeleteOutlined class="text-[11.5px]" />
              </button>
            </Tooltip>
          </div>

          <div v-if="!projects.length" class="px-3 py-6 text-center text-[12px] text-ink-3 leading-[1.6]">
            还没有添加项目。<br />点右上角的 + 选择一个目录。
          </div>
        </div>
      </div>

      <!-- Right: the selected project, or the browser while adding -->
      <div class="flex-1 min-w-0 flex flex-col min-h-0 overflow-y-auto">
        <template v-if="adding">
          <FolderBrowser
            ref="browser"
            :path="current || undefined"
            :active="props.open && adding"
            list-height="h-[248px]"
            @pick="addProject"
          />
          <div class="flex items-center gap-2 mt-3 flex-none">
            <span class="flex-1" />
            <Button @click="adding = false">取消</Button>
            <Button
              type="primary"
              :loading="busy"
              :disabled="!browser?.current"
              @click="addProject(browser?.current?.path ?? '')"
            >
              添加这个目录
            </Button>
          </div>
        </template>

        <template v-else-if="current">
          <div class="flex items-start gap-2">
            <span class="w-8 h-8 rounded-[9px] inline-grid place-items-center flex-none bg-surface-strong border border-solid border-line text-ink-2">
              <FolderOutlined class="text-[15px]" />
            </span>
            <div class="min-w-0 flex-1">
              <div class="text-[14px] fw-580 text-ink leading-[1.35] truncate">{{ projectName(current) }}</div>
              <div class="text-[11.5px] font-mono text-ink-3 break-all leading-[1.5]">{{ displayPath(current) }}</div>
            </div>
          </div>

          <div class="mt-3 rounded-[10px] bg-surface-2 border border-solid border-line overflow-hidden">
            <div class="flex items-center justify-between gap-2 px-3 py-2">
              <span class="text-[11.5px] text-ink-3">Git</span>
              <span class="text-[11.5px] text-ink-2 flex items-center gap-1.5 min-w-0">
                <Spin v-if="gitLoading" size="small" />
                <template v-else-if="git?.isRepo">
                  <span class="text-[10.5px] text-ink-3 bg-surface-strong border border-solid border-line rounded-[5px] px-[6px] leading-[18px] font-mono flex-none">git</span>
                  <span class="font-mono truncate">{{ git.branch || "HEAD" }}</span>
                </template>
                <span v-else class="text-ink-3">不是 Git 仓库</span>
              </span>
            </div>
            <div class="flex items-center justify-between gap-2 px-3 py-2 border-0 border-t border-solid border-line">
              <span class="text-[11.5px] text-ink-3">已有对话</span>
              <span class="text-[11.5px] text-ink-2">{{ conversationCount }} 个</span>
            </div>
          </div>

          <p class="m-0 mt-3 text-[11.5px] text-ink-3 leading-[1.6]">
            Agent 会在这个目录里读写文件与执行命令。从列表移除不会删除目录，也不会删除已有对话。
          </p>

          <div class="flex items-center gap-2 mt-auto pt-3 flex-none">
            <Button danger :disabled="busy" @click="remove(current)">从列表移除</Button>
            <span class="flex-1" />
            <Button @click="close">取消</Button>
            <Button type="primary" @click="use(current)">使用这个项目</Button>
          </div>
        </template>

        <div v-else class="flex-1 grid place-items-center text-[12.5px] text-ink-3">
          选择左侧的项目，或添加一个新目录。
        </div>
      </div>
    </div>
  </Modal>
</template>
