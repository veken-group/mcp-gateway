<script setup lang="ts">
import type { AnalysisPeriod } from "~/types/analysis";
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
  trendOption(props.period.sync.trend, [
    {
      name: "成功",
      values: props.period.sync.trend.map((p) => p.success),
      color: "#22c55e",
    },
    {
      name: "失败或中断",
      values: props.period.sync.trend.map((p) => p.failed),
      color: "#ef4444",
    },
    { name: "总同步", values: props.period.sync.trend.map((p) => p.total) },
    ...(props.previous
      ? [
          {
            name: "前期总同步（对齐）",
            values: props.previous.sync.trend.map((p) => p.total),
            dashed: true,
            color: "#94a3b8",
          },
        ]
      : []),
  ]),
);
const sources = computed(() =>
  pieOption(
    props.period.sync.sources.map((s) => ({
      name: sourceLabels[s.name] || s.name,
      value: s.count,
    })),
  ),
);
</script>
<template>
  <div class="analysis-sections">
    <div class="analysis-metrics">
      <AnalysisMetric
        label="同步次数"
        :value="numberText(period.sync.total)"
        :current="period.sync.total"
        :previous="previous?.sync.total"
        :compare="!!previous"
      />
      <AnalysisMetric
        label="同步成功率"
        :value="percentText(period.sync.successRate)"
        :current="period.sync.successRate"
        :previous="previous?.sync.successRate"
        :compare="!!previous"
        percentage-points
        hint="成功 ÷（成功 + 失败 + 中断）"
      />
      <AnalysisMetric
        label="平均同步耗时"
        :value="durationText(period.sync.avgMs)"
        :current="period.sync.avgMs"
        :previous="previous?.sync.avgMs"
        :compare="!!previous"
        hint="排除执行中和进程中断"
      />
      <AnalysisMetric
        label="失败或中断"
        :value="numberText(period.sync.failed)"
        :current="period.sync.failed"
        :previous="previous?.sync.failed"
        :compare="!!previous"
      />
    </div>
    <div class="analysis-chart-grid analysis-chart-grid-wide">
      <AnalysisChart
        title="工具同步趋势"
        description="每次同步尝试计一条，包括定时重试；工具筛选不影响 Server 级同步分析。"
        :option="trend"
        :empty="!period.sync.total"
      /><AnalysisChart
        title="同步来源"
        :option="sources"
        :empty="!period.sync.total"
      />
    </div>
    <div class="flex flex-wrap items-center gap-4 bg-muted/20 p-4 text-sm">
      <span>成功同步带来的工具变更：</span
      ><UBadge color="success" variant="subtle"
        >新增 {{ period.sync.added }}</UBadge
      ><UBadge color="primary" variant="subtle"
        >更新 {{ period.sync.updated }}</UBadge
      ><UBadge color="neutral" variant="subtle"
        >移除 {{ period.sync.removed }}</UBadge
      ><span class="text-xs text-muted">进行中 {{ period.sync.running }}</span>
    </div>
  </div>
</template>
