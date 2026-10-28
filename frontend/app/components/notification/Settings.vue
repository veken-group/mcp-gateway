<script setup lang="ts">
import { createReusableTemplate } from "#imports";
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
import type {
  NotificationPolicy,
  NotificationSettings,
} from "~/types/notification";
const props = defineProps<{
  scope: string;
  embedded?: boolean;
  draft?: boolean;
  disabled?: boolean;
}>();
const savedScope = ref("");
const recipientDraft = ref<string[]>();
const request = useMonitorClient();
const api = useNuxtApp().$api;
const data = ref<NotificationSettings>();
const policy = ref<NotificationPolicy>();
const persisted = ref<NotificationPolicy>();
type PolicyKey = keyof NotificationPolicy;
const fieldErrors = reactive<Partial<Record<PolicyKey, string>>>({});
const pendingFields = reactive(new Set<PolicyKey>());
let saveQueue: Promise<void> = Promise.resolve();
function fieldDisabled(key: PolicyKey) {
  return props.disabled || resetting.value || (props.embedded && saving.value) || pendingFields.has(key);
}
const feedback = reactive<
  Partial<Record<PolicyKey, "saving" | "saved" | "failed">>
>({});
const feedbackTimers = new Map<PolicyKey, ReturnType<typeof setTimeout>>();
function resetFeedback() {
  for (const timer of feedbackTimers.values()) clearTimeout(timer);
  feedbackTimers.clear();
  for (const key of Object.keys(feedback)) delete feedback[key as PolicyKey];
}
function showFeedback(key: PolicyKey, state: "saving" | "saved" | "failed") {
  const old = feedbackTimers.get(key);
  if (old) clearTimeout(old);
  feedback[key] = state;
  if (state !== "saving")
    feedbackTimers.set(
      key,
      setTimeout(
        () => {
          delete feedback[key];
          feedbackTimers.delete(key);
        },
        state === "saved" ? 1800 : 3000,
      ),
    );
}
function feedbackIcon(key: PolicyKey) {
  return feedback[key] === "saved"
    ? "i-lucide-check"
    : feedback[key] === "failed"
      ? "i-lucide-x"
      : undefined;
}
function feedbackStyle(key: PolicyKey) {
  if (feedback[key] === "saving") return { root: "opacity-100" };
  if (feedback[key] === "saved")
    return {
      base: "data-[state=unchecked]:bg-success data-[state=checked]:bg-success",
      icon: "group-data-[state=unchecked]:text-success",
    };
  if (feedback[key] === "failed")
    return {
      base: "data-[state=unchecked]:bg-error data-[state=checked]:bg-error",
      icon: "group-data-[state=unchecked]:text-error",
    };
  return undefined;
}
function copyPolicy(value: NotificationPolicy): NotificationPolicy {
  return JSON.parse(JSON.stringify(value));
}
function fieldDirty(key: PolicyKey) {
  return (
    JSON.stringify(policy.value?.[key] ?? null) !==
    JSON.stringify(persisted.value?.[key] ?? null)
  );
}
function fieldError(key: PolicyKey) {
  return fieldErrors[key];
}
function clearFieldError(key: PolicyKey) {
  delete fieldErrors[key];
}
function setField<K extends PolicyKey>(key: K, value: NotificationPolicy[K]) {
  if (policy.value) policy.value[key] = value;
}
function restoreField(key: PolicyKey) {
  if (!policy.value || !persisted.value || pendingFields.has(key)) return;
  if (key === 'recipients') recipientDraft.value = undefined;
  Object.assign(policy.value, { [key]: copyPolicy(persisted.value)[key] ?? null });
  clearFieldError(key);
  const timer = feedbackTimers.get(key);
  if (timer) clearTimeout(timer);
  feedbackTimers.delete(key);
  delete feedback[key];
}
async function saveField(key: PolicyKey, rollback = false) {
  if (props.embedded || pendingFields.has(key)) return;
  const operation = sequence;
  delete fieldErrors[key];
  pendingFields.add(key);
  showFeedback(key, "saving");
  // Serialize writes so rapid edits use the latest server version.
  const previous = saveQueue;
  let release!: () => void;
  saveQueue = new Promise<void>((resolve) => { release = resolve; });
  await previous;
  try {
    if (operation !== sequence) return;
    await save(undefined, [key]);
    if (operation === sequence) showFeedback(key, "saved");
  } catch (e) {
    if (operation !== sequence) return;
    fieldErrors[key] = (e as Error).message;
    showFeedback(key, "failed");
    if (rollback && persisted.value && policy.value)
      Object.assign(policy.value, { [key]: persisted.value[key] ?? null });
  } finally {
    if (operation === sequence) pendingFields.delete(key);
    release();
  }
}
function restoreOverride(key: PolicyKey) {
  if (fieldDisabled(key)) return;
  if (key === 'recipients') recipientDraft.value = undefined;
  if (policy.value) Object.assign(policy.value, { [key]: null });
  clearFieldError(key);
  void saveField(key, true);
}
function editDuration(key: "queueSeconds" | "repeatSeconds" | "recoverySeconds", value: unknown) {
  const next = value === '' || value == null ? null : Number(value);
  setField(key, local.value && next === data.value?.global[key] ? null : next);
  clearFieldError(key);
}
const loading = ref(false),
  saving = ref(false),
  error = ref("");
let sequence = 0;
const local = computed(() => props.draft || props.scope !== "global");
const resetting = ref(false);
const overrideKeys = computed(() =>
  (Object.keys(data.value?.global ?? {}) as PolicyKey[]).filter(
    (key) => policy.value?.[key] != null,
  ),
);
function differsFromGlobal(key: PolicyKey) {
  return local.value && policy.value?.[key] != null &&
    JSON.stringify(policy.value[key]) !== JSON.stringify(data.value?.global[key]);
}
async function restoreGlobal() {
  if (!policy.value || resetting.value || pendingFields.size) return;
  const keys = [...overrideKeys.value];
  const before = copyPolicy(policy.value);
  recipientDraft.value = undefined;
  for (const key of keys) Object.assign(policy.value, { [key]: null });
  if (props.embedded) return;
  resetting.value = true;
  try { await save(undefined, keys); }
  catch { policy.value = before; }
  finally { resetting.value = false; }
}
const virtual = computed(() => props.scope.startsWith("virtual:"));
type Flag =
  | "enabled"
  | "health"
  | "sync"
  | "circuit"
  | "queue"
  | "toolChange"
  | "recovery";
const flags: { key: Flag; label: string; description: string }[] = [
  {
    key: "enabled",
    label: "邮件通知",
    description: "控制当前范围内的全部邮件通知",
  },
  {
    key: "health",
    label: "健康异常",
    description: "连续探测失败确认不可用后告警",
  },
  {
    key: "sync",
    label: "同步失败",
    description: "自动同步本轮重试耗尽，或手动同步失败后告警",
  },
  { key: "circuit", label: "熔断开启", description: "上游调用熔断开启时告警" },
  {
    key: "queue",
    label: "持续排队",
    description: "持续存在等待请求达到阈值后告警",
  },
  {
    key: "toolChange",
    label: "工具新版本",
    description: "目录变化时通知，注明已自动生效或待手动同步；首次基线不通知",
  },
  {
    key: "recovery",
    label: "恢复通知",
    description: "仅对已成功发送告警的问题发送恢复邮件",
  },
];
const visibleFlags = computed(() =>
  flags.filter(
    (f) => !virtual.value || ["enabled", "queue", "recovery"].includes(f.key),
  ),
);
const sections = computed(() => [
  {
    title: "通知渠道",
    description: "设置邮件通知和接收邮箱。",
    fields: visibleFlags.value.filter((f) => f.key === "enabled"),
  },
  {
    title: "告警与变更",
    description: virtual.value
      ? "设置当前虚拟入口的持续排队告警。"
      : "选择需要通知的告警和工具变更。",
    fields: visibleFlags.value.filter((f) => !["enabled", "recovery"].includes(f.key)),
  },
]);
type Section = (typeof sections.value)[number];
const recoverySection = computed<Section>(() => ({
  title: "恢复通知",
  description: "",
  fields: visibleFlags.value.filter((f) => f.key === "recovery"),
}));
const [DefineFlags, ReuseFlags] = createReusableTemplate<{
  section: Section;
}>();
const [DefineRecipients, ReuseRecipients] = createReusableTemplate();
const [DefineStrategy, ReuseStrategy] = createReusableTemplate();
const accordionItems = [
  {
    label: "通知方式",
    value: "channel",
    description: "设置邮件通知和收件人。",
  },
  {
    label: "通知事件",
    value: "events",
    description: "选择需要通知的告警和工具变更。",
  },
  {
    label: "提醒策略",
    value: "policy",
    description: "控制排队阈值、重复提醒和稳定恢复。",
  },
];
function effectiveFlag(key: Flag) {
  return policy.value?.[key] ?? data.value?.global[key] ?? false;
}
function setFlag(key: Flag, value: boolean) {
  if (policy.value) {
    policy.value[key] = local.value && value === data.value?.global[key] ? null : value;
    void saveField(key, true);
  }
}
const durations: {
  key: "queueSeconds" | "repeatSeconds" | "recoverySeconds";
  label: string;
  min: number;
  max: number;
  note: string;
}[] = [
  {
    key: "queueSeconds",
    label: "持续排队阈值（秒）",
    min: 5,
    max: 86400,
    note: "持续存在排队才触发",
  },
  {
    key: "repeatSeconds",
    label: "重复提醒间隔（秒）",
    min: 60,
    max: 604800,
    note: "同一问题在间隔内去重",
  },
  {
    key: "recoverySeconds",
    label: "稳定恢复时间（秒）",
    min: 1,
    max: 3600,
    note: "用于排队清空、熔断关闭；健康与同步沿用各自恢复判定",
  },
];
const recipientInputs = computed({
  get: () => {
    const values = recipientDraft.value ?? policy.value?.recipients ?? data.value?.global.recipients ?? [];
    return values.length ? [...values] : [''];
  },
  set: (values: string[]) => {
    recipientDraft.value = [...values];
    clearFieldError('recipients');
    if (!policy.value) return;
    const next = values.flatMap((value) => value.split(/[\n;,；]+/)).map((value) => value.trim()).filter(Boolean);
    policy.value.recipients = local.value && JSON.stringify(next) === JSON.stringify(data.value?.global.recipients ?? []) ? null : next;
  },
});
async function load() {
  recipientDraft.value = undefined;
  const seq = ++sequence;
  resetFeedback();
  loading.value = true;
  error.value = "";
  data.value = undefined;
  savedScope.value = "";
  pendingFields.clear();
  policy.value = undefined;
  persisted.value = undefined;
  for (const key of Object.keys(fieldErrors))
    delete fieldErrors[key as PolicyKey];
  try {
    const result = await request<NotificationSettings>(
      `/notifications/settings?scope=${encodeURIComponent(props.scope)}`,
    );
    if (seq !== sequence) return;
    data.value = result;
    policy.value = structuredClone(
      props.draft
        ? ({} as NotificationPolicy)
        : local.value
          ? result.policy
          : result.effective,
    );
    persisted.value = copyPolicy(policy.value);
  } catch (e) {
    if (seq === sequence) error.value = (e as Error).message;
  } finally {
    if (seq === sequence) loading.value = false;
  }
}
async function save(scopeOverride?: string, keys?: PolicyKey[]) {
  if (!data.value || !policy.value || loading.value)
    throw new Error("通知配置尚未加载，请稍后重试");
  saving.value = true;
  error.value = "";
  const scope = scopeOverride || savedScope.value || props.scope,
    seq = sequence;
  const submitted = copyPolicy(
    keys && persisted.value ? persisted.value : policy.value,
  );
  if (keys)
    for (const key of keys)
      Object.assign(submitted, { [key]: policy.value[key] ?? null });
  try {
    const result = await api<{
      success: boolean;
      message?: string;
      data: NotificationSettings;
    }>(`/notifications/settings?scope=${encodeURIComponent(scope)}`, {
      method: "PUT",
      body: {
        version: props.draft && !savedScope.value ? 0 : data.value.version,
        policy: submitted,
      },
      retry: 0,
      onResponse({ response }) {
        if (response.status >= 400 || !response._data?.success)
          throw new Error(response._data?.message || "保存失败");
      },
    });
    if (seq !== sequence) throw new Error("通知配置范围已变化，请重试");
    savedScope.value = scope;
    data.value = result.data;
    const updated = copyPolicy(
      local.value ? result.data.policy : result.data.effective,
    );
    persisted.value = updated;
    if (!keys || keys.includes('recipients')) recipientDraft.value = undefined;
    if (keys) {
      for (const key of keys)
        Object.assign(policy.value, { [key]: updated[key] ?? null });
    } else policy.value = copyPolicy(updated);
    return true;
  } catch (e) {
    if (seq === sequence && !keys) error.value = (e as Error).message;
    throw e;
  } finally {
    saving.value = false;
  }
}
function validate() {
  if (loading.value || !data.value || !policy.value)
    throw new Error("通知配置尚未加载，请稍后重试");
}
defineExpose({
  save, validate, restoreGlobal, resetting,
  overrideCount: computed(() => overrideKeys.value.length),
  ready: computed(() => !!data.value && !!policy.value && !loading.value),
  resetDisabled: computed(() => props.disabled || pendingFields.size > 0),
});
watch(() => props.scope, load, { immediate: true });
onBeforeUnmount(() => {
  sequence++;
  resetFeedback();
});
</script>
<template>
  <DefineFlags v-slot="{ section }">
    <NotificationSettingsRow v-for="flag in section.fields" :key="flag.key"
      :name="flag.key" :label="flag.label" :description="flag.description" :error="fieldError(flag.key)">
      <template #label-suffix>
        <NotificationOverrideControl v-if="differsFromGlobal(flag.key)" :label="flag.label"
          :disabled="fieldDisabled(flag.key)" @restore="restoreOverride(flag.key)" />
      </template>
          <div class="flex shrink-0 items-center gap-3">
            <USwitch
              :aria-label="flag.label"
              :model-value="effectiveFlag(flag.key)"
              :loading="feedback[flag.key as Flag] === 'saving'"
              :color="
                feedback[flag.key as Flag] === 'saved'
                  ? 'success'
                  : feedback[flag.key as Flag] === 'failed'
                    ? 'error'
                    : 'primary'
              "
              :checked-icon="feedbackIcon(flag.key)"
              :unchecked-icon="feedbackIcon(flag.key)"
              :ui="feedbackStyle(flag.key)"
              :disabled="fieldDisabled(flag.key)"
              @update:model-value="(v) => setFlag(flag.key, v)"
            />
          </div>
    </NotificationSettingsRow>
  </DefineFlags>
  <DefineRecipients>
    <div>
      <NotificationSettingsCard>
        <ReuseFlags :section="sections[0]!" />
        <NotificationSettingsRow stacked name="recipients"
          label="邮件地址"
          description="每项一个邮箱，可添加多个收件人。"
          :error="fieldError('recipients')"
        >
          <template #label-suffix>
            <NotificationOverrideControl v-if="differsFromGlobal('recipients')" label="邮件地址"
              :disabled="fieldDisabled('recipients')" @restore="restoreOverride('recipients')" />
          </template>
          <div class="relative flex flex-col items-stretch gap-3">
            <fieldset :disabled="fieldDisabled('recipients')" class="min-w-0 w-full"
              :class="fieldDisabled('recipients') ? 'opacity-60' : undefined"
              aria-label="邮件收件人">
              <ProFormFieldDynamicInput v-model="recipientInputs" :disabled="fieldDisabled('recipients')" />
            </fieldset>
            <div
              v-if="!embedded && fieldDirty('recipients')"
              class="flex self-end items-center gap-1 xl:absolute xl:left-[calc(100%+2.5rem)] xl:top-0.5"
            >
              <UFieldGroup size="md">
              <UTooltip text="保存修改">
                <UButton size="sm" icon="i-lucide-check" label="保存" variant="outline"
                  class="whitespace-nowrap" :ui="{ leadingIcon: 'size-4' }"
                  aria-label="修改邮件收件人"
                  :loading="pendingFields.has('recipients')"
                  :disabled="fieldDisabled('recipients')"
                  @click="saveField('recipients')" />
              </UTooltip>
              <NotificationConfirmReset outlined label="复原" action-label="复原邮件收件人"
                :disabled="fieldDisabled('recipients')"
                @confirm="restoreField('recipients')" />
              </UFieldGroup>
            </div>
          </div>
        </NotificationSettingsRow>
      </NotificationSettingsCard>
    </div>
  </DefineRecipients>
  <DefineStrategy>
    <div>
      <NotificationSettingsCard>
        <NotificationSettingsRow v-for="field in durations" :key="field.key" :name="field.key" :responsive="!embedded"
          :label="field.label.replace('（秒）', '')"
          :description="field.key === 'recoverySeconds' ? '排队清空、熔断关闭后的稳定时长' : field.note"
          :error="fieldError(field.key)">
          <template #label-suffix>
            <NotificationOverrideControl v-if="differsFromGlobal(field.key)" :label="field.label"
              :disabled="fieldDisabled(field.key)" @restore="restoreOverride(field.key)" />
          </template>
          <div class="flex shrink-0 items-center gap-2">
            <div class="relative">
              <UFieldGroup size="md">
                <UInput
                  :id="`notification-value-${field.key}`"
                  :model-value="local && policy![field.key] == null ? data!.global[field.key] ?? undefined : policy![field.key] ?? undefined"
                  type="number"
                  :disabled="fieldDisabled(field.key)"
                  :min="field.min"
                  :max="field.max"
                  :aria-label="field.label"
                  class="w-32"
                  @update:model-value="(value) => editDuration(field.key, value)"
                >
                  <template #trailing><span class="text-sm text-muted">秒</span></template>
                </UInput>
                <template v-if="!embedded && fieldDirty(field.key)">
                  <UTooltip text="保存修改">
                    <UButton icon="i-lucide-check" label="保存" variant="outline"
                      class="whitespace-nowrap" :ui="{ leadingIcon: 'size-4' }"
                      :aria-label="`修改${field.label}`"
                      :loading="pendingFields.has(field.key)"
                      :disabled="fieldDisabled(field.key)"
                      @click="saveField(field.key)" />
                  </UTooltip>
                  <NotificationConfirmReset outlined label="复原" :action-label="`复原${field.label}`"
                    :disabled="fieldDisabled(field.key)"
                    @confirm="restoreField(field.key)" />
                </template>
              </UFieldGroup>
            </div>
          </div>
        </NotificationSettingsRow>
        <ReuseFlags :section="recoverySection" />
      </NotificationSettingsCard>
    </div>
  </DefineStrategy>
  <div class="flex flex-col gap-6">
    <USkeleton v-if="loading" class="h-64 w-full" />
    <UAlert
      v-if="error"
      color="error"
      variant="subtle"
      title="通知配置未完成"
      :description="error"
    />
    <UButton
      v-if="error && !data"
      label="重试"
      variant="outline"
      class="self-start"
      @click="load"
    />
    <template v-if="data && policy">
      <div v-if="local && !embedded" class="flex items-center justify-between gap-3 rounded-lg bg-elevated/50 px-3 py-2.5">
        <div class="flex items-center gap-2 text-sm">
          <UIcon :name="overrideKeys.length ? 'i-lucide-sliders-horizontal' : 'i-lucide-link'" class="size-4 text-muted" />
          <span>{{ overrideKeys.length ? `已自定义 ${overrideKeys.length} 项` : '继承全局配置' }}</span>
        </div>
        <NotificationConfirmReset v-if="overrideKeys.length"
          label="恢复全局" action-label="恢复全局配置" :loading="resetting"
          :disabled="disabled || pendingFields.size > 0" @confirm="restoreGlobal" />
      </div>
      <UAlert
        v-if="!data.smtpEnabled"
        color="warning"
        variant="subtle"
        icon="i-lucide-mail-warning"
        title="SMTP 未启用"
        description="请在后端启用 SMTP 并重启服务。规则可先保存。"
      />
      <UAlert
        v-if="virtual"
        color="info"
        variant="subtle"
        title="当前入口的排队通知"
        description="上游健康、同步、熔断和工具版本通知，请在对应 Server 配置。"
      />
      <template v-if="embedded">
        <NotificationSettingsSection v-for="item in accordionItems" :key="item.value"
          :title="item.label" :description="item.description">
          <ReuseRecipients v-if="item.value === 'channel'" />
          <NotificationSettingsCard v-else-if="item.value === 'events'">
            <ReuseFlags :section="sections[1]!" />
          </NotificationSettingsCard>
          <ReuseStrategy v-else />
        </NotificationSettingsSection>
      </template>
      <template v-else>
        <NotificationSettingsSection v-for="section in sections" :key="section.title"
          :title="section.title" :description="section.description">
          <ReuseRecipients v-if="section.fields.some((field) => field.key === 'enabled')" />
          <NotificationSettingsCard v-else>
            <ReuseFlags :section="section" />
          </NotificationSettingsCard>
        </NotificationSettingsSection>
        <NotificationSettingsSection title="提醒与恢复策略" description="控制持续排队判定、重复提醒和稳定恢复时间。">
          <ReuseStrategy />
        </NotificationSettingsSection>
      </template>
    </template>
  </div>
</template>
