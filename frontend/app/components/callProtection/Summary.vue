<script setup lang="ts">
import { callProtectionFields, customCallProtectionFields } from "~/constants/callProtection";
import type { CallProtection, CallProtectionPolicy } from "~/types/callProtection";
const props = defineProps<{ policy?: CallProtection; compact?: boolean }>();
const fields = computed(() => customCallProtectionFields(props.policy));
function text(key: keyof CallProtectionPolicy) {
  const value = props.policy?.[key];
  if (value == null) return '—';
  if (key === 'requestsPerSecond') return value ? `${value} 次 / 秒` : '不限频';
  if (key === 'maxQueued' && value === 0) return '不排队';
  return String(value);
}
</script>
<template>
  <DetailLayout v-if="fields.length" :compact="compact" title="调用保护" icon="i-lucide-shield" description-tooltip description="仅展示当前 Server 自定义的调用保护项；其余项目继承后台默认配置。">
    <template v-if="fields.length < callProtectionFields.length" #badges>
      <UBadge label="其余继承默认" color="neutral" variant="soft" size="sm" />
    </template>
    <DetailField v-for="field in fields" :key="field.key" :label="field.label">
      <span class="tabular-nums">{{ text(field.key) }}</span>
    </DetailField>
  </DetailLayout>
</template>
