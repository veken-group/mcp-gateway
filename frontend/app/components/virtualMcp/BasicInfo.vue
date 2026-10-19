<script setup lang="ts">
import type { VirtualMCP, VirtualMCPDetail } from "~/types/virtualMcp";

const props = defineProps<{
  virtualMcp: VirtualMCP;
  detail?: VirtualMCPDetail;
}>();
const origin = ref("");
onMounted(() => {
  origin.value = location.origin;
});
const endpoint = computed(() => `${origin.value}/mcp/${props.virtualMcp.slug}`);
const invalidSourceCount = computed(
  () => props.detail?.invalidSourceCount ?? 0,
);
const invalidToolCount = computed(() => props.detail?.invalidToolCount ?? 0);
</script>

<template>
  <DetailLayout
    :title="virtualMcp.name"
    icon="i-lucide-boxes"
    :description="virtualMcp.description || '暂无入口描述'"
  >
    <template #badges>
      <span class="mr-1 text-xs text-muted"
        ><span class="font-medium text-default tabular-nums">{{
          virtualMcp.sourceCount
        }}</span>
        个来源</span
      >
      <span class="mr-1 text-xs text-muted"
        ><span class="font-medium text-default tabular-nums">{{
          virtualMcp.effectiveToolCount
        }}</span>
        个有效工具</span
      >
      <UBadge
        :color="virtualMcp.enabled ? 'success' : 'neutral'"
        variant="subtle"
        size="sm"
        >{{ virtualMcp.enabled ? "启用" : "停用" }}</UBadge
      >
      <UBadge
        v-if="virtualMcp.invalidCount > 0"
        color="warning"
        variant="subtle"
        size="sm"
        >{{ virtualMcp.invalidCount }} 项失效</UBadge
      >
    </template>
    <DetailField label="Slug" mono>{{ virtualMcp.slug }}</DetailField>
    <DetailField label="入口地址" class="sm:col-span-2"
      ><DetailCopyValue :value="endpoint" label="入口地址"
    /></DetailField>
    <DetailField label="来源数"
      ><span class="tabular-nums">{{ virtualMcp.sourceCount }}</span></DetailField
    >
    <DetailField label="配置工具数"
      ><span class="tabular-nums">{{
        virtualMcp.configuredToolCount
      }}</span></DetailField
    >
    <DetailField label="有效工具数"
      ><span class="tabular-nums">{{
        virtualMcp.effectiveToolCount
      }}</span></DetailField
    >
    <DetailField label="失效引用"
      ><UBadge
        :color="virtualMcp.invalidCount > 0 ? 'warning' : 'neutral'"
        variant="subtle"
        size="sm"
        >{{ virtualMcp.invalidCount }} 项</UBadge
      ></DetailField
    >
    <DetailField label="创建时间 · 北京时间" icon="i-lucide-history"
      ><span class="tabular-nums">{{
        formatBeijingTime(virtualMcp.createdAt)
      }}</span></DetailField
    >
    <DetailField label="更新时间 · 北京时间" icon="i-lucide-refresh-cw"
      ><span class="tabular-nums">{{
        formatBeijingTime(virtualMcp.updatedAt)
      }}</span></DetailField
    >
    <template
      v-if="invalidSourceCount > 0 || invalidToolCount > 0"
      #footer
    >
      <UAlert
        v-if="invalidSourceCount > 0"
        color="warning"
        variant="soft"
        icon="i-lucide-triangle-alert"
        title="存在失效来源"
        :description="`${invalidSourceCount} 个来源的 MCP Server 已删除，其工具不会通过入口提供。来源配置会保留，其他来源继续工作。`"
      />
      <UAlert
        v-if="invalidToolCount > 0"
        color="warning"
        variant="soft"
        icon="i-lucide-triangle-alert"
        title="存在失效工具"
        :description="`${invalidToolCount} 个已选工具已不存在，这些工具不会出现在入口中；工具重新出现后会自动恢复。`"
      />
    </template>
  </DetailLayout>
</template>
