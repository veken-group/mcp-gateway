<script setup lang="ts">
import {
  DetailCopyValue,
  UBadge,
  UTooltip,
  UButton,
  ToolTestModal,
} from "#components";
import type { Filter } from "v-nuxt-ui/infra";
import type { VColumn } from "v-nuxt-ui/types";
import type { VirtualMCP, VirtualMCPTool } from "~/types/virtualMcp";
import { withScopedSource } from "~/utils/serverCatalogQuery";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const props = withDefaults(
  defineProps<{
    virtualMcp: VirtualMCP;
    revision: number;
    toolbarTarget?: string;
    active?: boolean;
  }>(),
  { active: true },
);
const table = useTemplateRef("table");
const testModal = useOverlay().create(ToolTestModal);
const api = useVirtualMcpToolsApi(props.virtualMcp.id);
const search = ref("");
const searchQuery = refDebounced(search, 300);
const tableName = `mcp-virtual-mcp-tools-${props.virtualMcp.id}`;

const scopedSource = withScopedSource(api, () => {
  const filters: Filter[] = [];
  const keyword = searchQuery.value.trim();
  if (keyword) {
    filters.push({ field: "gatewayName", op: "contains", value: keyword });
  }
  return filters;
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
    id: "test",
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

const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility(tableName, columns);

useLazyTableRefresh(
  () => props.active,
  () => [
    props.virtualMcp.id,
    props.virtualMcp.version,
    props.revision,
    searchQuery.value,
  ],
  () => {
    if (table.value) table.value.state.page.value = 1;
    void table.value?.refresh();
  },
);
</script>

<template>
  <div class="monitor-catalog">
    <section
      :aria-label="`${virtualMcp.name} 的工具`"
      class="monitor-section-card catalog-card flex h-[30rem] flex-col overflow-hidden"
    >
      <header class="monitor-section-heading catalog-heading shrink-0">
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
        </div>
      </header>
      <UAlert
        v-if="!virtualMcp.enabled"
        title="入口已停用"
        description="客户端暂不可访问此入口。"
        icon="i-lucide-circle-pause"
        color="warning"
        variant="soft"
        :ui="{ root: 'rounded-none shrink-0' }"
      />
      <UAlert
        v-if="virtualMcp.invalidCount > 0"
        :title="`${virtualMcp.invalidCount} 项失效引用`"
        description="请在编辑入口中检查来源和所选工具。"
        icon="i-lucide-triangle-alert"
        color="warning"
        variant="soft"
        :ui="{ root: 'rounded-none shrink-0' }"
      />
      <div class="min-h-0 flex-1 overflow-hidden">
        <ProResourceTable
          ref="table"
          :settings-key="tableName"
          title="入口工具"
          class="catalog-table h-full min-w-0"
          :source="scopedSource"
          :columns="columns"
          :fill="true"
          read-only
          :filter-choices="filterChoices"
        />
      </div>
    </section>
  </div>
</template>
