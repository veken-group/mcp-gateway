<script setup lang="ts">
import type {
  SearchEntry,
  SearchDescriptions,
  SearchSettings,
  ToolSearchResult,
} from "~/types/toolSearch";
const props = defineProps<{ scope: string; flush?: boolean; embedded?: boolean }>();
const emit = defineEmits<{
  loaded: [entry: SearchEntry];
  saved: [entry: SearchEntry];
  pending: [value: boolean];
}>();
const tab = ref("settings");
const route = useRoute();
const router = useRouter();
const tabs = computed(() => [
  { label: "入口配置", value: "settings", slot: "settings" },
  ...(props.scope === "global"
    ? [{ label: "LLM 配置", value: "models", slot: "models" }]
    : []),
]);
const modeDescription = computed(() => props.scope.startsWith("virtual:")
  ? "仅作用于当前虚拟 MCP 的独立入口，模式选择后立即保存；来源工具以已保存配置为准。"
  : "仅作用于当前 Server 的独立入口，模式选择后立即保存。",
);
const request = useToolTestClient();
const toast = useToast();
const entry = ref<SearchEntry>(),
  settings = ref<SearchSettings>();
const mode = ref<"direct" | "search">("direct");
const showEffective = ref(false);
const draft = reactive<SearchDescriptions>({
  search: "",
  describe: "",
  execute: "",
});
const fields = [
  {
    key: "search" as const,
    label: "搜索工具",
    name: "search_tools",
    help: "告诉客户端如何描述需求、缩小搜索范围，以及如何处理返回的候选工具。",
  },
  {
    key: "describe" as const,
    label: "查看定义",
    name: "describe_tool",
    help: "告诉客户端如何读取完整参数定义，并在执行前确认最新工具版本。",
  },
  {
    key: "execute" as const,
    label: "执行工具",
    name: "execute_tool",
    help: "告诉客户端如何提交已确认的工具和参数，以及执行前需要确认的事项。",
  },
];
const busy = ref(false);
const generatingField = ref<keyof SearchDescriptions | "all" | null>(null);
const feedback = useActionFeedback();
const { completed } = feedback;
const indexing = ref(false), indexProgress = ref("");
let indexController: AbortController | undefined;
let indexRun = 0;
const indexElapsed = ref(0);
const indexClock = useIntervalFn(() => indexElapsed.value++, 1000, { immediate: false });
function stopIndexing() {
  indexRun++;
  indexClock.pause();
  indexController?.abort();
  indexController = undefined;
  indexing.value = false;
  indexProgress.value = "已停止，已完成的索引已保留。";
}
const previewStrategy = ref("hybrid");
const previewRerank = ref(false);
let previewController: AbortController | undefined;
function stopPreview() {
  previewController?.abort();
  previewController = undefined;
  searching.value = false;
}
const showAllResults = ref(false);
const visibleResults = computed(() => showAllResults.value ? result.value?.tools : result.value?.tools.slice(0, 5));
const query = ref(""),
  result = ref<ToolSearchResult>(),
  searching = ref(false);
const draftChanged = computed(
  () => JSON.stringify(draft) !== JSON.stringify(entry.value?.draft),
);
function apply(value: SearchEntry) {
  entry.value = value;
  mode.value = value.mode;
  Object.assign(draft, value.hasDraft ? value.draft : value.effective);
}
async function load() {
  feedback.reset();
  busy.value = true;
  try {
    const [value, config] = await Promise.all([
      request<SearchEntry>("/search/entry", { query: { scope: props.scope } }),
      request<SearchSettings>("/search/settings"),
    ]);
    apply(value);
    settings.value = config;
    emit("loaded", value);
  } catch (e) {
    toast.add({
      title: "操作未完成",
      description: (e as Error).message,
      color: "error",
      duration: 5000,
    });
  } finally {
    busy.value = false;
  }
}
async function update(action: "mode" | "draft" | "generate" | "publish", field?: keyof SearchDescriptions) {
  if (!entry.value || busy.value) return;
  generatingField.value = action === "generate" ? (field || "all") : null;
  busy.value = true;
  feedback.reset();
  try {
    const suffix =
      action === "mode" ? "" : action === "generate" ? "/draft" : `/${action}`;
    const value = await request<SearchEntry>(`/search/entry${suffix}`, {
      method: action === "mode" ? "PUT" : "POST",
      body: {
        scope: props.scope,
        version: entry.value.version,
        mode: mode.value,
        descriptions: { ...draft },
        sourceHash: entry.value.sourceHash,
        generate: action === "generate",
        field,
      },
    });
    const localDraft = { ...draft };
    apply(value);
    if (action === "mode") Object.assign(draft, localDraft);
    if (action !== "mode") feedback.complete(field ? `generate:${field}` : action);
    emit("saved", value);
  } catch (e) {
    if (action === "mode" && entry.value) mode.value = entry.value.mode;
    toast.add({
      title: "操作未完成",
      description: (e as Error).message,
      color: "error",
      duration: 5000,
    });
  } finally {
    busy.value = false;
    generatingField.value = null;
  }
}
async function saveEnabled(enabled: boolean): Promise<boolean> {
  if (!entry.value || busy.value) return false;
  const original = entry.value.enabled;
  entry.value.enabled = enabled;
  busy.value = true;
  try {
    const value = await request<SearchEntry>("/search/entry", {
      method: "PUT",
      body: { scope: props.scope, version: entry.value.version, enabled },
    });
    // Do not replace editable description drafts when toggling the endpoint.
    entry.value = value;
    emit("saved", value);
    return true;
  } catch (e) {
    entry.value.enabled = original;
    toast.add({ title: "入口状态未保存", description: (e as Error).message, color: "error", duration: 5000 });
    return false;
  } finally {
    busy.value = false;
  }
}
async function saveMode(value: unknown) {
  if (
    busy.value ||
    !entry.value ||
    (value !== "direct" && value !== "search") ||
    value === entry.value.mode
  )
    return;
  if (indexing.value) stopIndexing();
  mode.value = value;
  await update("mode");
}
const descriptionActions = computed(() => [
  {
    label: "使用默认描述",
    icon: "i-lucide-rotate-ccw",
    disabled: busy.value,
    onSelect: () => {
      if (entry.value) Object.assign(draft, entry.value.defaults);
    },
  },
  {
    label: showEffective.value ? "收起生效描述" : "查看生效描述",
    icon: "i-lucide-eye",
    onSelect: () => {
      showEffective.value = !showEffective.value;
    },
  },
]);
async function indexTools(force = false) {
  if (indexing.value || busy.value) return;
  const run = ++indexRun;
  const scope = props.scope;
  const controller = new AbortController();
  indexController = controller;
  indexing.value = true;
  indexProgress.value = force ? "正在重建索引，可随时停止…" : "正在更新索引，可随时停止…";
  let cursor = 0;
  let previousRemaining: number | undefined;
  indexElapsed.value = 0;
  indexClock.resume();
  try {
    do {
      const value = await request<{
        processed: number; remaining: number; total: number; nextCursor: number; indexedCount: number;
      }>("/search/index", {
        method: "POST",
        body: { scope, force, cursor },
        signal: controller.signal,
        timeout: 45000,
      });
      if (run !== indexRun || controller.signal.aborted) return;
      indexProgress.value = force
        ? `已重建 ${value.nextCursor} / ${value.total} 个工具`
        : `已索引 ${value.indexedCount} / ${value.total} 个工具`;
      if (entry.value) {
        entry.value.indexedCount = value.indexedCount;
        entry.value.toolCount = value.total;
        emit("saved", entry.value);
      }
      if (!value.remaining) break;
      if (!value.processed || (force && value.nextCursor <= cursor) ||
          (!force && previousRemaining != null && value.remaining >= previousRemaining)) {
        throw new Error("待索引数量没有减少，已停止重复更新。请检查工具或模型配置后重试。");
      }
      previousRemaining = value.remaining;
      cursor = value.nextCursor;
    } while (!controller.signal.aborted);
    if (run === indexRun && !controller.signal.aborted) indexProgress.value = "";
  } catch (e) {
    if (run !== indexRun || controller.signal.aborted) return;
    indexProgress.value = `索引更新未完成：${(e as Error).message}。已完成的索引已保留。`;
    toast.add({ title: "索引更新未完成", description: (e as Error).message, color: "error", duration: 5000 });
  } finally {
    if (run === indexRun) {
      indexClock.pause();
      indexing.value = false;
      indexController = undefined;
    }
  }
}
async function preview() {
  if (searching.value) return;
  showAllResults.value = false;
  searching.value = true;
  const controller = new AbortController();
  previewController = controller;
  try {
    const value = await request<ToolSearchResult>("/search/preview", {
      method: "POST",
      body: { scope: props.scope, query: query.value, limit: 5, strategy: previewStrategy.value, rerank: previewRerank.value },
      signal: controller.signal, timeout: 65000,
    });
    if (!controller.signal.aborted) result.value = value;
  } catch (e) {
    if (controller.signal.aborted) return;
    toast.add({
      title: "操作未完成",
      description: (e as Error).message,
      color: "error",
      duration: 5000,
    });
  } finally {
    if (previewController === controller) { searching.value = false; previewController = undefined; }
  }
}
watch([query, previewStrategy, previewRerank], () => { result.value = undefined; });
watch(
  () => route.query.tab,
  (value) => {
    if (props.scope === "global") {
      const target = ["preview", "connection", "descriptions"].includes(String(value)) ? "settings" : value;
      tab.value = tabs.value.some((item) => item.value === target) ? String(target) : "settings";
    }
  },
  { immediate: true },
);
watch(tab, (value) => {
  if (props.scope === "global")
    void router.replace({ query: { ...route.query, tab: value === "settings" ? undefined : value } });
});
watch(draft, () => {
  if (!busy.value) feedback.reset();
}, { deep: true, flush: "sync" });
watch(
  () => props.scope,
  () => {
    if (indexing.value) stopIndexing();
    stopPreview();
    result.value = undefined;
    void load();
  },
  { immediate: true },
);
watch([busy, indexing, searching], ([saving, building, testing]) => {
  emit("pending", saving || building || testing);
}, { immediate: true });
onBeforeUnmount(() => {
  stopPreview();
  stopIndexing();
});
</script>

<template>
  <section aria-label="入口搜索配置" class="min-w-0">
    <header
      v-if="!flush && !embedded"
      class="mb-5 flex flex-wrap items-center justify-between gap-3"
    >
      <div class="min-w-0 space-y-1">
        <h2 class="text-base font-semibold text-highlighted">
          {{ entry?.label || "读取入口配置" }}
        </h2>
        <p class="flex flex-wrap items-center gap-2 text-sm text-muted">
          <code>{{ entry?.path || "…" }}</code
          ><span v-if="entry">· {{ entry.toolCount }} 个可用工具</span>
        </p>
      </div>
      <div class="flex items-center gap-3">
        <UBadge
          v-if="entry"
          :label="entry.mode === 'search' ? '按需搜索' : '直接提供'"
          color="neutral"
          variant="soft"
        />
        <UButton
          label="刷新"
          icon="i-lucide-refresh-cw"
          variant="ghost"
          color="neutral"
          :disabled="indexing"
          :loading="busy"
          @click="load"
        />
      </div>
    </header>
    <ContentTabs
      :sticky-nav="!embedded"
      :hide-nav="embedded"
      :nav-class="flush ? 'px-4 sm:px-6' : undefined"
      :content-class="embedded ? 'p-0' : 'mx-auto w-full max-w-2xl px-4 py-6 sm:px-6 lg:px-0 lg:py-8'"
      v-if="entry"
      v-model="tab"
      :items="tabs"
      :unmount-on-hide="false"
      class="gap-0"
    >
      <template #settings>
        <div class="space-y-8">
          <slot name="before-mode" />
          <SettingsSection v-if="embedded" title="工具提供方式" :description="modeDescription">
            <SettingsCard>
              <SettingsRow label="工具提供方式" description="直接提供全部工具定义；按需搜索通过搜索、查看定义和执行三个入口工具调用。" responsive>
                <USelect :model-value="mode" :items="[{ label: '直接提供', value: 'direct' }, { label: '按需搜索', value: 'search' }]" aria-label="工具提供方式" class="w-32" :disabled="busy" :loading="busy" @update:model-value="saveMode" />
              </SettingsRow>
              <SettingsRow label="范围内可用工具" description="当前入口内已启用、可调用的工具数量。" responsive>
                <span class="text-sm tabular-nums">{{ entry.toolCount }} 个</span>
              </SettingsRow>
            </SettingsCard>
          </SettingsSection>
          <slot name="after-mode" />
          <slot v-if="$slots.connection" name="connection" />
          <SettingsSection v-if="!embedded"
            :title="scope === 'global' ? '统一 /mcp 入口' : '工具提供方式'"
            :description="scope === 'global'
              ? '仅配置统一 /mcp 入口，不影响各 Server 或虚拟 MCP 的独立入口。各入口可独立选择直接提供或按需搜索。'
              : `仅配置当前入口 ${entry.path}，不影响统一 /mcp 或其他入口。直接提供返回完整工具定义；按需搜索通过三个固定工具按需发现和调用。`"
          >
            <SettingsCard>
              <SettingsRow v-if="scope === 'global'" label="启用统一入口" description="关闭后 /mcp 暂不可访问，Server 和虚拟 MCP 的独立入口不受影响。" responsive>
                <SettingsAutoSwitch :model-value="entry.enabled" :save="saveEnabled" :disabled="busy" label="启用统一 /mcp 入口" />
              </SettingsRow>
              <SettingsRow label="提供方式" description="直接提供全部工具定义；按需搜索先检索再调用，可配置向量索引增强语义匹配。" responsive>
                <USelect
                  :model-value="mode"
                  :items="[
                    { label: '直接提供', value: 'direct' },
                    { label: '按需搜索', value: 'search' },
                  ]"
                  aria-label="工具提供方式"
                  class="w-32"
                  :disabled="busy"
                  :loading="busy"
                  @update:model-value="saveMode"
                />
              </SettingsRow>
            </SettingsCard>
          </SettingsSection>
          <SettingsSection
            v-if="entry.mode === 'search'"
            title="搜索索引"
            :description="scope === 'global'
              ? '覆盖统一 /mcp 入口内所有已启用 MCP Server 的已启用工具。向量索引用于语义匹配，是关键词检索的补充；未配置模型或尚未建立索引时也可搜索。'
              : '仅覆盖当前入口内可用的工具。向量索引用于语义匹配，是关键词检索的补充；未配置模型或尚未建立索引时也可搜索。'"
          >
            <SettingsCard>
              <SettingsRow
                label="已索引工具"
                :description="
                  settings?.embedding.baseURL ? '更新仅补充缺失或变化项；重建全部会重新生成当前范围的所有向量。' : '尚未配置 Embedding 模型，当前仍可使用关键词检索。'
                "
                stacked
              >
                <div class="flex flex-wrap items-center justify-end gap-3">
                  <span
                    class="mr-auto tabular-nums text-sm text-default whitespace-nowrap"
                    aria-label="有效向量索引"
                    >{{ entry.indexedCount }} / {{ entry.toolCount }} 个工具</span
                  >
                  <UFieldGroup v-if="settings?.embedding.baseURL">
                    <UButton
                      label="更新索引"
                      icon="i-lucide-refresh-cw"
                      color="neutral"
                      variant="outline"
                      :loading="indexing"
                      :disabled="busy"
                      @click="indexTools()"
                    />
                    <UButton
                      v-if="indexing"
                      label="停止"
                      color="neutral"
                      variant="outline"
                      @click="stopIndexing"
                    />
                    <UDropdownMenu
                      v-else
                      :items="[{
                        label: '重建全部索引',
                        icon: 'i-lucide-database',
                        disabled: busy,
                        onSelect: () => indexTools(true),
                      }]"
                    >
                      <UButton
                        aria-label="索引操作"
                        icon="i-lucide-ellipsis"
                        color="neutral"
                        variant="outline"
                        :disabled="busy"
                      />
                    </UDropdownMenu>
                  </UFieldGroup>
                  <UButton
                    v-else
                    to="/unified-entry?tab=models"
                    label="配置模型"
                    color="neutral"
                    variant="outline"
                  />
                </div>
              </SettingsRow>
            </SettingsCard>
            <p v-if="entry.mode === 'search' && indexProgress" role="status" class="mt-3 text-sm text-muted">
              {{ indexProgress }}<span v-if="indexing" aria-hidden="true" class="tabular-nums"> · 已等待 {{ indexElapsed }} 秒</span>
            </p>
          </SettingsSection>
          <SettingsSection v-if="entry.mode === 'search'" title="客户端工具说明" description="配置客户端可见的 search_tools、describe_tool 和 execute_tool 三个入口工具的说明，不会修改上游业务工具的定义。默认说明可直接使用；自定义内容先保存草稿，再审核发布。">
            <UAlert
              v-if="entry.publishedStale || entry.draftStale"
              title="工具范围已变化"
              description="当前使用默认描述，可分别重新生成或人工核对草稿，再审核发布。"
              color="warning"
              variant="soft"
              class="mb-5"
            />
            <SettingsCard>
              <SettingsRow
                v-for="field in fields"
                :key="field.key"
                :label="field.label"
                :description="field.help"
                stacked
              >
                <template #label-suffix
                  ><code class="text-xs font-normal text-muted">{{
                    field.name
                  }}</code>
                  <UBadge v-if="entry.publishedStale || entry.draftStale" label="建议重新生成" color="warning" variant="soft" size="sm" />
                </template>
                <UTextarea
                  v-model="draft[field.key]"
                  :aria-label="`${field.name} 描述草稿`"
                  :rows="4"
                  :maxlength="2000"
                  class="w-full"
                  :disabled="busy"
                />
                <div class="mt-2 flex justify-end">
                  <UTooltip :text="settings?.entryGenerationEnabled ? '仅生成这一项说明，保留其他两项内容；审核发布后生效。' : '请先在 LLM 配置中开启入口描述生成'">
                    <span><UButton
                      :label="completed === `generate:${field.key}` ? '已生成' : (entry.hasDraft || entry.published[field.key]?.trim()) ? 'AI 重新生成' : 'AI 生成'"
                      :icon="completed === `generate:${field.key}` ? 'i-lucide-check' : 'i-lucide-sparkles'"
                      :color="completed === `generate:${field.key}` ? 'success' : 'neutral'"
                      variant="soft" size="sm" :aria-label="`${field.name} AI 生成或重新生成`"
                      :loading="generatingField === field.key"
                      :disabled="busy || !settings?.entryGenerationEnabled"
                      @click="update('generate', field.key)"
                    /></span>
                  </UTooltip>
                </div>
              </SettingsRow>
              <template #footer>
                <div class="flex w-full flex-wrap items-center justify-between gap-3">
                  <UFieldGroup>
                    <UTooltip
                      :text="
                        settings?.entryGenerationEnabled
                          ? '生成待审核草稿'
                          : '请先在统一入口的 LLM 配置中开启入口描述生成'
                      "
                    >
                      <UButton
                        :label="completed === 'generate' ? '已全部生成' : 'AI 生成全部'"
                        :icon="completed === 'generate' ? 'i-lucide-check' : 'i-lucide-sparkles'"
                        aria-live="polite"
                        :color="completed === 'generate' ? 'success' : 'neutral'"
                        variant="outline"
                        :loading="generatingField === 'all'"
                        :disabled="busy || !settings?.entryGenerationEnabled"
                        @click="update('generate')"
                      />
                    </UTooltip>
                    <UDropdownMenu :items="descriptionActions"
                      ><UButton
                        icon="i-lucide-ellipsis"
                        aria-label="描述操作"
                        color="neutral"
                        variant="outline"
                        :disabled="busy"
                    /></UDropdownMenu>
                  </UFieldGroup>
                  <div class="flex gap-2">
                    <UButton
                      :label="completed === 'draft' ? '已保存' : '保存草稿'"
                      :icon="completed === 'draft' ? 'i-lucide-check' : 'i-lucide-save'"
                      class="w-auto justify-center"
                      aria-live="polite"
                      :color="completed === 'draft' ? 'success' : 'neutral'"
                      variant="outline"
                      :loading="busy"
                      @click="update('draft')"
                    />
                    <UButton
                      :label="completed === 'publish' ? '已发布' : '审核并发布'"
                      :icon="completed === 'publish' ? 'i-lucide-check' : 'i-lucide-upload'"
                      class="w-auto justify-center"
                      :color="completed === 'publish' ? 'success' : 'primary'"
                      aria-live="polite"
                      :disabled="
                        busy || !entry.hasDraft || entry.draftStale || draftChanged
                      "
                      @click="update('publish')"
                    />
                  </div>
                </div>
              </template>
            </SettingsCard>
          </SettingsSection>
          <SettingsSection v-if="entry.mode === 'search' && showEffective" title="当前生效描述">
            <SettingsCard
              ><dl class="divide-y divide-default">
                <div
                  v-for="field in fields"
                  :key="field.key"
                  class="py-3 first:pt-0 last:pb-0"
                >
                  <dt class="font-mono text-xs font-medium">{{ field.name }}</dt>
                  <dd
                    class="mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-muted"
                  >
                    {{ entry.effective[field.key] }}
                  </dd>
                </div>
              </dl></SettingsCard
            >
          </SettingsSection>
          <SettingsSection v-if="entry.mode === 'search'" title="检索测试" description="输入实际业务需求，检查当前入口返回的候选工具。测试使用当前可用工具和有效索引，不会执行业务操作，也不会发布上方的说明草稿。">
            <SettingsCard>
              <form @submit.prevent="preview">
                <SettingsRow label="检索方式" description="比较关键词、语义或两者结合的候选结果，不改变客户端的默认检索方式。" responsive>
                  <USelect v-model="previewStrategy" aria-label="检索方式" :disabled="searching" class="w-full sm:w-36"
                    :items="[{label:'混合检索',value:'hybrid'},{label:'关键词检索',value:'keyword'},{label:'语义检索',value:'semantic'}]" />
                </SettingsRow>
                <SettingsRow label="模型复核" description="仅测试本次复核效果，不改变各入口配置；会额外请求生成模型。" responsive>
                  <USwitch v-model="previewRerank" aria-label="本次检索启用模型复核" :disabled="searching || !settings?.generation.baseURL" />
                </SettingsRow>
                <SettingsRow label="检索语句" description="" stacked><div class="flex gap-2">
                    <UInput
                      v-model="query"
                      placeholder="例如：查询昨天失败的订单"
                      aria-label="检索语句"
                      :disabled="searching"
                      class="flex-1"
                      :maxlength="500"
                    /><UButton
                      type="submit"
                      label="搜索"
                      icon="i-lucide-search"
                      :loading="searching"
                      :disabled="!query.trim()"
                    /></div
                ></SettingsRow>
              </form>
              <div v-if="result" class="mt-5 space-y-3">
                <UAlert
                  v-if="result.warning"
                  :description="result.warning"
                  title="检索提示"
                  color="warning"
                  variant="soft"
                />
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <p class="text-sm font-medium">找到 {{ result.tools.length }} 个候选工具</p>
                  <UBadge v-if="result.reranked" label="模型已复核" color="neutral" variant="soft" size="sm" />
                  <UBadge v-else-if="result.uncertain" label="需确认用途" color="warning" variant="soft" size="sm" />
                </div>
                <p class="text-xs leading-5 text-muted">{{ result.uncertain ? '按相关性排序；先查看工具定义，确认是否符合需求。' : result.hint }}</p>
                <ol class="space-y-2">
                  <li
                    v-for="(hit, index) in visibleResults"
                    :key="hit.name"
                    class="rounded-lg border border-default bg-default p-3"
                  >
                    <div class="flex items-start gap-2.5">
                      <span class="flex size-6 shrink-0 items-center justify-center rounded-md bg-elevated text-xs font-medium text-muted">{{ index + 1 }}</span>
                      <div class="min-w-0 flex-1 space-y-1.5">
                      <div class="flex flex-wrap items-center gap-2">
                      <code class="break-all text-sm font-medium text-highlighted">{{
                        hit.name
                      }}</code
                      ><span class="text-xs text-muted">{{ hit.server }}</span
                      ><UBadge
                        v-if="hit.readOnly === true"
                        label="上游标注只读"
                        color="neutral"
                        variant="soft"
                        size="xs"
                      />
                    </div>
                    <p class="text-sm leading-5 text-muted">
                      {{ hit.description || "上游未提供说明" }}
                    </p>
                    </div>
                    </div>
                  </li>
                  <li
                    v-if="!result.tools.length"
                    class="py-8 text-center text-sm text-muted"
                  >
                    没有匹配工具，请补充来源或换个说法。
                  </li>
                </ol>
                <UButton v-if="result.tools.length > 5" color="neutral" variant="link" class="w-auto"
                  :label="showAllResults ? '收起候选' : `展开其余 ${result.tools.length - 5} 个候选`"
                  :icon="showAllResults ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" @click="showAllResults = !showAllResults" />
                <p v-if="result.hasMore" class="text-xs text-muted">
                  还有其他候选，可补充来源或业务对象缩小范围。
                </p>
              </div>
            </SettingsCard>
          </SettingsSection>
        </div>
      </template>
      <template #models>
        <SearchSettings @saved="settings = $event" />
      </template>
    </ContentTabs>
    <USkeleton v-else-if="busy" class="h-64 w-full" />
    <UButton v-else label="重新加载" color="neutral" variant="outline" class="m-6" @click="load" />
  </section>
</template>
