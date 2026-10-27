<script setup lang="ts">
import type { MCPTool } from "~/types/gateway";
import type { TestToolTarget } from "~/types/toolTest";
defineProps<{ target: TestToolTarget; virtualMcpId?: number }>();
const emit = defineEmits<{ close: [boolean] }>();
const busy = ref(false);
const tool = shallowRef<MCPTool>();
</script>
<template>
  <UModal
    :title="target.name"
    description="填写工具参数并查看执行结果"
    :dismissible="!busy"
    :close="busy ? false : { onClick: () => emit('close', false) }"
    :ui="{
      content: 'sm:max-w-3xl',
      header: 'h-14 px-5 py-0 min-h-0',
      body: 'p-0 sm:p-0',
      title: 'text-base font-semibold break-all',
      description: 'sr-only',
    }"
  >
    <template #title>
      <div class="min-w-0 pr-8">
        <span class="block truncate text-sm leading-5">{{ target.name }}</span>
        <ToolDescriptionPreview
          class="mt-0.5"
          :description="tool?.definition.description"
        />
      </div>
    </template>
    <template #body
      ><ToolTestPanel
        :target="target"
        @loaded="tool = $event"
        :virtual-mcp-id="virtualMcpId"
        @busy="busy = $event"
    /></template>
  </UModal>
</template>
