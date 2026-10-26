import { chartTime } from "./format";
import type { ChartData } from "@nuxt/ui";
export const chartColors = [
  "primary",
  "success",
  "warning",
  "error",
  "neutral",
];
export interface PlotSeries {
  name: string;
  values: (number | null)[];
  dashed?: boolean;
  color?: string;
}
export interface ChartSpec {
  type: "line" | "area" | "bar" | "donut";
  data: ChartData[];
  categories: {
    key: string;
    label: string;
    color?: string;
    dashed?: boolean;
  }[];
  colors?: string[];
  unit?: string;
}
function cartesian(
  type: "line" | "bar",
  labels: string[],
  series: PlotSeries[],
  unit: string,
): ChartSpec {
  return {
    type,
    unit,
    data: labels.map(
      (label, i) =>
        Object.fromEntries([
          ["label", label],
          ...series.map((s, j) => [`series${j}`, s.values[i] ?? null]),
        ]) as ChartData,
    ),
    categories: series.map((s, i) => ({
      key: `series${i}`,
      label: s.name,
      dashed: s.dashed,
      color: s.color || chartColors[i % chartColors.length],
    })),
  };
}
export function trendOption(
  points: { at: string }[],
  series: PlotSeries[],
  unit = "",
): ChartSpec {
  return cartesian(
    "line",
    points.map((p) => chartTime(p.at)),
    series,
    unit,
  );
}
export function barOption(
  labels: string[],
  series: PlotSeries[],
  unit = "",
): ChartSpec {
  return cartesian("bar", labels, series, unit);
}
export function pieOption(
  data: { name: string; value: number }[],
  colors = chartColors,
): ChartSpec {
  return {
    type: "donut",
    data: data.map((row) => ({ label: row.name, value: row.value })),
    categories: [{ key: "value", label: "次数" }],
    colors,
  };
}
