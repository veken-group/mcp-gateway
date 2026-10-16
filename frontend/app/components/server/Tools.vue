<script setup lang="ts">
import { ToolDefinitionModal, UButton, USwitch, UTooltip } from "#components";
import type { QueryTemplate, VColumn, TableSettings } from "v-nuxt-ui/types";
import type { MCPServer, MCPTool } from "~/types/gateway";
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
const props = withDefaults(
  defineProps<{
    server: MCPServer;
    revision: number;
    toolbarTarget: string;
    active?: boolean;
  }>(),
  { active: true },
);
const table = useTemplateRef("table");
const modal = useOverlay().create(ToolDefinitionModal);
const api = useToolsApi();
const nuxt = useNuxtApp();
const toast = useToast();
const tableName = `mcp-server-tools-${props.server.id}`;
const pending = reactive(new Set<number>());
const useServerToolsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<MCPTool>) =>
    api.countAndList(serverCatalogQuery(query, props.server.id)),
});
const columns = [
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
      h(USwitch, {
        modelValue: row.original.enabled,
        loading: pending.has(row.original.id),
        "aria-label": `${row.original.name} 工具开关`,
        "onUpdate:modelValue": (value: unknown) =>
          toggle(row.original, Boolean(value)),
      }),
  },

  {
    accessorKey: "name",
    header: "工具名称",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h(UButton, {
        label: row.original.name,
        variant: "link",
        class: "p-0 font-mono",
        onClick: () => modal.open({ tool: row.original }),
      }),
  },
  {
    accessorKey: "gatewayName",
    header: "网关工具名",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("span", { class: "font-mono text-xs" }, row.original.gatewayName),
  },
  {
    accessorKey: "description",
    header: "描述",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h(
        UTooltip,
        {
          text: row.original.description || "暂无描述",
          ui: {
            content: "h-auto max-w-md",
            text: "whitespace-pre-wrap break-words",
          },
        },
        () =>
          h(
            "span",
            { class: "block min-w-96 max-w-96 truncate", tabindex: 0 },
            row.original.description || "暂无描述",
          ),
      ),
  },
] satisfies VColumn<MCPTool>[];
// Reconcile the old list's saved column order with this embedded table's fixed schema.
// Keep page size, filters, and stored widths while putting the tool switch first.
const settings = useLocalStorage<TableSettings<MCPTool> | null>(
  `${tableName}-table-settings`,
  null,
  { serializer: { read: JSON.parse, write: JSON.stringify } },
);
if (settings.value?.columns) {
  const stored = settings.value.columns;
  const ordered = columns.map((column) => ({
    ...stored.find((item) => item.accessorKey === column.accessorKey),
    accessorKey: String(column.accessorKey),
    fixed: "unfixed" as const,
    checked: true,
  }));
  if (JSON.stringify(stored) !== JSON.stringify(ordered)) {
    settings.value = { ...settings.value, columns: ordered };
  }
}
const dirty = ref(false);
watch(
  () => [
    props.server.id,
    props.server.version,
    props.server.enabled,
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
async function toggle(tool: MCPTool, enabled: boolean) {
  if (pending.has(tool.id)) return;
  pending.add(tool.id);
  try {
    const { data } = await nuxt.runWithContext(() =>
      api.setEnabled(tool.id, enabled),
    );
    if (data.value.error) return;
    // Refresh so enabled filters and totals remain accurate.
    await table.value?.refresh();
  } catch (e) {
    toast.add({
      title: "工具开关更新失败",
      description: (e as Error).message,
      color: "error",
    });
  } finally {
    pending.delete(tool.id);
  }
}
</script>
<template>
  <div class="min-w-0">
    <section :aria-label="`${server.name} 的工具`" class="min-w-0">
      <p
        v-if="!server.enabled"
        class="border-b border-default px-4 py-3 text-sm text-warning"
      >
        此 Server 已停用，其工具不会通过统一入口提供。
      </p>
      <ProTable
        ref="table"
        :name="tableName"
        cn-name="Tools"
        class="h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
        :toolbar-portal="toolbarTarget"
        :toolbar-visible="active"
        :use-api-group="useServerToolsApi"
        :biz-columns="columns"
        disable-creation
        disable-row-actions
        disable-row-selection
        disable-batch-deletion
        disable-order-query
        disable-settings
      />
    </section>
  </div>
</template>
