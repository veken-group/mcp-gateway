<script setup lang="ts">
import type { MCPTool } from "~/types/gateway";
defineProps<{ tool: MCPTool }>();
const emit = defineEmits<{ close: [boolean] }>();
</script>
<template>
  <UModal
    :title="tool.gatewayName"
    description="查看上游工具描述及 JSON Schema。"
    :close="{ onClick: () => emit('close', false) }"
    :ui="{ content: 'sm:max-w-2xl' }"
  >
    <template #body
      ><p class="mb-4 text-sm text-muted">
        {{ tool.description || tool.definition.description || "暂无描述" }}
      </p>
      <h3 class="mb-2 text-sm font-medium">输入参数</h3>
      <ToolCallJsonCode
        :value="JSON.stringify(tool.definition.inputSchema, null, 2) || '{}'"
      />
      <template v-if="tool.definition.outputSchema"
        ><h3 class="my-3 text-sm font-medium">结构化输出</h3>
        <ToolCallJsonCode
          :value="JSON.stringify(tool.definition.outputSchema, null, 2)"
        />
      </template>
      <SearchToolProfile :tool-id="tool.id" />
    </template>
    <template #footer
      ><UButton color="neutral" variant="subtle" @click="emit('close', false)"
        >关闭</UButton
      ></template
    >
  </UModal>
</template>
