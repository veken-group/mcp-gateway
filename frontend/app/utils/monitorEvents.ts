import type { RuntimeEvent } from "~/types/monitor";
import { runtimeLabel } from "~/utils/monitor";
import { errorLabels } from "~/utils/analysis/format";

export function details(e: RuntimeEvent): Record<string, string | number> {
  try {
    return JSON.parse(e.details || "{}");
  } catch {
    return {};
  }
}
export function detailValue(value: string | number) {
  const labels: Record<string, string> = {
    queue: "排队",
    connect: "连接",
    execute: "执行",
    validate: "校验",
    manual: "手动",
    scheduled: "定时",
    sync: "同步",
    save: "保存服务",
    config: "配置",
    initial_result: "首次结果",
    check: "检查",
    failure: "失败",
  };
  return typeof value === "string"
    ? labels[value] || runtimeLabel(value)
    : value;
}
export function summary(e: RuntimeEvent) {
  if (
    e.kind === "health" &&
    e.summary === "check" &&
    details(e)["探测结果"] === "success" &&
    ["degraded", "unhealthy"].includes(e.status)
  )
    return "本次检查通过，等待恢复确认";
  const messages: Record<string, string> = {
    check: "检查完成",
    initial_result: "首次检查完成",
    healthy: "检查正常",
    unhealthy: "检查异常",
    degraded: "待确认异常",
    monitor_paused: "已暂停健康监测",
    monitor_resumed: "已恢复健康监测",
  };
  return (
    messages[e.summary] ||
    e.summary ||
    errorLabels[e.errorType] ||
    runtimeLabel(e.status)
  );
}
