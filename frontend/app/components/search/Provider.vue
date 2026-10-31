<script setup lang="ts">
defineProps<{
  label: string;
  description: string;
  hasKey: boolean;
  disabled: boolean;
}>();
const fieldId = useId();
const showKey = ref(false);
const provider = defineModel<{ baseURL: string; model: string }>({
  required: true,
});
const apiKey = defineModel<string>("apiKey", { required: true });
const clearKey = defineModel<boolean>("clearKey", { required: true });
</script>
<template>
  <SettingsSection :title="label" :description="description">
    <fieldset :disabled="disabled" class="min-w-0">
      <legend class="sr-only">{{ label }}连接</legend>
      <SettingsCard>
        <SettingsRow
          label="Base URL"
          description="填写兼容接口地址，包含所需的路径前缀。"
          stacked
        >
          <UInput
            v-model="provider.baseURL"
            class="w-full"
            placeholder="https://model.example.com/v1"
          />
        </SettingsRow>
        <SettingsRow
          label="模型名称"
          description="填写模型服务提供的模型 ID。"
          stacked
        >
          <UInput
            v-model="provider.model"
            class="w-full"
            placeholder="服务提供的模型 ID"
          />
        </SettingsRow>
        <SettingsRow
          label="API Key"
          :description="
            hasKey
              ? '已保存凭证，留空保留。'
              : '尚未配置；内部免密服务可以留空。'
          "
          stacked
        >
          <div class="space-y-3">
            <UInput
              v-model="apiKey"
              :id="`${fieldId}-api-key`"
              :type="showKey ? 'text' : 'password'"
              :ui="{ trailing: 'pe-1' }"
              autocomplete="new-password"
              class="w-full"
              :disabled="clearKey"
              placeholder="填写新凭证"
            >
              <template #trailing>
                <UButton color="neutral" variant="link" size="sm" type="button"
                  :icon="showKey ? 'i-lucide-eye-off' : 'i-lucide-eye'"
                  :aria-label="showKey ? '隐藏 API Key' : '显示 API Key'"
                  :aria-pressed="showKey" :aria-controls="`${fieldId}-api-key`"
                  :disabled="disabled || clearKey" @click="showKey = !showKey" />
              </template>
            </UInput>
            <UCheckbox
              :id="`${fieldId}-clear-key`"
              v-model="clearKey"
              label="清除已保存的 API Key"
            />
          </div>
        </SettingsRow>
        <template v-if="$slots.footer" #footer><slot name="footer" /></template>
      </SettingsCard>
    </fieldset>
  </SettingsSection>
</template>
