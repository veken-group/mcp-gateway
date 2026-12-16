<script setup lang="ts">
import { UBadge } from "#components";
import type { DropdownMenuItem } from "@nuxt/ui";
import type { VColumn } from "v-nuxt-ui/types";
import type { MCPTask } from "~/types/gateway";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const client = useGatewayClient();
const api = client.resource<MCPTask>("/tasks", "tasks");
const toast = useToast();
const table = useTemplateRef("table");

const statusMeta: Record<
  MCPTask["status"],
  { label: string; color: "info" | "warning" | "success" | "error" | "neutral" }
> = {
  working: { label: "执行中", color: "info" },
  input_required: { label: "待输入", color: "warning" },
  completed: { label: "已完成", color: "success" },
  failed: { label: "已失败", color: "error" },
  cancelled: { label: "已取消", color: "neutral" },
};

async function cancelTask(row: MCPTask) {
  await client.request(`/tasks/${encodeURIComponent(row.taskId)}/cancel`, "POST");
  toast.add({ title: `任务 ${row.taskId} 已取消`, color: "success" });
  await table.value?.refresh();
}

const columns: VColumn<MCPTask>[] = [
  {
    accessorKey: "taskId",
    header: "任务 ID",
    filterOption: { type: "input" },
    cell: ({ row }) => h("code", { class: "text-xs" }, row.original.taskId),
  },
  {
    accessorKey: "status",
    header: "状态",
    filterOption: {
      type: "select",
      multiple: true,
      items: Object.entries(statusMeta).map(([value, meta]) => ({
        value,
        label: meta.label,
      })),
    },
    cell: ({ row }) => {
      const meta = statusMeta[row.original.status] || {
        label: row.original.status,
        color: "neutral" as const,
      };
      return h(UBadge, {
        label: meta.label,
        color: meta.color,
        variant: "soft",
      });
    },
  },
  {
    accessorKey: "namespace",
    header: "命名空间",
    filterOption: { type: "input" },
  },
  {
    accessorKey: "toolName",
    header: "调用工具",
    filterOption: { type: "input" },
    cell: ({ row }) => h("code", { class: "text-xs" }, row.original.toolName),
  },
  {
    accessorKey: "scope",
    header: "入口范围",
    filterOption: { type: "input" },
  },
  {
    accessorKey: "principalSubject",
    header: "调用主体",
    filterOption: { type: "input" },
    cell: ({ row }) => row.original.principalSubject || "匿名",
  },
  {
    accessorKey: "statusMessage",
    header: "状态说明",
    cell: ({ row }) => row.original.statusMessage || "-",
  },
  {
    accessorKey: "createdAt",
    header: "创建时间",
    sortOption: true,
    filterOption: { type: "date-picker" },
    cell: ({ row }) =>
      row.original.createdAt ? formatBeijingTime(row.original.createdAt) : "-",
  },
];

const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-tasks", columns);

function rowMenuItems(row: MCPTask): DropdownMenuItem[] {
  if (row.status !== "working" && row.status !== "input_required") {
    return [];
  }
  return [
    {
      label: "取消任务",
      icon: "i-lucide-ban",
      color: "error",
      onSelect: () => void cancelTask(row),
    },
  ];
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <ProResourceTable
      ref="table"
      title="异步任务"
      settings-key="mcp-tasks"
      :source="api"
      :columns="columns"
      :filter-choices="filterChoices"
      :search-fields="['taskId', 'namespace', 'toolName', 'principalSubject']"
      :row-menu-items="rowMenuItems"
    >
      <template #toolbar-start>
        <div class="flex w-4 shrink-0 justify-center">
          <ProLayoutButtonCollapse class="shrink-0" />
        </div>
      </template>
    </ProResourceTable>
  </div>
</template>
