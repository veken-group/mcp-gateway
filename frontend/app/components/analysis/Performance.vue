<script setup lang="ts">
import type { AnalysisPeriod } from "~/types/analysis";
import { durationText } from "~/utils/analysis/format";
import { trendOption, barOption } from "~/utils/analysis/charts";
const props = defineProps<{
  period: AnalysisPeriod;
  previous: AnalysisPeriod | null;
  hideRankings?: boolean;
}>();
const emit = defineEmits<{
  focusServer: [number];
  focusTool: [string, number];
}>();
const percentiles = computed(() =>
  trendOption(
    props.period.trend,
    [
      { name: "P50", values: props.period.trend.map((p) => p.p50Ms) },
      {
        name: "P95",
        values: props.period.trend.map((p) => p.p95Ms),
        color: "#f97316",
      },
      {
        name: "P99",
        values: props.period.trend.map((p) => p.p99Ms),
        color: "#ef4444",
      },
      ...(props.previous
        ? [
            {
              name: "前期 P95（对齐）",
              values: props.previous.trend.map((p) => p.p95Ms),
              dashed: true,
              color: "#94a3b8",
            },
          ]
        : []),
    ],
    "ms",
  ),
);
const phases = computed(() =>
  trendOption(
    props.period.trend,
    [
      {
        name: "平均排队",
        values: props.period.trend.map((p) => p.queueAvgMs),
      },
      {
        name: "平均连接",
        values: props.period.trend.map((p) => p.connectAvgMs),
      },
      {
        name: "平均执行",
        values: props.period.trend.map((p) => p.executeAvgMs),
        color: "#22c55e",
      },
    ],
    "ms",
  ),
);
const histogram = computed(() =>
  barOption(
    props.period.latency.map((b) => b.label),
    [{ name: "样本数", values: props.period.latency.map((b) => b.count) }],
  ),
);
</script>
<template>
  <div class="analysis-sections">
    <div class="analysis-metrics">
      <AnalysisMetric
        v-for="key in ['avgMs', 'p50Ms', 'p95Ms', 'p99Ms'] as const"
        :key="key"
        :label="
          {
            avgMs: '平均总耗时',
            p50Ms: 'P50 总耗时',
            p95Ms: 'P95 总耗时',
            p99Ms: 'P99 总耗时',
          }[key]
        "
        :value="durationText(period.calls[key])"
        :current="period.calls[key]"
        :previous="previous?.calls[key]"
        :compare="!!previous"
      />
    </div>
    <AnalysisChart
      title="耗时分位数趋势"
      description="空白表示该时间桶没有耗时样本，不补零。"
      :option="percentiles"
      :empty="!period.calls.latencySamples"
    />
    <div class="analysis-chart-grid">
      <AnalysisChart
        title="排队、连接与执行耗时"
        description="阶段均值 · 各阶段样本数可能不同，不能直接相加推算平均总耗时。"
        :option="phases"
        :empty="!period.calls.latencySamples"
      />
      <AnalysisChart
        title="耗时分布"
        :option="histogram"
        :empty="!period.calls.latencySamples"
      />
    </div>
    <AnalysisRankings
      v-if="!hideRankings"
      :period="period"
      performance
      @focus-server="emit('focusServer', $event)"
      @focus-tool="(name, id) => emit('focusTool', name, id)"
    />
  </div>
</template>
