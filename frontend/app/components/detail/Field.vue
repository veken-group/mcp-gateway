<script setup lang="ts">
defineProps<{ label: string; icon?: string; mono?: boolean }>();
</script>
<template>
  <div class="flex min-w-0 flex-col gap-1">
    <dt class="text-xs leading-4 font-normal text-muted">{{ label }}</dt>
    <dd
      class="min-w-0 whitespace-normal break-words text-sm leading-5 font-medium text-highlighted"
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
