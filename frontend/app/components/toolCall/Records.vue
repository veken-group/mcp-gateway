<script setup lang="ts">
import type { QueryTemplate } from "v-nuxt-ui/types";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import {
  serverCatalogQuery,
  virtualMcpCatalogQuery,
} from "~/utils/serverCatalogQuery";
const props = defineProps<{
  serverId?: number;
  virtualMcpId?: number;
  toolbarTarget: string;
  active: boolean;
  revision: number;
}>();
const columns = useToolCallColumns({ expandable: false });
const table = useTemplateRef("table");
const api = useApi<ToolCall>("/tool-call-records");
// Scope to one Server or one virtual entry without trusting user filters.
const useRecordsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolCall>) =>
    api.countAndList(
      props.virtualMcpId
        ? virtualMcpCatalogQuery(query, props.virtualMcpId)
        : serverCatalogQuery(query, props.serverId ?? 0),
    ),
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
    class="h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
    :toolbar-portal="toolbarTarget"
    :toolbar-visible="active"
    :use-api-group="useRecordsApi"
    :biz-columns="columns"
    disable-creation
    disable-row-actions
    disable-row-selection
    disable-batch-deletion
    disable-order-query
    disable-settings
  />
</template>
