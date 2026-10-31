<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";
const props = defineProps<{
  modelValue: string;
  compact?: boolean;
  items: {
    label: string;
    value: string;
    icon?: string;
    badge?: NavigationMenuItem["badge"];
    disabled?: boolean;
  }[];
}>();
const emit = defineEmits<{ "update:modelValue": [value: string] }>();
</script>
<template>
  <ContentTabs
    :model-value="props.modelValue"
    :items="items"
    :content="false"
    overflow-menu
    :nav-class="compact ? 'px-6' : 'px-4'"
    class="shrink-0"
    @update:model-value="emit('update:modelValue', String($event))"
  >
    <template v-if="$slots.default" #list-trailing><slot /></template>
  </ContentTabs>
</template>
