<script setup lang="ts">
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const monitorRequest = useMonitorClient();
import type { EventPage } from "~/types/monitor";
import { useMonitorRange } from "~/composables/monitor/useMonitorRange";
import { trendOption } from "~/utils/analysis/charts";
const props = defineProps<{
  base: string;
  active: boolean;
  revision: number;
}>();
const { range, query } = useMonitorRange();

const timeline = useTemplateRef<{ refresh: () => void; loading: boolean }>(
  "timeline",
);
const kind = ref("health"),
  loading = ref(false),
  error = ref("");
const data = shallowRef<EventPage>();
const categories = [
  {
    key: "health",
    label: "健康检查",
    color: "#0ea5e9",
    description: "所选时段内的健康检查观测，包含正常、异常与确认恢复。",
  },
  {
    key: "circuit",
    label: "熔断保护",
    color: "#f59e0b",
    description: "所选时段内的熔断状态变化，包括暂停、试调用和恢复等事件。",
  },
  {
    key: "sync",
    label: "工具同步",
    color: "#8b5cf6",
    description: "所选时段内的工具同步记录，包含成功、失败及恢复。",
  },
];

const categoryCounts = computed(() =>
  Object.fromEntries(
    categories.map((c) => [
      c.key,
      data.value?.trend
        .filter((t) => t.kind === c.key)
        .reduce((sum, t) => sum + t.count, 0),
    ]),
  ),
);
const selectedCategory = computed(() =>
  categories.find((c) => c.key === kind.value)!,
);
const windowRange = ref<{ from: string; to: string }>();
const dirty = ref(true);
let seq = 0;
async function load() {
  if (!props.active) return;
  const request = ++seq;
  loading.value = true;
  error.value = "";
  try {
    const q = {
      ...query(),
      ...(!dirty.value && windowRange.value ? windowRange.value : {}),
    };
    const response = await monitorRequest<EventPage>(props.base + "/events", {
      ...q,
      kind: "",
      page: 1,
      pageSize: 20,
      summaryOnly: true,
      excludeCalls: true,
    });
    if (seq !== request) return;
    data.value = response;
    windowRange.value = { from: q.from, to: q.to };
    dirty.value = false;
  } catch (e) {
    if (seq === request) error.value = (e as Error).message;
  } finally {
    if (seq === request) loading.value = false;
  }
}
watch(
  () => [
    props.revision,
    props.base,
    range.value.preset,
    range.value.from,
    range.value.to,
  ],
  () => {
    seq++;
    loading.value = false;
    error.value = "";
    dirty.value = true;
    data.value = undefined;
    if (props.active) void load();
  },
);
watch(
  () => props.active,
  (active) => {
    if (active && dirty.value) void load();
    else if (!active && loading.value) {
      seq++;
      loading.value = false;
      dirty.value = true;
    }
  },
  { immediate: true },
);
onBeforeUnmount(() => seq++);
function refreshEvents() {
  dirty.value = true;
  timeline.value?.refresh();
  void load();
}
const points = computed(() => {
  const from = Date.parse(windowRange.value?.from || ""),
    to = Date.parse(windowRange.value?.to || "");
  if (!Number.isFinite(from) || !Number.isFinite(to)) return [];
  const steps = [60, 300, 900, 3600, 10800, 21600, 86400];
  const step = steps.find((v) => (to - from) / 1000 / v <= 96) || 86400;
  return Array.from(
    { length: Math.ceil((to - from) / 1000 / step) },
    (_, i) => ({ at: new Date(from + i * step * 1000).toISOString() }),
  );
});
const trend = computed(() => {
  const counts = new Map(
    data.value?.trend
      .filter((point) => point.kind === kind.value)
      .map((point) => [Date.parse(point.at), point.count]),
  );
  return trendOption(
    points.value,
    [
      {
        name: selectedCategory.value.label,
        color: selectedCategory.value.color,
        values: points.value.map(
          (point) => counts.get(Date.parse(point.at)) || 0,
        ),
      },
    ],
    "次",
  );
});
</script>
<template>
  <section class="monitor-events" aria-label="运行事件">
    <MonitorNotice v-if="error" :error="error" @retry="load" />
    <section class="event-workspace" aria-label="事件统计">
      <header class="event-workspace-heading">
        <div>
          <h4>运行事件</h4>
          <span>健康观测、保护与同步记录</span>
        </div>
        <div class="event-workspace-actions">
          <UButton
            icon="i-lucide-refresh-cw"
            aria-label="刷新运行事件"
            variant="ghost"
            color="neutral"
            size="sm"
            :loading="loading || timeline?.loading"
            @click="refreshEvents"
          />
        </div>
      </header>
      <div class="event-analysis-layout">
        <nav class="event-category-rail" aria-label="事件类别">
          <button
            v-for="c in categories"
            :key="c.key"
            type="button"
            class="event-category-button"
            :aria-pressed="kind === c.key"
            :aria-label="`查看${c.label}`"
            :style="{ '--event-accent': c.color }"
            @click="kind = c.key"
          >
            <span class="event-category-top"
              ><i
                class="event-category-dot"
                :style="{ background: c.color }"
              /><span>{{ c.label }}</span></span
            >
            <span class="event-category-bottom"
              ><strong>{{
                categoryCounts[c.key] == null
                  ? "—"
                  : categoryCounts[c.key]!.toLocaleString("zh-CN")
              }}</strong
              ><small>次</small></span
            >
          </button>
        </nav>
        <section class="event-trend-stage" aria-label="事件趋势">
          <header class="event-stage-heading">
            <div>
              <i :style="{ background: selectedCategory.color }" />
              <h5>{{ selectedCategory.label }}频次趋势图</h5>
              <UTooltip
                :text="selectedCategory.description"
                :ui="{ content: 'h-auto max-w-xs', text: 'whitespace-normal' }"
                ><UButton
                  icon="i-lucide-circle-help"
                  :aria-label="`${selectedCategory.label}说明`"
                  variant="link"
                  color="neutral"
                  size="xs"
              /></UTooltip>
            </div>
            <span>所选时段 · 次</span>
          </header>
          <USkeleton v-if="loading && !data" class="h-[210px] w-full" />
          <AnalysisChart
            v-else
            title="事件趋势"
            :option="trend"
            :height="210"
            :empty="!categoryCounts[kind]"
            compact-axes
            smooth
            hide-title
            hide-zero-values
            bare
          />
        </section>
      </div>
      <section class="event-history-stage" aria-label="状态历史">
        <div class="event-overview-timeline">
          <MonitorEventTimeline
            ref="timeline"
            :base="base"
            :active="active"
            :revision="revision"
            :selected-kind="kind"
          />
        </div>
      </section>
    </section>
  </section>
</template>
