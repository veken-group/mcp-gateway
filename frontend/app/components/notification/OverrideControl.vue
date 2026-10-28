<script setup lang="ts">
defineProps<{ label: string; disabled?: boolean }>();
const emit = defineEmits<{ restore: [] }>();
</script>
<template>
  <NotificationConfirmReset compact label="恢复" color="primary"
    :action-label="`${label}恢复全局`" :disabled="disabled" @confirm="emit('restore')" />
</template>
