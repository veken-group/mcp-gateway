import { beijingInput } from "~/utils/analysis/format";
export const monitorRangeItems = [
  { label: "今天", value: "today" },
  { label: "昨天", value: "yesterday" },
  { label: "最近 7 天", value: "7d" },
  { label: "最近 30 天", value: "30d" },
  { label: "自定义", value: "custom" },
];
export function useMonitorRange() {
  // Read before the first request so restoring preferences does not fetch twice.
  const range = useState("mcp-monitor-range", () => {
    const fallback = {
      preset: "today",
      from: beijingInput(new Date(Date.now() - 86400000)),
      to: beijingInput(new Date()),
    };
    if (import.meta.client) {
      try {
        const saved = JSON.parse(
          localStorage.getItem("mcp-monitor-range-v1") || "null",
        );
        if (
          saved &&
          monitorRangeItems.some((v) => v.value === saved.preset) &&
          typeof saved.from === "string" &&
          typeof saved.to === "string"
        )
          return saved as typeof fallback;
      } catch {
        /* Local preferences are optional. */
      }
    }
    return fallback;
  });
  watch(
    range,
    (value) => {
      try {
        localStorage.setItem("mcp-monitor-range-v1", JSON.stringify(value));
      } catch {
        /* Storage can be unavailable. */
      }
    },
    { deep: true },
  );
  function query() {
    const now = new Date();
    const midnight = new Date(
      `${beijingInput(now).slice(0, 10)}T00:00:00+08:00`,
    );
    let from: Date,
      to = now;
    switch (range.value.preset) {
      case "today":
        from = midnight;
        break;
      case "yesterday":
        from = new Date(+midnight - 86400000);
        to = midnight;
        break;
      case "7d":
        from = new Date(+now - 7 * 86400000);
        break;
      case "30d":
        from = new Date(+now - 30 * 86400000);
        break;
      case "custom":
        from = new Date(`${range.value.from}:00+08:00`);
        to = new Date(`${range.value.to}:00+08:00`);
        break;
      default:
        from = midnight;
    }
    if (
      !Number.isFinite(+from) ||
      !Number.isFinite(+to) ||
      from >= to ||
      to > now ||
      +to - +from > 366 * 86400000
    )
      throw new Error(
        "请选择有效时间范围，最多 366 天，结束时间不能晚于当前时间",
      );
    return {
      from: from.toISOString(),
      to: to.toISOString(),
      bucketSeconds: 0,
      compare: false,
      serverIds: [],
      toolName: "",
    };
  }
  return { range, query };
}
