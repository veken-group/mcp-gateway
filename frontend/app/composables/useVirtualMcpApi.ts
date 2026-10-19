import type {
  VirtualMCP,
  VirtualMCPDetail,
  VirtualMCPInput,
  VirtualMCPOptions,
  VirtualMCPPreview,
  VirtualMCPSourceInput,
  VirtualMCPTool,
} from "~/types/virtualMcp";

export interface VirtualMCPPreviewInput {
  id?: number;
  sources: VirtualMCPSourceInput[];
}

export const useVirtualMcpApi = () => ({
  ...useApi<VirtualMCP>("/virtual-mcps"),
  save: (input: VirtualMCPInput) =>
    input.id
      ? usePutFetch<VirtualMCPDetail>(`/virtual-mcps/${input.id}`, input)
      : usePostFetch<VirtualMCPDetail>("/virtual-mcps", input),
  // 详情比列表行多了来源与失效明细，覆盖 useApi 的 getById 以保留类型。
  getById: (id: number) => useGetFetch<VirtualMCPDetail>(`/virtual-mcps/${id}`),
  options: () => useGetFetch<VirtualMCPOptions>("/virtual-mcps/options"),
  preview: (input: VirtualMCPPreviewInput) =>
    usePostFetch<VirtualMCPPreview>("/virtual-mcps/preview", input),
  setEnabled: (id: number, enabled: boolean) =>
    usePutFetch<boolean>(`/virtual-mcps/${id}/enabled`, { enabled }),
});

/** 详情页工具表使用入口级工具 API：`/virtual-mcps/{id}/tools`。 */
export const useVirtualMcpToolsApi = (id: number) =>
  useApi<VirtualMCPTool>(`/virtual-mcps/${id}/tools`);
