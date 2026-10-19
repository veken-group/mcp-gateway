<script setup lang="ts">
import type { VirtualMCP } from "~/types/virtualMcp";

const props = defineProps<{ virtualMcp: VirtualMCP }>();
const endpoint = ref("");
onMounted(() => {
  endpoint.value = `${location.origin}/mcp/${props.virtualMcp.slug}`;
});
</script>

<template>
  <div class="min-w-0 space-y-4 p-4 sm:p-5">
    <UAlert
      v-if="!virtualMcp.enabled"
      color="warning"
      variant="soft"
      icon="i-lucide-pause"
      title="入口已停用"
      description="客户端访问此入口会返回 403，不会回退到统一入口。启用后即可正常接入。"
    />
    <McpConnectCard
      :endpoint="endpoint"
      title="虚拟 MCP 接入地址"
      :description="`仅暴露入口内的工具。slug 创建后不可修改；删除入口后旧客户端会失效，若之后重新创建同 slug，旧客户端会连接到新配置。`"
    />
    <UAlert
      color="neutral"
      variant="subtle"
      icon="i-lucide-info"
      title="入口地址"
      :description="`/mcp/${virtualMcp.slug} 与统一入口 /mcp 使用相同的工具名与调用链路。入口停用返回 403，未知 slug 返回 404。`"
    />
  </div>
</template>
