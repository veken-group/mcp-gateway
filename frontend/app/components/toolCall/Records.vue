<script setup lang="ts">
import type { QueryTemplate } from "v-nuxt-ui/types";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
const props = defineProps<{
  serverId: number;
  toolbarTarget: string;
  active: boolean;
  revision: number;
}>();
const columns = useToolCallColumns({ expandable: false });
const table = useTemplateRef("table");
const api = useApi<ToolCall>("/tool-call-records");
const useRecordsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolCall>) =>
    api.countAndList(serverCatalogQuery(query, props.serverId)),
});
useLazyTableRefresh(
  () => props.active,
  () => props.revision,
  () => table.value?.refresh(),
);
</script>
<template>
  <ProTable
    ref="table"
    :name="`mcp-tool-calls-${serverId}`"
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
