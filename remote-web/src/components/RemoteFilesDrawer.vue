<script setup lang="ts">
import { ArrowLeftOutlined, FileOutlined, FolderOutlined, ReloadOutlined } from "@antdv-next/icons";
import { Button, Drawer, Tag, message } from "antdv-next";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import type { WorkspaceNode } from "../../../web/src/types";
import { activeMeta, remoteFetchBlob, remoteWorkspaceReadFile, remoteWorkspaceTree } from "../state";

const props = defineProps<{ open: boolean }>();
const emit = defineEmits<{ "update:open": [boolean] }>();

const tree = ref<WorkspaceNode[]>([]);
const loadingTree = ref(false);
const viewingPath = ref("");
const fileText = ref("");
const fileBlobUrl = ref("");
const fileMime = ref("");
const loadingFile = ref(false);

const cwd = computed(() => activeMeta.value?.cwd || "");

function revokeBlob() {
  if (fileBlobUrl.value) {
    URL.revokeObjectURL(fileBlobUrl.value);
    fileBlobUrl.value = "";
  }
}

onBeforeUnmount(revokeBlob);

watch(
  () => [props.open, cwd.value] as const,
  ([open, dir]) => {
    if (open && dir) {
      viewingPath.value = "";
      void loadTree();
    }
  },
);

async function loadTree() {
  if (!cwd.value) return;
  loadingTree.value = true;
  try {
    tree.value = await remoteWorkspaceTree(cwd.value);
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    loadingTree.value = false;
  }
}

interface FlatNode {
  path: string;
  title: string;
  depth: number;
  isDir: boolean;
  gitStatus?: string;
}

const expandedDirs = ref<Record<string, boolean>>({});

const flatNodes = computed<FlatNode[]>(() => {
  const out: FlatNode[] = [];
  const walk = (nodes: WorkspaceNode[], depth: number) => {
    for (const n of nodes) {
      const isDir = Array.isArray(n.children);
      out.push({ path: n.path, title: n.title, depth, isDir, gitStatus: n.gitStatus });
      if (isDir && expandedDirs.value[n.path] && n.children) {
        walk(n.children, depth + 1);
      }
    }
  };
  walk(tree.value, 0);
  return out;
});

function isImagePath(p: string): boolean {
  return /\.(png|jpe?g|gif|webp|svg|bmp|ico)$/i.test(p);
}

async function onNodeClick(n: FlatNode) {
  if (n.isDir) {
    expandedDirs.value[n.path] = !expandedDirs.value[n.path];
    return;
  }
  viewingPath.value = n.path;
  loadingFile.value = true;
  fileText.value = "";
  fileMime.value = "";
  revokeBlob();
  try {
    if (isImagePath(n.path)) {
      const res = await remoteFetchBlob(cwd.value, n.path);
      fileMime.value = res.mimeType;
      fileBlobUrl.value = URL.createObjectURL(res.blob);
    } else {
      fileText.value = await remoteWorkspaceReadFile(cwd.value, n.path);
    }
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
    viewingPath.value = "";
  } finally {
    loadingFile.value = false;
  }
}
</script>

<template>
  <Drawer
    :open="props.open"
    placement="right"
    :width="420"
    :title="viewingPath ? viewingPath : '远程工作区文件 (E2EE)'"
    @close="emit('update:open', false)"
  >
    <template #extra>
      <Button v-if="viewingPath" size="small" @click="viewingPath = ''">
        <template #icon><ArrowLeftOutlined /></template>
        返回文件树
      </Button>
      <Button v-else size="small" :loading="loadingTree" @click="loadTree">
        <template #icon><ReloadOutlined /></template>
      </Button>
    </template>

    <div v-if="!cwd" class="text-[12.5px] text-ink-3 py-8 text-center">当前对话未绑定工作目录</div>

    <div v-else-if="viewingPath" class="flex flex-col gap-2">
      <div v-if="loadingFile" class="text-[12.5px] text-ink-3 py-8 text-center">加密拉取文件中…</div>
      <img
        v-else-if="fileBlobUrl"
        :src="fileBlobUrl"
        :alt="viewingPath"
        class="max-w-full rounded-[10px] border border-solid border-line"
      />
      <pre
        v-else
        class="m-0 p-3 rounded-[10px] bg-code border border-solid border-line font-mono text-[12px] leading-relaxed overflow-x-auto whitespace-pre"
      >{{ fileText }}</pre>
    </div>

    <div v-else class="flex flex-col gap-0.5">
      <div v-if="loadingTree" class="text-[12.5px] text-ink-3 py-8 text-center">加载目录树…</div>
      <button
        v-for="n in flatNodes"
        :key="n.path"
        type="button"
        class="w-full py-1.5 pr-2 rounded-[7px] border-0 bg-transparent hover:bg-hover text-left text-[12.5px] text-ink flex items-center gap-2 cursor-pointer"
        :style="{ paddingLeft: `${8 + n.depth * 14}px` }"
        @click="onNodeClick(n)"
      >
        <FolderOutlined v-if="n.isDir" class="text-ink-3 flex-none" />
        <FileOutlined v-else class="text-ink-3 flex-none" />
        <span class="truncate flex-1">{{ n.title }}</span>
        <Tag v-if="n.gitStatus" class="!m-0 !text-[10px]">{{ n.gitStatus }}</Tag>
      </button>
    </div>
  </Drawer>
</template>
