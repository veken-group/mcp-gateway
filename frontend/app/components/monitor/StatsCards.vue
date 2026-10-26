<script setup lang="ts">
import type { CallStats } from "~/types/analysis";
import type { RuntimeSnapshot } from "~/types/monitor";
import type { ChartSpec } from "~/utils/analysis/charts";
import { numberText, percentText, durationText } from "~/utils/analysis/format";
defineProps<{
  stats?: CallStats;
  historical?: CallStats;
  latencyStats?: CallStats;
  latencyHistorical?: CallStats;
  snapshot?: RuntimeSnapshot;
  showLoad?: boolean;
  toolScope?: boolean;
  chartLoading?: boolean;
  callMetric?: string;
  failures?: { key: string; label: string; count: number; color: string }[];
  latencyMetric?: string;
  callChart?: ChartSpec;
  latencyChart?: ChartSpec;
}>();
defineEmits<{
  select: [{ dataIndex: number; name?: string }];
  callMetric: [key: string];
  latencyMetric: [key: string];
}>();
const timeouts = [
  {
    key: "queueTimeoutMs",
    label: "排队超时",
    help: "等待执行名额的最长时间。",
  },
  {
    key: "connectTimeoutMs",
    label: "连接超时",
    help: "建立上游连接的等待时限。",
  },
  {
    key: "executeTimeoutMs",
    label: "执行超时",
    help: "等待单次上游工具执行的时限。",
  },
  {
    key: "totalTimeoutMs",
    label: "总超时",
    help: "一次调用从进入网关到完成的总等待时限。",
  },
] as const;

const callMetrics = [
  { key: "total", label: "调用量", color: "#6366f1" },
  { key: "successRate", label: "成功率", color: "#10b981" },
  { key: "failed", label: "失败", color: "#f43f5e" },
  { key: "rejected", label: "拒绝", color: "#f59e0b" },
] as const;
const percentiles = [
  { key: "p50Ms", label: "P50", color: "#0ea5e9" },
  { key: "p90Ms", label: "P90", color: "#8b5cf6" },
  { key: "p95Ms", label: "P95", color: "#f59e0b" },
] as const;
const descriptions: Record<string, string> = {
  total:
    "所选时段内记录的工具调用总次数，包含成功、失败、拒绝、执行中、取消等状态。历史图标后的数值为全部历史累计，不受时间范围影响。",
  successRate:
    "成功次数 ÷（成功次数 + 失败次数）× 100%。拒绝、取消、中断、执行中等状态不计入分母；没有成功或失败样本时显示 —。",
  failed:
    "所选时段内工具错误、网关错误和超时的调用次数。保护拒绝、取消、中断不计入失败；历史图标后的数值为全部历史统计。",
  rejected:
    "因队列已满、限频或熔断保护而被拒绝的调用次数，不计入失败或成功率分母。排队超时归入超时失败；历史图标表示全部历史统计。",
};
function percentileDescription(label: string) {
  return `所选时段内，${label.slice(1)}% 的有效耗时样本不超过此值。按原始样本计算；曲线各点为对应时间桶的分位数，不对桶分位数求平均。历史图标表示全部历史统计。`;
}
function occupancy(value: number | undefined, limit: number | undefined) {
  return limit && value != null ? Math.min(100, (value / limit) * 100) : 0;
}
</script>
<template>
  <div class="monitor-stat-cards">
    <section
      v-if="showLoad"
      class="monitor-load-strip"
      aria-label="当前与历史负载"
    >
      <header class="monitor-load-heading">
        <div class="stat-load-title">
          <span class="stat-icon"><UIcon name="i-lucide-activity" /></span>
          <h4>当前负载</h4>
        </div>
        <span class="stat-source-status"><i />历史负载未接入</span>
      </header>
      <div class="stat-load-summary">
        <div
          v-for="item in [
            {
              key: 'active',
              label: '执行中',
              limit: snapshot?.policy.maxConcurrent,
            },
            {
              key: 'queued',
              label: '排队中',
              limit: snapshot?.policy.maxQueued,
            },
          ] as const"
          :key="item.key"
          class="stat-load-item"
        >
          <div class="stat-load-ring" :class="`stat-load-${item.key}`">
            <svg viewBox="0 0 44 44" aria-hidden="true">
              <circle class="stat-ring-track" cx="22" cy="22" r="18" />
              <circle
                v-if="
                  !toolScope &&
                  item.limit &&
                  item.limit > 0 &&
                  (snapshot?.[item.key] || 0) > 0
                "
                class="stat-ring-value"
                cx="22"
                cy="22"
                r="18"
                pathLength="100"
                :stroke-dasharray="`${occupancy(snapshot?.[item.key], item.limit)} 100`"
              />
            </svg>
            <strong>{{ numberText(snapshot?.[item.key]) }}</strong>
          </div>
          <div class="stat-load-label">
            <span class="stat-load-key-row"
              >{{ item.label }}
              <UTooltip
                :text="
                  item.key === 'active'
                    ? '当前进程中已获得执行名额的调用数，包含连接、执行和清理阶段。读取时的即时快照，不等于上游实际仍在运行的任务数。'
                    : '当前进程中正在等待执行名额的调用数。进入执行、取消或排队超时后离开队列；这是读取时的即时快照。'
                "
                :ui="{ content: 'h-auto max-w-xs', text: 'whitespace-normal' }"
              >
                <UButton
                  icon="i-lucide-circle-help"
                  :aria-label="`${item.label}说明`"
                  color="neutral"
                  variant="link"
                  class="stat-metric-help"
                  :ui="{ leadingIcon: 'size-[1em]' }"
                />
              </UTooltip> </span
            ><small v-if="!toolScope">上限 {{ numberText(item.limit) }}</small>
          </div>
        </div>
        <div class="stat-load-settings">
          <dl class="stat-load-policy">
            <div>
              <dt class="stat-load-key-row">
                限频<UTooltip
                  text="当前 MCP 生效的每秒请求上限，0 表示不限频。单工具与所属 MCP 共享此限制。"
                  :ui="{
                    content: 'h-auto max-w-xs',
                    text: 'whitespace-normal',
                  }"
                  ><UButton
                    icon="i-lucide-circle-help"
                    aria-label="限频说明"
                    variant="link"
                    color="neutral"
                    class="stat-metric-help"
                    :ui="{ leadingIcon: 'size-[1em]' }"
                /></UTooltip>
              </dt>
              <dd>
                {{
                  !snapshot
                    ? "—"
                    : snapshot.policy.requestsPerSecond
                      ? `${numberText(snapshot.policy.requestsPerSecond)} / s`
                      : "不限频"
                }}
              </dd>
            </div>
          </dl>
          <dl class="stat-load-timeouts" aria-label="超时设置">
            <div v-for="item in timeouts" :key="item.key">
              <dt class="stat-load-key-row">
                {{ item.label
                }}<UTooltip :text="item.help"
                  ><UButton
                    icon="i-lucide-circle-help"
                    :aria-label="`${item.label}说明`"
                    variant="link"
                    color="neutral"
                    class="stat-metric-help"
                    :ui="{ leadingIcon: 'size-[1em]' }"
                /></UTooltip>
              </dt>
              <dd>{{ durationText(snapshot?.policy[item.key]) }}</dd>
            </div>
          </dl>
        </div>
      </div>
    </section>
    <section
      class="monitor-stat-card stat-calls"
      aria-label="累计与时段调用表现"
    >
      <header>
        <h4>
          <span class="stat-icon"><UIcon name="i-lucide-arrow-up-down" /></span
          >调用表现
        </h4>
        <slot name="call-actions" />
      </header>
      <div
        class="stat-metrics stat-call-metrics"
        role="group"
        aria-label="调用趋势指标"
      >
        <MonitorMetricValue
          v-for="item in callMetrics"
          :key="item.key"
          :label="item.label"
          :color="item.color"
          :description="descriptions[item.key]!"
          :selected="callMetric === item.key"
          :select-label="`查看${item.label}趋势`"
          :value="
            item.key === 'successRate'
              ? percentText(historical?.[item.key])
              : numberText(historical?.[item.key])
          "
          :historical="
            item.key === 'successRate'
              ? percentText(stats?.[item.key])
              : numberText(stats?.[item.key])
          "
          @select="$emit('callMetric', item.key)"
        />
      </div>
      <div class="stat-inline-chart">
        <USkeleton v-if="chartLoading" class="h-[150px] w-full rounded" />
        <AnalysisChart
          v-else-if="callChart"
          :title="`${callMetrics.find((item) => item.key === callMetric)?.label || '调用'}趋势`"
          :option="callChart"
          :height="150"
          :empty="
            callMetric === 'failed'
              ? !historical?.failed
              : callMetric === 'rejected'
                ? !historical?.rejected
                : callMetric === 'successRate'
                  ? historical?.successRate == null
                  : !historical?.total
          "
          compact-axes
          smooth
          hide-title
          hide-zero-values
          bare
          @select="$emit('select', $event)"
        />
      </div>
      <div
        v-if="callMetric === 'failed' && !chartLoading && failures?.length"
        class="stat-failure-breakdown"
        aria-label="失败错误类型"
      >
        <span
          v-for="failure in failures"
          :key="failure.key"
          class="stat-failure-reason"
          ><i :style="{ backgroundColor: failure.color }" />{{ failure.label
          }}<b>{{ numberText(failure.count) }}</b></span
        >
      </div>
    </section>
    <section
      class="monitor-stat-card stat-latency"
      aria-label="累计与时段响应耗时"
    >
      <header>
        <h4>
          <span class="stat-icon"><UIcon name="i-lucide-timer" /></span>响应耗时
        </h4>
        <slot name="latency-actions" />
      </header>
      <div
        class="stat-metrics stat-percentiles"
        role="group"
        aria-label="耗时趋势指标"
      >
        <MonitorMetricValue
          v-for="item in percentiles"
          :key="item.key"
          :label="item.label"
          :color="item.color"
          :description="percentileDescription(item.label)"
          :selected="latencyMetric === item.key"
          :select-label="`查看${item.label}耗时趋势`"
          :value="durationText(latencyHistorical?.[item.key])"
          :historical="durationText(latencyStats?.[item.key])"
          @select="$emit('latencyMetric', item.key)"
        />
      </div>
      <div class="stat-inline-chart stat-latency-chart">
        <USkeleton v-if="chartLoading" class="h-[150px] w-full rounded" />
        <AnalysisChart
          v-else-if="latencyChart"
          :title="latencyChart.type === 'bar' ? '耗时分布' : '耗时趋势'"
          :option="latencyChart"
          :height="150"
          :empty="!latencyHistorical?.latencySamples"
          compact-axes
          smooth
          hide-title
          hide-zero-values
          bare
          @select="latencyChart.type !== 'bar' && $emit('select', $event)"
        />
      </div>
    </section>
    <slot name="tools" />
  </div>
</template>
