<script setup lang="ts">
defineProps<{
  name?: string;
  label: string;
  description: string;
  error?: string;
  required?: boolean;
  stacked?: boolean;
  responsive?: boolean;
}>();
</script>
<template>
  <div class="py-4 first:pt-0 last:pb-0" data-settings-row>
    <UFormField
      :name="name"
      :label="label"
      :description="description"
      :error="error"
      :required="required"
      size="md"
      :class="
        stacked
          ? undefined
          : responsive
            ? 'flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4'
            : 'flex items-center justify-between gap-4'
      "
      :ui="{
        wrapper: 'min-w-0 flex-1',
        labelWrapper: 'min-h-6 justify-between gap-3',
        label: 'text-sm font-medium leading-5 text-default',
        description: 'mt-1 text-sm leading-5 text-muted',
        container: stacked ? 'mt-3' : 'mt-0 shrink-0',
        error: error ? 'sr-only' : undefined,
      }"
    >
      <template #label>
        <span class="inline-flex flex-wrap items-center gap-1.5">
          {{ label }}
          <slot name="label-suffix" />
        </span>
      </template>
      <slot />
    </UFormField>
    <p v-if="error" role="alert" class="mt-2 text-sm leading-5 text-error">
      {{ error }}
    </p>
  </div>
</template>
