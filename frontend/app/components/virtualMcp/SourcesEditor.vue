<script setup lang="ts">
import type { TreeItem } from "@nuxt/ui";
import type {
  VirtualMCPOptionServer,
  VirtualMCPSourceDetail,
  VirtualMCPSourceInput,
} from "~/types/virtualMcp";

const sources = defineModel<VirtualMCPSourceInput[]>({ required: true });
const props = defineProps<{
  servers: VirtualMCPOptionServer[];
  existing: VirtualMCPSourceDetail[];
}>();
const activeId = ref<number>();
const toolSearch = ref("");
const catalog = computed(() => {
  const rows = props.servers.map((server) => ({ ...server, exists: true }));
  for (const old of props.existing) {
    if (!rows.some((server) => server.id === old.serverId))
      rows.push({
        id: old.serverId,
        name:
          old.serverName || old.serverNamespace || `Server #${old.serverId}`,
        namespace: old.serverNamespace,
        enabled: false,
        exists: false,
        tools: [],
      });
  }
  return rows;
});
const serverItems = computed(() =>
  catalog.value.map((server) => ({
    label:
      server.name +
      (!server.exists ? "（已删除）" : !server.enabled ? "（已停用）" : ""),
    value: server.id,
    disabled:
      !selectedIds.value.has(server.id) &&
      (!server.exists || sources.value.length >= 50),
  })),
);
const activeServer = computed(() =>
  catalog.value.find((server) => server.id === activeId.value),
);
const activeSource = computed(() =>
  sources.value.find((source) => source.serverId === activeId.value),
);
const selectedIds = computed(
  () => new Set(sources.value.map((source) => source.serverId)),
);
watch(
  catalog,
  (rows) => {
    if (!rows.some((server) => server.id === activeId.value))
      activeId.value = sources.value[0]?.serverId;
  },
  { immediate: true },
);
watch(activeId, () => {
  toolSearch.value = "";
});

function toggleSource(serverId: number, included: boolean) {
  if (included) {
    if (!selectedIds.value.has(serverId) && sources.value.length < 50)
      sources.value = [
        ...sources.value,
        { serverId, mode: "selected", toolNames: [] },
      ];
    activeId.value = serverId;
  } else {
    sources.value = sources.value.filter(
      (source) => source.serverId !== serverId,
    );
    if (activeId.value === serverId)
      activeId.value = sources.value[0]?.serverId;
  }
}
function chooseServer(value: unknown) {
  const id = Number(value);
  if (catalog.value.some((server) => server.id === id)) toggleSource(id, true);
}

const allTools = computed(() => {
  if (!activeServer.value) return [];
  const tools = activeServer.value.tools.map((tool) => ({
    ...tool,
    exists: true,
  }));
  const existingNames = new Set(tools.map((tool) => tool.name));
  for (const name of activeSource.value?.toolNames ?? []) {
    if (!existingNames.has(name))
      tools.push({ name, gatewayName: name, enabled: false, exists: false });
  }
  return tools;
});
const filteredTools = computed(() => {
  const term = toolSearch.value.trim().toLowerCase();
  return allTools.value.filter((tool) =>
    tool.name.toLowerCase().includes(term),
  );
});
function treeItem(tool: (typeof allTools.value)[number]): TreeItem {
  const status = !tool.exists
    ? "（已失效）"
    : !tool.enabled
      ? "（已停用）"
      : "";
  return { label: tool.name + status, value: tool.name };
}
const sourceItems = computed(() => filteredTools.value.map(treeItem));
const targetItems = computed(() => {
  const names = new Set(activeSource.value?.toolNames ?? []);
  return allTools.value.filter((tool) => names.has(tool.name)).map(treeItem);
});
function updateSelection(items: TreeItem[]) {
  const source = activeSource.value;
  if (!source) return;
  // Filtering must never remove selections that are outside the search results.
  const visible = new Set(filteredTools.value.map((tool) => tool.name));
  source.toolNames = [
    ...new Set([
      ...source.toolNames.filter((name) => !visible.has(name)),
      ...items.map((item) => String(item.value)),
    ]),
  ];
}
function removeTool(name: string) {
  if (!activeSource.value) return;
  activeSource.value.toolNames = activeSource.value.toolNames.filter(
    (tool) => tool !== name,
  );
}
function selectAll() {
  if (!activeSource.value) return;
  activeSource.value.toolNames = allTools.value.map((tool) => tool.name);
}
function invertSelection() {
  if (!activeSource.value) return;
  const selected = new Set(activeSource.value.toolNames);
  activeSource.value.toolNames = allTools.value
    .filter((tool) => tool.exists && !selected.has(tool.name))
    .map((tool) => tool.name);
}
</script>

<template>
  <section aria-label="工具来源" class="space-y-3">
    <div class="flex items-center justify-between gap-3">
      <h3 class="text-sm font-semibold text-highlighted">工具来源</h3>
      <USelectMenu
        :key="`${sources.length}-${activeId}`"
        :items="serverItems"
        value-key="value"
        placeholder="添加 Server"
        aria-label="添加 MCP Server"
        icon="i-lucide-plus"
        variant="soft"
        size="sm"
        class="w-40"
        @update:model-value="chooseServer"
      />
    </div>
    <div
      v-if="sources.length"
      class="flex flex-wrap gap-1.5"
      aria-label="已添加的 Server"
    >
      <div
        v-for="source in sources"
        :key="source.serverId"
        class="inline-flex min-w-0 max-w-full items-center rounded-md"
        :class="activeId === source.serverId ? 'bg-primary/10' : 'bg-muted/50'"
      >
        <button
          type="button"
          class="flex min-w-0 items-center gap-1.5 px-2.5 py-1.5 text-xs focus-visible:outline-primary"
          :class="
            activeId === source.serverId
              ? 'font-medium text-primary'
              : 'text-muted'
          "
          :aria-pressed="activeId === source.serverId"
          @click="activeId = source.serverId"
        >
          <span class="truncate">{{
            catalog.find((server) => server.id === source.serverId)?.name
          }}</span>
          <UBadge
            :label="String(source.toolNames.length)"
            :color="activeId === source.serverId ? 'primary' : 'neutral'"
            variant="subtle"
            size="xs"
            class="shrink-0 tabular-nums"
          />
        </button>
        <UButton
          icon="i-lucide-x"
          variant="ghost"
          color="neutral"
          size="xs"
          class="mr-1 text-dimmed hover:bg-transparent hover:text-muted"
          :ui="{ leadingIcon: 'size-3.5' }"
          :aria-label="`移除来源 ${catalog.find((server) => server.id === source.serverId)?.name}`"
          @click="toggleSource(source.serverId, false)"
        />
      </div>
    </div>
    <template v-if="activeServer && activeSource">
      <p
        v-if="!activeServer.exists || !activeServer.enabled"
        class="flex items-start gap-2 text-xs text-warning"
      >
        <UIcon name="i-lucide-triangle-alert" class="size-4 shrink-0" />
        {{
          !activeServer.exists
            ? "来源已删除，已选配置会保留，但不提供工具。"
            : "来源已停用，重新启用后工具会恢复。"
        }}
      </p>
      <div class="overflow-hidden rounded-lg border border-default">
        <div
          class="flex flex-wrap items-center gap-2 border-b border-default p-2"
        >
          <UInput
            v-model="toolSearch"
            icon="i-lucide-search"
            placeholder="搜索工具"
            aria-label="搜索工具名称"
            variant="none"
            size="sm"
            class="min-w-28 flex-1"
          />
          <div
            class="flex shrink-0 items-center"
            role="group"
            aria-label="当前 Server 的全部工具操作"
          >
            <UButton
              label="全选"
              variant="ghost"
              color="neutral"
              size="xs"
              :disabled="!allTools.length"
              @click="selectAll"
            />
            <UButton
              label="全不选"
              variant="ghost"
              color="neutral"
              size="xs"
              :disabled="!activeSource.toolNames.length"
              @click="activeSource.toolNames = []"
            />
            <UButton
              label="反选"
              variant="ghost"
              color="neutral"
              size="xs"
              :disabled="!allTools.some((tool) => tool.exists)"
              @click="invertSelection"
            />
          </div>
        </div>
        <div
          class="grid grid-cols-1 border-b border-default bg-muted/30 text-xs text-muted sm:grid-cols-2"
        >
          <span class="px-3 py-2"
            >可选工具
            <span class="ml-1 tabular-nums">{{
              filteredTools.length
            }}</span></span
          >
          <span class="hidden border-l border-default px-3 py-2 sm:block"
            >已选
            <span class="ml-1 tabular-nums">{{
              activeSource.toolNames.length
            }}</span></span
          >
        </div>
        <div class="tool-transfer grid grid-cols-1 sm:grid-cols-2">
          <div class="h-64 overflow-y-auto p-1.5" aria-label="可选工具">
            <UTree
              :key="activeServer.id"
              :items="sourceItems"
              :model-value="targetItems"
              :get-key="(item: TreeItem) => String(item.value)"
              :as="{ link: 'div' }"
              multiple
              size="sm"
              @update:model-value="updateSelection"
            >
              <template #item-leading="{ selected, handleSelect }">
                <UCheckbox
                  :model-value="selected"
                  tabindex="-1"
                  size="sm"
                  @click.stop="handleSelect"
                />
              </template>
            </UTree>
            <p
              v-if="!sourceItems.length"
              class="py-8 text-center text-xs text-muted"
            >
              {{ toolSearch ? "没有匹配的工具" : "暂无工具" }}
            </p>
          </div>
          <div
            class="h-64 overflow-y-auto border-t border-default p-1.5 sm:border-t-0 sm:border-l"
            aria-label="已选工具"
          >
            <p
              v-if="!targetItems.length"
              class="py-8 text-center text-xs text-dimmed"
            >
              尚未选择工具
            </p>
            <div
              v-for="item in targetItems"
              :key="String(item.value)"
              class="group flex min-h-8 items-center gap-2 rounded-md px-2 py-1 hover:bg-muted/50"
            >
              <span
                class="min-w-0 flex-1 break-all text-xs leading-5 text-toned"
                >{{ item.label }}</span
              >
              <UButton
                icon="i-lucide-x"
                variant="ghost"
                color="neutral"
                size="xs"
                class="shrink-0 text-dimmed hover:text-muted"
                :ui="{ leadingIcon: 'size-3.5' }"
                :aria-label="`取消选择 ${item.value}`"
                @click="removeTool(String(item.value))"
              />
            </div>
          </div>
        </div>
      </div>
      <p v-if="toolSearch && !filteredTools.length" class="text-xs text-muted">
        未找到匹配工具，已选内容保持不变。
      </p>
      <p v-else-if="!allTools.length" class="text-xs text-muted">
        该 Server 暂无工具，请先同步工具目录。
      </p>
    </template>
    <p
      v-else
      class="rounded-md border border-dashed border-default py-8 text-center text-sm text-muted"
    >
      {{
        catalog.length
          ? "添加 Server 后选择要提供的工具"
          : "暂无 MCP Server，请先注册。"
      }}
    </p>
  </section>
</template>

<style scoped>
.tool-transfer :deep([role="treeitem"]) {
  min-height: 32px;
}
.tool-transfer :deep([role="treeitem"][data-selected]) {
  color: var(--ui-text);
}
.tool-transfer :deep([role="treeitem"][data-selected]::before) {
  background: color-mix(in oklab, var(--ui-primary) 5%, transparent);
}
.tool-transfer :deep([data-slot="linkLabel"]) {
  white-space: normal;
  overflow-wrap: anywhere;
}
@media (max-width: 639px) {
  .tool-transfer :deep([role="treeitem"]) {
    min-height: 44px;
  }
  .tool-transfer > div:last-child::before {
    content: "已选工具";
    display: block;
    padding: 8px;
    font-size: 12px;
    color: var(--ui-text-muted);
  }
}
</style>
