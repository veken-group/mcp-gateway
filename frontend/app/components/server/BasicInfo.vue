<script setup lang="ts">
import type { MCPServer } from "~/types/gateway";
const props = defineProps<{ server: MCPServer }>();
const syncStatus = computed(
  () =>
    ({
      healthy: { label: "已同步", color: "success" as const },
      error: { label: "同步失败", color: "error" as const },
      pending: { label: "待同步", color: "warning" as const },
    })[props.server.status],
);
const lastSynced = computed(() =>
  formatBeijingTime(props.server.lastSyncedAt, "尚未同步"),
);
</script>
<template>
  <section :aria-label="`${server.name} 的基本信息`" class="min-w-0">
    <header
      class="flex flex-wrap items-start justify-between gap-4 border-b border-default p-4 sm:p-5"
    >
      <div class="flex min-w-0 flex-1 items-start gap-3">
        <div
          class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary"
        >
          <UIcon name="i-lucide-server" class="size-5" />
        </div>
        <div class="min-w-0 space-y-1">
          <h3
            class="text-base leading-6 font-semibold text-highlighted break-words"
          >
            {{ server.name }}
          </h3>
          <p class="max-w-prose text-sm leading-6 text-muted break-words">
            {{ server.description || "暂无服务描述" }}
          </p>
        </div>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <span class="mr-1 text-xs text-muted"
          ><span class="font-medium text-default tabular-nums">{{
            server.toolCount
          }}</span>
          个工具</span
        >
        <UBadge
          :color="server.enabled ? 'success' : 'neutral'"
          variant="subtle"
          size="sm"
          >{{ server.enabled ? "启用" : "停用" }}</UBadge
        >
        <UBadge :color="syncStatus.color" variant="subtle" size="sm">{{
          syncStatus.label
        }}</UBadge>
      </div>
    </header>
    <dl
      class="grid min-w-0 grid-cols-1 gap-x-8 gap-y-6 p-4 text-sm sm:p-5 sm:grid-cols-2 xl:grid-cols-3"
    >
      <div class="min-w-0 space-y-2">
        <dt class="text-xs text-muted">命名空间</dt>
        <dd class="font-mono font-medium text-default break-all">
          {{ server.namespace }}
        </dd>
      </div>
      <div class="min-w-0 space-y-2">
        <dt class="text-xs text-muted">上游协议</dt>
        <dd class="font-mono text-default">
          {{ server.protocolVersion || "待协商" }}
        </dd>
      </div>
      <div class="min-w-0 space-y-2">
        <dt class="text-xs text-muted">上游凭证</dt>
        <dd class="text-default">
          {{ server.hasHeaders ? "已配置请求头" : "未配置" }}
        </dd>
      </div>
      <div class="min-w-0 space-y-2 sm:col-span-2">
        <dt class="text-xs text-muted">MCP 地址</dt>
        <dd class="font-mono leading-6 text-default break-all">
          {{ server.url }}
        </dd>
      </div>
      <div class="min-w-0 space-y-2">
        <dt class="text-xs text-muted">
          最近成功同步 <span class="text-dimmed">· 北京时间</span>
        </dt>
        <dd class="leading-6 text-default tabular-nums">{{ lastSynced }}</dd>
      </div>
    </dl>
    <UAlert
      v-if="server.lastError"
      title="最近同步错误"
      :description="server.lastError"
      color="error"
      variant="soft"
      class="mx-4 mb-4 sm:mx-5 sm:mb-5"
    />
  </section>
</template>
