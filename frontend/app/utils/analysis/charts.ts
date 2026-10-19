import { chartTime } from "./format";
export const chartColors = [
  "#0ea5e9",
  "#22c55e",
  "#f97316",
  "#ef4444",
  "#64748b",
];
export interface PlotSeries {
  name: string;
  values: (number | null)[];
  dashed?: boolean;
  color?: string;
}
export function trendOption(
  points: { at: string }[],
  series: PlotSeries[],
  unit = "",
) {
  return {
    animationDuration: 200,
    color: chartColors,
    legend: { type: "scroll", bottom: 0 },
    tooltip: { trigger: "axis", confine: true, renderMode: "richText" },
    grid: { top: 24, left: 12, right: 12, bottom: 48, containLabel: true },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: points.map((p) => chartTime(p.at)),
      axisLabel: { hideOverlap: true },
    },
    yAxis: { type: "value", name: unit, min: 0 },
    series: series.map((s) => ({
      name: s.name,
      type: "line",
      cursor: "default",
      data: s.values,
      smooth: false,
      connectNulls: false,
      showSymbol: true,
      symbolSize: (value: number) =>
        value === 0 && points.length > 24 && !s.values.includes(null) ? 0 : 5,
      lineStyle: { width: 2, type: s.dashed ? "dashed" : "solid" },
      ...(s.color ? { itemStyle: { color: s.color } } : {}),
    })),
  };
}
export function barOption(labels: string[], series: PlotSeries[], unit = "") {
  return {
    animationDuration: 200,
    color: chartColors,
    legend: { type: "scroll", bottom: 0 },
    tooltip: { trigger: "axis", confine: true, renderMode: "richText" },
    grid: { top: 24, left: 12, right: 12, bottom: 48, containLabel: true },
    xAxis: { type: "category", data: labels, axisLabel: { hideOverlap: true } },
    yAxis: { type: "value", name: unit, min: 0 },
    series: series.map((s) => ({
      name: s.name,
      type: "bar",
      cursor: "default",
      barMaxWidth: 32,
      data: s.values,
      ...(s.color ? { itemStyle: { color: s.color } } : {}),
    })),
  };
}
export function pieOption(
  data: { name: string; value: number }[],
  colors = chartColors,
) {
  return {
    animationDuration: 200,
    color: colors,
    legend: { type: "scroll", bottom: 0 },
    xAxis: { show: false },
    yAxis: { show: false },
    tooltip: { trigger: "item", confine: true, renderMode: "richText" },
    series: [
      {
        type: "pie",
        cursor: "default",
        radius: ["45%", "68%"],
        center: ["50%", "43%"],
        avoidLabelOverlap: true,
        label: { show: false },
        data,
      },
    ],
  };
}
