import type { MCPServer, MCPTool } from "~/types/gateway";

export const useServersApi = () => ({
  ...useApi<MCPServer>("/servers"),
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
