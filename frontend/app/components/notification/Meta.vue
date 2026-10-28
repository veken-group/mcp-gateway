<script setup lang="ts">
defineProps<{ icon: string; label: string; value: string; detail?: string }>();
</script>
<template>
  <UTooltip :text="detail ? `${label}：${detail}` : label">
    <span class="inline-flex items-center gap-1.5 text-xs leading-4 text-muted" :aria-label="`${label}：${detail ?? value}`">
      <UIcon mode="svg" :name="icon" class="size-3.5 shrink-0 text-dimmed" />
      <span class="tabular-nums">{{ value }}</span>
    </span>
  </UTooltip>
</template>
