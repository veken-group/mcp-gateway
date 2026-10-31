<script setup lang="ts">
import type { VNode } from "vue";
import type { VFormFieldProps } from "v-nuxt-ui/types";
import * as z from "zod";

type NamedField = VFormFieldProps & { name: string };
const props = defineProps<{
  fields: VFormFieldProps[];
  modelValue: Record<string, any>;
  loading?: boolean;
}>();
const emit = defineEmits<{
  "update:modelValue": [value: Record<string, any>];
  triggerSubmit: [event: Event];
}>();
const form = useTemplateRef("form");
const visibleFields = computed(() =>
  props.fields.filter((field): field is NamedField => !field.hidden && !!field.name),
);
const schema = computed(() => {
  const shape: Record<string, z.ZodType> = {};
  for (const field of visibleFields.value) {
    if (field.disabled || !field.zodType) continue;
    shape[field.name] = toValue(field.required) === false
      ? field.zodType.optional()
      : field.zodType;
  }
  return z.object(shape);
});

// Keep the functional component identity stable across field updates. Creating
// this function in the template would remount custom inputs on each keystroke.
const CustomField = ({ node }: { node: VNode }) => node;

function required(field: VFormFieldProps) {
  if (field.disabled) return false;
  return toValue(field.required) ?? (
    field.zodType ? !field.zodType.safeParse(undefined).success : false
  );
}
function update(name: string, value: unknown) {
  emit("update:modelValue", { ...props.modelValue, [name]: value });
}
defineExpose({ validate: () => form.value?.validate({}) });
</script>

<template>
  <UForm
    ref="form"
    :schema="schema"
    :state="modelValue"
    :validate-on="['change']"
    @submit="emit('triggerSubmit', $event)"
  >
    <SettingsCard>
      <SettingsRow
        v-for="field in visibleFields"
        :key="field.name"
        :name="field.name"
        :label="field.label || ''"
        :description="field.help || ''"
        :required="required(field)"
        :responsive="field.type === 'switch' || field.type === 'select'"
        :stacked="field.type !== 'switch' && field.type !== 'select'"
      >
        <USwitch
          v-if="field.type === 'switch'"
          :model-value="!!modelValue[field.name]"
          :aria-label="field.label"
          :disabled="loading || field.disabled"
          @update:model-value="update(field.name, $event)"
        />
        <USelect
          v-else-if="field.type === 'select'"
          :model-value="modelValue[field.name]"
          :items="field.items"
          :aria-label="field.label"
          :disabled="loading || field.disabled"
          class="w-full sm:w-56"
          @update:model-value="update(field.name, $event)"
        />
        <UTextarea
          v-else-if="field.type === 'textarea'"
          :model-value="String(modelValue[field.name] ?? '')"
          :rows="2"
          :aria-label="field.label"
          :disabled="loading || field.disabled"
          class="w-full"
          @update:model-value="update(field.name, $event)"
        />
        <CustomField v-else-if="field.type === 'custom'" :node="field.component" />
        <UInput
          v-else
          :model-value="String(modelValue[field.name] ?? '')"
          :placeholder="field.placeholder"
          :aria-label="field.label"
          :disabled="loading || field.disabled"
          class="w-full"
          @update:model-value="update(field.name, $event)"
        />
      </SettingsRow>
    </SettingsCard>
  </UForm>
</template>
