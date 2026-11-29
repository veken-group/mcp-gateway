<script setup lang="ts">
defineProps<{
  title: string;
  description?: string;
  icon?: string;
  flush?: boolean;
}>();
</script>

<template>
  <UDashboardPanel
    :ui="{
      root: 'relative flex min-h-0 min-w-0 flex-1 flex-col',
      body: flush ? 'gap-0 sm:gap-0 p-0 sm:p-0' : 'gap-4 p-4 sm:p-6',
    }"
  >
    <template #header>
      <div
        data-slot="table-header"
        class="flex h-(--ui-header-height) shrink-0 items-center gap-3 border-b border-default bg-default px-4"
      >
        <div class="flex min-w-0 items-center gap-3">
          <div class="flex w-4 shrink-0 justify-center">
            <ProLayoutButtonCollapse class="shrink-0" />
          </div>
          <UIcon v-if="icon" :name="icon" class="size-5 text-primary" />
          <span class="truncate font-semibold text-highlighted">{{
            title
          }}</span>
        </div>
        <div class="ml-auto flex items-center gap-3">
          <slot name="actions" />
        </div>
      </div>
    </template>
    <template #body>
      <p v-if="description" class="text-sm text-muted">{{ description }}</p>
      <slot />
    </template>
  </UDashboardPanel>
</template>
