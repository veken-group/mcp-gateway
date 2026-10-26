<script setup lang="ts">
defineProps<{ hasHeaders: boolean; disabled: boolean }>();
const text = defineModel<string>("text", { required: true });
const clear = defineModel<boolean>("clear", { required: true });
</script>
<template>
  <div class="space-y-2">
    <UTextarea
      v-model="text"
      :rows="3"
      :disabled="clear || disabled"
      class="w-full font-mono"
      placeholder='{"Authorization":"Bearer your-token"}'
    />
    <UCheckbox
      v-if="hasHeaders"
      v-model="clear"
      :disabled="disabled"
      label="清除已保存的请求头"
    />
  </div>
</template>
