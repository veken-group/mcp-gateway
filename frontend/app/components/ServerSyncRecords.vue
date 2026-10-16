<script setup lang="ts">
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
import { useSyncRecordColumns } from "~/composables/useSyncRecordColumns";
import type { QueryTemplate } from "v-nuxt-ui/types";
import type { MCPServer, ToolSyncRecord } from "~/types/gateway";
const props = defineProps<{
  server: MCPServer;
  revision: number;
  toolbarTarget: string;
  active: boolean;
}>();
const table = useTemplateRef("table");
const columns = useSyncRecordColumns();
const api = useApi<ToolSyncRecord>("/sync-records");
// Scope pagination to this Server, independently of saved table settings.
const useHistoryApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolSyncRecord>) =>
    api.countAndList(serverCatalogQuery(query, props.server.id)),
});
const dirty = ref(false);
watch(
  () => [
    props.server.id,
    props.server.version,
    props.server.lastSyncedAt,
    props.revision,
  ],
  () => {
    dirty.value = true;
  },
);
watch(
  () => [props.active, dirty.value],
  async () => {
    if (props.active && dirty.value) {
      dirty.value = false;
      await table.value?.refresh();
    }
  },
);
</script>
<template>
  <section :aria-label="`${server.name} 的同步记录`" class="min-w-0">
    <ProTable
      ref="table"
      :name="`mcp-sync-records-${server.id}`"
      cn-name="同步记录"
      class="h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
      :toolbar-portal="toolbarTarget"
      :toolbar-visible="active"
      :use-api-group="useHistoryApi"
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
