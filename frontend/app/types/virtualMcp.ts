import type { CallProtection } from "~/types/callProtection";
export type VirtualMCPSourceMode = "all" | "selected";

/** 保存时提交的来源规则。toolNames 使用上游工具名，不是 gatewayName。 */
export interface VirtualMCPSourceInput {
  serverId: number;
  mode: VirtualMCPSourceMode;
  toolNames: string[];
}

export interface VirtualMCPInput {
  protection?: CallProtection;
  id: number;
  version?: number;
  name: string;
  slug: string;
  description: string;
  enabled: boolean;
  sources: VirtualMCPSourceInput[];
}

/** 列表行。计数由服务端在分页后补齐，只展示不参与排序/筛选。 */
export interface VirtualMCP {
  protection?: CallProtection;
  id: number;
  version: number;
  createdAt: string;
  updatedAt: string;
  name: string;
  slug: string;
  description: string;
  enabled: boolean;
  sourceCount: number;
  configuredToolCount: number;
  effectiveToolCount: number;
  invalidCount: number;
}

/** 详情里的来源工具状态。 */
export interface VirtualMCPSourceTool {
  name: string;
  gatewayName: string;
  enabled: boolean;
  available: boolean;
  exists: boolean;
}

export interface VirtualMCPSourceDetail {
  serverId: number;
  serverName: string;
  serverNamespace: string;
  serverEnabled: boolean;
  serverExists: boolean;
  mode: VirtualMCPSourceMode;
  toolCount: number;
  tools: VirtualMCPSourceTool[];
}

export interface VirtualMCPDetail extends VirtualMCP {
  invalidSourceCount: number;
  invalidToolCount: number;
  sources: VirtualMCPSourceDetail[];
}

export interface VirtualMCPOptionTool {
  name: string;
  gatewayName: string;
  enabled: boolean;
}

export interface VirtualMCPOptionServer {
  id: number;
  name: string;
  namespace: string;
  enabled: boolean;
  tools: VirtualMCPOptionTool[];
}

export interface VirtualMCPOptions {
  servers: VirtualMCPOptionServer[];
}

export interface VirtualMCPPreviewTool {
  gatewayName: string;
  serverName: string;
}

export interface VirtualMCPPreviewInvalid {
  serverId: number;
  serverName: string;
  toolName: string;
  reason: string;
}

export interface VirtualMCPPreview {
  toolCount: number;
  truncated: boolean;
  tools: VirtualMCPPreviewTool[];
  invalidSourceCount: number;
  invalidToolCount: number;
  invalid: VirtualMCPPreviewInvalid[];
  warnings: string[];
}

/** 详情页工具表行。 */
export interface VirtualMCPTool {
  id: number;
  serverId: number;
  serverName: string;
  namespace: string;
  name: string;
  gatewayName: string;
  description: string;
  enabled: boolean;
  available: boolean;
  reason: string;
}
