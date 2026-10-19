<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    endpoint: string;
    title?: string;
    description?: string;
  }>(),
  {
    title: "统一接入地址",
    description: "使用 Streamable HTTP。远程客户端需替换为可访问的域名或 IP。",
  },
);
const toast = useToast();
const config = computed(() =>
  JSON.stringify(
    { mcpServers: { veken: { url: props.endpoint } } },
    null,
    2,
  ),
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
    `curl '${props.endpoint}'`,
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
  <div class="min-w-0 space-y-6">
    <UCard>
      <template #header>
        <h2 class="text-sm font-semibold">{{ title }}</h2>
      </template>
      <div class="flex min-w-0 items-center justify-between gap-3">
        <code class="break-all text-sm text-primary">{{ endpoint }}</code>
        <UButton
          icon="i-lucide-copy"
          color="neutral"
          variant="ghost"
          aria-label="复制 MCP 地址"
          @click="copy(endpoint)"
        />
      </div>
      <p class="mt-3 text-xs text-muted">{{ description }}</p>
    </UCard>
    <UCard>
      <template #header>
        <h2 class="text-sm font-semibold">客户端配置</h2>
      </template>
      <div class="code-heading">
        <span class="text-muted">JSON 配置示例</span>
        <UButton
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
      </p>
    </UCard>
    <UCard>
      <template #header>
        <h2 class="text-sm font-semibold">验证工具发现</h2>
      </template>
      <div class="code-heading">
        <span class="text-muted">tools/list 请求</span>
        <UButton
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
      </p>
    </UCard>
  </div>
</template>
