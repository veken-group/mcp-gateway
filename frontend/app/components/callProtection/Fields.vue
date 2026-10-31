<script setup lang="ts">
import { callProtectionFields as fields } from "~/constants/callProtection";
import type {
  CallProtection,
  CallProtectionPolicy,
} from "~/types/callProtection";
withDefaults(defineProps<{ bordered?: boolean; collapsible?: boolean; settings?: boolean }>(), {
  bordered: true,
  collapsible: true,
});
const model = defineModel<CallProtection>({ required: true });
const defaults = ref<CallProtectionPolicy>();
const error = ref("");
function update(key: keyof CallProtectionPolicy, value: string | number) {
  model.value = { ...model.value, [key]: value === "" ? null : Number(value) };
}
async function load() {
  error.value = "";
  try {
    const { data } = await useGetFetch<CallProtectionPolicy>(
      "/call-protection/defaults",
    );
    if (data.value.error) {
      error.value = data.value.error.message;
      return;
    }
    defaults.value = data.value.data;
  } catch {
    error.value = "默认配置读取失败";
  }
}
onMounted(load);
</script>
<template>
  <div v-if="settings" class="space-y-3">
    <p v-if="error" role="alert" class="text-sm text-error">{{ error }} <UButton label="重试" variant="link" @click="load" /></p>
    <SettingsCard>
      <SettingsRow v-for="field in fields" :key="field.key" :label="field.label" :description="field.help || '留空继承后台默认值。'" responsive>
        <UInput :model-value="model[field.key] == null ? '' : String(model[field.key])" type="number" :aria-label="field.label" :min="field.min" :max="field.max" :step="1"
          :placeholder="defaults ? `默认 ${defaults[field.key]}` : '继承后台配置'" class="w-full sm:w-40" @update:model-value="update(field.key, $event)" />
      </SettingsRow>
      <template v-if="Object.values(model).some((value) => value != null)" #footer>
        <UButton label="全部恢复默认" variant="link" color="neutral" size="sm" @click="model = {}" />
      </template>
    </SettingsCard>
  </div>
  <component v-else
    :is="collapsible ? 'details' : 'div'"
    class="group"
    :class="bordered ? 'rounded-lg border border-default' : ''"
  >
    <summary
      v-if="collapsible"
      :class="bordered ? 'px-4' : ''"
      class="flex cursor-pointer list-none items-center gap-2 py-3 text-sm font-medium text-highlighted"
    >
      <UIcon name="i-lucide-shield-check" class="size-4 text-muted" />
      调用保护
      <UBadge color="neutral" variant="subtle" size="sm">{{
        Object.values(model).some((v) => v != null) ? "已自定义" : "默认配置"
      }}</UBadge>
      <UIcon
        name="i-lucide-chevron-down"
        class="ml-auto size-4 text-muted transition-transform group-open:rotate-180"
      />
    </summary>
    <div class="space-y-4 pb-4" :class="bordered ? 'px-4' : ''">
      <p class="text-xs text-muted">
        留空继承后台配置。虚拟 MCP 调用还需满足上游 Server 的限制。
      </p>
      <div
        v-if="error"
        class="flex items-center justify-between gap-2 text-sm text-error"
      >
        {{ error }}<UButton label="重试" variant="link" @click="load" />
      </div>
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <UFormField
          v-for="field in fields"
          :key="field.key"
          :label="field.label"
          :help="field.help"
        >
          <UInput
            :model-value="
              model[field.key] == null ? '' : String(model[field.key])
            "
            type="number"
            :min="field.min"
            :max="field.max"
            :step="1"
            :placeholder="
              defaults ? `默认 ${defaults[field.key]}` : '继承后台配置'
            "
            class="w-full"
            @update:model-value="update(field.key, $event)"
          />
        </UFormField>
      </div>
      <UButton
        v-if="Object.values(model).some((v) => v != null)"
        label="全部恢复默认"
        color="neutral"
        variant="link"
        size="sm"
        class="p-0"
        @click="model = {}"
      />
    </div>
  </component>
</template>
