<script setup lang="ts">
import type { SearchSettings } from "~/types/toolSearch";
type ProviderKind = "embedding" | "generation";
type Block = ProviderKind | "permissions";
const emit = defineEmits<{ saved: [settings: SearchSettings] }>();
const request = useToolTestClient();
const toast = useToast();
const settings = ref<SearchSettings>();
const persisted = ref<SearchSettings>();
const keys = reactive({ embedding: "", generation: "" });
const clearKeys = reactive({ embedding: false, generation: false });
const loading = ref(false);
const saving = ref<Block>();
const testing = reactive<Record<ProviderKind, boolean>>({ embedding: false, generation: false });
const testResults = reactive<Record<ProviderKind, { success: boolean; message: string } | undefined>>({ embedding: undefined, generation: undefined });
const testControllers: Partial<Record<ProviderKind, AbortController>> = {};
function clearTest(kind: ProviderKind) {
  testControllers[kind]?.abort();
  delete testControllers[kind];
  testing[kind] = false;
  testResults[kind] = undefined;
}
async function testProvider(kind: ProviderKind) {
  if (!settings.value || testing[kind]) return;
  const controller = new AbortController();
  testControllers[kind] = controller;
  testing[kind] = true;
  testResults[kind] = undefined;
  try {
    const body: Record<string, unknown> = { kind, provider: { ...settings.value[kind] }, version: settings.value.version };
    if (clearKeys[kind] || keys[kind]) body.key = clearKeys[kind] ? "" : keys[kind];
    const result = await request<{ durationMS: number; dimensions?: number }>("/search/settings/test", {
      method: "POST", body, signal: controller.signal, timeout: 35000,
    });
    if (controller.signal.aborted) return;
    testResults[kind] = { success: true, message: `连接成功 · ${result.durationMS} ms${result.dimensions ? ` · ${result.dimensions} 维` : ""}` };
  } catch (error) {
    if (!controller.signal.aborted) testResults[kind] = { success: false, message: (error as Error).message || "测试失败" };
  } finally {
    if (testControllers[kind] === controller) {
      testing[kind] = false;
      delete testControllers[kind];
    }
  }
}
onBeforeUnmount(() => { clearTest("embedding"); clearTest("generation"); });
const completedTimers: Partial<Record<Block, ReturnType<typeof setTimeout>>> = {};
onBeforeUnmount(() => { Object.values(completedTimers).forEach(clearTimeout); });
const completed = reactive<Record<Block, boolean>>({
  embedding: false,
  generation: false,
  permissions: false,
});
const providers = [
  {
    key: "embedding" as const,
    label: "Embedding 模型",
    description: "将工具说明和搜索语句转换为向量，用于语义检索。",
  },
  {
    key: "generation" as const,
    label: "生成模型",
    description: "为工具用途和入口描述生成待审核草稿。仅在主动生成时调用。",
  },
];
const clone = (value: SearchSettings): SearchSettings =>
  JSON.parse(JSON.stringify(value));
async function load() {
  loading.value = true;
  try {
    const value = await request<SearchSettings>("/search/settings");
    persisted.value = clone(value);
    settings.value = clone(value);
  } catch (e) {
    toast.add({
      title: "操作未完成",
      description: (e as Error).message,
      color: "error",
      duration: 5000,
    });
  } finally {
    loading.value = false;
  }
}
async function save(block: Block) {
  if (!settings.value || !persisted.value || saving.value) return false;
  if (block !== "permissions" && (!testResults[block]?.success || testing[block])) return false;
  clearTimeout(completedTimers[block]);
  saving.value = block;
  completed[block] = false;
  try {
    // Save this block against the persisted snapshot, preserving other local edits.
    const body: Record<string, unknown> = { ...clone(persisted.value) };
    if (block === "permissions") {
      body.toolGenerationEnabled = settings.value.toolGenerationEnabled;
      body.entryGenerationEnabled = settings.value.entryGenerationEnabled;
      body.searchRerankEnabled = settings.value.searchRerankEnabled;
      body.searchRerankThinking = settings.value.searchRerankThinking || "";
    } else {
      body[block] = { ...settings.value[block] };
      if (clearKeys[block] || keys[block])
        body[`${block}Key`] = clearKeys[block] ? "" : keys[block];
    }
    const value = await request<SearchSettings>("/search/settings", {
      method: "PUT",
      body,
    });
    persisted.value = clone(value);
    settings.value.version = value.version;
    if (block === "permissions") {
      settings.value.toolGenerationEnabled = value.toolGenerationEnabled;
      settings.value.entryGenerationEnabled = value.entryGenerationEnabled;
      settings.value.searchRerankEnabled = value.searchRerankEnabled;
      settings.value.searchRerankThinking = value.searchRerankThinking || "";
    } else {
      settings.value[block] = { ...value[block] };
      settings.value.hasEmbeddingKey = value.hasEmbeddingKey;
      settings.value.hasGenerationKey = value.hasGenerationKey;
      keys[block] = "";
      clearKeys[block] = false;
    }
    completed[block] = true;
    completedTimers[block] = setTimeout(() => { completed[block] = false; }, 2000);
    emit("saved", value);
    return true;
  } catch (e) {
    if (block === "permissions" && settings.value && persisted.value) {
      settings.value.toolGenerationEnabled = persisted.value.toolGenerationEnabled;
      settings.value.entryGenerationEnabled = persisted.value.entryGenerationEnabled;
      settings.value.searchRerankEnabled = persisted.value.searchRerankEnabled;
      settings.value.searchRerankThinking = persisted.value.searchRerankThinking || "";
    }
    toast.add({
      title: "操作未完成",
      description: (e as Error).message,
      color: "error",
      duration: 5000,
    });
    return false;
  } finally {
    saving.value = undefined;
  }
}
for (const { key } of providers) {
  watch(
    () => [settings.value?.[key], keys[key], clearKeys[key]],
    () => { clearTest(key); if (!saving.value) completed[key] = false; },
    { deep: true, flush: "sync" },
  );
}
async function savePermission(
  key: "toolGenerationEnabled" | "entryGenerationEnabled" | "searchRerankEnabled",
  value: boolean,
) {
  if (!settings.value || saving.value) return false;
  if (settings.value[key] === value) return true;
  settings.value[key] = value;
  return await save("permissions");
}
async function saveRerankThinking(value: unknown) {
  const mode = value === "default" ? "" : value;
  if (!settings.value || saving.value || (mode !== "" && mode !== "disabled" && mode !== "enabled")) return;
  if ((settings.value.searchRerankThinking || "") === mode) return;
  settings.value.searchRerankThinking = mode;
  await save("permissions");
}
onMounted(load);
</script>

<template>
  <section aria-label="搜索模型与 AI 生成配置" class="min-w-0 space-y-8">
    <template v-if="settings">
      <SearchProvider
        v-for="provider in providers"
        :key="provider.key"
        v-model="settings[provider.key]"
        v-model:api-key="keys[provider.key]"
        v-model:clear-key="clearKeys[provider.key]"
        :label="provider.label"
        :description="provider.description"
        :has-key="provider.key === 'embedding' ? settings.hasEmbeddingKey : settings.hasGenerationKey"
        :disabled="!!saving"
      >
        <template #footer>
          <div class="mr-4 min-w-0 flex-1 space-y-2">
            <UButton label="测试连接" icon="i-lucide-plug-zap" color="neutral" variant="outline"
              :loading="testing[provider.key]" :disabled="!!saving" @click="testProvider(provider.key)" />
            <p v-if="testResults[provider.key]" role="status" class="text-sm break-words"
              :class="testResults[provider.key]?.success ? 'text-success' : 'text-error'">{{ testResults[provider.key]?.message }}</p>
          </div>
          <UButton
            :label="completed[provider.key] ? '已保存' : '保存配置'"
            :icon="completed[provider.key] ? 'i-lucide-check' : 'i-lucide-save'"
            :color="completed[provider.key] ? 'success' : 'primary'"
            class="w-auto shrink-0 self-start justify-center"
            aria-live="polite"
            :loading="saving === provider.key"
            :disabled="!!saving || testing[provider.key] || !testResults[provider.key]?.success"
            :title="testResults[provider.key]?.success ? undefined : '请先测试当前配置，连接成功后即可保存'"
            @click="save(provider.key)"
          />
        </template>
      </SearchProvider>
      <SettingsSection title="检索复核" description="使用上面的生成模型细读候选工具及参数，区分相似工具并排除不适用项。每次非精确名称检索会额外请求模型；不会生成或发布工具草稿。">
        <SettingsCard>
          <SettingsRow label="模型复核候选" description="默认关闭。启用后作用于各入口的混合检索；模型不可用时返回基础候选并提示。" responsive>
            <SettingsAutoSwitch :model-value="!!settings.searchRerankEnabled" :save="(value) => savePermission('searchRerankEnabled', value)" label="模型复核候选" :disabled="!!saving" />
          </SettingsRow>
          <SettingsRow label="复核思考模式" description="仅影响检索复核，选择后自动保存。关闭思考可减少延迟；开启/关闭需模型服务支持 thinking 参数，不支持时请选择服务默认。" responsive>
            <USelect :model-value="settings.searchRerankThinking || 'default'" aria-label="复核思考模式" class="w-full sm:w-40" :disabled="!!saving"
              :items="[{label:'服务默认',value:'default'},{label:'关闭思考',value:'disabled'},{label:'开启思考',value:'enabled'}]" @update:model-value="saveRerankThinking" />
          </SettingsRow>
        </SettingsCard>
      </SettingsSection>
      <SettingsSection title="生成权限" description="按需开启生成权限，生成内容审核发布后才会生效。">
        <SettingsCard>
          <SettingsRow label="工具信息增强" description="允许生成用途、标签和别名，在工具定义弹窗中发起。" responsive>
            <SettingsAutoSwitch :model-value="settings.toolGenerationEnabled" :save="(value) => savePermission('toolGenerationEnabled', value)" label="允许生成工具信息草稿" :disabled="!!saving" />
          </SettingsRow>
          <SettingsRow label="入口描述生成" description="允许为三个固定工具生成描述，在入口配置中发起。" responsive>
            <SettingsAutoSwitch :model-value="settings.entryGenerationEnabled" :save="(value) => savePermission('entryGenerationEnabled', value)" label="允许生成入口描述草稿" :disabled="!!saving" />
          </SettingsRow>
        </SettingsCard>
      </SettingsSection>
    </template>
    <USkeleton v-else-if="loading" class="h-64 w-full" />
    <UButton v-else label="重新加载" color="neutral" variant="outline" @click="load" />
  </section>
</template>
