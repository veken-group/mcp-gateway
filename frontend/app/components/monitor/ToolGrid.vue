<script setup lang="ts">
import type { MonitorToolSummary } from "~/types/monitor";
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
import { useMonitorRange } from "~/composables/monitor/useMonitorRange";
import { numberText, percentText, durationText } from "~/utils/analysis/format";
const props = defineProps<{
  base: string;
  serverId?: number;
  virtualMcpId?: number;
  active: boolean;
  revision: number;
}>();
const request = useMonitorClient();
const { range, query } = useMonitorRange();
const expanded = ref(false);
const tools = shallowRef<MonitorToolSummary[]>([]);
const loading = ref(false),
  error = ref("");
const dirty = ref(true),
  search = ref(""),
  page = ref(1);
const selected = ref<MonitorToolSummary>();
const open = ref(false);
let seq = 0;
const bodyId = `tool-statistics-${useId()}`;
async function load() {
  if (!props.active || !expanded.value) return;
  const id = ++seq;
  loading.value = true;
  error.value = "";
  try {
    const data = await request<MonitorToolSummary[]>(
      props.base + "/tools",
      query(),
    );
    if (id === seq) {
      tools.value = data;
      dirty.value = false;
    }
  } catch (e) {
    if (id === seq) error.value = (e as Error).message;
  } finally {
    if (id === seq) loading.value = false;
  }
}
watch(
  () => [
    props.revision,
    props.base,
    range.value.preset,
    range.value.from,
    range.value.to,
  ],
  () => {
    seq++;
    loading.value = false;
    dirty.value = true;
    page.value = 1;
    if (expanded.value && props.active) void load();
  },
);
watch(
  () => props.active && expanded.value,
  (active) => {
    if (active && dirty.value) void load();
    else if (!active && loading.value) {
      seq++;
      loading.value = false;
      dirty.value = true;
    }
  },
);
watch(
  () => props.active,
  (active) => {
    if (!active) open.value = false;
  },
);
watch(search, () => (page.value = 1));
onBeforeUnmount(() => seq++);
const rows = computed(() =>
  tools.value
    .filter((tool) =>
      tool.toolName.toLowerCase().includes(search.value.toLowerCase()),
    )
    .toSorted(
      (a, b) => b.total - a.total || a.toolName.localeCompare(b.toolName),
    ),
);
function inspect(tool: MonitorToolSummary) {
  selected.value = tool;
  open.value = true;
}
</script>
<template>
  <section
    class="tool-stat-section monitor-stat-card tool-summary-card"
    :class="{ 'tool-summary-open': expanded }"
    aria-label="工具统计"
  >
    <header class="tool-stat-header">
      <h3>
        <button
          class="tool-summary-toggle"
          :aria-expanded="expanded"
          :aria-controls="bodyId"
          @click="expanded = !expanded"
        >
          <span class="tool-summary-title">
            <span class="stat-icon"><UIcon name="i-lucide-blocks" /></span>
            工具统计
            <UBadge
              v-if="expanded && !dirty"
              :label="String(tools.length)"
              variant="soft"
              color="neutral"
              size="xs"
            />
          </span>
          <UIcon
            :name="expanded ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
            class="size-4 text-dimmed"
          />
        </button>
      </h3>
      <div v-if="expanded" class="tool-stat-controls">
        <UInput
          v-model="search"
          icon="i-lucide-search"
          placeholder="搜索工具"
          aria-label="搜索工具统计"
          size="xs"
          class="w-40"
        />
        <UButton
          label="刷新"
          icon="i-lucide-refresh-cw"
          aria-label="刷新工具统计"
          variant="ghost"
          color="neutral"
          size="xs"
          :loading="loading"
          @click="load"
        />
      </div>
    </header>
    <div v-if="expanded" :id="bodyId" class="tool-summary-body">
      <MonitorNotice v-if="error" :error="error" @retry="load" />
      <div v-else-if="loading && !tools.length" class="tool-stat-grid">
        <USkeleton v-for="i in 3" :key="i" class="h-40" />
      </div>
      <div v-else class="tool-stat-grid">
        <button
          v-for="tool in rows.slice((page - 1) * 12, page * 12)"
          :key="tool.toolName"
          class="tool-stat-card"
          :aria-label="`查看 ${tool.toolName} 的统计`"
          @click="inspect(tool)"
        >
          <header>
            <span class="tool-card-identity">
              <span class="min-w-0">
                <span v-if="virtualMcpId" class="tool-stat-namespace">{{
                  tool.toolName.includes("__")
                    ? tool.toolName.split("__")[0]
                    : "工具"
                }}</span>
                <span class="tool-stat-name">{{
                  tool.toolName.includes("__")
                    ? tool.toolName.slice(tool.toolName.indexOf("__") + 2)
                    : tool.toolName
                }}</span>
              </span>
            </span>
            <UIcon name="i-lucide-arrow-up-right" class="tool-card-arrow" />
          </header>
          <div class="tool-card-performance">
            <div class="tool-stat-volume">
              <strong>{{ numberText(tool.total) }}</strong
              ><span>次调用</span>
            </div>
            <div class="tool-card-success">
              <span
                >成功率
                <strong>{{ percentText(tool.successRate) }}</strong></span
              >
              <span class="tool-card-meter" aria-hidden="true"
                ><i
                  :style="{
                    width: `${Math.min(100, Math.max(0, tool.successRate || 0))}%`,
                  }"
              /></span>
            </div>
          </div>
          <dl>
            <div>
              <dt>失败</dt>
              <dd :class="{ 'text-error!': tool.failed > 0 }">
                {{ numberText(tool.failed) }}
              </dd>
            </div>
            <div>
              <dt>拒绝</dt>
              <dd :class="{ 'text-warning!': tool.rejected > 0 }">
                {{ numberText(tool.rejected) }}
              </dd>
            </div>
            <div>
              <dt>P95</dt>
              <dd>{{ durationText(tool.p95Ms) }}</dd>
            </div>
          </dl>
          <span v-if="!tool.current" class="tool-stat-legacy">历史工具</span>
        </button>
      </div>
      <p
        v-if="!loading && !error && !rows.length"
        class="py-6 text-center text-sm text-muted"
      >
        暂无工具
      </p>
      <UPagination
        v-if="rows.length > 12"
        v-model:page="page"
        :total="rows.length"
        :items-per-page="12"
        size="sm"
        class="mt-4 justify-end"
      />
    </div>
    <USlideover
      v-model:open="open"
      :title="selected?.toolName"
      :ui="{ content: 'sm:max-w-xl', body: 'p-0 sm:p-0', title: 'break-all' }"
    >
      <template #body>
        <div v-if="open && selected" class="tool-stat-detail">
          <MonitorPanel
            :key="selected.toolName"
            :server-id="serverId"
            :virtual-mcp-id="virtualMcpId"
            :tool-name="selected.toolName"
            mode="calls"
            :active="active && open"
            :revision="revision"
          />
        </div>
      </template>
    </USlideover>
  </section>
</template>
