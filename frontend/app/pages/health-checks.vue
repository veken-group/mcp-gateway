<script setup lang="ts">
import type { HealthEvent } from "~/types/gateway";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const columns = useHealthEventColumns(true);
const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-health-checks", columns);

const source = useGatewayClient().resource<HealthEvent>(
  "/health-events",
  "health-events",
);
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <ProResourceTable
      settings-key="mcp-health-checks"
      title="健康检查"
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
