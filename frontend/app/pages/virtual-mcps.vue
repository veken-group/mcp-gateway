<script setup lang="ts">
import {
  VirtualMcpDetails,
  VirtualMcpSaveModal,
  UBadge,
  UButton,
} from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { VirtualMCP } from "~/types/virtualMcp";

const table = useTemplateRef("table");
const modal = useOverlay().create(VirtualMcpSaveModal);
const api = useVirtualMcpApi();
const toast = useToast();
const revisions = reactive<Record<number, number>>({});
const columns: VColumn<VirtualMCP>[] = [
  {
    accessorKey: "name",
    header: "名称",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "slug",
    header: "Slug",
    sortOption: true,
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("span", { class: "font-mono text-xs" }, row.original.slug),
  },
  {
    // Count columns are filled in by the server after pagination: display only.
    accessorKey: "sourceCount",
    header: "来源数",
    cell: ({ row }) =>
      h(UButton, {
        label: `${row.original.sourceCount} 个来源`,
        variant: "link",
        class: "p-0",
        "aria-label": `${row.getIsExpanded() ? "收起" : "展开"} ${row.original.name} 的详情`,
        onClick: () => row.toggleExpanded(),
      }),
  },
  {
    accessorKey: "configuredToolCount",
    header: "配置工具数",
    cell: ({ row }) =>
      h("span", { class: "tabular-nums" }, row.original.configuredToolCount),
  },
  {
    accessorKey: "effectiveToolCount",
    header: "有效工具数",
    cell: ({ row }) =>
      h("span", { class: "tabular-nums" }, row.original.effectiveToolCount),
  },
  {
    accessorKey: "invalidCount",
    header: "失效引用",
    cell: ({ row }) =>
      row.original.invalidCount > 0
        ? h(
            UBadge,
            { color: "warning", variant: "subtle" },
            () => `${row.original.invalidCount} 项`,
          )
        : h("span", { class: "text-muted" }, "—"),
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
    accessorKey: "description",
    header: "描述",
    initHide: true,
    filterOption: { type: "input" },
    cell: ({ row }) => row.original.description || "—",
  },
  {
    accessorKey: "updatedAt",
    header: "更新时间（北京时间）",
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.updatedAt),
  },
  {
    accessorKey: "createdAt",
    header: "创建时间（北京时间）",
    initHide: true,
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) => formatBeijingTime(row.original.createdAt),
  },
];
function invalidate(row: VirtualMCP) {
  revisions[row.id] = (revisions[row.id] || 0) + 1;
  return table.value?.refresh();
}
async function toggle(row: VirtualMCP) {
  const { data } = await api.setEnabled(row.id, !row.enabled);
  if (!data.value.error) await invalidate(row);
}
async function edit(row: VirtualMCP) {
  const saved = await modal.open({ model: row }).result;
  if (saved) await invalidate(row);
  return Boolean(saved);
}
async function copyEndpoint(row: VirtualMCP) {
  const endpoint = `${location.origin}/mcp/${row.slug}`;
  try {
    await navigator.clipboard.writeText(endpoint);
    toast.add({
      title: "入口地址已复制",
      description: endpoint,
      color: "success",
    });
  } catch {
    toast.add({
      title: "复制失败，请手动复制",
      description: endpoint,
      color: "error",
    });
  }
}
</script>

<template>
  <ProTablePage
    ref="table"
    class="virtual-mcp-page"
    name="virtual-mcps"
    cn-name="虚拟 MCP"
    :use-api-group="useVirtualMcpApi"
    :biz-columns="columns"
    expandable
    :expand-v-node="
      (row: VirtualMCP) =>
        h(VirtualMcpDetails, {
          virtualMcp: row,
          revision: revisions[row.id] || 0,
        })
    "
    :disable-row-copy="true"
    :disable-row-diff="true"
    :display-fn-in-delete-modal="(row: VirtualMCP) => row.name"
    :export-excel="{ filename: '虚拟 MCP', filenameWithDateTime: true }"
    :extra-order-query-options="[
      { field: 'createdAt', label: '创建时间', defaultOpr: 'desc' },
    ]"
    :extra-row-actions="[
      {
        label: '搜索配置',
        icon: 'i-lucide-search',
        fn: (row: VirtualMCP) =>
          navigateTo({
            path: '/entry-search',
            query: { scope: `virtual:${row.id}` },
          }),
      },
      {
        label: '复制入口地址',
        icon: 'i-lucide-link',
        asyncFn: withRowErrorToast(copyEndpoint),
      },
      {
        label: '切换启用状态',
        icon: 'i-lucide-power',
        asyncFn: withRowErrorToast(toggle),
      },
    ]"
    @edit-row-from-modal="edit"
  />
</template>

<style scoped>
/* Size the expansion against the visible table viewport, including during horizontal scroll. */
.virtual-mcp-page :deep([id^="v-table-portal-"]) {
  container-type: inline-size;
}
.virtual-mcp-page :deep(td:has(> .sticky > [role="expand-row"])) {
  padding: 0;
  vertical-align: top;
  transition: none;
}
.virtual-mcp-page :deep(.sticky:has(> [role="expand-row"])) {
  inset-inline: 0;
  inset-block: auto;
  width: 100cqw !important;
  padding: 16px;
}
</style>
