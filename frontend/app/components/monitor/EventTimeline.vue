<script setup lang="ts">
import type { RuntimeEvent } from "~/types/monitor";
import { useEventHistory } from "~/composables/monitor/useEventHistory";
import { eventKinds, runtimeLabel, runtimeColor } from "~/utils/monitor";
import { details, detailValue, summary } from "~/utils/monitorEvents";
import { statusBins } from "~/utils/monitorStatus";
const props = defineProps<{
  base: string;
  active: boolean;
  revision: number;
  selectedKind: string;
}>();
const opened = ref("");
const kind = ref(props.selectedKind || "health");
const resultLabel = (type: string) =>
  ({ health: "健康检查", circuit: "熔断保护", sync: "工具同步" })[type] ||
  eventKinds[type];
watch(
  () => props.selectedKind,
  (value) => {
    if (value) kind.value = value;
  },
);
const { data, loading, error, windowRange, refresh } = useEventHistory({
  base: () => props.base,
  active: () => props.active,
  revision: () => props.revision,
  kind,
});
defineExpose({ refresh, loading });
watch(kind, () => (opened.value = ""));
watch(windowRange, () => (opened.value = ""));
const lanes = computed(() => {
  const groups = new Map<
    string,
    { name: string; title: string; color: string; items: RuntimeEvent[] }
  >();
  const color = (type: string) =>
    ({ health: "#0ea5e9", circuit: "#f59e0b", sync: "#8b5cf6" })[type] ||
    "var(--ui-primary)";
  for (const e of data.value?.intervals || []) {
    const key = `${e.kind}:${e.serverId}`;
    if (!groups.has(key))
      groups.set(key, {
        name: `${e.serverName} · ${resultLabel(e.kind)}状态时间图`,
        title: `${resultLabel(e.kind)}状态时间图`,
        color: color(e.kind),
        items: [],
      });
    groups.get(key)!.items.push(e);
  }
  const sources = new Map(
    (data.value?.intervals || []).map((e) => [e.serverId, e.serverName]),
  );
  for (const [serverId, name] of sources) {
    for (const type of kind.value
      ? [kind.value]
      : ["health", "circuit", "sync"]) {
      const key = `${type}:${serverId}`;
      if (!groups.has(key))
        groups.set(key, {
          name: `${name} · ${resultLabel(type)}状态时间图`,
          title: `${resultLabel(type)}状态时间图`,
          color: color(type),
          items: [],
        });
    }
  }
  for (const lane of groups.values())
    lane.items.sort(
      (a, b) => Date.parse(a.occurredAt) - Date.parse(b.occurredAt),
    );
  return [...groups.entries()]
    .sort(
      ([a], [b]) =>
        Number(a.split(":")[1]) - Number(b.split(":")[1]) ||
        ["health", "circuit", "sync"].indexOf(a.split(":")[0]!) -
          ["health", "circuit", "sync"].indexOf(b.split(":")[0]!),
    )
    .map(([, lane]) => {
      const from = windowRange.value?.from || "",
        to = windowRange.value?.to || "";
      const observed = lane.items.filter(
        (e) =>
          Date.parse(e.occurredAt) >= Date.parse(from) &&
          Date.parse(e.occurredAt) < Date.parse(to) &&
          runtimeColor(e.status) !== "neutral",
      );
      const normal = observed.filter(
        (e) => runtimeColor(e.status) === "success",
      ).length;
      return {
        ...lane,
        bins: statusBins(lane.items, from, to),
        normalRate:
          !data.value?.intervalsTruncated && observed.length
            ? `${((normal / observed.length) * 100).toFixed(1)}%`
            : "—",
      };
    });
});
const selectedBin = computed(() => {
  for (const lane of lanes.value) {
    const bin = lane.bins.find(
      (bin) => `${lane.name}:${bin.from}` === opened.value,
    );
    if (bin)
      return {
        ...bin,
        name: lane.name,
        events: [...bin.events].sort(
          (a, b) => Date.parse(b.occurredAt) - Date.parse(a.occurredAt),
        ),
      };
  }
});
function segmentLabel(bin: ReturnType<typeof statusBins>[number]) {
  return `${formatBeijingTime(bin.from)} — ${formatBeijingTime(bin.to)} · ${bin.events.length ? `${bin.events.length} 次观测 · ${runtimeLabel(bin.events[0]!.status)}` : "无观测"}`;
}
</script>
<template>
  <section class="event-timeline-card" aria-label="状态时间线">
    <MonitorNotice v-if="error" :error="error" @retry="refresh" />
    <div v-if="loading" class="p-4">
      <USkeleton class="h-40 w-full" />
    </div>
    <div v-else-if="!error && lanes.length" class="event-timeline-body">
      <div v-for="lane in lanes" :key="lane.name" class="status-service-row">
        <div class="status-service-heading">
          <div class="status-lane-title">
            <i :style="{ background: lane.color }" />
            <h5>{{ lanes.length > 1 ? lane.name : lane.title }}</h5>
          </div>
          <div class="status-lane-actions">
            <UTooltip
              text="正常观测次数占已知状态观测次数的比例，不是连续可用率。"
              ><span class="status-observed-rate"
                ><small>正常观测</small>{{ lane.normalRate }}</span
              ></UTooltip
            >
          </div>
        </div>
        <div class="status-segment-grid" :class="{ 'has-selection': !!opened }">
          <UTooltip
            v-for="(bin, i) in lane.bins"
            :key="i"
            :text="segmentLabel(bin)"
            :ui="{ content: 'h-auto max-w-xs', text: 'whitespace-normal' }"
          >
            <button
              class="status-segment"
              :class="`status-segment-${bin.color}`"
              :aria-label="`${lane.name}，${segmentLabel(bin)}`"
              :aria-pressed="opened === `${lane.name}:${bin.from}`"
              :aria-expanded="opened === `${lane.name}:${bin.from}`"
              @click="
                opened =
                  opened === `${lane.name}:${bin.from}`
                    ? ''
                    : `${lane.name}:${bin.from}`
              "
            />
          </UTooltip>
        </div>
      </div>
      <div v-if="windowRange" class="status-history-footer">
        <span class="status-date-range"
          >{{ formatBeijingTime(windowRange.from).slice(5, 10) }} —
          {{ formatBeijingTime(windowRange.to).slice(5, 10) }}</span
        >
        <div class="status-segment-legend">
          <span><i class="bg-success" />正常</span
          ><span><i class="bg-warning" />待确认</span
          ><span><i class="bg-error" />异常</span
          ><span><i class="bg-neutral-200" />无观测 / 未知</span>
        </div>
      </div>
      <div
        v-if="selectedBin"
        class="status-bin-records"
        :aria-label="`所选时段记录：${segmentLabel(selectedBin)}`"
      >
        <ProScrollArea
          class="status-bin-record-list h-auto!"
          viewport-class="h-auto! max-h-72"
        >
          <details
            v-for="event in selectedBin.events"
            :key="event.key"
            class="status-bin-record"
          >
            <summary>
              <span
                class="status-record-marker"
                :class="`status-record-marker-${runtimeColor(event.status)}`"
                ><UIcon
                  :name="
                    runtimeColor(event.status) === 'success'
                      ? 'i-lucide-check'
                      : runtimeColor(event.status) === 'error'
                        ? 'i-lucide-x'
                        : runtimeColor(event.status) === 'warning'
                          ? 'i-lucide-alert-triangle'
                          : 'i-lucide-minus'
                  "
              /></span>
              <span class="status-record-content"
                ><span class="status-record-message">{{ summary(event) }}</span
                ><UBadge
                  :label="runtimeLabel(event.status)"
                  :color="runtimeColor(event.status)"
                  variant="soft"
                  size="xs"
              /></span>
              <time
                :datetime="event.occurredAt"
                :title="formatBeijingTime(event.occurredAt)"
                >{{ formatBeijingTime(event.occurredAt).slice(5) }}</time
              >
              <UIcon
                name="i-lucide-chevron-down"
                class="status-record-chevron"
              />
            </summary>
            <div class="status-bin-record-details">
              <ToolCallDetails
                v-if="event.kind === 'circuit' && event.recordId > 0"
                :row="{
                  id: event.recordId,
                  status: event.status,
                  finishedAt: event.occurredAt,
                }"
              />
              <dl v-else>
                <div v-for="(value, label) in details(event)" :key="label">
                  <dt>{{ label }}</dt>
                  <dd>{{ detailValue(value) }}</dd>
                </div>
              </dl>
            </div>
          </details>
          <p v-if="!selectedBin.events.length" class="status-bin-empty">
            该时段暂无记录
          </p>
        </ProScrollArea>
      </div>
      <p v-if="data?.intervalsTruncated" class="mt-3 text-xs text-warning">
        区间过多，请缩小时间范围
      </p>
    </div>
    <div v-else-if="!error" class="event-timeline-empty">该时段暂无数据</div>
  </section>
</template>
