<script setup lang="ts">
import { CheckOutlined } from "@antdv-next/icons";
import { Button, Modal } from "antdv-next";
import { ref } from "vue";
import FolderBrowser from "./FolderBrowser.vue";

const props = defineProps<{ open: boolean; path?: string }>();
const emit = defineEmits<{ "update:open": [boolean]; pick: [path: string] }>();

const browser = ref<InstanceType<typeof FolderBrowser> | null>(null);

function choose(path: string) {
  emit("pick", path);
  emit("update:open", false);
}
</script>

<template>
  <Modal
    :open="props.open"
    :width="560"
    centered
    title="选择工作目录"
    @cancel="emit('update:open', false)"
  >
    <p class="m-0 mb-3 text-[12.5px] text-ink-3">Agent 将在这个目录里读写文件与执行命令，也可以不指定目录直接对话。</p>

    <FolderBrowser ref="browser" :path="props.path" :active="props.open" @pick="choose" />

    <template #footer>
      <div class="flex items-center gap-2">
        <Button @click="choose('')">不使用工作目录</Button>
        <span class="flex-1" />
        <Button @click="emit('update:open', false)">取消</Button>
        <Button type="primary" :disabled="!browser?.current" @click="choose(browser?.current?.path ?? '')">
          <template #icon><CheckOutlined /></template>
          用这个目录
        </Button>
      </div>
    </template>
  </Modal>
</template>
