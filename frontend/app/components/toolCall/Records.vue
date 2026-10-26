<script setup lang="ts">
import type { QueryTemplate } from "v-nuxt-ui/types";
import { ToolCallDetails } from "#components";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import {
  serverCatalogQuery,
  virtualMcpCatalogQuery,
} from "~/utils/serverCatalogQuery";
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
const table = useTemplateRef("table");
const api = useApi<ToolCall>("/tool-call-records");
// Scope to one Server or one virtual entry without trusting user filters.
const useRecordsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolCall>) => {
    const scoped = props.virtualMcpId
      ? virtualMcpCatalogQuery(query, props.virtualMcpId)
      : serverCatalogQuery(query, props.serverId ?? 0);
    const items = scoped.whereQuery!.items!;
    if (props.from)
      items.push({ field: "startedAt", opr: "gte", value: props.from });
    if (props.to)
      items.push({ field: "startedAt", opr: "lt", value: props.to });
    if (props.errorType)
      items.push({ field: "errorType", opr: "eq", value: props.errorType });
    if (props.toolName)
      items.push({
        field: "gatewayToolName",
        opr: "eq",
        value: props.toolName,
      });
    return api.countAndList(scoped);
  },
});
const tableName = computed(() =>
  props.virtualMcpId
    ? `mcp-virtual-mcp-calls-${props.virtualMcpId}`
    : `mcp-tool-calls-${props.serverId}`,
);
useLazyTableRefresh(
  () => props.active,
  () => props.revision,
  () => table.value?.refresh(),
);
</script>
<template>
  <ProTable
    ref="table"
    :name="tableName"
    cn-name="调用记录"
    class="mcp-call-records h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
    :toolbar-portal="toolbarTarget"
    :toolbar-visible="active"
    :use-api-group="useRecordsApi"
    :biz-columns="columns"
    :expand-v-node="(row: ToolCall) => h(ToolCallDetails, { row })"
    disable-creation
    disable-row-actions
    disable-row-selection
    disable-batch-deletion
    disable-order-query
  />
</template>
