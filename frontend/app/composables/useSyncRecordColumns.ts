import { UBadge } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { ToolSyncRecord } from "~/types/gateway";
export function useSyncRecordColumns(includeServer = false) {
  const statusLabels: Record<string, string> = {
    running: "执行中",
    success: "成功",
    error: "失败",
    cancelled: "已取消",
    interrupted: "已中断",
  };
  const triggerLabels: Record<string, string> = {
    create: "新增",
    update: "编辑",
    manual: "手动",
    scheduled: "定时",
  };
  const columns: VColumn<ToolSyncRecord>[] = [
    {
      accessorKey: "startedAt",
      header: "开始时间（北京时间）",
      sortOption: true,
      filterOption: { type: "date-picker" },
      cell: ({ row }) => formatBeijingTime(row.original.startedAt),
    },
    {
      accessorKey: "trigger",
      header: "来源",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(triggerLabels).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        `${triggerLabels[row.original.trigger] || row.original.trigger}${row.original.trigger === "scheduled" ? ` · 第 ${row.original.attempt} 次` : ""}`,
    },
    {
      accessorKey: "status",
      header: "结果",
      filterOption: {
        type: "select",
        multiple: true,
        items: Object.entries(statusLabels).map(([value, label]) => ({
          value,
          label,
        })),
      },
      cell: ({ row }) =>
        h(
          UBadge,
          {
            color:
              row.original.status === "success"
                ? "success"
                : row.original.status === "error"
                  ? "error"
                  : "neutral",
            variant: "subtle",
          },
          () => statusLabels[row.original.status] || row.original.status,
        ),
    },
    {
      accessorKey: "durationMs",
      header: "耗时",
      cell: ({ row }) =>
        row.original.finishedAt
          ? `${(row.original.durationMs / 1000).toFixed(1)}s`
          : "—",
    },
    {
      accessorKey: "toolsAfter",
      header: "工具数",
      cell: ({ row }) =>
        `${row.original.toolsBefore} → ${row.original.toolsAfter}`,
    },
    {
      accessorKey: "added",
      header: "变更",
      cell: ({ row }) =>
        row.original.status === "success"
          ? `新增 ${row.original.added} / 更新 ${row.original.updated} / 移除 ${row.original.removed}`
          : "—",
    },
    {
      accessorKey: "errorMessage",
      header: "错误信息",
      cell: ({ row }) =>
        h(
          "span",
          {
            class: "block max-w-md whitespace-normal break-words",
            title: row.original.errorMessage,
          },
          row.original.errorMessage || "—",
        ),
    },
  ];
  if (includeServer)
    columns.unshift(
      {
        accessorKey: "serverName",
        header: "服务名称",
        filterOption: { type: "input" },
      },
      {
        accessorKey: "namespace",
        header: "命名空间",
        initHide: true,
        filterOption: { type: "input" },
      },
    );
  return columns;
}
