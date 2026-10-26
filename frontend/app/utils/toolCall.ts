export const toolCallStatuses: Record<string, string> = {
  rejected: "已拒绝",
  running: "执行中",
  success: "成功",
  tool_error: "工具错误",
  gateway_error: "网关错误",
  timeout: "超时",
  cancelled: "已取消",
  interrupted: "已中断",
  input_required: "等待输入",
};

export function toolCallStatusColor(status: string) {
  if (status === "success") return "success" as const;
  if (["tool_error", "gateway_error"].includes(status)) return "error" as const;
  if (["timeout", "input_required", "rejected"].includes(status))
    return "warning" as const;
  return "neutral" as const;
}
