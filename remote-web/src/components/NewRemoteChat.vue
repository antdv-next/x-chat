<script setup lang="ts">
import { ArrowUpOutlined, FolderOutlined, PlayCircleOutlined } from "@antdv-next/icons";
import { Button, Input, Select, Tag, message } from "antdv-next";
import { computed, onMounted, ref } from "vue";
import type { DirListing } from "../../../web/src/types";
import { createConversation, remoteListDir, remoteStore } from "../state";

const availableAgents = computed(() =>
  remoteStore.agents.filter((a) => a.available && !a.disabled),
);

const selectedAgent = ref("");
const cwd = ref("");
const listing = ref<DirListing | null>(null);
const loadingDir = ref(false);
const creating = ref(false);

const recentDirs = computed(() => remoteStore.boot?.settings?.recentDirs ?? []);

onMounted(async () => {
  const def = remoteStore.boot?.settings?.defaultAgent;
  selectedAgent.value =
    (def && availableAgents.value.some((a) => a.id === def) ? def : availableAgents.value[0]?.id) ?? "";
  const initialDir = recentDirs.value[0] || remoteStore.boot?.home || "";
  if (initialDir) {
    await browse(initialDir);
  }
});

async function browse(path: string) {
  loadingDir.value = true;
  try {
    const res = await remoteListDir(path);
    listing.value = res;
    cwd.value = res.path;
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    loadingDir.value = false;
  }
}

async function start() {
  if (!selectedAgent.value) {
    message.warning("请先选择一个可用的 Agent");
    return;
  }
  creating.value = true;
  try {
    await createConversation(selectedAgent.value, cwd.value.trim());
  } catch (e) {
    message.error(e instanceof Error ? e.message : String(e));
  } finally {
    creating.value = false;
  }
}
</script>

<template>
  <div class="flex-1 min-h-0 overflow-y-auto p-4 sm:p-8">
    <div class="max-w-[600px] mx-auto rounded-[16px] border border-solid border-line bg-modal shadow-card p-5 flex flex-col gap-4">
      <div>
        <div class="text-[16px] font-semibold text-ink">新建远程对话</div>
        <div class="text-[12px] text-ink-3 mt-0.5">在目标桌面端启动一个新的 ACP Agent 会话。</div>
      </div>

      <label class="flex flex-col gap-1.5">
        <span class="text-[12px] font-medium text-ink-2">选择远程桌面已安装的 Agent</span>
        <Select
          v-model:value="selectedAgent"
          placeholder="选择 Agent"
          :options="availableAgents.map((a) => ({ value: a.id, label: `${a.name} (${a.id})` }))"
        />
      </label>

      <div class="flex flex-col gap-2">
        <span class="text-[12px] font-medium text-ink-2">选择远程工作目录</span>
        <div class="flex items-center gap-2">
          <Input v-model:value="cwd" class="font-mono" placeholder="/Users/..." @press-enter="browse(cwd)" />
          <Button :loading="loadingDir" @click="browse(cwd)">进入</Button>
        </div>

        <div v-if="recentDirs.length > 0" class="flex flex-wrap gap-1.5">
          <Tag
            v-for="d in recentDirs.slice(0, 6)"
            :key="d"
            class="cursor-pointer !m-0"
            @click="browse(d)"
          >
            {{ d.split("/").filter(Boolean).pop() || d }}
          </Tag>
        </div>

        <div v-if="listing" class="rounded-[10px] border border-solid border-line bg-hover overflow-hidden">
          <div class="px-3 py-1.5 border-0 border-b border-solid border-line flex items-center justify-between gap-2 text-[11.5px]">
            <span class="font-mono text-ink-2 truncate">{{ listing.path }}</span>
            <div class="flex items-center gap-1.5 flex-none">
              <Tag v-if="listing.isRepo" color="blue" class="!m-0">Git</Tag>
              <Button v-if="listing.parent && listing.parent !== listing.path" size="small" type="text" @click="browse(listing.parent)">
                <template #icon><ArrowUpOutlined /></template>
                上级
              </Button>
            </div>
          </div>
          <div class="max-h-[210px] overflow-y-auto p-1.5 flex flex-col gap-0.5">
            <button
              v-for="sub in listing.dirs"
              :key="sub"
              type="button"
              class="w-full px-2.5 py-1.5 rounded-[7px] border-0 bg-transparent hover:bg-active text-left text-[12.5px] text-ink flex items-center gap-2 cursor-pointer"
              @click="browse(`${listing.path.replace(/\/$/, '')}/${sub}`)"
            >
              <FolderOutlined class="text-ink-3 flex-none" />
              <span class="truncate">{{ sub }}</span>
            </button>
            <div v-if="listing.dirs.length === 0" class="text-[11.5px] text-ink-3 px-2.5 py-3 text-center">
              没有子目录
            </div>
          </div>
        </div>
      </div>

      <div class="flex items-center justify-end gap-2 pt-1">
        <Button @click="remoteStore.view = 'chat'">取消</Button>
        <Button type="primary" :loading="creating" :disabled="!selectedAgent" @click="start">
          <template #icon><PlayCircleOutlined /></template>
          创建并开始
        </Button>
      </div>
    </div>
  </div>
</template>
