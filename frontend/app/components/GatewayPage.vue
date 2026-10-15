<script setup lang="ts">
defineProps<{ title: string; description?: string; icon?: string }>();
</script>

<template>
  <UDashboardPanel
    :ui="{
      root: 'relative flex min-h-0 min-w-0 flex-1 flex-col',
      body: 'gap-4 p-4 sm:p-6',
    }"
  >
    <template #header>
      <UDashboardNavbar
        :title="title"
        :ui="{
          root: 'h-(--ui-header-height) shrink-0',
          title: 'text-sm font-bold',
        }"
      >
        <template #leading
          ><ProLayoutButtonCollapse /><UIcon
            v-if="icon"
            :name="icon"
            class="size-5 text-primary"
        /></template>
        <template #right><slot name="actions" /></template>
      </UDashboardNavbar>
    </template>
    <template #body>
      <p v-if="description" class="text-sm text-muted">{{ description }}</p>
      <slot />
    </template>
  </UDashboardPanel>
</template>
