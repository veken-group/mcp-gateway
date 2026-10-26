<script setup lang="ts">
import {
  defineChart,
  lineY,
  areaY,
  barY,
  crosshair,
  type ChartPoint,
} from "@tanstack/charts";
import { scaleLinear } from "@tanstack/charts/scales/linear";
import { decorative } from "@tanstack/charts/mark/decorative";
import { chartCurves } from "@nuxt/ui/utils/chart";
import { scaleBand } from "@tanstack/charts/scales/band";
import { scalePoint } from "@tanstack/charts/scales/point";
import { durationText } from "~/utils/analysis/format";
import type { ChartSpec } from "~/utils/analysis/charts";
const props = withDefaults(
  defineProps<{
    title: string;
    description?: string;
    option: ChartSpec;
    empty?: boolean;
    emptyLabel?: string;
    height?: number;
    bare?: boolean;
    hideTitle?: boolean;
    smooth?: boolean;
    sparkline?: boolean;
    compactAxes?: boolean;
    hideZeroValues?: boolean;
  }>(),
  { height: 200 },
);
const chartRoot = useTemplateRef<HTMLElement>("chartRoot");
const focusedPoint = shallowRef<ChartPoint | null>(null);
const tooltipOptions = computed(() =>
  props.compactAxes
    ? {
        portal: true,
        content: {
          side:
            focusedPoint.value &&
            focusedPoint.value.x > (chartRoot.value?.clientWidth || 0) / 2
              ? ("left" as const)
              : ("right" as const),
          sideOffset: 16,
          align: "center" as const,
          avoidCollisions: true,
          collisionPadding: 8,
          updatePositionStrategy: "always" as const,
        },
      }
    : undefined,
);
const emit = defineEmits<{ select: [{ dataIndex: number; name?: string }] }>();
function select(point: ChartPoint | null) {
  if (!point) return;
  const label =
    props.option.type === "donut"
      ? point.datum && (point.datum as { label?: string }).label
      : (point.datum as { x?: string; label?: string })?.x ||
        (point.datum as { label?: string })?.label;
  const index = props.option.data.findIndex((row) => row.label === label);
  if (index >= 0) {
    const sourceIndex = props.option.data[index]?.sourceIndex;
    emit("select", {
      dataIndex: typeof sourceIndex === "number" ? sourceIndex : index,
      name: String(label),
    });
  }
}
const numberValue = (value: number) =>
  new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 }).format(value) +
  (props.option.unit ? ` ${props.option.unit}` : "");
const formatter = (value: number) =>
  props.hideZeroValues &&
  (value === 0 || (!props.option.unit && !Number.isInteger(value)))
    ? ""
    : props.compactAxes && props.option.unit === "ms"
      ? durationText(value)
      : new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 }).format(
          value,
        ) + (props.option.unit ? ` ${props.option.unit}` : "");
// Compact dashboard axes keep semantic values without the dense default ticks.
const gradientId = `monitor-area-${useId().replace(/[^A-Za-z0-9-]/g, "")}`;
const compactDefinition = computed(() => {
  if (!props.compactAxes) return undefined;
  const chart = props.option;
  const labels = chart.data.map((row) => String(row.label));
  const tickLabels = [
    ...new Set(
      [0, 0.33, 0.66, 1]
        .map((fraction) => labels[Math.round((labels.length - 1) * fraction)])
        .filter((label): label is string => !!label),
    ),
  ];
  const dates = new Set(tickLabels.map((label) => label.slice(0, 5)));
  const values = chart.data
    .flatMap((row) => chart.categories.map((category) => row[category.key]))
    .filter(
      (value): value is number =>
        typeof value === "number" && Number.isFinite(value),
    );
  const maximum = chart.unit === "%" ? 100 : Math.max(1, ...values);
  const y = scaleLinear().domain([0, maximum]).nice(2);
  const upper = y.domain()[1]!;
  const ticks =
    chart.unit === "%"
      ? [0, 50, 100]
      : !chart.unit && upper <= 1
        ? [0, 1]
        : [0, upper / 2, upper];
  const marks = chart.categories.flatMap((category) => {
    const channels = { x: "label", y: category.key, z: () => category.label };
    const color = category.color || "var(--ui-primary)";
    if (chart.type === "bar")
      return [
        barY(chart.data, {
          ...channels,
          fill: color,
          radius: { end: 3 },
          inset: 1,
        }),
      ];
    const line = lineY(chart.data, {
      ...channels,
      stroke: color,
      strokeWidth: 2,
      strokeDasharray: category.dashed ? "5 4" : undefined,
      points: false,
      curve: props.smooth ? chartCurves.monotone : undefined,
    });
    return chart.type === "area"
      ? [
          decorative(
            areaY(chart.data, {
              ...channels,
              y1: 0,
              y2: category.key,
              fill: `url(#${gradientId})`,
              curve: props.smooth ? chartCurves.monotone : undefined,
            }),
          ),
          line,
        ]
      : [line];
  });
  return defineChart({
    theme: { focusRing: { radius: 2, strokeWidth: 1, fill: "var(--ui-bg)" } },
    marks: [
      ...marks,
      crosshair({
        x: { strokeWidth: 1, strokeOpacity: 0.4, strokeDasharray: "3 4" },
        y: false,
        marker: false,
      }),
    ],
    scales: {
      x: {
        scale:
          chart.type === "bar"
            ? () => scaleBand<string>().padding(0.2)
            : () => scalePoint<string>().padding(0),
        axis: {
          line: false,
          ticks: {
            values: tickLabels,
            size: 0,
            line: false,
            padding: 10,
            format: (value: string) =>
              chart.type === "bar" && !value.includes(":")
                ? value
                : dates.size >= 3
                  ? value.slice(0, 5)
                  : value.slice(6),
          },
          tickLabels: {
            fontSize: 10,
            opacity: 0.65,
            thin: { minGap: 12, priority: "ends" },
          },
        },
      },
      y: {
        scale: y,
        nice: false,
        grid: {
          stroke: "var(--ui-border)",
          strokeOpacity: 0.5,
          strokeWidth: 1,
          strokeDasharray: "3 5",
        },
        axis: {
          line: false,
          ticks: {
            values: ticks,
            size: 0,
            line: false,
            padding: 10,
            format: formatter,
          },
          tickLabels: { fontSize: 10, opacity: 0.65 },
        },
      },
    },
    gradients: [
      {
        id: gradientId,
        stops: [
          {
            offset: 0,
            color: chart.categories[0]?.color || "var(--ui-primary)",
            opacity: 0.18,
          },
          {
            offset: 1,
            color: chart.categories[0]?.color || "var(--ui-primary)",
            opacity: 0.01,
          },
        ],
      },
    ],
    focus: "group-x",
    maxFocusDistance: Number.POSITIVE_INFINITY,
  });
});
// Native UChart auto-scales constant percentages beyond 100; pin this
// single-series plot to the percentage domain with its public definition API.
const definition = computed(() => {
  if (compactDefinition.value) return compactDefinition.value;
  if (!props.smooth || props.option.unit !== "%" || props.option.type === "bar")
    return undefined;
  return defineChart({
    marks: props.option.categories.map((category) =>
      lineY(props.option.data, {
        x: "label",
        y: category.key,
        stroke: category.color || "var(--ui-primary)",
        strokeWidth: 2,
        points: false,
      }),
    ),
    scales: {
      x: {
        scale: () => scalePoint<string>().padding(0),
        axis: props.sparkline ? false : { ticks: { count: 5 } },
      },
      y: {
        scale: scaleLinear().domain([0, 100]),
        nice: false,
        grid: !props.sparkline,
        axis: props.sparkline
          ? false
          : { ticks: { values: [0, 50, 100], format: formatter } },
      },
    },
    focus: "group-x",
  });
});
</script>
<template>
  <section
    ref="chartRoot"
    class="min-w-0 overflow-hidden"
    :class="bare ? '' : 'px-4 py-4'"
  >
    <header
      v-if="!hideTitle"
      class="mb-3 flex items-center justify-between gap-2"
    >
      <h3 class="text-xs font-medium text-muted">{{ title }}</h3>
      <UTooltip
        v-if="description"
        :text="description"
        :ui="{ content: 'h-auto max-w-sm', text: 'whitespace-normal' }"
        ><UButton
          icon="i-lucide-info"
          aria-label="查看图表说明"
          color="neutral"
          variant="link"
          size="xs"
          class="p-0 text-dimmed" /></UTooltip
      ><slot name="actions" />
    </header>
    <div
      v-if="empty"
      class="flex items-center justify-center rounded-md bg-muted/20 text-xs text-muted"
      :style="{ height: `${height}px` }"
    >
      {{ emptyLabel || "该时段暂无数据" }}
    </div>
    <UChart
      v-else
      :definition="definition"
      :type="option.type"
      :data="option.data"
      index="label"
      :categories="option.categories"
      :colors="option.colors"
      :height="height"
      :x-axis="sparkline ? false : undefined"
      :y-axis="sparkline ? false : undefined"
      :grid="sparkline ? false : undefined"
      :legend="smooth ? false : undefined"
      :points="!smooth && option.type === 'line'"
      :curve="smooth ? 'monotone' : 'linear'"
      :transition="false"
      :format="formatter"
      :tooltip="tooltipOptions"
      @focus-change="focusedPoint = $event"
      :aria-label="title"
      class="w-full"
      @select="select"
    >
      <template v-if="compactAxes" #tooltip="{ title: tooltipTitle, points }">
        <p class="text-xs text-muted">{{ tooltipTitle }}</p>
        <div
          v-for="(point, i) in points"
          :key="i"
          class="flex items-center justify-between gap-5 text-xs"
        >
          <span>{{ point.groupLabel }}</span
          ><b class="font-medium tabular-nums">{{
            option.unit === "ms"
              ? durationText(Number(point.yValue))
              : numberValue(Number(point.yValue))
          }}</b>
        </div>
      </template>
    </UChart>
  </section>
</template>
