<script setup lang="ts">
import type { VirtualMCP } from "~/types/virtualMcp";
const props = defineProps<{ virtualMcp: VirtualMCP }>();
</script>
<template>
  <McpConnectCard
    :path="`/mcp/${props.virtualMcp.slug}`"
    title="客户端接入"
    :disabled="!virtualMcp.enabled"
  />
</template>
