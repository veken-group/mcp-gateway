export interface AnalysisQuery {
  from: string;
  to: string;
  serverIds: number[];
  toolName: string;
  bucketSeconds: number;
  compare: boolean;
}
export interface CallStats {
  rejected: number;
  queueAvgMs: number | null;
  total: number;
  success: number;
  failed: number;
  running: number;
  cancelled: number;
  interrupted: number;
  inputRequired: number;
  successRate: number | null;
  latencySamples: number;
  avgMs: number | null;
  p50Ms: number | null;
  p90Ms: number | null;
  p95Ms: number | null;
  p99Ms: number | null;
  connectAvgMs: number | null;
  executeAvgMs: number | null;
}
export interface CallGroup extends CallStats {
  key: string;
  serverId: number;
  serverName: string;
  toolName: string;
}
export interface CallPoint extends CallStats {
  at: string;
  until: string;
}
export interface NamedCount {
  name: string;
  count: number;
}
export interface ProbeStats {
  samples: number;
  success: number;
  failed: number;
  successRate: number | null;
  avgMs: number | null;
  legacyEvents: number;
}
export interface HealthServer extends ProbeStats {
  serverId: number;
  serverName: string;
  currentStatus: string;
  currentReason: string;
  outageMs: number;
  outages: number;
}
export interface Outage {
  serverId: number;
  serverName: string;
  startedAt: string;
  endedAt: string | null;
  endReason: string;
  windowDurationMs: number;
}
export interface HealthAnalysis extends ProbeStats {
  current: Record<string, number>;
  servers: HealthServer[];
  trend: (ProbeStats & { at: string; until: string })[];
  outages: Outage[];
  outageCount: number;
  outageMs: number;
  recoveries: number;
  mttrMs: number | null;
  sources: NamedCount[];
}
export interface SyncStats {
  total: number;
  success: number;
  failed: number;
  running: number;
  successRate: number | null;
  avgMs: number | null;
  added: number;
  updated: number;
  removed: number;
}
export interface SyncAnalysis extends SyncStats {
  trend: (SyncStats & { at: string; until: string })[];
  sources: NamedCount[];
}
export interface AnalysisPeriod {
  errorTrend: {
    at: string;
    status: string;
    errorType: string;
    count: number;
  }[];
  hourly: NamedCount[];
  from: string;
  to: string;
  calls: CallStats;
  trend: CallPoint[];
  servers: CallGroup[];
  tools: CallGroup[];
  errors: { status: string; errorType: string; count: number }[];
  latency: {
    label: string;
    minMs: number;
    maxMs: number | null;
    count: number;
  }[];
  health: HealthAnalysis;
  sync: SyncAnalysis;
}
export interface AnalysisResult {
  generatedAt: string;
  query: AnalysisQuery;
  coverage: {
    callsSince: string | null;
    healthSince: string | null;
    syncSince: string | null;
    probeSamplesSince: string | null;
  };
  current: AnalysisPeriod;
  previous: AnalysisPeriod | null;
}
export interface AnalysisOptions {
  servers: { id: number; name: string; deleted: boolean }[];
  tools: { name: string; serverId: number }[];
}
