<script setup lang="ts">
import type { MCPServer } from "~/types/gateway";
const props = defineProps<{ server: MCPServer }>();
const syncStatus = computed(
  () =>
    ({
      healthy: { label: "已同步", color: "success" as const },
      error: { label: "同步失败", color: "error" as const },
      pending: { label: "待同步", color: "warning" as const },
    })[props.server.status],
);
const lastSynced = computed(() =>
  formatBeijingTime(props.server.lastSyncedAt, "尚未同步"),
);
</script>
<template>
  <DetailLayout
    :title="server.name"
    icon="i-lucide-server"
    :description="server.description || '暂无服务描述'"
  >
    <template #badges>
      <span class="mr-1 text-xs text-muted"
        ><span class="font-medium text-default tabular-nums">{{
          server.toolCount
        }}</span>
        个工具</span
      >
      <UBadge
        :color="server.enabled ? 'success' : 'neutral'"
        variant="subtle"
        size="sm"
        >{{ server.enabled ? "启用" : "停用" }}</UBadge
      >
      <UBadge :color="syncStatus.color" variant="subtle" size="sm">{{
        syncStatus.label
      }}</UBadge>
    </template>
    <DetailField label="命名空间" mono>{{ server.namespace }}</DetailField>
    <DetailField label="上游协议" mono>{{
      server.protocolVersion || "待协商"
    }}</DetailField>
    <DetailField label="上游凭证"
      ><UBadge
        :color="server.hasHeaders ? 'primary' : 'neutral'"
        variant="subtle"
        size="sm"
        >{{ server.hasHeaders ? "已配置请求头" : "未配置" }}</UBadge
      ></DetailField
    >
    <DetailField label="MCP 地址" class="sm:col-span-2"
      ><DetailCopyValue :value="server.url" label="MCP 地址"
    /></DetailField>
    <DetailField label="最近成功同步 · 北京时间" icon="i-lucide-history"
      ><span class="tabular-nums">{{ lastSynced }}</span></DetailField
    >
    <template v-if="server.lastError" #footer
      ><UAlert
        title="最近同步错误"
        :description="server.lastError"
        color="error"
        variant="soft"
    /></template>
  </DetailLayout>
</template>
