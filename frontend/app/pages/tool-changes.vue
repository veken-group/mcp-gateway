<script setup lang="ts">
import { ToolChangeDetailModal, UBadge, UButton } from "#components";
import type { VColumn, QueryTemplate } from "v-nuxt-ui/types";
import type { ToolCatalogRevision } from "~/types/toolChange";
import { publicationLabels, mailStatusLabels } from "~/utils/toolChanges";
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
const route = useRoute();
const table = useTemplateRef("table");
const modal = useOverlay().create(ToolChangeDetailModal);
const api = useApi<ToolCatalogRevision>("/tool-changes");
const serverId = computed(() => {
  const value = Number(route.query.server);
  return Number.isSafeInteger(value) && value > 0 ? value : undefined;
});
const useChangesApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolCatalogRevision>) =>
    api.countAndList(
      serverId.value ? serverCatalogQuery(query, serverId.value) : query,
    ),
});
async function inspect(id: number) {
  if (await modal.open({ revisionId: id }).result) await table.value?.refresh();
}
onMounted(() => {
  const id = Number(route.query.revision);
  if (Number.isSafeInteger(id) && id > 0) void inspect(id);
});
watch(serverId, () => table.value?.refresh());
const columns: VColumn<ToolCatalogRevision>[] = [
  {
    accessorKey: "serverName",
    header: "服务名称",
    filterOption: { type: "input" },
  },
  {
    accessorKey: "id",
    header: "变更记录",
    cell: ({ row }) =>
      h(UButton, {
        label: `#${row.original.id}`,
        variant: "link",
        class: "p-0",
        onClick: () => inspect(row.original.id),
      }),
  },
  {
    accessorKey: "detectedAt",
    header: "发现时间",
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.detectedAt),
  },
  {
    accessorKey: "status",
    header: "发布状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: Object.entries(publicationLabels).map(([value, label]) => ({
        value,
        label,
      })),
    },
    cell: ({ row }) =>
      h(UBadge, {
        label: row.original.baseline
          ? "初始基线"
          : publicationLabels[row.original.status],
        color:
          row.original.status === "pending"
            ? "warning"
            : row.original.status === "published"
              ? "success"
              : "neutral",
        variant: "soft",
      }),
  },
  {
    accessorKey: "added",
    header: "定义变更",
    cell: ({ row }) =>
      `新增 ${row.original.added} / 修改 ${row.original.updated} / 删除 ${row.original.removed}`,
  },
  {
    accessorKey: "publishedAt",
    header: "发布时间",
    cell: ({ row }) => formatBeijingTime(row.original.publishedAt, "尚未发布"),
  },
  {
    accessorKey: "notificationStatus",
    header: "邮件通知",
    cell: ({ row }) =>
      mailStatusLabels[row.original.notificationStatus] ||
      row.original.notificationStatus,
  },
  {
    accessorKey: "notificationAttempts",
    header: "邮件尝试次数",
    initHide: true,
  },
];
</script>
<template>
  <div class="flex h-full min-h-0 w-full min-w-0 flex-1 flex-col">
    <div
      v-if="serverId"
      class="flex items-center gap-3 border-b border-default px-4 py-2 text-sm"
    >
      <span>仅显示 Server #{{ serverId }} 的工具变更</span
      ><UButton
        label="查看全部"
        variant="link"
        size="xs"
        @click="navigateTo('/tool-changes')"
      />
    </div>
    <ProTablePage
      ref="table"
      name="mcp-tool-changes"
      cn-name="工具变更"
      class="min-h-0 flex-1 [&>div:last-of-type>div.truncate]:hidden"
      :use-api-group="useChangesApi"
      :biz-columns="columns"
      disable-creation
      disable-row-actions
      disable-row-selection
      disable-batch-deletion
    />
  </div>
</template>
