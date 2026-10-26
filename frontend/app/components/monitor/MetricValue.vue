<script setup lang="ts">
const props = defineProps<{
  label: string;
  value: string;
  historical?: string;
  color: string;
  description: string;
  selected: boolean;
  selectLabel: string;
}>();
defineEmits<{ select: [] }>();
const display = computed(() => {
  const duration = props.value.match(/^(.+?) (ms|s|min|h)$/);
  if (duration) return { value: duration[1], unit: duration[2] };
  if (props.value.endsWith("%"))
    return { value: props.value.slice(0, -1), unit: "%" };
  return { value: props.value, unit: "" };
});
</script>
<template>
  <div
    class="stat-metric-cell"
    :class="{
      'stat-metric-selected': selected,
      'stat-metric-zero': value === '0' || value === '—',
    }"
    :style="{ '--metric-color': color }"
    @click="$emit('select')"
  >
    <div class="stat-metric-key-row">
      <span
        ><i class="stat-dot" :style="{ background: color }" />{{ label }}</span
      >
      <UTooltip
        :text="description"
        :ui="{ content: 'h-auto max-w-xs', text: 'whitespace-normal' }"
      >
        <UButton
          icon="i-lucide-circle-help"
          :aria-label="`${label}说明`"
          color="neutral"
          variant="link"
          class="stat-metric-help"
          :ui="{ leadingIcon: 'size-[1em]' }"
          @click.stop
        />
      </UTooltip>
    </div>
    <button
      type="button"
      class="stat-metric-values"
      :aria-pressed="selected"
      :aria-label="selectLabel"
      @click.stop="$emit('select')"
    >
      <strong
        >{{ display.value
        }}<span v-if="display.unit" class="stat-metric-unit">{{
          display.unit
        }}</span></strong
      >
      <small
        v-if="historical != null"
        title="全部历史统计，不受所选时间范围影响"
        ><UIcon
          name="i-lucide-history"
          aria-label="全部历史累计"
          class="size-[1em]"
        />{{ historical }}</small
      >
    </button>
  </div>
</template>
