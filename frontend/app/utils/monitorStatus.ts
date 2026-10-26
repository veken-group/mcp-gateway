import type { RuntimeEvent } from "~/types/monitor";
import { runtimeColor } from "./monitor";
/** Fixed time bins contain observations only; gaps are never filled as healthy. */
export function statusBins(
  items: RuntimeEvent[],
  from: string,
  to: string,
  count = 56,
) {
  const start = Date.parse(from),
    end = Date.parse(to),
    step = (end - start) / count;
  if (!Number.isFinite(step) || step <= 0) return [];
  const bins = Array.from({ length: count }, (_, i) => ({
    from: new Date(start + i * step).toISOString(),
    to: new Date(start + (i + 1) * step).toISOString(),
    events: [] as RuntimeEvent[],
    color: "neutral" as ReturnType<typeof runtimeColor>,
  }));
  for (const event of items) {
    const i = Math.floor((Date.parse(event.occurredAt) - start) / step);
    if (i >= 0 && i < count) bins[i]!.events.push(event);
  }
  const severity = { neutral: 0, success: 1, warning: 2, error: 3 };
  for (const bin of bins) {
    bin.events.sort(
      (a, b) =>
        severity[runtimeColor(b.status)] - severity[runtimeColor(a.status)] ||
        Date.parse(b.occurredAt) - Date.parse(a.occurredAt),
    );
    if (bin.events[0]) bin.color = runtimeColor(bin.events[0].status);
  }
  return bins;
}
