<script setup lang="ts">
import { UBadge } from "#components";
import type { VColumn, QueryTemplate } from "v-nuxt-ui/types";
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
const eventLabels: Record<string, string> = {
  initial_result: "首次检查",
  degraded: "检查异常",
  unhealthy: "确认故障",
  recovered: "恢复正常",
  config_reset: "配置变更",
  monitor_paused: "暂停监测",
  monitor_resumed: "恢复监测",
};
const sourceLabels: Record<string, string> = {
  manual: "手动",
  scheduled: "定时",
  sync: "工具同步",
  config: "配置",
};
const columns: VColumn<HealthEvent>[] = [
  {
    accessorKey: "occurredAt",
    header: "时间（北京时间）",
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.occurredAt),
  },
  {
    accessorKey: "eventType",
    header: "事件",
    filterOption: {
      type: "select",
      multiple: true,
      items: Object.entries(eventLabels).map(([value, label]) => ({
        value,
        label,
      })),
    },
    cell: ({ row }) =>
      eventLabels[row.original.eventType] || row.original.eventType,
  },
  {
    accessorKey: "source",
    header: "来源",
    filterOption: {
      type: "select",
      multiple: true,
      items: Object.entries(sourceLabels).map(([value, label]) => ({
        value,
        label,
      })),
    },
    cell: ({ row }) => sourceLabels[row.original.source] || row.original.source,
  },
  {
    accessorKey: "toStatus",
    header: "状态",
    cell: ({ row }) =>
      h(
        UBadge,
        { color: healthStatusColor(row.original.toStatus), variant: "subtle" },
        () => healthStatusLabel(row.original.toStatus),
      ),
  },
  {
    accessorKey: "durationMs",
    header: "检查耗时",
    cell: ({ row }) =>
      row.original.source === "config" ? "—" : `${row.original.durationMs} ms`,
  },
  {
    accessorKey: "outageDurationMs",
    header: "确认故障时长",
    cell: ({ row }) =>
      row.original.outageDurationMs == null
        ? "—"
        : `${(row.original.outageDurationMs / 1000).toFixed(1)} s`,
  },
  {
    accessorKey: "errorMessage",
    header: "错误信息",
    cell: ({ row }) =>
      h(
        "span",
        { class: "block max-w-sm truncate", title: row.original.errorMessage },
        row.original.errorMessage || "—",
      ),
  },
];
const dirty = ref(false);
watch(
  () => [props.revision, props.server.version],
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
