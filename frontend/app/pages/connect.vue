<script setup lang="ts">
import type { VirtualMCP } from "~/types/virtualMcp";

const toast = useToast();
const origin = ref("http://127.0.0.1:18080");
const endpoint = ref("http://127.0.0.1:18080/mcp");
const virtualMcps = ref<VirtualMCP[]>([]);
const loadingVirtualMcps = ref(true);
onMounted(() => {
  origin.value = location.origin;
  endpoint.value = `${origin.value}/mcp`;
});
function virtualEndpoint(slug: string) {
  return `${origin.value}/mcp/${slug}`;
}
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.add({ title: "已复制", color: "success" });
  } catch {
    toast.add({ title: "复制失败，请手动复制", color: "error" });
  }
}
onMounted(async () => {
  try {
    const { data } = await useVirtualMcpApi().list({
      pagination: { pageNum: 0, pageSize: 0 },
    });
    if (!data.value.error)
      virtualMcps.value = (data.value.data?.list || []).filter(
        (entry) => entry.enabled,
      );
  } catch {
    // 接入指南不因入口列表加载失败而不可用。
  } finally {
    loadingVirtualMcps.value = false;
  }
});
</script>

<template>
  <GatewayPage
    title="接入指南"
    icon="i-lucide-plug-zap"
    description="统一入口暴露所有已启用的工具；虚拟 MCP 入口按业务场景组合工具，二者都通过 Streamable HTTP 接入。"
  >
    <div class="grid min-w-0 gap-6 xl:grid-cols-[minmax(0,1fr)_320px]">
      <div class="min-w-0 space-y-6">
        <McpConnectCard :endpoint="endpoint" />
      </div>
      <div class="min-w-0 space-y-4">
        <UCard>
          <template #header>
            <h2 class="flex items-center gap-2 text-sm font-semibold">
              <UIcon name="i-lucide-boxes" class="text-primary" />虚拟 MCP 入口
            </h2>
          </template>
          <p class="text-sm text-muted">
            按业务场景组合工具后的独立入口，客户端只会看到入口内的工具。
          </p>
          <p v-if="loadingVirtualMcps" class="mt-4 text-sm text-muted">
            加载中…
          </p>
          <p v-else-if="!virtualMcps.length" class="mt-4 text-sm text-muted">
            暂无启用的虚拟 MCP 入口。
          </p>
          <ul v-else class="mt-4 space-y-3">
            <li
              v-for="entry in virtualMcps"
              :key="entry.id"
              class="min-w-0 rounded-md border border-default p-3"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="truncate text-sm font-medium">{{ entry.name }}</span>
                <span class="shrink-0 text-xs text-muted"
                  >{{ entry.effectiveToolCount }} 个工具</span
                >
              </div>
              <div class="mt-2 flex min-w-0 items-center justify-between gap-2">
                <code class="break-all text-xs text-primary">{{
                  virtualEndpoint(entry.slug)
                }}</code>
                <UButton
                  icon="i-lucide-copy"
                  color="neutral"
                  variant="ghost"
                  size="xs"
                  :aria-label="`复制 ${entry.name} 入口地址`"
                  @click="copy(virtualEndpoint(entry.slug))"
                />
              </div>
            </li>
          </ul>
          <template #footer>
            <UButton
              to="/virtual-mcps"
              color="neutral"
              variant="outline"
              icon="i-lucide-boxes"
              >管理虚拟 MCP</UButton
            >
          </template>
        </UCard>
        <UCard>
          <template #header>
            <h2 class="flex items-center gap-2 text-sm font-semibold">
              <UIcon
                name="i-lucide-flask-conical"
                class="text-primary"
              />演示服务
            </h2>
          </template>
          <p class="text-sm text-muted">
            本地开发同时启动演示 Server，提供 echo 和 add 两个工具。
          </p>
          <dl class="mt-4 space-y-3 text-sm">
            <div>
              <dt class="text-xs text-muted">服务名称</dt>
              <dd class="mt-1">演示服务</dd>
            </div>
            <div>
              <dt class="text-xs text-muted">命名空间</dt>
              <dd class="mt-1 font-mono text-xs">demo</dd>
            </div>
            <div>
              <dt class="text-xs text-muted">MCP 地址</dt>
              <dd class="mt-1 break-all font-mono text-xs">
                http://127.0.0.1:9090/mcp
              </dd>
            </div>
          </dl>
          <template #footer>
            <UButton
              to="/servers"
              color="neutral"
              variant="outline"
              icon="i-lucide-server"
              >前往 MCP Server</UButton
            >
          </template>
        </UCard>
        <UAlert
          color="neutral"
          variant="subtle"
          icon="i-lucide-info"
          title="当前访问方式"
          description="本版未启用认证，所有接入者均可使用已启用的工具。"
        />
      </div>
    </div>
  </GatewayPage>
</template>
