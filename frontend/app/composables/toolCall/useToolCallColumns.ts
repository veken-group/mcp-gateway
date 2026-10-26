import { UBadge, UButton, UIcon, UTooltip } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { ToolCall } from "~/types/toolCall";

export function useToolCallColumns({
  includeServer = false,
  includeEntry = false,
  expandable = true,
}: {
  includeServer?: boolean;
  includeEntry?: boolean;
  expandable?: boolean;
} = {}) {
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
      header: "总耗时",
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
          { value: "queue", label: "排队" },
          { value: "connect", label: "连接" },
          { value: "execute", label: "执行" },
        ],
      },
      cell: ({ row }) =>
        ({ queue: "排队", validate: "校验", connect: "连接", execute: "执行" })[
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
  for (const [key, started, label] of [
    ["queueDurationMs", "queueStarted", "排队耗时"],
    ["connectDurationMs", "connectStarted", "连接耗时"],
    ["executeDurationMs", "executeStarted", "执行耗时"],
  ] as const)
    columns.push({
      accessorKey: key,
      header: label,
      initHide: true,
      sortOption: true,
      cell: ({ row }) => {
        const r = row.original;
        const ran = r.timingVersion
          ? r[started]
          : key === "connectDurationMs"
            ? ["connect", "execute"].includes(r.phase)
            : key === "executeDurationMs" && r.phase === "execute";
        return !ran ? "未执行" : r.finishedAt ? `${r[key]} ms` : "—";
      },
    });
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
  if (includeEntry)
    columns.splice(includeServer ? 4 : 2, 0, {
      accessorKey: "virtualMcpName",
      header: "入口",
      filterOption: { type: "input" },
      cell: ({ row }) => {
        const isVirtual = row.original.virtualMcpId > 0;
        const label = isVirtual
          ? row.original.virtualMcpName || "虚拟 MCP"
          : "统一入口";
        return h(
          UTooltip,
          {
            text: isVirtual
              ? row.original.virtualMcpSlug
                ? `虚拟 MCP · ${row.original.virtualMcpSlug}`
                : "虚拟 MCP 入口"
              : "统一入口 /mcp",
          },
          () =>
            h(
              "span",
              {
                class: isVirtual
                  ? "inline-flex items-center gap-1.5"
                  : "inline-flex items-center gap-1.5 text-muted",
              },
              [
                h(UIcon, {
                  name: isVirtual ? "i-lucide-boxes" : "i-lucide-network",
                  class: "size-3.5 shrink-0",
                }),
                h("span", null, label),
              ],
            ),
        );
      },
    });
  if (includeEntry)
    columns.splice(includeServer ? 5 : 3, 0, {
      accessorKey: "virtualMcpId",
      header: "入口 ID",
      initHide: true,
      filterOption: { type: "input-number" },
    });
  return columns;
}
