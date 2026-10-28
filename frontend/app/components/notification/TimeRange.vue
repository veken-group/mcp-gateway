<script setup lang="ts">
const props = defineProps<{ start: string; end?: string | null }>();
const startLabel = computed(() => formatBeijingShortTime(props.start));
const endLabel = computed(() => {
  if (!props.end) return '';
  const short = formatBeijingShortTime(props.end);
  return formatBeijingTime(props.start).split(' ')[0] === formatBeijingTime(props.end).split(' ')[0]
    ? short.split(' ').at(-1) : short;
});
const detail = computed(() => `开始：${formatBeijingTime(props.start)}${props.end ? `；恢复：${formatBeijingTime(props.end)}` : ''}`);
</script>
<template>
  <UTooltip :text="detail">
    <span class="inline-flex items-center gap-1.5 text-xs leading-4 text-muted" :aria-label="detail">
      <UIcon name="i-lucide-calendar-days" class="size-3.5 shrink-0 text-dimmed" />
      <span class="tabular-nums">{{ startLabel }}</span>
      <template v-if="end">
        <UIcon name="i-lucide-arrow-right" class="size-3 shrink-0 text-dimmed" />
        <span class="tabular-nums">{{ endLabel }}</span>
      </template>
    </span>
  </UTooltip>
</template>
