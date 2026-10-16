export interface MCPServer {
  createdAt: string;
  updatedAt: string;
  version: number;
  id: number;
  name: string;
  namespace: string;
  url: string;
  description: string;
  enabled: boolean;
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
