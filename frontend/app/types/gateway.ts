import type { CallProtection } from "~/types/callProtection";
export interface MCPServer {
  mcpPath: string;
  toolMode: "direct" | "search";
  toolModeVersion: number;
  publishMode: "auto" | "manual";
  publishedCatalogId: number;
  latestCatalogId: number;
  pendingCatalogId: number;
  protection?: CallProtection;
  createdAt: string;
  updatedAt: string;
  version: number;
  id: number;
  name: string;
  namespace: string;
  url: string;
  description: string;
  enabled: boolean;
  healthCheckEnabled: boolean;
  healthCheckMethod: "auto" | "ping" | "list_tools";
  healthStatus: HealthStatus;
  healthDisplayReason: string;
  lastHealthCheckedAt: string | null;
  status: "pending" | "healthy" | "error";
  lastError: string;
  lastSyncedAt: string | null;
  toolCount: number;
  hasHeaders: boolean;
  protocolVersion: string;
}
export interface MCPTool {
  version: number;
  description: string;
  id: number;
  serverId: number;
  serverName: string;
  name: string;
  gatewayName: string;
  enabled: boolean;
  available: boolean;
  definition: {
    name: string;
    description?: string;
    inputSchema: Record<string, unknown>;
    outputSchema?: Record<string, unknown>;
  };
}

export interface ToolSyncRecord {
  id: number;
  serverId: number;
  serverName: string;
  namespace: string;
  trigger: string;
  attempt: number;
  status: string;
  startedAt: string;
  finishedAt: string | null;
  durationMs: number;
  toolsBefore: number;
  toolsAfter: number;
  added: number;
  updated: number;
  removed: number;
  errorMessage: string;
}

export type HealthStatus = "unknown" | "healthy" | "degraded" | "unhealthy";
export interface ServerHealth {
  healthyIntervalSeconds: number;
  syncIntervalSeconds: number;
  serverId: number;
  observedHealthStatus: HealthStatus;
  healthStatus: HealthStatus;
  healthDisplayReason: string;
  lastCheckedAt: string | null;
  lastHealthyAt: string | null;
  durationMs: number;
  method: string;
  protocolVersion: string;
  consecutiveFailures: number;
  recoverySuccesses: number;
  recoveryThreshold: number;
  nextCheckAt: string | null;
  freshUntil: string | null;
  errorCategory: string;
  errorMessage: string;
  checkOutcome?: "success" | "failure";
  shared: boolean;
}
export interface HealthEvent {
  checkOutcome?: "success" | "failure" | "";
  id: number;
  serverId: number;
  serverName: string;
  namespace: string;
  eventType: string;
  source: string;
  fromStatus: string;
  toStatus: string;
  occurredAt: string;
  durationMs: number;
  errorCategory: string;
  errorMessage: string;
  outageDurationMs: number | null;
}
