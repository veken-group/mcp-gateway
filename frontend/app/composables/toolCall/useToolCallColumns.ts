import { UBadge, UButton, UTooltip } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { ToolCall } from "~/types/toolCall";

export function useToolCallColumns({
  includeServer = false,
  expandable = true,
}: { includeServer?: boolean; expandable?: boolean } = {}) {
  const columns: VColumn<ToolCall>[] = [
    {
      accessorKey: "startedAt",
      header: "开始时间（北京时间）",
      sortOption: true,
      filterOption: { type: "date-picker" },
      cell: ({ row }) => formatBeijingTime(row.original.startedAt),
    },
    {
      accessorKey: "gatewayToolName",
      header: "工具名称",
      filterOption: { type: "input" },
      cell: ({ row }) =>
        expandable
          ? h(UButton, {
              variant: "link",
              class: "p-0 font-mono",
              label: row.original.gatewayToolName || "未知工具",
              "aria-expanded": row.getIsExpanded(),
              "aria-label": `${row.getIsExpanded() ? "收起" : "展开"}调用详情`,
              onClick: () => row.toggleExpanded(),
            })
          : h(
              "span",
              { class: "font-mono" },
              row.original.gatewayToolName || "未知工具",
            ),
    },
    {
      accessorKey: "status",
      header: "结果",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(toolCallStatuses).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        h(
          UBadge,
          {
            variant: "subtle",
            color: toolCallStatusColor(row.original.status),
          },
          () => toolCallStatuses[row.original.status] || row.original.status,
        ),
    },
    {
      accessorKey: "durationMs",
      header: "耗时",
      sortOption: true,
      filterOption: { type: "input-number" },
      cell: ({ row }) =>
        row.original.finishedAt ? `${row.original.durationMs} ms` : "—",
    },
    {
      accessorKey: "phase",
      header: "阶段",
      filterOption: {
        type: "select",
        multiple: true,
        items: [
          { value: "validate", label: "校验" },
          { value: "connect", label: "连接" },
          { value: "execute", label: "执行" },
        ],
      },
      cell: ({ row }) =>
        ({ validate: "校验", connect: "连接", execute: "执行" })[
          row.original.phase
        ] || row.original.phase,
    },
    {
      accessorKey: "errorSummary",
      header: "错误摘要",
      cell: ({ row }) =>
        h(UTooltip, { text: row.original.errorSummary || "无错误" }, () =>
          h(
            "span",
            { class: "block max-w-72 truncate" },
            row.original.errorSummary || "—",
          ),
        ),
    },
    {
      accessorKey: "callId",
      header: "调用 ID",
      initHide: true,
      filterOption: { type: "input" },
    },
    {
      accessorKey: "traceId",
      header: "Trace ID",
      initHide: true,
      filterOption: { type: "input" },
    },
  ];
  if (includeServer)
    columns.splice(
      2,
      0,
      {
        accessorKey: "serverName",
        header: "来源服务",
        filterOption: { type: "input" },
      },
      {
        accessorKey: "serverId",
        header: "服务 ID",
        initHide: true,
        filterOption: { type: "input-number" },
      },
    );
  return columns;
}
