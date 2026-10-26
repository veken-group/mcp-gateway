<script setup lang="ts">
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const monitorRequest = useMonitorClient();
import type { AnalysisResult } from "~/types/analysis";
import type { RuntimeSnapshot, MonitorCallSummary } from "~/types/monitor";
import { useMonitorRange } from "~/composables/monitor/useMonitorRange";
import {
  trendOption,
  barOption,
  type PlotSeries,
} from "~/utils/analysis/charts";
import { failureGroups } from "~/utils/analysis/failures";
const props = defineProps<{
  serverId?: number;
  virtualMcpId?: number;
  mode: "calls" | "events" | "config";
  active: boolean;
  revision: number;
  toolName?: string;
}>();
const { range, query } = useMonitorRange();
const base = computed(() =>
  props.virtualMcpId
    ? `/virtual-mcps/${props.virtualMcpId}/monitor`
    : `/servers/${props.serverId}/monitor`,
);

const snapshot = shallowRef<RuntimeSnapshot>();
const analysis = shallowRef<AnalysisResult>();
const summary = shallowRef<MonitorCallSummary>();
const latencySummary = shallowRef<MonitorCallSummary>();
const latencyAnalysis = shallowRef<AnalysisResult>();
const cardLoading = reactive({ calls: false, latency: false });
const chartLoading = ref(false);
const chartError = ref("");
const chartDirty = ref(true);
let chartSeq = 0;
function invalidateCharts() {
  chartSeq++;
  chartDirty.value = true;
  chartLoading.value = false;
}
async function loadCharts() {
  if (
    !props.active ||
    props.mode !== "calls" ||
    !loadedRange.value ||
    !chartDirty.value
  )
    return;
  const request = ++chartSeq;
  chartLoading.value = true;
  chartError.value = "";
  try {
    const q = {
      ...query(),
      ...loadedRange.value,
      toolName: props.toolName || "",
    };
    const data = await monitorRequest<AnalysisResult>(
      base.value + "/analysis",
      q,
    );
    if (request !== chartSeq) return;
    analysis.value = data;
    latencyAnalysis.value = data;
    chartDirty.value = false;
  } catch (e) {
    if (request === chartSeq) chartError.value = (e as Error).message;
  } finally {
    if (request === chartSeq) chartLoading.value = false;
  }
}
const loading = ref(false),
  error = ref("");
const loaded = ref(false),
  dirty = ref(true),
  refreshVersion = ref(0);
const loadedRange = ref<{ from: string; to: string }>();
let seq = 0;
async function refresh() {
  if (!props.active) return;
  if (props.mode === "events" || props.mode === "config") {
    dirty.value = false;
    loaded.value = true;
    return;
  }
  invalidateCharts();
  const request = ++seq;
  loading.value = true;
  error.value = "";
  try {
    const q = { ...query(), toolName: props.toolName || "" };
    const jobs: Promise<unknown>[] = [];
    if (!props.toolName)
      jobs.push(
        monitorRequest<RuntimeSnapshot>(base.value).then((v) => {
          if (seq === request) snapshot.value = v;
        }),
      );
    jobs.push(
      monitorRequest<MonitorCallSummary>(base.value + "/summary", q).then(
        (v) => {
          if (seq === request) {
            summary.value = v;
            latencySummary.value = v;
          }
        },
      ),
    );
    await Promise.all(jobs);
    if (seq === request) {
      loaded.value = true;
      dirty.value = false;
      loadedRange.value = { from: q.from, to: q.to };
      refreshVersion.value++;
      void loadCharts();
    }
  } catch (e) {
    if (seq === request)
      error.value = (e as Error).message || "运行数据读取失败";
  } finally {
    if (seq === request) loading.value = false;
  }
}
async function refreshCard(card: "calls" | "latency") {
  if (
    !props.active ||
    !loadedRange.value ||
    chartDirty.value ||
    loading.value ||
    cardLoading[card]
  )
    return;
  const request = chartSeq;
  cardLoading[card] = true;
  error.value = "";
  try {
    const q = {
      ...query(),
      ...loadedRange.value,
      toolName: props.toolName || "",
    };
    const [totals, result] = await Promise.all([
      monitorRequest<MonitorCallSummary>(base.value + "/summary", q),
      monitorRequest<AnalysisResult>(base.value + "/analysis", q),
    ]);
    if (request !== chartSeq || !props.active) return;
    if (card === "calls") {
      summary.value = totals;
      analysis.value = result;
    } else {
      latencySummary.value = totals;
      latencyAnalysis.value = result;
    }
  } catch (e) {
    if (request === chartSeq) error.value = (e as Error).message || "刷新失败";
  } finally {
    cardLoading[card] = false;
  }
}
watch(
  () => [
    range.value.preset,
    range.value.from,
    range.value.to,
    props.revision,
    base.value,
    props.toolName,
  ],
  () => {
    seq++;
    loading.value = false;
    invalidateCharts();
    dirty.value = true;
    if (props.active) void refresh();
  },
);
watch(
  () => props.active,
  (active) => {
    if (active && dirty.value) void refresh();
    else if (active && props.mode === "calls") void loadCharts();
    if (!active) {
      invalidateCharts();
    }
    if (!active && loading.value) {
      seq++;
      loading.value = false;
      dirty.value = true;
    }
  },
  { immediate: true },
);
onBeforeUnmount(() => {
  seq++;
  chartSeq++;
});
const period = computed(() => analysis.value?.current);
const latencyPeriod = computed(() => latencyAnalysis.value?.current);
function recordLocation(
  from = loadedRange.value?.from,
  to = loadedRange.value?.to,
) {
  return {
    path: "/tool-call-records",
    query: {
      ...(props.virtualMcpId
        ? { virtualMcp: String(props.virtualMcpId) }
        : { server: String(props.serverId) }),
      ...(props.toolName ? { tool: props.toolName } : {}),
      ...(from ? { from } : {}),
      ...(to ? { to } : {}),
    },
  };
}
function selectTime(event: { dataIndex?: number }) {
  const bucket = period.value?.trend[event.dataIndex ?? -1];
  if (bucket) void navigateTo(recordLocation(bucket.at, bucket.until));
}
const overview = computed(() => summary.value?.allTime);
const historical = computed(() => summary.value?.selected);
// A percentile or ratio describes a bucket, not a single instant. Draw a
// short interval so a lone populated bucket stays visible without point dots.
function intervalTrend(
  series: PlotSeries[],
  unit: string,
  buckets = period.value?.trend || [],
) {
  const points = buckets.flatMap((point) => {
    const from = Date.parse(point.at),
      duration = Date.parse(point.until) - from;
    return [0.25, 0.75].map((fraction) => ({
      at: new Date(from + duration * fraction).toISOString(),
    }));
  });
  const chart = trendOption(
    points,
    series.map((item) => ({
      ...item,
      values: item.values.flatMap((value) => [value, value]),
    })),
    unit,
  );
  chart.data = chart.data.map((row, i) => {
    const point = points[i]!;
    const bucket = buckets[Math.floor(i / 2)]!;
    const seconds =
      Date.parse(bucket.until) - Date.parse(bucket.at) < 120000
        ? ":" + point.at.slice(17, 19)
        : "";
    return {
      ...row,
      label: String(row.label) + seconds,
      sourceIndex: Math.floor(i / 2),
    };
  });
  return chart;
}
const latencyMode = ref("trend");
const latencyMetric = ref("");
const latencyDistribution = computed(() =>
  barOption(latencyPeriod.value?.latency.map((b) => b.label) || [], [
    {
      name: "调用数",
      values: latencyPeriod.value?.latency.map((b) => b.count) || [],
      color: "#8b5cf6",
    },
  ]),
);
const callChartMode = ref("total");
const callChartOptions = [
  { label: "调用量", value: "total" },
  { label: "成功率", value: "successRate" },
  { label: "失败", value: "failed" },
  { label: "拒绝", value: "rejected" },
];
const failures = computed(() => failureGroups(period.value));
const callChart = computed(() => {
  const key = callChartMode.value as
    "total" | "successRate" | "failed" | "rejected";
  if (key === "failed") {
    return trendOption(
      period.value?.trend || [],
      failures.value.map((group) => ({
        name: group.label,
        values: group.values,
        color: group.color,
      })),
    );
  }
  const values = period.value?.trend.map((point) => point[key]) || [];
  const series = [
    {
      name: callChartOptions.find((item) => item.value === key)!.label,
      values,
      color:
        key === "successRate"
          ? "#10b981"
          : key === "rejected"
            ? "#f59e0b"
            : "#6366f1",
    },
  ];
  if (key === "successRate") return intervalTrend(series, "%");
  return {
    ...trendOption(period.value?.trend || [], series),
    type: "area" as const,
  };
});
const latencyChart = computed(() =>
  intervalTrend(
    [
      {
        name: "P50",
        color: "#0ea5e9",
        values: latencyPeriod.value?.trend.map((p) => p.p50Ms) || [],
      },
      {
        name: "P90",
        color: "#8b5cf6",
        values: latencyPeriod.value?.trend.map((p) => p.p90Ms) || [],
      },
      {
        name: "P95",
        color: "#f59e0b",
        values: latencyPeriod.value?.trend.map((p) => p.p95Ms) || [],
      },
    ].filter(
      (item) =>
        !latencyMetric.value ||
        item.name.toLowerCase() + "Ms" === latencyMetric.value,
    ),
    "ms",
    latencyPeriod.value?.trend || [],
  ),
);
function downloadCsv(
  name: string,
  rows: (string | number | null | undefined)[][],
) {
  const cell = (value: string | number | null | undefined) => {
    let text = String(value ?? "");
    if (/^[=+\-@\t\r]/.test(text)) text = "'" + text;
    return '"' + text.replaceAll('"', '""') + '"';
  };
  const blob = new Blob(
    ["\uFEFF" + rows.map((row) => row.map(cell).join(",")).join("\r\n")],
    { type: "text/csv;charset=utf-8" },
  );
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = name + ".csv";
  anchor.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
function exportStats() {
  const fields = [
    ["total", "调用量"],
    ["successRate", "成功率(%)"],
    ["failed", "失败"],
    ["rejected", "拒绝"],
    ["p50Ms", "P50(ms)"],
    ["p90Ms", "P90(ms)"],
    ["p95Ms", "P95(ms)"],
  ] as const;
  downloadCsv("mcp-statistics", [
    ["开始时间", loadedRange.value?.from, "结束时间", loadedRange.value?.to],
    ["指标", "所选时段", "全部历史"],
    ...fields.map(([key, label]) => [
      label,
      historical.value?.[key],
      overview.value?.[key],
    ]),
  ]);
}
function exportTrend(latency: boolean) {
  const rows = (latency ? latencyPeriod.value : period.value)?.trend || [];
  downloadCsv(
    latency ? "mcp-latency-trend" : "mcp-call-trend",
    latency
      ? [
          ["统计时段开始", "统计时段结束", "P50(ms)", "P90(ms)", "P95(ms)"],
          ...rows.map((row) => [
            row.at,
            row.until,
            row.p50Ms,
            row.p90Ms,
            row.p95Ms,
          ]),
        ]
      : [
          [
            "统计时段开始",
            "统计时段结束",
            "调用量",
            "成功率(%)",
            "失败",
            "拒绝",
          ],
          ...rows.map((row) => [
            row.at,
            row.until,
            row.total,
            row.successRate,
            row.failed,
            row.rejected,
          ]),
        ],
  );
}
</script>
<template>
  <section
    class="monitor-panel min-w-0"
    :aria-label="
      mode === 'calls'
        ? '调用分析'
        : mode === 'events'
          ? '运行事件'
          : '配置与接入'
    "
  >
    <div v-if="error" class="px-4 pb-3">
      <MonitorNotice :error="error" @retry="refresh" />
    </div>
    <div
      v-if="mode === 'calls' && loading && !loaded"
      class="grid grid-cols-4 gap-4 px-4 py-5"
    >
      <USkeleton v-for="i in 4" :key="i" class="h-14 rounded-md" />
    </div>
    <template v-if="mode === 'calls'">
      <section class="call-summary" aria-label="调用统计">
        <MonitorStatsCards
          :stats="overview"
          :historical="historical"
          :snapshot="snapshot"
          :tool-scope="!!toolName"
          :chart-loading="chartDirty && !chartError"
          :call-metric="callChartMode"
          :failures="failures"
          :latency-stats="latencySummary?.allTime"
          :latency-historical="latencySummary?.selected"
          :latency-metric="latencyMode === 'trend' ? latencyMetric : ''"
          @call-metric="callChartMode = $event"
          @latency-metric="
            latencyMetric = latencyMetric === $event ? '' : $event;
            latencyMode = 'trend';
          "
          :call-chart="chartDirty ? undefined : callChart"
          :latency-chart="
            chartDirty
              ? undefined
              : latencyMode === 'distribution'
                ? latencyDistribution
                : latencyChart
          "
          :show-load="!toolName"
          @select="selectTime"
        >
          <template #call-actions>
            <div class="flex items-center gap-1">
              <UButton
                icon="i-lucide-refresh-cw"
                aria-label="刷新调用表现"
                color="neutral"
                variant="ghost"
                size="xs"
                :loading="cardLoading.calls"
                :disabled="loading || chartDirty || chartLoading"
                @click="refreshCard('calls')"
              />
              <UDropdownMenu
                :items="[
                  {
                    label: '导出统计 CSV',
                    icon: 'i-lucide-table-2',
                    onSelect: () => exportStats(),
                  },
                  {
                    label: '导出调用趋势 CSV',
                    icon: 'i-lucide-chart-no-axes-combined',
                    onSelect: () => exportTrend(false),
                  },
                ]"
              >
                <UButton
                  icon="i-lucide-download"
                  aria-label="导出调用统计"
                  variant="ghost"
                  color="neutral"
                  size="xs"
                  :disabled="!historical || chartDirty"
                />
              </UDropdownMenu>
            </div>
          </template>
          <template #latency-actions>
            <div class="flex items-center gap-1">
              <UButton
                icon="i-lucide-refresh-cw"
                aria-label="刷新响应耗时"
                color="neutral"
                variant="ghost"
                size="xs"
                :loading="cardLoading.latency"
                :disabled="loading || chartDirty || chartLoading"
                @click="refreshCard('latency')"
              />
              <UDropdownMenu
                :items="[
                  [
                    {
                      label: '导出耗时趋势 CSV',
                      icon: 'i-lucide-download',
                      onSelect: () => exportTrend(true),
                    },
                  ],
                  [
                    {
                      label:
                        latencyMode === 'distribution'
                          ? '查看分位趋势'
                          : '查看耗时分布',
                      icon: 'i-lucide-chart-no-axes-column',
                      onSelect: () => {
                        latencyMode =
                          latencyMode === 'distribution'
                            ? 'trend'
                            : 'distribution';
                      },
                    },
                  ],
                ]"
              >
                <UButton
                  icon="i-lucide-download"
                  aria-label="耗时统计操作"
                  variant="ghost"
                  color="neutral"
                  size="xs"
                  :disabled="chartDirty"
                />
              </UDropdownMenu>
            </div>
          </template>
          <template v-if="!toolName" #tools>
            <MonitorToolGrid
              :base="base"
              :server-id="serverId"
              :virtual-mcp-id="virtualMcpId"
              :active="active"
              :revision="revision"
            />
          </template>
        </MonitorStatsCards>
      </section>
      <div v-if="chartError" class="px-5 pb-4">
        <MonitorNotice :error="chartError" @retry="loadCharts" />
      </div>
    </template>
    <MonitorEvents
      v-if="mode === 'events'"
      :base="base"
      :active="active"
      :revision="revision + refreshVersion"
    />
    <div v-if="mode === 'config'" class="monitor-config">
      <slot />
    </div>
  </section>
</template>
