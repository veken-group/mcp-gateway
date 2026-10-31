<script setup lang="ts">
import type { SearchEntry } from "~/types/toolSearch";
const emit = defineEmits<{ loaded: [entry: SearchEntry] }>();
const props = withDefaults(
  defineProps<{ scope: string; active?: boolean; revision?: number; compact?: boolean }>(),
  { active: true, revision: 0 },
);
const request = useToolTestClient();
const entry = ref<SearchEntry>();
const loading = ref(false),
  error = ref("");
let sequence = 0;
const descriptionsOpen = ref(false);
const fields = [
  { key: "search" as const, name: "search_tools", label: "搜索工具" },
  { key: "describe" as const, name: "describe_tool", label: "查看定义" },
  { key: "execute" as const, name: "execute_tool", label: "执行工具" },
];
async function load() {
  const token = ++sequence;
  loading.value = true;
  error.value = "";
  try {
    const value = await request<SearchEntry>("/search/entry", {
      query: { scope: props.scope },
    });
    if (token === sequence) {
      entry.value = value;
      emit("loaded", value);
    }
  } catch (e) {
    if (token === sequence) error.value = (e as Error).message;
  } finally {
    if (token === sequence) loading.value = false;
  }
}
watch(
  () => [props.scope, props.revision],
  () => {
    if (props.active) void load();
  },
);
watch(
  () => props.active,
  (active) => {
    if (active) void load();
  },
  { immediate: true },
);
onBeforeUnmount(() => sequence++);
</script>
<template>
  <section v-if="!compact || loading || error || entry?.mode === 'search'" aria-label="搜索配置详情（只读）" :class="compact ? 'min-w-0 p-4 empty:hidden'  : 'min-w-0 px-4 py-5 sm:px-5'">
    <USkeleton v-if="loading && !entry" class="h-32 w-full" />
    <MonitorNotice v-else-if="error" :error="error" @retry="load" />
    <template v-else-if="entry">
      <dl v-if="!compact" class="grid grid-cols-2 text-sm lg:grid-cols-4" :class="compact ? 'gap-x-5 gap-y-3 [&>div]:space-y-1' : 'gap-x-8 gap-y-5'">
        <DetailField label="工具提供方式"
          ><UBadge
            :label="entry.mode === 'search' ? '按需搜索' : '直接提供'"
            color="neutral"
            variant="soft"
        /></DetailField>
        <DetailField v-if="!compact" label="入口地址"
          ><code class="break-all">{{ entry.path }}</code></DetailField
        >
        <DetailField label="范围内可用工具"
          >{{ entry.toolCount }} 个</DetailField
        >
        <DetailField label="有效向量索引"
          >{{ entry.indexedCount }} / {{ entry.toolCount }}</DetailField
        >
      </dl>
      <DetailField v-if="compact && entry.mode === 'search'" label="有效向量索引"><span class="tabular-nums">{{ entry.indexedCount }} / {{ entry.toolCount }}</span></DetailField>
      <UCollapsible v-if="!compact || entry.mode === 'search'" :open="!compact || descriptionsOpen" @update:open="descriptionsOpen = $event" :class="compact ? 'mt-3' : 'mt-6 border-t border-default pt-4'">
        <UButton v-if="compact" label="客户端工具说明" :trailing-icon="descriptionsOpen ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" variant="link" color="neutral" size="xs" class="p-0" />
        <template #content>
        <div class="mb-4 flex flex-wrap items-center gap-2">
          <h4 class="text-sm font-medium text-highlighted">生效工具描述</h4>
          <UBadge
            v-if="entry.hasDraft"
            label="另有待审核草稿"
            color="warning"
            variant="subtle"
            size="xs"
          /><span v-if="entry.mode === 'direct'" class="text-xs text-muted"
            >切换为搜索模式后提供给客户端</span
          >
        </div>
        <dl class="divide-y divide-default">
          <div
            v-for="field in fields"
            :key="field.key"
            class="grid min-w-0 gap-2 py-3 first:pt-0 sm:grid-cols-4 sm:gap-6"
          >
            <dt class="space-y-1">
              <code class="text-xs font-medium text-highlighted">{{
                field.name
              }}</code
              ><span class="block text-xs text-muted">{{ field.label }}</span>
            </dt>
            <dd
              class="max-h-40 overflow-y-auto whitespace-pre-wrap break-words text-sm leading-6 text-muted sm:col-span-3"
            >
              {{ entry.effective[field.key] }}
            </dd>
          </div>
        </dl>
        <p v-if="entry.publishedStale" class="mt-3 text-xs text-warning">
          工具范围已变化，当前使用默认描述。
        </p>
        <p class="mt-4 text-xs text-muted">
          此处仅展示。修改请使用列表行操作中的“搜索配置”。
        </p>
        </template>
      </UCollapsible>
    </template>
  </section>
</template>
