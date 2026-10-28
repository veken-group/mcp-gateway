<script setup lang="ts">
import { useToolTestCatalog } from "~/composables/toolTest/useToolTestCatalog";
const {
  entry,
  entryItems,
  selectedEntry,
  selected,
  search,
  page,
  error,
  busy,
  loading,
  filtered,
  virtualMcpId,
  refresh,
} = useToolTestCatalog();
</script>
<template>
  <GatewayPage title="工具测试台" flush>
    <template #actions>
      <UTooltip text="刷新目录"
        ><UButton
          icon="i-lucide-refresh-cw"
          aria-label="刷新目录"
          color="neutral"
          variant="ghost"
          size="sm"
          :loading="loading"
          :disabled="busy"
          @click="refresh"
      /></UTooltip>
    </template>
    <UAlert
      v-if="error"
      :title="error"
      color="error"
      variant="soft"
      class="rounded-none"
    />
    <div class="flex min-h-0 flex-1 flex-col md:flex-row">
      <aside
        class="flex shrink-0 flex-col border-b border-default md:w-72 md:border-r md:border-b-0"
      >
        <div class="h-14 shrink-0 border-b border-default">
          <div class="h-full w-full">
            <USelectMenu
              v-model="entry"
              value-key="value"
              :items="entryItems"
              :icon="selectedEntry?.icon"
              :disabled="busy || loading"
              placeholder="选择 MCP 入口"
              :search-input="{ placeholder: '搜索 Server 或虚拟 MCP…' }"
              aria-label="选择 MCP 入口"
              variant="ghost"
              class="h-full w-full"
              :ui="{
                base: 'h-full rounded-none ps-10 pe-10 text-highlighted hover:bg-elevated/60',
                leading: 'start-0 ps-4',
                trailing: 'end-0 pe-4',
                leadingIcon: 'size-4',
                trailingIcon: 'size-4',
                content: 'w-88 max-w-[calc(100vw-2rem)] max-h-96',
                itemLabel: 'truncate',
              }"
            >
              <span class="min-w-0 flex-1 truncate text-left">{{
                selectedEntry?.label || "选择 MCP 入口"
              }}</span>
              <UBadge
                v-if="selectedEntry && !selectedEntry.enabled"
                label="停用"
                color="neutral"
                variant="subtle"
                size="xs"
              />
              <template #item-trailing="{ item }"
                ><span
                  v-if="
                    item &&
                    typeof item === 'object' &&
                    'enabled' in item &&
                    !item.enabled
                  "
                  class="text-xs text-muted"
                  >停用</span
                ></template
              >
            </USelectMenu>
          </div>
        </div>
        <div
          class="flex h-9 shrink-0 items-center border-b border-default px-3"
        >
          <UInput
            v-model="search"
            icon="i-lucide-search"
            placeholder="搜索工具…"
            aria-label="搜索测试工具"
            size="sm"
            variant="none"
            class="w-full"
            :ui="{ base: 'pe-10', leadingIcon: 'size-4' }"
          >
            <template #trailing
              ><span class="text-xs tabular-nums text-muted">{{
                filtered.length
              }}</span></template
            >
          </UInput>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto p-2">
          <USkeleton v-if="loading" class="h-24" />
          <UButton
            v-for="tool in filtered.slice((page - 1) * 12, page * 12)"
            v-else
            :key="tool.id"
            block
            color="neutral"
            :variant="selected?.id === tool.id ? 'soft' : 'ghost'"
            :disabled="busy"
            :aria-pressed="selected?.id === tool.id"
            class="mb-1 justify-start px-3 py-2.5 text-left"
            @click="selected = tool"
          >
            <template #leading
              ><UIcon name="i-lucide-wrench" class="size-4 shrink-0 text-muted"
            /></template>
            <span class="min-w-0 flex-1"
              ><span class="block truncate text-sm font-medium">{{
                tool.name
              }}</span
              ><span class="block truncate text-xs font-normal text-muted">{{
                tool.serverName
              }}</span></span
            >
            <UIcon
              v-if="!tool.available"
              name="i-lucide-circle-pause"
              class="size-3.5 text-muted"
            />
          </UButton>
          <UEmpty
            v-if="!loading && !filtered.length"
            title="暂无工具"
            icon="i-lucide-search"
            variant="naked"
            size="sm"
          />
        </div>
        <UPagination
          v-if="filtered.length > 12"
          v-model:page="page"
          :total="filtered.length"
          :items-per-page="12"
          :sibling-count="0"
          :show-edges="false"
          size="xs"
          class="flex h-(--ui-footer-height) shrink-0 items-center justify-center shadow-[0_-1px_0_var(--ui-border)] px-3"
        />
      </aside>
      <section class="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto">
        <template v-if="selected">
          <header
            class="flex h-14 shrink-0 flex-col justify-center border-b border-default px-5"
          >
            <h2 class="truncate text-sm font-semibold leading-5">
              {{ selected.name }}
            </h2>
            <ToolDescriptionPreview
              class="mt-0.5"
              :description="selected.definition.description"
            />
          </header>
          <ToolTestPanel
            :key="`${entry}:${selected.serverId}:${selected.name}`"
            :target="selected"
            :virtual-mcp-id="virtualMcpId"
            @busy="busy = $event"
          />
        </template>
        <UEmpty
          v-else
          icon="i-lucide-flask-conical"
          title="选择一个工具"
          description="从左侧目录选择工具，开始测试。"
          variant="naked"
          class="min-h-80 flex-1"
        />
      </section>
    </div>
  </GatewayPage>
</template>
