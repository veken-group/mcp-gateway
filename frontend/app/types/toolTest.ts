import type { MCPTool } from "~/types/gateway";
import type { ToolCall } from "~/types/toolCall";
export type TestToolTarget = Pick<MCPTool, "serverId" | "name" | "gatewayName">;
export interface ToolTestOutput {
  result: Record<string, unknown> | null;
  error?: string;
  call: ToolCall;
}
