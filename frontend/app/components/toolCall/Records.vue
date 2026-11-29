<script setup lang="ts">
import type { Filter } from "v-nuxt-ui/infra";
import { ToolCallDetails } from "#components";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import { withScopedSource } from "~/utils/serverCatalogQuery";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const props = defineProps<{
  serverId?: number;
  virtualMcpId?: number;
  toolbarTarget?: string;
  from?: string;
  to?: string;
  errorType?: string;
  toolName?: string;
  active: boolean;
  revision: number;
}>();
const columns = useToolCallColumns();
const filterChoices = extractFilterChoices(columns);
const table = useTemplateRef("table");
const api = useGatewayClient().resource<ToolCall>(
  "/tool-call-records",
  "tool-call-records",
);
const tableName = computed(() =>
  props.virtualMcpId
    ? `mcp-virtual-mcp-calls-${props.virtualMcpId}`
    : `mcp-tool-calls-${props.serverId}`,
);
watch(
  tableName,
  (key) => seedInitialColumnVisibility(key, columns),
  { immediate: true },
);

const scopedSource = withScopedSource(api, () => {
  const filters: Filter[] = [
    props.virtualMcpId
      ? { field: "virtualMcpId", op: "eq", value: props.virtualMcpId }
      : { field: "serverId", op: "eq", value: props.serverId ?? 0 },
  ];
  if (props.from)
    filters.push({ field: "startedAt", op: "gte", value: props.from });
  if (props.to) filters.push({ field: "startedAt", op: "lt", value: props.to });
  if (props.errorType)
    filters.push({ field: "errorType", op: "eq", value: props.errorType });
  if (props.toolName)
    filters.push({ field: "gatewayToolName", op: "eq", value: props.toolName });
  return filters;
});

function toggleExpand(row: ToolCall) {
  const tableRow = table.value?.table?.tableApi
    ?.getRowModel()
    .rows.find((item) => item.original.id === row.id);
  tableRow?.toggleExpanded();
}

useLazyTableRefresh(
  () => props.active,
  () => props.revision,
  () => table.value?.refresh(),
);
</script>
<template>
  <div class="h-96 min-w-0 overflow-hidden">
    <ProResourceTable
      ref="table"
      :settings-key="tableName"
      title="调用记录"
      class="mcp-call-records h-full min-w-0"
      :source="scopedSource"
      :columns="columns"
      :fill="true"
      expandable
      read-only
      :filter-choices="filterChoices"
      @detail="toggleExpand"
    >
      <template #expanded="{ row }">
        <ToolCallDetails :row="row.original" />
      </template>
    </ProResourceTable>
  </div>
</template>
