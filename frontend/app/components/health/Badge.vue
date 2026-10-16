<script setup lang="ts">
defineProps<{
  status?: string;
  reason?: string;
  checkedAt?: string | null;
  recovering?: boolean;
}>();
</script>
<template>
  <UTooltip :text="`最近检查：${formatBeijingTime(checkedAt, '尚未检查')}`">
    <UBadge :color="healthStatusColor(status, reason)" variant="subtle">{{
      !reason && recovering ? "恢复确认中" : healthStatusLabel(status, reason)
    }}</UBadge>
  </UTooltip>
</template>
