import type { CallProtection, CallProtectionPolicy } from "~/types/callProtection";

export const callProtectionFields: {
  key: keyof CallProtectionPolicy;
  label: string;
  min: number;
  max: number;
  help?: string;
}[] = [
  { key: "maxConcurrent", label: "最大并发", min: 1, max: 10000 },
  {
    key: "maxQueued",
    label: "最多排队",
    min: 0,
    max: 10000,
    help: "0 表示不排队",
  },
  { key: "queueTimeoutMs", label: "排队超时（ms）", min: 0, max: 60000 },
  { key: "connectTimeoutMs", label: "连接超时（ms）", min: 1, max: 3600000 },
  {
    key: "executeTimeoutMs",
    label: "工具执行超时（ms）",
    min: 1,
    max: 3600000,
  },
  {
    key: "totalTimeoutMs",
    label: "总超时（ms）",
    min: 1,
    max: 3600000,
    help: "覆盖校验、排队、连接和执行",
  },
  {
    key: "requestsPerSecond",
    label: "每秒请求数",
    min: 0,
    max: 100000,
    help: "0 表示不限频",
  },
];

export function customCallProtectionFields(policy?: CallProtection) {
  return callProtectionFields.filter((field) => policy?.[field.key] != null);
}
