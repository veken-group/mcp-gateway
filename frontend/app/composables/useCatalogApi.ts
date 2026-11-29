import type { MCPServer, MCPTool, ServerHealth } from "~/types/gateway";
import { useGatewayClient } from "~/composables/useGatewayClient";

export const useServersApi = () => {
  const client = useGatewayClient();
  const base = client.resource<MCPServer>("/servers", "mcp-servers");
  return {
    ...base,
    listAll: () => client.request<MCPServer[]>("/servers"),
    createServer: (body: Record<string, unknown>) =>
      client.request<MCPServer>("/servers", "POST", body),
    updateServer: (body: Record<string, unknown>) =>
      client.request<MCPServer>("/servers", "PUT", body),
    health: (id: number) => client.request<ServerHealth>(`/servers/${id}/health`),
    checkHealth: (id: number) =>
      client.request<ServerHealth>(`/servers/${id}/health-check`, "POST", {}),
    sync: (id: number) =>
      client.request<MCPServer>(`/servers/${id}/sync`, "POST", {}),
    test: (body: Record<string, unknown>) =>
      client.request<{ toolCount: number; protocolVersion: string }>(
        "/servers/test",
        "POST",
        body,
      ),
    setEnabled: (id: number, enabled: boolean) =>
      client.request<boolean>(`/servers/${id}/enabled`, "PUT", { enabled }),
  };
};

export const useToolsApi = () => {
  const client = useGatewayClient();
  const base = client.resource<MCPTool>("/tools", "mcp-tools");
  return {
    ...base,
    setEnabled: (id: number, enabled: boolean) =>
      client.request<boolean>(`/tools/${id}/enabled`, "PUT", { enabled }),
  };
};
