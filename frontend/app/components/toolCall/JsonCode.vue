<script setup lang="ts">
import { highlightJson } from "~/utils/highlightJson";
const props = defineProps<{ value: string }>();
const code = computed(() => {
  try {
    return JSON.stringify(JSON.parse(props.value), null, 2);
  } catch {
    // Truncated JSON remains readable without changing its saved content.
    return props.value;
  }
});
const html = ref("");
watch(
  code,
  async (value, _, onCleanup) => {
    let cancelled = false;
    onCleanup(() => {
      cancelled = true;
    });
    html.value = "";
    try {
      const highlighted = await highlightJson(value);
      if (!cancelled) html.value = highlighted;
    } catch {
      // Highlighting is optional; always retain a readable plain-text fallback.
    }
  },
  { immediate: true },
);
</script>
<template>
  <div
    class="json-code schema-code my-3 max-h-96 overflow-auto"
    aria-label="JSON 代码"
  >
    <!-- Shiki escapes source text before generating the highlighted markup. -->
    <div v-if="html" v-html="html" />
    <pre v-else>{{ code }}</pre>
  </div>
</template>
<style scoped>
.json-code :deep(pre) {
  margin: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  background: transparent !important;
}
:global(.dark) .json-code :deep(.shiki),
:global(.dark) .json-code :deep(.shiki span) {
  color: var(--shiki-dark) !important;
}
</style>
