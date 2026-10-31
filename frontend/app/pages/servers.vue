<script setup lang="ts">
import {
  ServerSaveModal,
  ServerDetails,
  UBadge,
  UButton,
  UTooltip,
  HealthBadge,
  ToolChangeDetailModal,
} from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { MCPServer } from "~/types/gateway";
import { useServerActions } from "~/composables/server/useServerActions";

const actions = useServerActions();
const table = useTemplateRef("table");
const modal = useOverlay().create(ServerSaveModal);
const api = useServersApi();
const changesModal = useOverlay().create(ToolChangeDetailModal);
async function reviewChanges(row: MCPServer) {
  if (await changesModal.open({ revisionId: row.pendingCatalogId }).result)
    await invalidate(row);
}
const toolRevisions = reactive<Record<number, number>>({});
const columns: VColumn<MCPServer>[] = [
  {
    accessorKey: "publishMode",
    header: "工具发布",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "自动发布", value: "auto" },
        { label: "手动发布", value: "manual" },
      ],
    },
    cell: ({ row }) =>
      h("div", { class: "flex items-center gap-2" }, [
        h("span", row.original.publishMode === "auto" ? "自动" : "手动"),
        row.original.pendingCatalogId
          ? h(UButton, {
              label: "待发布",
              variant: "soft",
              size: "xs",
              color: "warning",
              onClick: () => reviewChanges(row.original),
            })
          : null,
      ]),
  },
  {
    accessorKey: "name",
    header: "服务名称",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "namespace",
    header: "命名空间",
    sortOption: true,
    filterOption: { type: "input" },
  },
  { accessorKey: "url", header: "MCP 地址", filterOption: { type: "input" } },
  {
    accessorKey: "toolCount",
    header: "工具数",
    sortOption: true,
    filterOption: { type: "input-number" },
    cell: ({ row }) =>
      h(UButton, {
        label: `${row.original.toolCount} 个工具`,
        variant: "link",
        class: "p-0",
        "aria-label": `${row.getIsExpanded() ? "收起" : "展开"} ${row.original.name} 的详情`,
        onClick: () => row.toggleExpanded(),
      }),
  },
  {
    accessorKey: "enabled",
    header: "启用状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "启用", value: true },
        { label: "停用", value: false },
      ],
    },
    cell: ({ row }) =>
      h(
        UBadge,
        {
          color: row.original.enabled ? "success" : "warning",
          variant: "subtle",
        },
        () => (row.original.enabled ? "启用" : "停用"),
      ),
  },
  {
    accessorKey: "status",
    header: "同步状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "已同步", value: "healthy" },
        { label: "同步失败", value: "error" },
        { label: "待同步", value: "pending" },
      ],
    },
    cell: ({ row }) =>
      h(
        UBadge,
        {
          color:
            row.original.status === "healthy"
              ? "success"
              : row.original.status === "error"
                ? "error"
                : "warning",
          variant: "subtle",
        },
        () =>
          ({ healthy: "已同步", error: "同步失败", pending: "待同步" })[
            row.original.status
          ],
      ),
  },
  {
    accessorKey: "healthStatus",
    header: "健康状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "未检查 / 待复查", value: "unknown" },
        { label: "健康", value: "healthy" },
        { label: "检查异常", value: "degraded" },
        { label: "不可用 / 恢复确认中", value: "unhealthy" },
      ],
    },
    cell: ({ row }) =>
      h(HealthBadge, {
        status: row.original.healthStatus,
        reason: row.original.healthDisplayReason,
        checkedAt: row.original.lastHealthCheckedAt,
      }),
  },
  {
    accessorKey: "lastHealthCheckedAt",
    header: "最近健康检查",
    initHide: true,
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.lastHealthCheckedAt),
  },
  {
    accessorKey: "protocolVersion",
    header: "上游协议",
    filterOption: { type: "input" },
    cell: ({ row }) => row.original.protocolVersion || "待协商",
  },
  {
    accessorKey: "lastSyncedAt",
    header: "最近同步",
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.lastSyncedAt, "尚未同步"),
  },
  {
    accessorKey: "description",
    header: "描述",
    initHide: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "hasHeaders",
    header: "上游凭证",
    initHide: true,
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "已配置", value: true },
        { label: "未配置", value: false },
      ],
    },
    cell: ({ row }) => (row.original.hasHeaders ? "已配置" : "未配置"),
  },
  {
    accessorKey: "lastError",
    header: "最近错误",
    initHide: true,
    cell: ({ row }) =>
      row.original.lastError
        ? h(UTooltip, { text: row.original.lastError }, () =>
            h(
              "span",
              { class: "block max-w-60 truncate text-error" },
              row.original.lastError,
            ),
          )
        : "—",
  },
];
async function invalidate(row: MCPServer) {
  toolRevisions[row.id] = (toolRevisions[row.id] || 0) + 1;
  await table.value?.refresh();
}
async function sync(row: MCPServer) {
  await actions.syncTools(row.id);
  await invalidate(row);
}
async function checkHealth(row: MCPServer) {
  await actions.checkHealth(row.id);
  await invalidate(row);
}
async function toggle(row: MCPServer) {
  const { data } = await api.setEnabled(row.id, !row.enabled);
  if (!data.value.error) await table.value?.refresh();
}
</script>

<template>
  <ProTablePage
    ref="table"
    class="mcp-server-page"
    name="mcp-servers"
    cn-name="MCP Server"
    :use-api-group="useServersApi"
    :biz-columns="columns"
    expandable
    :expand-v-node="
      (row: MCPServer) =>
        h(ServerDetails, {
          server: row,
          revision: toolRevisions[row.id] || 0,
          onChanged: () => table?.refresh(),
        })
    "
    :disable-row-copy="true"
    :disable-row-diff="true"
    :display-fn-in-delete-modal="(row: MCPServer) => row.name"
    :export-excel="{ filename: 'MCP Server', filenameWithDateTime: true }"
    :extra-order-query-options="[
      { field: 'createdAt', label: '创建时间', defaultOpr: 'desc' },
    ]"
    :extra-row-actions="[
      {
        label: '搜索配置',
        icon: 'i-lucide-search',
        fn: async (row: MCPServer) => {
          if (await modal.open({ model: row, initialTab: 'entry' }).result)
            await table?.refresh();
        },
      },
      {
        label: '健康检查',
        icon: 'i-lucide-heart-pulse',
        asyncFn: withRowErrorToast(checkHealth),
      },
      {
        label: '同步工具',
        icon: 'i-lucide-arrow-right-left',
        asyncFn: withRowErrorToast(sync),
      },
      {
        label: '切换启用状态',
        icon: 'i-lucide-power',
        asyncFn: withRowErrorToast(toggle),
      },
    ]"
    @edit-row-from-modal="
      async (row: MCPServer) => await modal.open({ model: row }).result
    "
  />
</template>

<style scoped>
/* Size the expansion against the visible table viewport, including during horizontal scroll. */
.mcp-server-page :deep([id^="v-table-portal-"]) {
  container-type: inline-size;
}
.mcp-server-page :deep(td:has(> .sticky > [role="expand-row"])) {
  padding: 0;
  vertical-align: top;
  transition: none;
}
.mcp-server-page :deep(.sticky:has(> [role="expand-row"])) {
  inset-inline: 0;
  inset-block: auto;
  width: 100cqw !important;
  padding: 16px;
}
</style>
