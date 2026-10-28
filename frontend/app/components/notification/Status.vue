<script setup lang="ts">
import { notificationStatuses } from '~/types/notification';
const props = defineProps<{ status: string; detail?: string }>();
const appearance = computed(() => {
  const states: Record<string, { icon: string; color: string }> = {
    active: { icon: 'i-lucide-circle-alert', color: 'text-error' },
    failed: { icon: 'i-lucide-circle-x', color: 'text-error' },
    resolved: { icon: 'i-lucide-circle-check', color: 'text-success' },
    sent: { icon: 'i-lucide-check', color: 'text-success' },
    pending: { icon: 'i-lucide-hourglass', color: 'text-warning' },
    queued: { icon: 'i-lucide-refresh-cw', color: 'text-warning' },
    sending: { icon: 'i-lucide-loader-circle', color: 'text-primary' },
    interrupted: { icon: 'i-lucide-circle-pause', color: 'text-muted' },
    disabled: { icon: 'i-lucide-bell-off', color: 'text-muted' },
    cancelled: { icon: 'i-lucide-ban', color: 'text-muted' },
  };
  return states[props.status] ?? { icon: 'i-lucide-circle', color: 'text-muted' };
});
</script>
<template>
  <UTooltip :disabled="!detail" :text="detail">
  <span class="inline-flex shrink-0 items-center gap-1.5 text-xs font-medium leading-5" :class="appearance.color">
    <UIcon mode="svg" :name="appearance.icon" class="size-4 shrink-0" :class="status === 'sending' ? 'animate-spin' : undefined" />
    {{ notificationStatuses[status] || status }}
  </span>
  </UTooltip>
</template>
