<script setup lang="ts">
import { UButton } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { AnalysisPeriod, CallGroup } from "~/types/analysis";
import { numberText, percentText, durationText } from "~/utils/analysis/format";
const props = defineProps<{
  period: AnalysisPeriod;
  performance?: boolean;
  initialKind?: "server" | "tool";
}>();
const emit = defineEmits<{
  focusServer: [number];
  focusTool: [string, number];
}>();
const kind = ref(props.initialKind || "server");
const metric = ref(props.performance ? "p95Ms" : "total");
const page = ref(1);
const search = ref("");
const sorted = computed(() => {
  const rows =
    kind.value === "server" ? props.period.servers : props.period.tools;
  return rows
    .filter((r) =>
      (kind.value === "server" ? r.serverName : r.toolName)
        .toLowerCase()
        .includes(search.value.toLowerCase()),
    )
    .toSorted(
      (a, b) =>
        Number(b[metric.value as keyof CallGroup] ?? -1) -
          Number(a[metric.value as keyof CallGroup] ?? -1) ||
        a.key.localeCompare(b.key),
    );
});
watch([kind, metric, search, () => props.period], () => {
  page.value = 1;
});
const columns = computed<VColumn<CallGroup>[]>(() => [
  {
    id: "rank",
    header: "#",
    cell: ({ row }) =>
      h(
        "span",
        { class: "text-dimmed tabular-nums" },
        (page.value - 1) * 10 + row.index + 1,
      ),
  },
  {
    accessorKey: kind.value === "server" ? "serverName" : "toolName",
    header: kind.value === "server" ? "MCP Server" : "工具名称",
    cell: ({ row }) =>
      h(UButton, {
        variant: "link",
        class: "p-0 max-w-72 text-left truncate",
        label:
          (kind.value === "server"
            ? row.original.serverName
            : row.original.toolName) || "未解析来源",
        disabled: !row.original.serverId,
        onClick: () =>
          kind.value === "server"
            ? emit("focusServer", row.original.serverId)
            : emit("focusTool", row.original.toolName, row.original.serverId),
      }),
  },
  {
    accessorKey: "total",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "调用量",
    cell: ({ row }) => numberText(row.original.total),
  },
  {
    accessorKey: "successRate",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "成功率",
    cell: ({ row }) => percentText(row.original.successRate),
  },
  {
    accessorKey: "failed",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "失败",
    cell: ({ row }) => numberText(row.original.failed),
  },
  {
    accessorKey: "p95Ms",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "P95",
    cell: ({ row }) => durationText(row.original.p95Ms),
  },
  {
    accessorKey: "connectAvgMs",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "平均连接",
    cell: ({ row }) => durationText(row.original.connectAvgMs),
  },
  {
    accessorKey: "executeAvgMs",
    meta: { class: { th: "text-right", td: "text-right tabular-nums" } },
    header: "平均执行",
    cell: ({ row }) => durationText(row.original.executeAvgMs),
  },
]);
</script>
<template>
  <section class="analysis-table-section min-w-0 overflow-hidden bg-default">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h3 class="text-sm font-semibold text-highlighted">
        {{ performance ? "慢调用定位" : "服务与工具排行" }}
      </h3>
      <div class="flex flex-wrap items-center gap-2">
        <UInput
          v-model="search"
          placeholder="搜索名称"
          aria-label="搜索排行"
          size="sm"
          class="w-40"
        />
        <USelect
          v-model="kind"
          :items="[
            { label: 'Server', value: 'server' },
            { label: '工具', value: 'tool' },
          ]"
          aria-label="排行维度"
          size="sm"
        />
        <USelect
          v-model="metric"
          :items="[
            { label: '按调用量', value: 'total' },
            { label: '按失败数', value: 'failed' },
            { label: '按 P95', value: 'p95Ms' },
          ]"
          aria-label="排行指标"
          size="sm"
        />
      </div>
    </header>
    <AnalysisTable
      :data="sorted.slice((page - 1) * 10, page * 10)"
      :columns="columns"
      class="min-w-0"
      empty="该范围内暂无调用"
    >
      <template #footer>
        <footer
          class="flex flex-wrap items-center justify-between gap-2 border-t border-default px-4 py-3 text-xs text-muted"
        >
          <span>共 {{ sorted.length }} 项</span
          ><UPagination
            v-model:page="page"
            :total="sorted.length"
            :items-per-page="10"
            size="sm"
          />
        </footer>
      </template>
    </AnalysisTable>
  </section>
</template>
