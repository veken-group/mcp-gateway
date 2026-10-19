<script setup lang="ts">
defineProps<{
  label: string;
  value: string;
  captured: boolean;
  truncated: boolean;
}>();
</script>
<template>
  <p v-if="!captured" class="p-4 text-sm text-muted sm:p-5">
    未保存{{ label }}。
  </p>
  <div v-else class="px-4 py-2 sm:px-5">
    <p v-if="truncated" class="my-2 text-sm text-warning">
      {{ label }}已截断，以下内容不完整。
    </p>
    <ToolCallJsonCode :value="value" />
  </div>
</template>
