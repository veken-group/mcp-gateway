import { UBadge } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { HealthEvent } from "~/types/gateway";
import { healthLabels } from "~/utils/health";
export function useHealthEventColumns(includeServer = false) {
  const eventLabels: Record<string, string> = {
    check: "检查结果",
    initial_result: "首次检查",
    degraded: "检查异常",
    unhealthy: "确认故障",
    recovered: "恢复正常",
    config_reset: "配置变更",
    monitor_paused: "暂停监测",
    monitor_resumed: "恢复监测",
  };
  const sourceLabels: Record<string, string> = {
    manual: "手动",
    scheduled: "定时",
    sync: "工具同步",
    config: "配置",
  };
  const columns: VColumn<HealthEvent>[] = [
    {
      accessorKey: "occurredAt",
      header: "时间（北京时间）",
      sortOption: true,
      filterOption: { type: "date-picker" },
      cell: ({ row }) => formatBeijingTime(row.original.occurredAt),
    },
    {
      accessorKey: "eventType",
      header: "事件",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(eventLabels).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        eventLabels[row.original.eventType] || row.original.eventType,
    },
    {
      accessorKey: "source",
      header: "来源",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(sourceLabels).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        sourceLabels[row.original.source] || row.original.source,
    },
    {
      accessorKey: "checkOutcome",
      header: "观测结果",
      filterOption: {
        type: "select",
        multiple: true,
        items: [
          { label: "成功", value: "success" },
          { label: "失败", value: "failure" },
        ],
      },
      cell: ({ row }) =>
        row.original.checkOutcome
          ? h(
              UBadge,
              {
                variant: "subtle",
                color:
                  row.original.checkOutcome === "success" ? "success" : "error",
              },
              () => (row.original.checkOutcome === "success" ? "成功" : "失败"),
            )
          : "—",
    },
    {
      accessorKey: "toStatus",
      header: "状态",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(healthLabels).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        h(
          UBadge,
          {
            color: healthStatusColor(row.original.toStatus),
            variant: "subtle",
          },
          () => healthStatusLabel(row.original.toStatus),
        ),
    },
    {
      accessorKey: "durationMs",
      header: "检查耗时",
      cell: ({ row }) =>
        row.original.source === "config"
          ? "—"
          : `${row.original.durationMs} ms`,
    },
    {
      accessorKey: "outageDurationMs",
      header: "确认故障时长",
      cell: ({ row }) =>
        row.original.outageDurationMs == null
          ? "—"
          : `${(row.original.outageDurationMs / 1000).toFixed(1)} s`,
    },
    {
      accessorKey: "errorMessage",
      header: "错误信息",
      cell: ({ row }) =>
        h(
          "span",
          {
            class: "block max-w-sm truncate",
            title: row.original.errorMessage,
          },
          row.original.errorMessage || "—",
        ),
    },
  ];
  if (includeServer)
    columns.unshift({
      accessorKey: "serverName",
      header: "MCP Server",
      filterOption: { type: "input" },
    });
  return columns;
}
