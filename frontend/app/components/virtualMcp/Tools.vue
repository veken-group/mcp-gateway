<script setup lang="ts">
import {
  DetailCopyValue,
  UBadge,
  UTooltip,
  UButton,
  ToolTestModal,
} from "#components";
import type { QueryTemplate, VColumn, TableSettings } from "v-nuxt-ui/types";
import type { VirtualMCP, VirtualMCPTool } from "~/types/virtualMcp";

const props = withDefaults(
  defineProps<{
    virtualMcp: VirtualMCP;
    revision: number;
    toolbarTarget: string;
    active?: boolean;
  }>(),
  { active: true },
);
const table = useTemplateRef("table");
const testModal = useOverlay().create(ToolTestModal);
// Tools are read-only here: they come from the entry's source Servers.
const api = useVirtualMcpToolsApi(props.virtualMcp.id);
const toolbarReady = ref(false);
onMounted(() => (toolbarReady.value = true));
const search = ref("");
const searchQuery = refDebounced(search, 300);
const localToolbarId = `virtual-tools-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
const useToolsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<VirtualMCPTool>) => {
    const scoped = {
      ...query,
      whereQuery: {
        items: searchQuery.value.trim()
          ? [
              {
                field: "gatewayName",
                opr: "like" as const,
                value: searchQuery.value.trim(),
              },
            ]
          : [],
        groups: query.whereQuery
          ? [{ ...query.whereQuery, andOr: "and" as const }]
          : [],
      },
    };
    return api.countAndList(scoped);
  },
});
const columns: VColumn<VirtualMCPTool>[] = [
  {
    accessorKey: "gatewayName",
    header: "工具",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("div", { class: "catalog-tool-identity" }, [
        h(DetailCopyValue, {
          value: row.original.gatewayName,
          label: "网关工具名",
        }),
        h(
          "p",
          { class: "catalog-tool-description" },
          row.original.description || row.original.name,
        ),
      ]),
  },
  {
    accessorKey: "name",
    header: "上游工具名",
    initHide: true,
    filterOption: { type: "input" },
    cell: ({ row }) => h("span", { class: "font-mono" }, row.original.name),
  },
  {
    accessorKey: "serverName",
    header: "来源 Server",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("div", { class: "catalog-tool-identity" }, [
        h(
          "span",
          { class: "text-xs text-highlighted" },
          row.original.serverName,
        ),
        h("span", { class: "text-[11px] text-muted" }, row.original.namespace),
      ]),
  },
  {
    accessorKey: "namespace",
    header: "命名空间",
    initHide: true,
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("span", { class: "font-mono text-xs" }, row.original.namespace),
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
        UTooltip,
        {
          text:
            row.original.reason ||
            (row.original.available ? "可调用" : "不可调用"),
        },
        () =>
          h(
            UBadge,
            {
              color: row.original.available ? "success" : "neutral",
              variant: "subtle",
            },
            () => (row.original.available ? "可用" : "不可用"),
          ),
      ),
  },
  {
    accessorKey: "reason",
    header: "失效原因",
    initHide: true,
    cell: ({ row }) =>
      h(
        "span",
        {
          class: "block max-w-80 truncate",
          title: row.original.reason || "无",
        },
        row.original.reason || "—",
      ),
  },
  {
    accessorKey: "test",
    header: "测试",
    cell: ({ row }) =>
      h(UButton, {
        label: "测试",
        icon: "i-lucide-play",
        size: "xs",
        variant: "soft",
        onClick: () =>
          testModal.open({
            target: row.original,
            virtualMcpId: props.virtualMcp.id,
          }),
      }),
  },
];
// Tables created before testing existed have a persisted column whitelist.
const settings = useLocalStorage<TableSettings<VirtualMCPTool> | null>(
  `mcp-virtual-mcp-tools-${props.virtualMcp.id}-table-settings`,
  null,
  { serializer: { read: JSON.parse, write: JSON.stringify } },
);
if (settings.value?.columns) {
  const stored = settings.value.columns;
  const testColumn = stored.find((column) => column.accessorKey === "test");
  if (!testColumn || !testColumn.checked)
    settings.value = {
      ...settings.value,
      columns: [
        ...stored.filter((column) => column.accessorKey !== "test"),
        {
          ...testColumn,
          accessorKey: "test",
          checked: true,
          fixed: "unfixed" as const,
        },
      ],
    };
}
useLazyTableRefresh(
  () => props.active,
  () => [
    props.virtualMcp.id,
    props.virtualMcp.version,
    props.revision,
    searchQuery.value,
  ],
  // ProTable forwards to fetchList(fromStart); its published ref type omits the argument.
  () =>
    (table.value?.refresh as ((fromStart: boolean) => unknown) | undefined)?.(
      true,
    ),
);
</script>

<template>
  <div class="monitor-catalog">
    <section
      :aria-label="`${virtualMcp.name} 的工具`"
      class="monitor-section-card catalog-card"
    >
      <header class="monitor-section-heading catalog-heading">
        <h4>
          <span class="stat-icon"><UIcon name="i-lucide-wrench" /></span
          >入口工具<UBadge
            :label="String(virtualMcp.effectiveToolCount)"
            color="neutral"
            variant="soft"
            size="xs"
          />
        </h4>
        <div class="catalog-actions">
          <UInput
            v-model="search"
            icon="i-lucide-search"
            placeholder="搜索工具名称"
            aria-label="搜索入口工具"
            size="xs"
            class="catalog-search"
          />
          <div :id="localToolbarId" class="catalog-table-actions" />
        </div>
      </header>
      <UAlert
        v-if="!virtualMcp.enabled"
        title="入口已停用"
        description="客户端暂不可访问此入口。"
        icon="i-lucide-circle-pause"
        color="warning"
        variant="soft"
        :ui="{ root: 'rounded-none' }"
      />
      <UAlert
        v-if="virtualMcp.invalidCount > 0"
        :title="`${virtualMcp.invalidCount} 项失效引用`"
        description="请在编辑入口中检查来源和所选工具。"
        icon="i-lucide-triangle-alert"
        color="warning"
        variant="soft"
        :ui="{ root: 'rounded-none' }"
      />
      <ProTable
        ref="table"
        :name="`mcp-virtual-mcp-tools-${virtualMcp.id}`"
        cn-name="入口工具"
        class="catalog-table h-[26rem] min-w-0 [&>div:last-of-type>div.truncate]:hidden"
        :toolbar-portal="`#${localToolbarId}`"
        :toolbar-visible="active && toolbarReady"
        :use-api-group="useToolsApi"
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
