<script setup lang="ts">
import { ToolDefinitionModal, ToolTestModal, UBadge } from "#components";
import type { DropdownMenuItem } from "@nuxt/ui";
import type { VColumn } from "v-nuxt-ui/types";
import type { MCPTool, MCPServer } from "~/types/gateway";
import { withScopedSource } from "~/utils/serverCatalogQuery";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const route = useRoute();
const table = useTemplateRef("table");
const modal = useOverlay().create(ToolDefinitionModal);
const testModal = useOverlay().create(ToolTestModal);
const api = useToolsApi();
const serversApi = useServersApi();
const servers = ref<MCPServer[]>([]);

const scopedSource = withScopedSource(api, () => {
  const id = Number(route.query.server);
  return Number.isSafeInteger(id) && id > 0
    ? [{ field: "serverId", op: "eq", value: id }]
    : [];
});

watch(
  () => route.query.server,
  () => {
    if (table.value) table.value.state.page.value = 1;
    void table.value?.refresh();
  },
);

onMounted(async () => {
  servers.value = await serversApi.listAll().catch(() => []);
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

const staticChoices = extractFilterChoices(columns);
const filterChoices = computed(() => ({
  ...staticChoices,
  serverId: servers.value.map((s) => ({ label: s.name, value: s.id })),
}));
seedInitialColumnVisibility("mcp-tools", columns);

async function toggle(row: MCPTool) {
  await api.setEnabled(row.id, !row.enabled);
  await table.value?.refresh();
}
const safeToggle = withRowErrorToast(toggle);

function rowMenuItems(row: MCPTool): DropdownMenuItem[] {
  return [
    {
      label: "测试",
      icon: "i-lucide-play",
      onSelect: () => void testModal.open({ target: row }),
    },
    {
      label: "查看定义",
      icon: "i-lucide-code-xml",
      onSelect: () => void modal.open({ tool: row }),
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
      settings-key="mcp-tools"
      title="MCP 工具"
      :source="scopedSource"
      :columns="columns"
      :fill="true"
      read-only
      :search-fields="['gatewayName', 'name', 'serverName', 'description']"
      :filter-choices="filterChoices"
      :row-menu-items="rowMenuItems"
      @detail="(row) => modal.open({ tool: row })"
    >
      <template #toolbar-start>
        <div class="flex w-4 shrink-0 justify-center">
          <ProLayoutButtonCollapse class="shrink-0" />
        </div>
      </template>
    </ProResourceTable>
  </div>
</template>
