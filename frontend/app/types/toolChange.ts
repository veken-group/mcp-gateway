export interface FieldChange {
  path: string;
  kind: "added" | "modified" | "removed";
  before?: unknown;
  after?: unknown;
}
export interface ToolChange {
  name: string;
  kind: "added" | "modified" | "removed";
  before?: Record<string, unknown>;
  after?: Record<string, unknown>;
  fields: FieldChange[];
}
export interface ToolCatalogRevision {
  id: number;
  serverId: number;
  serverName: string;
  namespace: string;
  syncRecordId: number;
  detectedAt: string;
  publishedAt: string | null;
  status: "pending" | "published" | "superseded";
  baseline: boolean;
  added: number;
  updated: number;
  removed: number;
  notificationStatus: string;
  notificationAttempts: number;
  notificationError: string;
}
export interface ToolChangeDetail extends ToolCatalogRevision {
  changes: ToolChange[];
  publishChanges: ToolChange[];
  currentChanges: ToolChange[];
  canPublish: boolean;
}
