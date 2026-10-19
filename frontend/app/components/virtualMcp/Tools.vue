<script setup lang="ts">
import { UBadge, UTooltip } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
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
// Tools are read-only here: they come from the entry's source Servers.
const api = useVirtualMcpToolsApi(props.virtualMcp.id);
const useToolsApi = () => api;
const columns: VColumn<VirtualMCPTool>[] = [
  {
    accessorKey: "gatewayName",
    header: "网关工具名",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("span", { class: "font-mono text-xs" }, row.original.gatewayName),
  },
  {
    accessorKey: "name",
    header: "上游工具名",
    filterOption: { type: "input" },
    cell: ({ row }) => h("span", { class: "font-mono" }, row.original.name),
  },
  {
    accessorKey: "serverName",
    header: "来源 Server",
    filterOption: { type: "input" },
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
        { text: row.original.reason || (row.original.available ? "可调用" : "不可调用") },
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
];
useLazyTableRefresh(
  () => props.active,
  () => [props.virtualMcp.id, props.virtualMcp.version, props.revision],
  () => table.value?.refresh(),
);
</script>

<template>
  <div class="min-w-0">
    <section :aria-label="`${virtualMcp.name} 的工具`" class="min-w-0">
      <p
        v-if="!virtualMcp.enabled"
        class="border-b border-default px-4 py-3 text-sm text-warning"
      >
        此入口已停用，客户端访问 /mcp/{{ virtualMcp.slug }} 会返回 403。
      </p>
      <p
        v-if="virtualMcp.invalidCount > 0"
        class="border-b border-default px-4 py-3 text-sm text-warning"
      >
        此入口存在 {{ virtualMcp.invalidCount }}
        项失效引用（来源 Server 已删除或所选工具已不存在），这些工具不会出现在入口中；请在编辑弹窗中检查来源配置。
      </p>
      <ProTable
        ref="table"
        :name="`mcp-virtual-mcp-tools-${virtualMcp.id}`"
        cn-name="入口工具"
        class="h-96 min-w-0 [&>div:last-of-type>div.truncate]:hidden"
        :toolbar-portal="toolbarTarget"
        :toolbar-visible="active"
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
