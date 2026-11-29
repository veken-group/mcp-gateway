import type {
  VirtualMCP,
  VirtualMCPDetail,
  VirtualMCPInput,
  VirtualMCPOptions,
  VirtualMCPPreview,
  VirtualMCPSourceInput,
  VirtualMCPTool,
} from "~/types/virtualMcp";
import { useGatewayClient } from "~/composables/useGatewayClient";

export interface VirtualMCPPreviewInput {
  id?: number;
  sources: VirtualMCPSourceInput[];
}

export const useVirtualMcpApi = () => {
  const client = useGatewayClient();
  const base = client.resource<VirtualMCP>("/virtual-mcps", "virtual-mcps");
  return {
    ...base,
    save: (input: VirtualMCPInput) =>
      input.id
        ? client.request<VirtualMCPDetail>(`/virtual-mcps/${input.id}`, "PUT", input)
        : client.request<VirtualMCPDetail>("/virtual-mcps", "POST", input),
    getById: (id: number) =>
      client.request<VirtualMCPDetail>(`/virtual-mcps/${id}`),
    options: () => client.request<VirtualMCPOptions>("/virtual-mcps/options"),
    preview: (input: VirtualMCPPreviewInput) =>
      client.request<VirtualMCPPreview>("/virtual-mcps/preview", "POST", input),
    setEnabled: (id: number, enabled: boolean) =>
      client.request<boolean>(`/virtual-mcps/${id}/enabled`, "PUT", { enabled }),
  };
};

/** 详情页工具表使用入口级工具 API：`/virtual-mcps/{id}/tools`。 */
export const useVirtualMcpToolsApi = (id: number) =>
  useGatewayClient().resource<VirtualMCPTool>(
    `/virtual-mcps/${id}/tools`,
    "virtual-mcp-tools",
  );
