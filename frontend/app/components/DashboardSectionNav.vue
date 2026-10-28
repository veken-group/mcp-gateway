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
const links = computed<NavigationMenuItem[]>(() =>
  props.items.map((item) => ({
    ...item,
    active: props.modelValue === item.value,
    onSelect: () => emit("update:modelValue", item.value),
  })),
);
</script>
<template>
  <UDashboardToolbar
    class="shrink-0"
    :ui="compact ? { root: 'min-h-[49px] h-[49px] overflow-hidden px-6 sm:px-6' } : undefined"
  >
    <UNavigationMenu
      :items="links"
      highlight
      :class="compact ? 'min-w-0 w-full flex-1' : '-mx-1 min-w-0 flex-1'"
      :ui="
        compact
          ? {
              root: 'h-12 w-full overflow-visible [&>div]:w-full',
              list: 'h-12 w-full justify-start gap-3 items-stretch',
              item: 'h-12 min-w-0 shrink-0 py-2',
              link: 'justify-start gap-1.5 px-1 py-1.5 before:-inset-x-1 before:rounded-lg text-sm whitespace-nowrap after:-bottom-2 after:inset-x-1',
              linkLeadingIcon: 'size-5',
            }
          : undefined
      "
    />
    <slot />
  </UDashboardToolbar>
</template>
