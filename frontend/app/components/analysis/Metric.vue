<script setup lang="ts">
import { numberText } from "~/utils/analysis/format";
const props = defineProps<{
  label: string;
  value: string;
  hint?: string;
  current?: number | null;
  previous?: number | null;
  compare?: boolean;
  percentagePoints?: boolean;
}>();
const change = computed(() => {
  if (props.current == null || props.previous == null) return null;
  const delta = props.current - props.previous;
  if (props.percentagePoints)
    return `${delta > 0 ? "+" : ""}${numberText(delta)} pp`;
  if (props.previous === 0) return props.current === 0 ? "持平" : null;
  return `${delta > 0 ? "+" : ""}${numberText((delta / props.previous) * 100)}%`;
});
</script>
<template>
  <div class="analysis-metric min-w-0 px-5 py-5">
    <div class="flex items-center gap-1.5 text-sm text-muted">
      <span>{{ label }}</span>
      <UTooltip
        v-if="hint"
        :text="hint"
        :ui="{ content: 'h-auto max-w-sm', text: 'whitespace-normal' }"
      >
        <UButton
          icon="i-lucide-circle-help"
          aria-label="查看指标说明"
          color="neutral"
          variant="link"
          size="xs"
          class="p-0 text-dimmed"
        />
      </UTooltip>
    </div>
    <div class="mt-3 flex flex-wrap items-baseline gap-3">
      <span
        class="text-3xl font-semibold tracking-tight text-highlighted tabular-nums"
        >{{ value }}</span
      >
      <UTooltip
        v-if="compare"
        :text="change ? '较前一等长时段' : '前期无可比样本'"
      >
        <span class="text-xs text-muted tabular-nums">{{ change || "—" }}</span>
      </UTooltip>
    </div>
  </div>
</template>
