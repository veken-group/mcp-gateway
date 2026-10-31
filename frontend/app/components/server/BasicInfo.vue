<script setup lang="ts">
import { customCallProtectionFields } from "~/constants/callProtection";
import type { MCPServer } from "~/types/gateway";
const props = defineProps<{ server: MCPServer; section: "basic" | "connection" | "health"; compact?: boolean; availableToolCount?: number }>();
const customProtectionCount = computed(() => customCallProtectionFields(props.server.protection).length);
const methods: Record<string, string> = { auto: "自动", ping: "Ping", list_tools: "工具列表" };
</script>
<template>
  <DetailLayout :compact="compact" v-if="section === 'basic'" title="基本" icon="i-lucide-info" description="Server 身份、启用状态和独立入口路径。">
    <DetailField label="服务名称">{{ server.name }}</DetailField>
    <DetailField label="启用服务"><DetailBoolean :value="server.enabled" /></DetailField>
    <DetailField label="命名空间" mono>{{ server.namespace }}</DetailField>
    <DetailField label="工具提供方式"><UBadge :label="server.toolMode === 'search' ? '按需搜索' : '直接提供'" color="neutral" variant="soft" size="sm" /></DetailField>
    <DetailField label="范围内可用工具"><span class="tabular-nums">{{ availableToolCount ?? server.toolCount }} 个</span></DetailField>
    <DetailField label="调用保护"><UBadge :label="customProtectionCount ? `${customProtectionCount} 项自定义` : '继承默认'" color="neutral" variant="soft" size="sm" /></DetailField>
    <DetailField label="描述">{{ server.description || '暂无描述' }}</DetailField>
  </DetailLayout>
  <DetailLayout :compact="compact" v-else-if="section === 'connection'" title="上游连接" icon="i-lucide-plug" description-tooltip description="网关 → 远程 MCP Server；用于同步工具和转发调用。">
    <DetailField label="上游 MCP 地址" class="sm:col-span-2">
      <ProsePre :code="server.url" :ui="{ root: 'my-0', base: 'p-3 pr-12 text-xs', copy: 'top-1/2 -translate-y-1/2' }"><code>{{ server.url }}</code></ProsePre>
    </DetailField>
    <DetailField label="上游认证请求头"><DetailBoolean :value="server.hasHeaders" true-label="已配置" false-label="未配置" /></DetailField>
    <DetailField label="上游协议" mono>{{ server.protocolVersion || '待协商' }}</DetailField>
  </DetailLayout>
  <DetailLayout :compact="compact" v-else title="健康/发布" icon="i-lucide-heart-pulse" description="健康监测方式、工具发布策略与当前目录状态。">
    <template #actions><slot name="actions" /></template>
    <DetailField label="启用健康监测"><DetailBoolean :value="server.healthCheckEnabled" /></DetailField>
    <DetailField label="健康检查方式"><UBadge :label="methods[server.healthCheckMethod] || server.healthCheckMethod" color="neutral" variant="soft" size="sm" /></DetailField>
    <DetailField label="工具发布模式"><UBadge :label="server.publishMode === 'manual' ? '手动发布' : '自动发布'" color="neutral" variant="soft" size="sm" /></DetailField>
    <DetailField label="已发布目录">{{ server.publishedCatalogId ? `#${server.publishedCatalogId}` : '尚未发布' }}</DetailField>
    <DetailField label="待发布目录">{{ server.pendingCatalogId ? `#${server.pendingCatalogId}` : '无待发布变更' }}</DetailField>
    <DetailField label="监测状态"><DetailBoolean :value="server.enabled && server.healthCheckEnabled && server.healthDisplayReason !== 'monitor_paused'" true-label="监测中" false-label="监测暂停" /></DetailField>
    <template v-if="server.lastError" #footer>
      <p role="status" class="text-sm text-warning">最近同步失败：{{ server.lastError }}</p>
    </template>
  </DetailLayout>
</template>
