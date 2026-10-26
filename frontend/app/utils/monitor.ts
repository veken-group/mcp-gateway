import { toolCallStatuses } from "~/utils/toolCall";
export const eventKinds: Record<string, string> = {
  call: "调用异常",
  circuit: "熔断保护",
  health: "健康检查",
  sync: "工具同步",
};
export const runtimeStatuses: Record<string, string> = {
  ...toolCallStatuses,
  opened: "熔断暂停",
  open: "熔断暂停",
  closed: "正常接收",
  probing: "试调用中",
  waiting: "等待试调用",
  recovered: "已确认恢复",
  reset: "重启后状态未知",
  healthy: "健康",
  unhealthy: "不可用",
  degraded: "异常待确认",
  unknown: "未知",
  pending: "待同步",
  error: "失败",
  failed: "失败",
};
export function runtimeLabel(value: string) {
  return runtimeStatuses[value] || value;
}
export function runtimeColor(value: string) {
  if (["success", "recovered", "healthy", "closed"].includes(value))
    return "success" as const;
  if (
    [
      "unhealthy",
      "failed",
      "error",
      "tool_error",
      "gateway_error",
      "opened",
      "open",
    ].includes(value)
  )
    return "error" as const;
  if (["degraded", "timeout", "rejected", "waiting", "probing"].includes(value))
    return "warning" as const;
  return "neutral" as const;
}
