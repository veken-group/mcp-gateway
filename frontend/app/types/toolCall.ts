export interface ToolCall {
  id: number;
  callId: string;
  serverId: number;
  serverName: string;
  namespace: string;
  // 入口快照：统一入口的 virtualMcpId 为 0，虚拟入口保留当时的 id/名称/slug。
  virtualMcpId: number;
  virtualMcpName: string;
  virtualMcpSlug: string;
  gatewayToolName: string;
  upstreamToolName: string;
  startedAt: string;
  finishedAt: string | null;
  durationMs: number;
  connectDurationMs: number;
  executeDurationMs: number;
  status: string;
  phase: string;
  errorType: string;
  errorSummary: string;
  errorCode: number;
  outcomeKnown: boolean;
  traceId: string;
  spanId: string;
  parentSpanId: string;
  traceSampled: boolean;
  userAgent: string;
  arguments: string;
  result: string;
  argumentsCaptured: boolean;
  resultCaptured: boolean;
  argumentsTruncated: boolean;
  resultTruncated: boolean;
}
