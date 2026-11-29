<script setup lang="ts">
import {
  VirtualMcpDetails,
  VirtualMcpSaveModal,
  UBadge,
  UButton,
} from "#components";
import type { DropdownMenuItem } from "@nuxt/ui";
import type { VColumn } from "v-nuxt-ui/types";
import type { VirtualMCP } from "~/types/virtualMcp";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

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
const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("virtual-mcps", columns);

function invalidate(row?: VirtualMCP) {
  if (row?.id) revisions[row.id] = (revisions[row.id] || 0) + 1;
  return table.value?.refresh();
}
async function toggle(row: VirtualMCP) {
  await api.setEnabled(row.id, !row.enabled);
  await invalidate(row);
}
async function edit(row: Partial<VirtualMCP>, initialTab?: string) {
  const saved = await modal.open({ model: row, initialTab }).result;
  if (saved) await invalidate(row as VirtualMCP);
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
const safeCopyEndpoint = withRowErrorToast(copyEndpoint);
const safeToggle = withRowErrorToast(toggle);
function toggleExpand(row: VirtualMCP) {
  const tableRow = table.value?.table?.tableApi
    ?.getRowModel()
    .rows.find((item) => item.original.id === row.id);
  tableRow?.toggleExpanded();
}
function rowMenuItems(row: VirtualMCP): DropdownMenuItem[] {
  return [
    {
      label: "搜索配置",
      icon: "i-lucide-search",
      onSelect: () => void edit(row, "entry"),
    },
    {
      label: "复制入口地址",
      icon: "i-lucide-link",
      onSelect: () => void safeCopyEndpoint(row),
    },
    {
      label: "切换启用状态",
      icon: "i-lucide-power",
      onSelect: () => void safeToggle(row),
    },
  ];
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <ProResourceTable
      ref="table"
      class="virtual-mcp-page"
      settings-key="virtual-mcps"
      title="虚拟 MCP"
      :source="api"
      :columns="columns"
      :fill="true"
      expandable
      :search-fields="['name', 'slug', 'description']"
      :filter-choices="filterChoices"
      :display-fn-in-delete-modal="(row: VirtualMCP) => row.name"
      :row-menu-items="rowMenuItems"
      @create="edit({})"
      @edit="edit"
      @detail="toggleExpand"
    >
      <template #toolbar-start>
        <div class="flex w-4 shrink-0 justify-center">
          <ProLayoutButtonCollapse class="shrink-0" />
        </div>
      </template>
      <template #expanded="{ row }">
        <VirtualMcpDetails
          :virtual-mcp="row.original"
          :revision="revisions[row.original.id] || 0"
        />
      </template>
    </ProResourceTable>
  </div>
</template>
