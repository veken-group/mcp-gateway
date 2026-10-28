<script setup lang="ts">
withDefaults(defineProps<{ value?: string | null; label?: string }>(), { label: '创建时间' });
</script>
<template>
  <NotificationMeta icon="i-lucide-calendar-days" :label="label"
    :value="formatBeijingShortTime(value)" :detail="formatBeijingTime(value)" />
</template>
