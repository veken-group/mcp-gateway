<script setup lang="ts">
import { ToolDefinitionModal, ToolTestModal, UBadge } from "#components";
import type { VColumn, WhereQuery } from "v-nuxt-ui/types";
import type { MCPTool, MCPServer } from "~/types/gateway";

const route = useRoute();
const table = useTemplateRef("table");
const modal = useOverlay().create(ToolDefinitionModal);
const testModal = useOverlay().create(ToolTestModal);
const api = useToolsApi();
const servers = ref<MCPServer[]>([]);
const baseQuery = computed(() =>
  route.query.server
    ? ({
        items: [
          {
            field: "serverId",
            opr: "in",
            value: [Number(route.query.server)],
            andOr: "and",
          },
        ],
      } as WhereQuery<MCPTool>)
    : undefined,
);
watch(
  () => route.query.server,
  () => table.value?.refresh(),
);
onMounted(async () => {
  const { data } = await useServersApi().countAndList({
    pagination: { pageNum: 0, pageSize: 0 },
  });
  servers.value = data.value.data?.list || [];
});
const columns: VColumn<MCPTool>[] = [
  {
    accessorKey: "gatewayName",
    header: "工具名称",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "serverName",
    header: "来源服务",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "name",
    header: "原始名称",
    filterOption: { type: "input" },
    initHide: true,
  },
  {
    accessorKey: "description",
    header: "描述",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h(
        "span",
        { class: "block max-w-xl truncate", title: row.original.description },
        row.original.description || "暂无描述",
      ),
  },
  {
    accessorKey: "available",
    header: "可用状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "可用", value: true },
        { label: "不可用", value: false },
      ],
    },
    cell: ({ row }) =>
      h(
        UBadge,
        {
          color: row.original.available ? "success" : "neutral",
          variant: "subtle",
        },
        () => (row.original.available ? "可用" : "不可用"),
      ),
  },
  {
    accessorKey: "enabled",
    header: "工具开关",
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
          color: row.original.enabled ? "success" : "neutral",
          variant: "subtle",
        },
        () => (row.original.enabled ? "启用" : "停用"),
      ),
  },
];
async function toggle(row: MCPTool) {
  const { data } = await api.setEnabled(row.id, !row.enabled);
  if (!data.value.error) await table.value?.refresh();
}
</script>

<template>
  <ProTablePage
    ref="table"
    name="mcp-tools"
    cn-name="MCP 工具"
    :use-api-group="useToolsApi"
    :biz-columns="columns"
    disable-creation
    disable-row-update
    disable-row-copy
    disable-row-deletion
    disable-batch-deletion
    disable-row-diff
    :extra-where-query-init-values="baseQuery"
    :extra-where-query-options="[
      {
        field: 'serverId',
        label: '来源服务',
        type: 'select',
        items: servers.map((s) => ({ label: s.name, value: s.id })),
      },
    ]"
    :export-excel="{ filename: 'MCP 工具', filenameWithDateTime: true }"
    :extra-row-actions="[
      {
        label: '测试',
        icon: 'i-lucide-play',
        fn: (row: MCPTool) => testModal.open({ target: row }),
      },
      {
        label: '查看定义',
        icon: 'i-lucide-code-xml',
        fn: (row: MCPTool) => modal.open({ tool: row }),
      },
      {
        label: '切换启用状态',
        icon: 'i-lucide-power',
        asyncFn: withRowErrorToast(toggle),
      },
    ]"
  />
</template>
