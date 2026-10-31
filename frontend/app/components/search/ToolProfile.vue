<script setup lang="ts">
import type {
  SearchProfile,
  ToolSearchIndex,
  SearchSettings,
  ToolEnrichment,
} from "~/types/toolSearch";
const props = defineProps<{ toolId: number }>();
const request = useToolTestClient();
const toast = useToast();
const profile = ref<SearchProfile>(),
  settings = ref<SearchSettings>();
const purpose = ref(""),
  tags = ref(""),
  aliases = ref("");
const busy = ref(false);
const indexBusy = ref(false);
const vectorIndex = ref<ToolSearchIndex>();
const feedback = useActionFeedback();
const { completed } = feedback;
const list = (text: string) =>
  text
    .split(/[,，\n]/)
    .map((x) => x.trim())
    .filter(Boolean);
const enrichment = computed<ToolEnrichment>(() => ({
  purpose: purpose.value,
  tags: list(tags.value),
  aliases: list(aliases.value),
}));
const unsaved = computed(
  () =>
    JSON.stringify(enrichment.value) !==
    JSON.stringify({
      purpose: profile.value?.draft.purpose || "",
      tags: profile.value?.draft.tags || [],
      aliases: profile.value?.draft.aliases || [],
    }),
);
function apply(value: SearchProfile) {
  profile.value = value;
  const draft = value.hasDraft
    ? value.draft
    : value.publishedStale
      ? undefined
      : value.published;
  purpose.value = draft?.purpose || "";
  tags.value = (draft?.tags || []).join(", ");
  aliases.value = (draft?.aliases || []).join(", ");
}
async function load() {
  feedback.reset();
  busy.value = true;
  try {
    const [value, config, index] = await Promise.all([
      request<SearchProfile>(`/tools/${props.toolId}/enrichment`),
      request<SearchSettings>("/search/settings"),
      request<ToolSearchIndex>(`/tools/${props.toolId}/search-index`),
    ]);
    apply(value);
    settings.value = config;
    vectorIndex.value = index;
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
async function update(action: "draft" | "generate" | "publish") {
  if (!profile.value) return;
  busy.value = true;
  feedback.reset();
  try {
    const value = await request<SearchProfile>(
      `/tools/${props.toolId}/enrichment/${action === "generate" ? "draft" : action}`,
      {
        method: "POST",
        body: {
          version: profile.value.version,
          sourceHash: profile.value.sourceHash,
          enrichment: enrichment.value,
          generate: action === "generate",
        },
      },
    );
    apply(value);
    if (action === "publish") vectorIndex.value = await request<ToolSearchIndex>(`/tools/${props.toolId}/search-index`);
    feedback.complete(action);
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
async function reindex() {
  if (busy.value || indexBusy.value) return;
  indexBusy.value = true;
  feedback.reset();
  try {
    vectorIndex.value = await request<ToolSearchIndex>(`/tools/${props.toolId}/search-index`, { method: 'POST' });
    feedback.complete('index');
  } catch (e) {
    toast.add({ title: '向量化未完成', description: (e as Error).message, color: 'error' });
  } finally { indexBusy.value = false; }
}
watch([purpose, tags, aliases], () => {
  if (!busy.value) feedback.reset();
}, { flush: "sync" });
watch(() => props.toolId, load, { immediate: true });
</script>
<template>
  <section
    class="mt-6 border-t border-default pt-5 space-y-4"
    aria-label="工具检索信息"
  >
    <div>
      <h3 class="font-medium">工具检索信息</h3>
      <p class="mt-1 text-sm text-muted">
        补充用途、标签和别名，不修改上游工具定义。草稿审核发布后参与搜索。
      </p>
    </div>
    <template v-if="profile">
      <UAlert
        v-if="profile.publishedStale || profile.draftStale"
        title="上游定义已变化"
        description="旧增强信息已停用，搜索使用最新原始定义。请重新核对草稿后发布。"
        color="warning"
        variant="soft"
      />
      <UFormField label="用途"
        ><UTextarea
          v-model="purpose"
          :rows="3"
          :maxlength="1000"
          class="w-full"
          :disabled="busy || indexBusy"
      /></UFormField>
      <UFormField label="标签" help="使用逗号分隔，最多 20 项"
        ><UInput
          v-model="tags"
          class="w-full"
          :disabled="busy || indexBusy"
          placeholder="订单, 查询"
      /></UFormField>
      <UFormField label="别名" help="使用逗号分隔，最多 20 项"
        ><UInput
          v-model="aliases"
          class="w-full"
          :disabled="busy || indexBusy"
          placeholder="失败订单, 查询订单状态"
      /></UFormField>
      <div class="flex flex-wrap gap-2">
        <UButton
          :label="completed === 'draft' ? '已保存' : '保存草稿'"
          :icon="completed === 'draft' ? 'i-lucide-check' : 'i-lucide-save'"
          class="w-auto justify-center"
          aria-live="polite"
          :color="completed === 'draft' ? 'success' : 'primary'"
          variant="soft"
          :loading="busy"
          :disabled="indexBusy"
          @click="update('draft')"
        /><UButton
          :label="completed === 'generate' ? '已生成' : profile.hasDraft || profile.published.purpose ? 'AI 重新生成' : 'AI 生成草稿'"
          :icon="completed === 'generate' ? 'i-lucide-check' : 'i-lucide-sparkles'"
          class="w-auto justify-center"
          aria-live="polite"
          :color="completed === 'generate' ? 'success' : 'primary'"
          variant="soft"
          :disabled="busy || indexBusy || !settings?.toolGenerationEnabled"
          @click="update('generate')"
        /><UButton
          :label="completed === 'publish' ? '已发布' : '审核并发布'"
          :icon="completed === 'publish' ? 'i-lucide-check' : 'i-lucide-upload'"
          class="w-auto justify-center"
          aria-live="polite"
          :color="completed === 'publish' ? 'success' : 'primary'"
          :disabled="busy || indexBusy || !profile.hasDraft || profile.draftStale || unsaved"
          @click="update('publish')"
        />
      </div>
      <p v-if="!settings?.toolGenerationEnabled" class="text-xs text-muted">
        工具信息 AI 生成默认关闭；可在 <NuxtLink to="/unified-entry?tab=models" class="text-primary">LLM 配置</NuxtLink>中启用。人工编辑不受此开关限制。
      </p>
      <div v-if="vectorIndex" class="flex flex-wrap items-center justify-between gap-3 border-t border-default pt-4">
        <div class="space-y-1">
          <div class="flex items-center gap-2 text-sm font-medium">
            向量索引
            <UBadge :label="!vectorIndex.configured ? '未配置模型' : !vectorIndex.available ? '工具已停用' : vectorIndex.indexed ? '已更新' : vectorIndex.stale ? '需要重新向量化' : '尚未向量化'"
              :color="vectorIndex.indexed ? 'success' : 'neutral'" variant="soft" size="sm" />
          </div>
          <p class="text-xs text-muted">仅重建当前工具，使用最新定义及已发布的检索信息；未发布草稿不参与。</p>
        </div>
        <UButton :label="completed === 'index' ? '已重新向量化' : '重新向量化'"
          :icon="completed === 'index' ? 'i-lucide-check' : 'i-lucide-refresh-cw'"
          :color="completed === 'index' ? 'success' : 'neutral'" variant="outline"
          :loading="indexBusy" :disabled="busy || !vectorIndex.configured || !vectorIndex.available" @click="reindex" />
      </div>
    </template>
    <UButton
      v-else
      label="重新读取"
      variant="ghost"
      color="neutral"
      :loading="busy"
      @click="load"
    />
  </section>
</template>
