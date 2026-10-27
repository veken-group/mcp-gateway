<script setup lang="ts">
import { highlightCode } from "~/utils/highlightJson";
// ProseCodeGroup needs ProsePre as the root to position its native copy button in the tab bar.
const props = defineProps<{
  code: string;
  language: "json" | "shell" | "text";
  disabled?: boolean;
  label?: string;
  filename?: string;
  icon?: string;
  hideHeader?: boolean;
}>();
const highlighted = ref("");
let sequence = 0;
watch(
  () => [props.code, props.language] as const,
  async ([code, language]) => {
    const current = ++sequence;
    highlighted.value = "";
    try {
      const html = await highlightCode(code, language);
      if (current === sequence)
        highlighted.value =
          html.match(/<code[^>]*>([\s\S]*)<\/code>/)?.[1]?.replace(/\n/g, "") ||
          "";
    } catch {
      /* Plain text remains available if highlighting cannot load. */
    }
  },
  { immediate: true },
);
onBeforeUnmount(() => sequence++);
</script>
<template>
  <ProsePre
    :code="code"
    :language="language"
    :filename="filename || label"
    :icon="icon"
    :hide-header="hideHeader"
    :copy="disabled ? { disabled: true } : true"
  >
    <code v-if="highlighted" class="highlighted-code" v-html="highlighted" />
    <code v-else>{{ code }}</code>
  </ProsePre>
</template>
