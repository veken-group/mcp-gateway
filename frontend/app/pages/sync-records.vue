<script setup lang="ts">
import { useSyncRecordColumns } from "~/composables/useSyncRecordColumns";
import type { ToolSyncRecord } from "~/types/gateway";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const columns = useSyncRecordColumns(true);
const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-sync-records", columns);

const source = useGatewayClient().resource<ToolSyncRecord>(
  "/sync-records",
  "sync-records",
);
</script>
<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <ProResourceTable
      settings-key="mcp-sync-records"
      title="同步记录"
      :source="source"
      :columns="columns"
      :fill="true"
      read-only
      :search-fields="['serverName', 'namespace', 'errorMessage']"
      :filter-choices="filterChoices"
    >
      <template #toolbar-start>
        <ProLayoutButtonCollapse />
      </template>
    </ProResourceTable>
  </div>
</template>
