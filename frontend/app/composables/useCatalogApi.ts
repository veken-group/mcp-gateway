import type { MCPServer, MCPTool, ServerHealth } from "~/types/gateway";

export const useServersApi = () => ({
  ...useApi<MCPServer>("/servers"),
  health: (id: number) => useGetFetch<ServerHealth>(`/servers/${id}/health`),
  checkHealth: (id: number) =>
    usePostFetch<ServerHealth>(`/servers/${id}/health-check`, {}),
  sync: (id: number) => usePostFetch<MCPServer>(`/servers/${id}/sync`, {}),
  test: (body: Record<string, unknown>) =>
    usePostFetch<{ toolCount: number; protocolVersion: string }>(
      "/servers/test",
      body,
    ),
  setEnabled: (id: number, enabled: boolean) =>
    usePutFetch<boolean>(`/servers/${id}/enabled`, { enabled }),
});
export const useToolsApi = () => ({
  ...useApi<MCPTool>("/tools"),
  setEnabled: (id: number, enabled: boolean) =>
    usePutFetch<boolean>(`/tools/${id}/enabled`, { enabled }),
});
