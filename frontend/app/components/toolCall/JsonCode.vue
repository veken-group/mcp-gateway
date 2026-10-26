<script setup lang="ts">
const props = defineProps<{ value: string }>();
const code = computed(() => {
  try {
    return JSON.stringify(JSON.parse(props.value), null, 2);
  } catch {
    // Retain truncated or non-JSON payloads exactly as recorded.
    return props.value;
  }
});
const expanded = ref(false);
watch(code, () => {
  expanded.value = false;
});
const long = computed(
  () => code.value.split("\n").length > 10 || code.value.length > 1200,
);
</script>
<template>
  <ProseCodeCollapse
    v-if="long"
    v-model:open="expanded"
    name="代码"
    open-text="展开"
    close-text="收起"
    class="code-preview [&_pre]:pb-3"
    :data-expanded="expanded"
    :ui="{
      footer: expanded
        ? 'code-preview-footer static h-10 border-x border-b border-muted bg-muted'
        : undefined,
    }"
  >
    <McpCodeBlock :code="code" language="json" />
  </ProseCodeCollapse>
  <McpCodeBlock v-else :code="code" language="json" />
</template>
