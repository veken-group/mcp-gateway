<script setup lang="ts">
const toast = useToast();
const endpoint = ref("http://127.0.0.1:18080/mcp");
onMounted(() => {
  endpoint.value = `${location.origin}/mcp`;
});
const config = computed(() =>
  JSON.stringify({ mcpServers: { veken: { url: endpoint.value } } }, null, 2),
);
const requestBody = {
  jsonrpc: "2.0",
  id: 1,
  method: "tools/list",
  params: {
    _meta: {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
    },
  },
};
const discover = computed(() =>
  [
    `curl '${endpoint.value}'`,
    "  -H 'Content-Type: application/json'",
    "  -H 'Accept: application/json, text/event-stream'",
    "  -H 'MCP-Protocol-Version: 2026-07-28'",
    "  -H 'Mcp-Method: tools/list'",
    `  -d '${JSON.stringify(requestBody)}'`,
  ].join(" \\\n"),
);
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value);
    toast.add({ title: "已复制", color: "success" });
  } catch {
    toast.add({ title: "复制失败，请手动复制", color: "error" });
  }
}
</script>

<template>
  <GatewayPage
    title="接入指南"
    icon="i-lucide-plug-zap"
    description="AI 客户端只需配置一个 MCP 地址，即可使用所有已启用的工具。"
  >
    <div class="grid min-w-0 gap-6 xl:grid-cols-[minmax(0,1fr)_320px]">
      <div class="min-w-0 space-y-6">
        <UCard
          ><template #header
            ><h2 class="text-sm font-semibold">统一接入地址</h2></template
          >
          <div class="flex min-w-0 items-center justify-between gap-3">
            <code class="break-all text-sm text-primary">{{ endpoint }}</code
            ><UButton
              icon="i-lucide-copy"
              color="neutral"
              variant="ghost"
              aria-label="复制网关地址"
              @click="copy(endpoint)"
            />
          </div>
          <p class="mt-3 text-xs text-muted">
            使用 Streamable HTTP。远程客户端需替换为可访问的域名或 IP。
          </p></UCard
        >
        <UCard
          ><template #header
            ><h2 class="text-sm font-semibold">客户端配置</h2></template
          >
          <div class="code-heading">
            <span class="text-muted">JSON 配置示例</span
            ><UButton
              icon="i-lucide-copy"
              color="neutral"
              variant="ghost"
              aria-label="复制客户端配置"
              @click="copy(config)"
            />
          </div>
          <pre class="schema-code">{{ config }}</pre>
          <p class="mt-3 text-xs text-muted">
            客户端需支持 MCP 2026-07-28，配置字段以客户端文档为准。上游
            Streamable HTTP 服务自动协商 2026-07-28、2025-11-25、2025-06-18 或
            2025-03-26。
          </p></UCard
        >
        <UCard
          ><template #header
            ><h2 class="text-sm font-semibold">验证工具发现</h2></template
          >
          <div class="code-heading">
            <span class="text-muted">tools/list 请求</span
            ><UButton
              icon="i-lucide-copy"
              color="neutral"
              variant="ghost"
              aria-label="复制发现工具请求"
              @click="copy(discover)"
            />
          </div>
          <pre class="schema-code">{{ discover }}</pre>
          <p class="mt-3 text-xs text-muted">
            工具名称包含来源命名空间，例如 demo__echo。
          </p></UCard
        >
      </div>
      <div class="min-w-0 space-y-4">
        <UCard
          ><template #header
            ><h2 class="flex items-center gap-2 text-sm font-semibold">
              <UIcon
                name="i-lucide-flask-conical"
                class="text-primary"
              />演示服务
            </h2></template
          >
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
          <template #footer
            ><UButton
              to="/servers"
              color="neutral"
              variant="outline"
              icon="i-lucide-server"
              >前往 MCP Server</UButton
            ></template
          ></UCard
        >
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
