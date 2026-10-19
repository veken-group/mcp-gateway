<script setup lang="ts">
import type { HealthEvent } from "~/types/gateway";

const columns = useHealthEventColumns(true);
const useEventsApi = () => useApi<HealthEvent>("/health-events");
</script>

<template>
  <ProTablePage
    name="mcp-health-checks"
    cn-name="健康检查"
    class="[&>div:last-of-type>div.truncate]:hidden"
    :use-api-group="useEventsApi"
    :biz-columns="columns"
    disable-creation
    disable-row-actions
    disable-row-selection
    disable-batch-deletion
    :export-excel="{ filename: '健康检查', filenameWithDateTime: true }"
  />
</template>
