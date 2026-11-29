import type { MCPServer, ServerHealth } from "~/types/gateway";

// Shared by row actions and expansion controls, including restored Nuxt context.
export function useServerActions() {
  const api = useServersApi();
  const toast = useToast();

  async function checkHealth(id: number) {
    const result: ServerHealth = await api.checkHealth(id);
    toast.add({
      title:
        result.checkOutcome === "failure" ? "健康检查未通过" : "健康检查完成",
      description:
        result.errorMessage ||
        healthStatusLabel(result.healthStatus, result.healthDisplayReason),
      color: result.checkOutcome === "failure" ? "warning" : "success",
    });
  }

  async function syncTools(id: number) {
    const result: MCPServer = await api.sync(id);
    toast.add({
      title: result.status === "error" ? "同步失败" : "工具同步完成",
      description:
        result.status === "error"
          ? result.lastError
          : result.pendingCatalogId
            ? `发现工具变更，目录 #${result.pendingCatalogId} 待手动发布`
            : `已同步 ${result.toolCount} 个工具`,
      color: result.status === "error" ? "error" : "success",
    });
  }

  return { checkHealth, syncTools };
}
