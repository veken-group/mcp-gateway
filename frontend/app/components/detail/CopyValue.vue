<script setup lang="ts">
defineProps<{ value: string; label: string }>();
const { copy, copied } = useClipboard({ legacy: true });
const toast = useToast();
async function copyValue(value: string) {
  try {
    await copy(value);
  } catch {
    toast.add({
      title: "复制失败",
      description: "请选中文本手动复制。",
      color: "error",
    });
  }
}
</script>
<template>
  <span class="flex min-w-0 items-center gap-1.5">
    <ProseCode class="min-w-0 break-all text-xs">{{ value }}</ProseCode>
    <UTooltip :text="copied ? '已复制' : `复制${label}`">
      <UButton
        :icon="copied ? 'i-lucide-check' : 'i-lucide-copy'"
        :aria-label="`复制${label}`"
        color="neutral"
        variant="ghost"
        size="xs"
        class="shrink-0"
        @click="copyValue(value)"
      />
    </UTooltip>
  </span>
</template>
