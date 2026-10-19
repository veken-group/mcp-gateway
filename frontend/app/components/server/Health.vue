<script setup lang="ts">
import type { QueryTemplate } from "v-nuxt-ui/types";
import type { MCPServer, HealthEvent } from "~/types/gateway";
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
const props = defineProps<{
  server: MCPServer;
  revision: number;
  toolbarTarget: string;
  active: boolean;
}>();
const table = useTemplateRef("table");
const events = useApi<HealthEvent>("/health-events");
const useEventsApi = () => ({
  ...events,
  countAndList: (query: QueryTemplate<HealthEvent>) =>
    events.countAndList(serverCatalogQuery(query, props.server.id)),
});
const columns = useHealthEventColumns();
useLazyTableRefresh(
  () => props.active,
  () => [props.revision, props.server.version],
  () => table.value?.refresh(),
);
</script>
<template>
  <section :aria-label="`${server.name} 的健康状态`" class="min-w-0">
    <ProTable
      ref="table"
      :name="`mcp-health-events-${server.id}`"
      cn-name="健康事件"
      class="h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
      :toolbar-portal="toolbarTarget"
      :toolbar-visible="active"
      :use-api-group="useEventsApi"
      :biz-columns="columns"
      disable-creation
      disable-row-actions
      disable-row-selection
      disable-batch-deletion
      disable-order-query
      disable-settings
    />
  </section>
</template>
