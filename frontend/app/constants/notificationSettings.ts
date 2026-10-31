export type NotificationFlag =
  | "enabled"
  | "health"
  | "sync"
  | "circuit"
  | "queue"
  | "toolChange"
  | "recovery";
export const notificationFlags: { key: NotificationFlag; label: string; description: string }[] = [
  {
    key: "enabled",
    label: "邮件通知总开关",
    description: "控制当前范围内的全部邮件通知；关闭后，已启用的事件也不会发送邮件",
  },
  {
    key: "health",
    label: "健康异常通知",
    description: "连续探测失败确认不可用后告警",
  },
  {
    key: "sync",
    label: "同步失败通知",
    description: "自动同步本轮重试耗尽，或手动同步失败后告警",
  },
  { key: "circuit", label: "熔断开启通知", description: "上游调用熔断开启时告警" },
  {
    key: "queue",
    label: "持续排队通知",
    description: "持续存在等待请求达到阈值后告警",
  },
  {
    key: "toolChange",
    label: "工具新版本通知",
    description: "目录变化时通知，注明已自动生效或待手动同步；首次基线不通知",
  },
  {
    key: "recovery",
    label: "恢复通知",
    description: "仅对已成功发送告警的问题发送恢复邮件",
  },
];
