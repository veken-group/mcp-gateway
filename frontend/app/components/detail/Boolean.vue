<script setup lang="ts">
withDefaults(defineProps<{ value: boolean | null | undefined; trueLabel?: string; falseLabel?: string }>(), {
  trueLabel: "已启用",
  falseLabel: "已停用",
});
</script>
<template>
  <UBadge :label="value == null ? '—' : value ? trueLabel : falseLabel" :color="value ? 'success' : 'neutral'" variant="soft" size="sm" />
</template>
