import type { MCPServer, ServerHealth } from "~/types/gateway";

// Shared by row actions and expansion controls, including restored Nuxt context.
export function useServerActions() {
  const api = useServersApi();
  const nuxt = useNuxtApp();
  const toast = useToast();

  async function checkHealth(id: number) {
    const { data } = await nuxt.runWithContext(() => api.checkHealth(id));
    if (data.value.error) return;
    const result: ServerHealth = data.value.data;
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
    const { data } = await nuxt.runWithContext(() => api.sync(id));
    if (data.value.error) return;
    const result: MCPServer = data.value.data;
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
