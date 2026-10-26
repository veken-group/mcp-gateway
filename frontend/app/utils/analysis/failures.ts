import type { AnalysisPeriod } from "~/types/analysis";
import { errorLabels } from "./format";
const statuses: Record<string, string> = {
  tool_error: "工具错误",
  gateway_error: "网关错误",
  timeout: "超时",
};
const colors = [
  "#f43f5e",
  "#f59e0b",
  "#8b5cf6",
  "#0ea5e9",
  "#f97316",
  "#d946ef",
  "#64748b",
];
/** Only failures: rejection, cancellation and process interruption are separate outcomes. */
export function failureGroups(period?: AnalysisPeriod) {
  const groups = (period?.errors || []).filter((e) =>
    Object.hasOwn(statuses, e.status),
  );
  const bucketCounts = new Map<string, Map<string, number>>();
  for (const point of period?.errorTrend || []) {
    const key = JSON.stringify([point.status, point.errorType]);
    const counts = bucketCounts.get(key) || new Map<string, number>();
    counts.set(point.at, (counts.get(point.at) || 0) + point.count);
    bucketCounts.set(key, counts);
  }
  return groups.map((group, index) => {
    const key = JSON.stringify([group.status, group.errorType]);
    const reason = errorLabels[group.errorType] || group.errorType;
    const status = statuses[group.status]!;
    return {
      key,
      label: reason && reason !== status ? `${status} · ${reason}` : status,
      count: group.count,
      color: colors[index % colors.length]!,
      values: (period?.trend || []).map(
        (p) => bucketCounts.get(key)?.get(p.at) || 0,
      ),
    };
  });
}
