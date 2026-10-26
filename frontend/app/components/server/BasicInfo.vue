<script setup lang="ts">
import type { MCPServer } from "~/types/gateway";
defineProps<{ server: MCPServer }>();

const methods: Record<string, string> = {
  auto: "自动",
  ping: "Ping",
  list_tools: "工具列表",
};
</script>
<template>
  <div class="monitor-config-layout">
    <section class="monitor-section-card" aria-label="上游服务配置">
      <header class="monitor-section-heading">
        <h4>
          <span class="stat-icon"><UIcon name="i-lucide-server" /></span
          >上游服务
        </h4>
        <UBadge
          :label="server.enabled ? '已启用' : '已停用'"
          :color="server.enabled ? 'success' : 'neutral'"
          variant="soft"
          size="xs"
        />
      </header>
      <div class="config-card-body">
        <div class="config-identity">
          <strong>{{ server.name }}</strong
          ><span>{{ server.namespace }}</span>
        </div>
        <p v-if="server.description" class="config-description">
          {{ server.description }}
        </p>
        <dl class="config-fields">
          <div class="config-field-wide">
            <dt>上游地址</dt>
            <dd><DetailCopyValue :value="server.url" label="上游地址" /></dd>
          </div>
          <div>
            <dt>上游协议</dt>
            <dd>{{ server.protocolVersion || "待协商" }}</dd>
          </div>
          <div>
            <dt>请求凭证</dt>
            <dd>{{ server.hasHeaders ? "已配置请求头" : "无请求头" }}</dd>
          </div>
          <div>
            <dt>健康检查</dt>
            <dd>
              {{
                server.healthDisplayReason === "monitor_paused"
                  ? "监测暂停"
                  : server.healthCheckEnabled
                    ? "已开启"
                    : "已关闭"
              }}
            </dd>
          </div>
          <div>
            <dt>检查方式</dt>
            <dd>
              {{
                methods[server.healthCheckMethod] || server.healthCheckMethod
              }}
            </dd>
          </div>
        </dl>
        <UAlert
          v-if="server.lastError"
          title="最近同步失败"
          :description="server.lastError"
          icon="i-lucide-triangle-alert"
          color="warning"
          variant="soft"
          class="mt-3"
        />
      </div>
    </section>
    <McpConnectCard path="/mcp" title="客户端接入" />
  </div>
</template>
