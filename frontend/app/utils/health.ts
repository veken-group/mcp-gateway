export const healthLabels: Record<string, string> = {
  unknown: "未检查",
  healthy: "健康",
  degraded: "检查异常",
  unhealthy: "不可用",
};
const healthReasons: Record<string, string> = {
  service_disabled: "服务已停用",
  monitor_paused: "监测已暂停",
  config_changed: "待复查",
  new_run: "待复查",
  stale: "检查已过期",
};
export function healthStatusLabel(status?: string, reason?: string) {
  return (
    (reason && healthReasons[reason]) ||
    healthLabels[status || "unknown"] ||
    "未检查"
  );
}
export function healthStatusColor(status?: string, reason?: string) {
  if (reason) return "neutral" as const;
  return status === "healthy"
    ? ("success" as const)
    : status === "unhealthy"
      ? ("error" as const)
      : status === "degraded"
        ? ("warning" as const)
        : ("neutral" as const);
}
