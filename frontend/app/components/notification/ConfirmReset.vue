<script setup lang="ts">
const props = withDefaults(defineProps<{
  icon?: string;
  label?: string;
  actionLabel: string;
  iconOnly?: boolean;
  outlined?: boolean;
  compact?: boolean;
  emphasized?: boolean;
  color?: "neutral" | "warning" | "primary";
  confirm?: boolean;
  disabled?: boolean;
  loading?: boolean;
}>(), { icon: 'i-lucide-rotate-ccw', confirm: true, color: 'neutral' });
const emit = defineEmits<{ confirm: [] }>();
const armed = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;
function cancel() {
  armed.value = false;
  clearTimeout(timer);
}
function activate() {
  if (props.disabled || props.loading) return;
  if (!props.confirm || armed.value) {
    cancel();
    emit('confirm');
    return;
  }
  armed.value = true;
  timer = setTimeout(cancel, 4000);
}
watch(() => props.disabled, cancel);
onBeforeUnmount(cancel);
</script>
<template>
  <UTooltip :disabled="compact" :text="armed ? '再次点击确认，Esc 取消' : actionLabel">
    <UButton
      :size="compact ? 'xs' : iconOnly || outlined || emphasized ? 'sm' : 'xs'"
      :icon="armed ? 'i-lucide-check' : icon"
      :label="iconOnly ? undefined : armed ? '确认' : label"
      :aria-label="armed ? `确认${actionLabel}` : actionLabel"
      :aria-pressed="armed"
      :color="armed ? 'warning' : color"
      :variant="emphasized ? 'soft' : outlined ? 'outline' : 'ghost'"
      :class="iconOnly ? (compact ? 'size-5.5 justify-center p-0' : outlined ? 'w-8 justify-center' : 'size-7 justify-center') : compact ? 'h-5 px-1 text-[11px] leading-4 align-middle' : undefined"
      :ui="iconOnly ? { leadingIcon: compact ? 'size-3' : 'size-4' } : { leadingIcon: compact ? 'size-3' : 'size-4', label: label && label.length > 2 ? 'min-w-12 text-center' : 'min-w-6 text-center' }"
      :disabled="disabled"
      :loading="loading"
      @click="activate"
      @blur="cancel"
      @mouseleave="cancel"
      @keydown.esc.stop.prevent="cancel"
    />
  </UTooltip>
</template>
