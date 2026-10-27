export const publicationLabels: Record<string, string> = {
  pending: "待发布",
  published: "已发布",
  superseded: "已被新目录替代",
};
export const changeKindLabels: Record<string, string> = {
  added: "新增",
  modified: "修改",
  removed: "删除",
};
export const mailStatusLabels: Record<string, string> = {
  skipped: "初始基线不通知",
  unchanged: "定义未变化，不通知",
  disabled: "邮件未启用",
  queued: "等待发送 / 重试",
  sending: "发送中",
  sent: "已发送",
  failed: "发送失败",
};
