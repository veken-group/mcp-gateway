<script setup lang="ts">
import { useSyncRecordColumns } from "~/composables/useSyncRecordColumns";
import type { ToolSyncRecord } from "~/types/gateway";
const columns = useSyncRecordColumns(true);
const useHistoryApi = () => useApi<ToolSyncRecord>("/sync-records");
</script>
<template>
  <ProTablePage
    name="mcp-sync-records"
    class="[&>div:last-of-type>div.truncate]:hidden"
    cn-name="同步记录"
    :use-api-group="useHistoryApi"
    :biz-columns="columns"
    disable-creation
    disable-row-actions
    disable-row-selection
    disable-batch-deletion
    :export-excel="{ filename: '同步记录', filenameWithDateTime: true }"
  />
</template>
