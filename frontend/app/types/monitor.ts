import type { CallStats } from "./analysis";
import type { CallProtectionPolicy } from "./callProtection";
export interface RuntimeSource {
  serverId: number;
  name: string;
  enabled: boolean;
  healthStatus: string;
  healthDisplayReason: string;
  lastHealthCheckedAt: string | null;
  syncStatus: string;
  lastSyncedAt: string | null;
  circuit: string;
  retryAt: string | null;
  active: number;
  queued: number;
  policy: CallProtectionPolicy;
}
export interface RuntimeSnapshot {
  generatedAt: string;
  processStartedAt: string;
  active: number;
  queued: number;
  total: number;
  policy: CallProtectionPolicy;
  sources: RuntimeSource[];
}
export interface RuntimeEvent {
  key: string;
  kind: string;
  serverId: number;
  serverName: string;
  occurredAt: string;
  endedAt: string | null;
  status: string;
  errorType: string;
  summary: string;
  callId: string;
  recordId: number;
  durationMs: number;
  details: string;
  startedAt: string | null;
}
export interface EventPage {
  generatedAt: string;
  items: RuntimeEvent[];
  total: number;
  trend: { at: string; kind: string; count: number }[];
  intervals: RuntimeEvent[];
  intervalsTruncated: boolean;
}

export interface MonitorCallSummary {
  allTime: CallStats;
  selected: CallStats;
}

export interface MonitorToolSummary {
  toolName: string;
  serverId: number;
  current: boolean;
  total: number;
  successRate: number | null;
  failed: number;
  rejected: number;
  p95Ms: number | null;
}
