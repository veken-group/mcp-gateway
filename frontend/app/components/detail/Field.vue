<script setup lang="ts">
defineProps<{ label: string; icon?: string; mono?: boolean }>();
</script>
<template>
  <div class="min-w-0 space-y-2">
    <dt class="text-xs text-muted">{{ label }}</dt>
    <dd
      class="min-w-0 break-words leading-6 text-default"
      :class="[
        { 'font-mono break-all': mono },
        icon ? 'flex items-start gap-2' : '',
      ]"
    >
      <UIcon v-if="icon" :name="icon" class="mt-1 size-4 shrink-0 text-muted" />
      <slot />
    </dd>
  </div>
</template>
