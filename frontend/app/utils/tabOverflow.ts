/** Keep a prefix of tabs, reserving the menu only when not all tabs fit. */
export function visibleTabCount(widths: number[], available: number, menuWidth: number, gap = 0) {
  const total = widths.reduce((sum, width) => sum + width, 0) + Math.max(0, widths.length - 1) * gap;
  if (total <= available) return widths.length;
  let used = menuWidth + gap;
  let count = 0;
  for (const width of widths) {
    const next = used + width + (count ? gap : 0);
    if (next > available) break;
    used = next;
    count++;
  }
  return count;
}
