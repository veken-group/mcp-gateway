<script setup lang="ts">
import { ToolCallDetails } from "#components";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
const columns = useToolCallColumns({ includeServer: true, includeEntry: true });
const useRecordsApi = () => useApi<ToolCall>("/tool-call-records");
</script>
<template>
  <ProTablePage
    name="mcp-tool-call-records"
    cn-name="调用记录"
    class="mcp-call-records [&>div:last-of-type>div.truncate]:hidden"
    :use-api-group="useRecordsApi"
    :biz-columns="columns"
    expandable
    :expand-v-node="(row: ToolCall) => h(ToolCallDetails, { row })"
    disable-creation
    disable-row-actions
    disable-row-selection
    disable-batch-deletion
    :export-excel="{ filename: '工具调用记录', filenameWithDateTime: true }"
  />
</template>
