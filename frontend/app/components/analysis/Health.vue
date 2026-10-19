<script setup lang="ts">
import { UBadge } from "#components";
import type { VColumn } from "v-nuxt-ui/types";
import type { AnalysisPeriod, HealthServer, Outage } from "~/types/analysis";
import {
  numberText,
  percentText,
  durationText,
  sourceLabels,
} from "~/utils/analysis/format";
import { trendOption, pieOption } from "~/utils/analysis/charts";
const props = defineProps<{
  period: AnalysisPeriod;
  previous: AnalysisPeriod | null;
}>();
const trend = computed(() =>
  trendOption(
    props.period.health.trend,
    [
      {
        name: "观测成功率",
        values: props.period.health.trend.map((p) => p.successRate),
      },
      ...(props.previous
        ? [
            {
              name: "前期成功率（对齐）",
              values: props.previous.health.trend.map((p) => p.successRate),
              dashed: true,
              color: "#94a3b8",
            },
          ]
        : []),
    ],
    "%",
  ),
);
const sources = computed(() =>
  pieOption(
    props.period.health.sources.map((s) => ({
      name: sourceLabels[s.name] || s.name,
      value: s.count,
    })),
  ),
);

const columns: VColumn<HealthServer>[] = [
  { accessorKey: "serverName", header: "MCP Server" },
  {
    accessorKey: "currentStatus",
    header: "当前状态",
    cell: ({ row }) =>
      h(
        UBadge,
        {
          variant: "subtle",
          color:
            row.original.currentStatus === "removed"
              ? "neutral"
              : healthStatusColor(
                  row.original.currentStatus,
                  row.original.currentReason,
                ),
        },
        () =>
          row.original.currentStatus === "removed"
            ? "已删除"
            : healthStatusLabel(
                row.original.currentStatus,
                row.original.currentReason,
              ),
      ),
  },
  { accessorKey: "samples", header: "观测样本" },
  {
    accessorKey: "successRate",
    header: "观测成功率",
    cell: ({ row }) => percentText(row.original.successRate),
  },
  { accessorKey: "failed", header: "失败样本" },
  {
    accessorKey: "avgMs",
    header: "平均观测耗时",
    cell: ({ row }) => durationText(row.original.avgMs),
  },
  {
    accessorKey: "outageMs",
    header: "区间故障时长",
    cell: ({ row }) => durationText(row.original.outageMs),
  },
  { accessorKey: "outages", header: "故障次数" },
];
const endLabels: Record<string, string> = {
  recovered: "已恢复",
  monitoring_interrupted: "监测中断",
  not_recovered_in_window: "窗口结束前未恢复",
};
const outageColumns: VColumn<Outage>[] = [
  { accessorKey: "serverName", header: "MCP Server" },
  {
    accessorKey: "startedAt",
    header: "确认故障 · 北京时间",
    cell: ({ row }) => formatBeijingTime(row.original.startedAt),
  },
  {
    accessorKey: "endedAt",
    header: "结束 · 北京时间",
    cell: ({ row }) => formatBeijingTime(row.original.endedAt, "未确认恢复"),
  },
  {
    accessorKey: "windowDurationMs",
    header: "所选区间内时长",
    cell: ({ row }) => durationText(row.original.windowDurationMs),
  },
  {
    accessorKey: "endReason",
    header: "结果",
    cell: ({ row }) =>
      endLabels[row.original.endReason] || row.original.endReason,
  },
];
</script>
<template>
  <div class="analysis-sections">
    <div class="analysis-metrics">
      <AnalysisMetric
        label="观测成功率"
        :value="percentText(period.health.successRate)"
        :current="period.health.successRate"
        :previous="previous?.health.successRate"
        :compare="!!previous"
        percentage-points
      />
      <AnalysisMetric
        label="完整观测样本"
        :value="numberText(period.health.samples)"
        :current="period.health.samples"
        :previous="previous?.health.samples"
        :compare="!!previous"
        :hint="`失败 ${period.health.failed} · 旧状态事件 ${period.health.legacyEvents}（未计入）`"
      />
      <AnalysisMetric
        label="观测故障时长 · 服务累计"
        :value="durationText(period.health.outageMs)"
        :current="period.health.outageMs"
        :previous="previous?.health.outageMs"
        :compare="!!previous"
        hint="裁剪到所选区间，多服务时长相加"
      />
      <AnalysisMetric
        label="平均确认恢复时长"
        :value="durationText(period.health.mttrMs)"
        :current="period.health.mttrMs"
        :previous="previous?.health.mttrMs"
        :compare="!!previous"
        :hint="`区间内 ${period.health.recoveries} 次恢复的完整故障时长`"
      />
    </div>
    <div class="flex flex-wrap items-center gap-3 text-sm text-muted">
      <span>当前状态</span
      ><UBadge
        v-for="status in ['healthy', 'degraded', 'unhealthy', 'unknown']"
        :key="status"
        :color="healthStatusColor(String(status))"
        variant="subtle"
        size="sm"
        >{{ healthStatusLabel(String(status)) }}
        {{ period.health.current[status] || 0 }}</UBadge
      >
    </div>
    <div class="analysis-chart-grid analysis-chart-grid-wide">
      <AnalysisChart
        title="观测成功率趋势"
        description="无完整样本的时间桶留空，不补为 100%。"
        :option="trend"
        :empty="!period.health.samples"
      />
      <AnalysisChart
        title="观测来源"
        :option="sources"
        :empty="!period.health.samples"
      />
    </div>
    <section class="analysis-table-section min-w-0 overflow-hidden">
      <header class="text-sm font-semibold text-highlighted">
        服务可用度分析
      </header>
      <AnalysisTable
        :data="period.health.servers"
        :columns="columns"
        empty="暂无服务或观测记录"
      />
    </section>
    <section class="analysis-table-section min-w-0 overflow-hidden">
      <header class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-sm font-semibold text-highlighted">故障与恢复</h3>
        <span class="text-xs text-muted"
          >共 {{ period.health.outageCount }} 次，展示最近
          {{ period.health.outages.length }} 次；监测中断不算恢复</span
        >
      </header>
      <AnalysisTable
        :data="period.health.outages"
        :columns="outageColumns"
        empty="该范围内没有可确认的故障区间"
      />
    </section>
  </div>
</template>
