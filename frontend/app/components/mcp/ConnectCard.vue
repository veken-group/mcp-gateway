<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    path: string;
    title?: string;
    disabled?: boolean;
    bare?: boolean;
    compact?: boolean;
  }>(),
  {
    title: "统一接入地址",
  },
);
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const request = useMonitorClient();
const {
  data: connection,
  status,
  refresh,
} = useAsyncData("mcp-connection", () =>
  request<{ baseURL: string }>("/mcp/connection"),
);
const endpoint = computed(() =>
  connection.value?.baseURL ? `${connection.value.baseURL}${props.path}` : "",
);
const example = ref("0");
const expanded = ref(false);
const codeOpen = computed({
  get: () => example.value !== "1" || expanded.value,
  set: (value) => {
    expanded.value = value;
  },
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
    `  -d '${JSON.stringify(requestBody, null, 2)}'`,
  ].join(" \\\n"),
);
</script>

<template>
  <section
    :class="bare ? 'min-w-0' : 'monitor-section-card mcp-connect-card'"
    aria-label="客户端接入配置"
  >
    <header v-if="!bare" class="monitor-section-heading">
      <h4>
        <span class="stat-icon"><UIcon name="i-lucide-plug" /></span>{{ title }}
      </h4>
      <UBadge
        label="Streamable HTTP"
        color="neutral"
        variant="soft"
        size="xs"
      />
    </header>
    <div :class="bare ? '' : 'config-card-body'">
      <ProsePre
        :code="endpoint"
        :copy="{ disabled: !endpoint }"
        :ui="{ root: 'my-0', copy: 'top-1/2 -translate-y-1/2' }"
        aria-label="MCP 接入地址"
      ><code>{{ endpoint || "—" }}</code></ProsePre>
      <UAlert
        v-if="disabled"
        title="入口已停用，客户端暂不可访问"
        color="warning"
        variant="soft"
        icon="i-lucide-circle-pause"
        class="mt-3"
      />
      <div v-if="status === 'error'" class="mt-2">
        <UButton
          label="重试读取接入地址"
          size="xs"
          variant="link"
          @click="refresh()"
        />
      </div>
    </div>
    <div :class="bare ? (compact ? 'mt-3' : 'mt-4') : 'mcp-example-body'">
      <ProseCodeCollapse
        v-model:open="codeOpen"
        name="代码"
        open-text="展开"
        close-text="收起"
        class="code-preview my-0 [&_pre]:pb-3"
        :data-expanded="codeOpen"
        :ui="{
          footer:
            example !== '1'
              ? 'hidden'
              : codeOpen
                ? 'code-preview-footer static h-10 border-x border-b border-muted bg-muted'
                : undefined,
        }"
      >
        <ProseCodeGroup v-model="example" :ui="{ root: 'my-0' }">
          <McpCodeBlock
            filename="客户端配置"
            icon="i-lucide-braces"
            :code="endpoint ? config : '—'"
            language="json"
            :disabled="!endpoint"
          />
          <McpCodeBlock
            filename="curl"
            icon="i-lucide-terminal"
            :code="endpoint ? discover : '—'"
            language="shell"
            :disabled="!endpoint"
          />
        </ProseCodeGroup>
      </ProseCodeCollapse>
    </div>
  </section>
</template>
