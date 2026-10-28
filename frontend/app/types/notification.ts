export type NotificationPolicy = {
  enabled: boolean | null;
  recipients: string[] | null;
  health: boolean | null;
  sync: boolean | null;
  circuit: boolean | null;
  queue: boolean | null;
  toolChange: boolean | null;
  recovery: boolean | null;
  queueSeconds: number | null;
  repeatSeconds: number | null;
  recoverySeconds: number | null;
};
export type NotificationSettings = {
  scope: string;
  version: number;
  policy: NotificationPolicy;
  effective: NotificationPolicy;
  global: NotificationPolicy;
  smtpEnabled: boolean;
};
export type NotificationRecord = {
  id: number;
  scope: string;
  name: string;
  kind: string;
  phase: string;
  subject: string;
  body: string;
  recipients: string[];
  status: string;
  attempts: number;
  error: string;
  createdAt: string;
  sentAt: string | null;
  revisionId: number;
};
export type AlertState = {
  key: string;
  scope: string;
  name: string;
  kind: string;
  status: string;
  generation: number;
  startedAt: string;
  resolvedAt: string | null;
  summary: string;
};
export const notificationKinds: Record<string, string> = {
  health: "健康异常",
  sync: "同步失败",
  circuit: "熔断开启",
  queue: "持续排队",
  toolChange: "工具新版本",
};
export const notificationStatuses: Record<string, string> = {
  active: "告警中",
  pending: "等待达到阈值",
  resolved: "已恢复",
  interrupted: "观察中断",
  queued: "等待 / 重试",
  sending: "发送中",
  sent: "已发送",
  failed: "发送失败",
  disabled: "未启用",
  cancelled: "已取消",
};
