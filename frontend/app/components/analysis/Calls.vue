<script setup lang="ts">
import type { AnalysisPeriod } from "~/types/analysis";
import { numberText, percentText, errorLabels } from "~/utils/analysis/format";
import { trendOption, barOption, pieOption } from "~/utils/analysis/charts";
const props = defineProps<{
  period: AnalysisPeriod;
  previous: AnalysisPeriod | null;
}>();
const emit = defineEmits<{
  focusServer: [number];
  focusTool: [string, number];
}>();
const volume = computed(() =>
  trendOption(props.period.trend, [
    {
      name: "成功",
      values: props.period.trend.map((p) => p.success),
      color: "#22c55e",
    },
    {
      name: "失败",
      values: props.period.trend.map((p) => p.failed),
      color: "#ef4444",
    },
    {
      name: "保护拒绝",
      values: props.period.trend.map((p) => p.rejected),
      color: "#f97316",
    },
    { name: "总调用", values: props.period.trend.map((p) => p.total) },
    ...(props.previous
      ? [
          {
            name: "前期总调用（对齐）",
            values: props.previous.trend.map((p) => p.total),
            dashed: true,
            color: "#94a3b8",
          },
        ]
      : []),
  ]),
);
const errors = computed(() =>
  pieOption(
    props.period.errors.map((e) => ({
      name: `${toolCallStatuses[e.status] || e.status} · ${errorLabels[e.errorType] || e.errorType || "未分类"}`,
      value: e.count,
    })),
    ["#ef4444", "#f97316", "#eab308"],
  ),
);
const hours = computed(() =>
  barOption(
    Array.from({ length: 24 }, (_, i) => `${i}时`),
    [
      {
        name: "调用量",
        values: Array.from(
          { length: 24 },
          (_, i) =>
            props.period.hourly.find((h) => Number(h.name) === i)?.count || 0,
        ),
      },
    ],
  ),
);
</script>
<template>
  <div class="analysis-sections">
    <div class="analysis-metrics">
      <AnalysisMetric
        label="总调用量"
        :value="numberText(period.calls.total)"
        :current="period.calls.total"
        :previous="previous?.calls.total"
        :compare="!!previous"
      />
      <AnalysisMetric
        label="调用成功率"
        :value="percentText(period.calls.successRate)"
        :current="period.calls.successRate"
        :previous="previous?.calls.successRate"
        :compare="!!previous"
        percentage-points
        hint="拒绝、取消、中断、待输入及执行中不计分母"
      />
      <AnalysisMetric
        label="失败调用"
        :value="numberText(period.calls.failed)"
        :current="period.calls.failed"
        :previous="previous?.calls.failed"
        :compare="!!previous"
        hint="工具错误 + 网关错误 + 超时"
      />
      <AnalysisMetric
        label="保护拒绝"
        :value="numberText(period.calls.rejected)"
        :current="period.calls.rejected"
        :previous="previous?.calls.rejected"
        :compare="!!previous"
        hint="队列已满、请求过于频繁或上游熔断暂停"
      />
      <AnalysisMetric
        label="有调用的工具"
        :value="
          numberText(
            period.tools.filter((t) => t.serverId > 0 && t.toolName).length,
          )
        "
        :current="
          period.tools.filter((t) => t.serverId > 0 && t.toolName).length
        "
        :previous="
          previous?.tools.filter((t) => t.serverId > 0 && t.toolName).length
        "
        :compare="!!previous"
      />
    </div>
    <div class="analysis-chart-grid analysis-chart-grid-wide">
      <AnalysisChart
        title="调用趋势"
        description="当前与前一等长时段对齐对比 · 北京时间"
        :option="volume"
        :empty="!period.calls.total"
      />
      <AnalysisChart
        title="错误分类"
        :empty-label="period.calls.total ? '暂无失败调用' : '暂无数据'"
        description="包含调用失败、保护拒绝、取消与中断"
        :option="errors"
        :empty="!period.errors.length"
      />
    </div>
    <div
      v-if="
        period.calls.running ||
        period.calls.cancelled ||
        period.calls.interrupted ||
        period.calls.inputRequired
      "
      class="flex flex-wrap items-center gap-x-5 gap-y-2 bg-muted/20 px-4 py-3 text-xs text-muted"
    >
      <span>执行中 {{ period.calls.running }}</span
      ><span>已取消 {{ period.calls.cancelled }}</span
      ><span>已中断 {{ period.calls.interrupted }}</span
      ><span v-if="period.calls.inputRequired"
        >等待输入 {{ period.calls.inputRequired }}</span
      >
    </div>
    <AnalysisRankings
      :period="period"
      @focus-server="emit('focusServer', $event)"
      @focus-tool="(name, id) => emit('focusTool', name, id)"
    />
    <AnalysisChart
      title="一天中的调用分布"
      description="按调用实际开始时间统计，汇总所选范围内相同的北京时间小时。"
      :option="hours"
      :empty="!period.calls.total"
    />
  </div>
</template>
