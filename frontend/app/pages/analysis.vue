<script setup lang="ts">
import { useAnalysis } from "~/composables/analysis/useAnalysis";
const {
  preset,
  serverIds,
  toolName,
  bucketSeconds,
  compare,
  customFrom,
  customTo,
  servers,
  tools,
  data,
  loading,
  error,
  optionError,
  loadOptions,
  refresh,
  focusServer,
  focusTool,
  reset,
} = useAnalysis();
const tab = ref("calls");
const queryOpen = ref(false);
function onQueryOutside(event: CustomEvent<{ originalEvent?: Event }>) {
  const target = event.detail?.originalEvent?.target;
  if (
    target instanceof Element &&
    target.closest("[data-analysis-query-trigger]")
  )
    event.preventDefault();
}
async function applyQuery() {
  await refresh();
  if (!error.value) queryOpen.value = false;
}

const queryKind = computed(() =>
  tab.value === "health" ? "health" : tab.value === "sync" ? "sync" : "calls",
);
const rangeItems = [
  { label: "最近 1 小时", value: "1h" },
  { label: "最近 6 小时", value: "6h" },
  { label: "最近 24 小时", value: "24h" },
  { label: "最近 7 天", value: "7d" },
  { label: "最近 30 天", value: "30d" },
  { label: "自定义时间", value: "custom" },
];
const bucketItems = [
  { label: "自动粒度", value: 0 },
  { label: "每分钟", value: 60 },
  { label: "每 5 分钟", value: 300 },
  { label: "每 15 分钟", value: 900 },
  { label: "每小时", value: 3600 },
  { label: "每 3 小时", value: 10800 },
  { label: "每 6 小时", value: 21600 },
  { label: "每天", value: 86400 },
];
const items = [
  { label: "调用分析", value: "calls", slot: "calls" },
  { label: "性能分析", value: "performance", slot: "performance" },
  { label: "可用度分析", value: "health", slot: "health" },
  { label: "同步分析", value: "sync", slot: "sync" },
];
const comparisonNote = computed(() => {
  if (!data.value?.previous) return "";
  const start = data.value.previous.from;
  const coverage = data.value.coverage;
  const earliest =
    tab.value === "health"
      ? coverage.probeSamplesSince
      : tab.value === "sync"
        ? coverage.syncSince
        : coverage.callsSince;
  const signal =
    tab.value === "health"
      ? "完整健康观测样本"
      : tab.value === "sync"
        ? "同步记录"
        : "调用记录";
  return !earliest || Date.parse(start) < Date.parse(earliest)
    ? `前期可能不完整：筛选范围内保留的${signal}未覆盖前期开始时间；无样本不代表没有发生观测或调用。`
    : "";
});
</script>
<template>
  <GatewayPage title="分析看板" flush>
    <template #actions>
      <UButton
        color="neutral"
        variant="outline"
        icon="i-lucide-refresh-ccw"
        :loading="loading"
        label="刷新"
        @click="refresh"
      />
      <UButton
        data-analysis-query-trigger
        :class="{ 'pointer-events-auto': queryOpen }"
        color="neutral"
        variant="outline"
        icon="i-lucide-list-filter"
        label="查询"
        :aria-expanded="queryOpen"
        @click="queryOpen = !queryOpen"
      />
    </template>
    <div
      id="analysis-query-content"
      class="relative min-h-0 flex-1 overflow-y-auto"
    >
      <USlideover
        title="查询条件"
        v-model:open="queryOpen"
        :overlay="false"
        :content="{ onInteractOutside: onQueryOutside }"
        side="top"
        inset
        :close="false"
        portal="#analysis-query-content"
        :ui="{
          content:
            '!absolute z-3 flex h-fit max-h-[calc(100%-2rem)] flex-col overflow-y-auto',
        }"
      >
        <template #content>
          <section aria-label="看板筛选" class="p-4">
            <header class="mb-4 flex items-center justify-between">
              <h2 class="text-sm font-semibold">查询条件</h2>
              <UButton
                icon="i-lucide-x"
                aria-label="关闭查询面板"
                variant="ghost"
                color="neutral"
                size="sm"
                @click="queryOpen = false"
              />
            </header>
            <form
              class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4"
              @submit.prevent="applyQuery"
            >
              <UFormField label="时间范围"
                ><USelect
                  v-model="preset"
                  :items="rangeItems"
                  icon="i-lucide-calendar-days"
                  aria-label="分析时间范围"
                  class="w-full"
              /></UFormField>
              <UFormField
                label="开始时间（北京时间）"
                v-if="preset === 'custom'"
                ><UInput
                  v-model="customFrom"
                  type="datetime-local"
                  aria-label="开始时间（北京时间）"
                  class="w-full"
              /></UFormField>
              <UFormField
                label="结束时间（北京时间）"
                v-if="preset === 'custom'"
                ><UInput
                  v-model="customTo"
                  type="datetime-local"
                  aria-label="结束时间（北京时间）"
                  class="w-full"
              /></UFormField>
              <UFormField label="MCP Server"
                ><USelectMenu
                  v-model="serverIds"
                  :items="servers"
                  value-key="id"
                  label-key="label"
                  multiple
                  placeholder="全部 Server"
                  aria-label="筛选 MCP Server"
                  class="w-full"
              /></UFormField>
              <UFormField label="工具" v-if="queryKind === 'calls'"
                ><USelectMenu
                  v-model="toolName"
                  :items="tools"
                  value-key="value"
                  aria-label="筛选工具"
                  class="w-full"
              /></UFormField>
              <UFormField label="趋势粒度"
                ><USelect
                  v-model="bucketSeconds"
                  :items="bucketItems"
                  aria-label="趋势粒度"
                  class="w-full"
              /></UFormField>
              <div
                class="col-span-full flex items-center justify-end gap-3 border-t border-default pt-4"
              >
                <USwitch v-model="compare" label="环比" size="sm" />
                <UTooltip
                  v-if="comparisonNote"
                  :text="comparisonNote"
                  :ui="{
                    content: 'h-auto max-w-sm',
                    text: 'whitespace-normal',
                  }"
                >
                  <UButton
                    icon="i-lucide-info"
                    aria-label="查看对比数据说明"
                    color="neutral"
                    variant="ghost"
                    size="sm"
                  />
                </UTooltip>
                <UButton
                  type="submit"
                  icon="i-lucide-filter"
                  :loading="loading"
                  label="查询"
                  variant="subtle"
                />
                <UButton
                  type="button"
                  color="neutral"
                  variant="ghost"
                  label="重置"
                  :disabled="loading"
                  @click="reset"
                />
              </div>
            </form>
          </section>
        </template>
      </USlideover>
      <UAlert
        v-if="optionError"
        color="warning"
        :description="`筛选项读取失败：${optionError}`"
        ><template #actions
          ><UButton
            label="重试"
            color="neutral"
            variant="subtle"
            @click="loadOptions" /></template
      ></UAlert>
      <UAlert v-if="error" color="error" title="分析未更新" :description="error"
        ><template #actions
          ><UButton
            label="重试"
            color="neutral"
            variant="subtle"
            @click="refresh" /></template
      ></UAlert>
      <div v-if="loading && !data" class="space-y-4" aria-label="正在加载分析">
        <div class="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <USkeleton v-for="n in 4" :key="n" class="h-28" />
        </div>
        <USkeleton class="h-72" />
      </div>
      <template v-if="data">
        <UTabs
          v-model="tab"
          :items="items"
          variant="link"
          class="min-w-0"
          :class="{ 'pointer-events-none opacity-60': loading }"
          :ui="{
            root: 'gap-0',
            list: 'w-full border-default px-2',
            content: 'min-w-0',
          }"
        >
          <template #calls
            ><AnalysisCalls
              :period="data.current"
              :previous="data.previous"
              @focus-server="focusServer"
              @focus-tool="focusTool"
          /></template>
          <template #performance
            ><AnalysisPerformance
              :period="data.current"
              :previous="data.previous"
              @focus-server="focusServer"
              @focus-tool="focusTool"
          /></template>
          <template #health
            ><AnalysisHealth :period="data.current" :previous="data.previous"
          /></template>
          <template #sync
            ><AnalysisSync :period="data.current" :previous="data.previous"
          /></template>
        </UTabs>
      </template>
    </div>
  </GatewayPage>
</template>
