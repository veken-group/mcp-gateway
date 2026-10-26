<script setup lang="ts">
import type { VirtualMCP, VirtualMCPDetail } from "~/types/virtualMcp";
defineProps<{ virtualMcp: VirtualMCP; detail?: VirtualMCPDetail }>();
</script>
<template>
  <section class="monitor-section-card" aria-label="虚拟 MCP 配置">
    <header class="monitor-section-heading">
      <h4>
        <span class="stat-icon"><UIcon name="i-lucide-boxes" /></span>入口配置
      </h4>
      <UBadge
        :label="virtualMcp.enabled ? '已启用' : '已停用'"
        :color="virtualMcp.enabled ? 'success' : 'neutral'"
        variant="soft"
        size="xs"
      />
    </header>
    <div class="config-card-body">
      <div class="config-identity">
        <strong>{{ virtualMcp.name }}</strong
        ><span>{{ virtualMcp.slug }}</span>
      </div>
      <p v-if="virtualMcp.description" class="config-description">
        {{ virtualMcp.description }}
      </p>
      <dl class="config-fields config-entry-counts">
        <div>
          <dt>来源</dt>
          <dd>{{ virtualMcp.sourceCount }}</dd>
        </div>
        <div>
          <dt>有效工具</dt>
          <dd>{{ virtualMcp.effectiveToolCount }}</dd>
        </div>
        <div>
          <dt>失效引用</dt>
          <dd :class="{ 'text-warning!': virtualMcp.invalidCount > 0 }">
            {{ virtualMcp.invalidCount }}
          </dd>
        </div>
      </dl>
      <UAlert
        v-if="detail?.invalidSourceCount || detail?.invalidToolCount"
        :title="`${detail?.invalidSourceCount || 0} 个来源、${detail?.invalidToolCount || 0} 个工具引用失效`"
        description="请在编辑入口时检查来源配置。"
        color="warning"
        variant="soft"
        icon="i-lucide-triangle-alert"
        class="mt-3"
      />
    </div>
    <details v-if="detail" class="config-source-disclosure">
      <summary>
        来源映射<UIcon name="i-lucide-chevron-down" class="size-3.5" />
      </summary>
      <div
        v-for="source in detail.sources"
        :key="source.serverId"
        class="config-source-row"
      >
        <div class="flex min-w-0 items-center gap-2">
          <span class="truncate text-xs font-medium">{{
            source.serverName || `Server #${source.serverId}`
          }}</span
          ><UBadge
            v-if="!source.serverExists || !source.serverEnabled"
            :label="!source.serverExists ? '来源已删除' : '来源已停用'"
            color="warning"
            variant="soft"
            size="xs"
          />
        </div>
        <div
          class="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-muted"
        >
          <span>{{ source.serverNamespace }}</span
          ><span>{{ source.mode === "all" ? "全部工具" : "指定工具" }}</span
          ><span>{{ source.toolCount }} 项</span>
        </div>
        <div v-if="source.mode === 'selected'" class="config-source-tools">
          <UBadge
            v-for="tool in source.tools"
            :key="tool.name"
            :label="tool.name"
            :color="tool.exists && tool.available ? 'neutral' : 'warning'"
            variant="soft"
            size="xs"
          />
        </div>
      </div>
    </details>
  </section>
</template>
