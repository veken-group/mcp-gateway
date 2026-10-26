const numbers = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 });
const chartDateTime = new Intl.DateTimeFormat("zh-CN", {
  timeZone: "Asia/Shanghai",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});
export const numberText = (value: number | null | undefined) =>
  value == null ? "—" : numbers.format(value);
export const percentText = (value: number | null | undefined) =>
  value == null ? "—" : `${numberText(value)}%`;
export function durationText(value: number | null | undefined) {
  if (value == null) return "—";
  if (value < 1000) return `${numberText(value)} ms`;
  if (value < 60000) return `${numberText(value / 1000)} s`;
  if (value < 3600000) return `${numberText(value / 60000)} min`;
  return `${numberText(value / 3600000)} h`;
}
export function beijingInput(date: Date) {
  return new Date(date.getTime() + 8 * 3600000).toISOString().slice(0, 16);
}
export function chartTime(value: string) {
  return chartDateTime.format(new Date(value));
}
export const sourceLabels: Record<string, string> = {
  manual: "手动",
  scheduled: "定时",
  sync: "工具同步",
  config: "配置",
  save: "保存服务",
  recovery: "恢复触发",
};
export const errorLabels: Record<string, string> = {
  circuit_open: "上游熔断暂停",
  queue_full: "等待队列已满",
  queue_timeout: "排队超时",
  rate_limited: "请求过于频繁",
  tool_error: "工具执行错误",
  invalid_arguments: "参数无效",
  unknown_tool: "未知工具",
  timeout: "超时",
  cancelled: "取消",
  connect: "连接失败",
  network: "网络错误",
  upstream: "上游错误",
  upstream_auth: "上游认证",
  protocol: "协议错误",
  process_interrupted: "进程中断",
};
