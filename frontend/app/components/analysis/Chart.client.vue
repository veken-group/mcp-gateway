<script setup lang="ts">
defineProps<{
  title: string;
  description?: string;
  option: Record<string, unknown>;
  empty?: boolean;
  emptyLabel?: string;
}>();
</script>
<template>
  <section class="min-w-0 overflow-hidden bg-default px-5 py-4">
    <header class="flex items-center gap-2">
      <h3 class="text-sm font-semibold text-highlighted">{{ title }}</h3>
      <UTooltip
        v-if="description"
        :text="description"
        :ui="{ content: 'h-auto max-w-sm', text: 'whitespace-normal' }"
      >
        <UButton
          icon="i-lucide-info"
          aria-label="查看图表说明"
          color="neutral"
          variant="link"
          size="xs"
          class="p-0 text-dimmed"
        />
      </UTooltip>
    </header>
    <div
      v-if="empty"
      class="flex h-48 flex-col items-center justify-center gap-2 text-muted"
    >
      <UIcon
        name="i-lucide-chart-no-axes-combined"
        class="size-6 text-dimmed"
      />
      <span class="text-sm">{{ emptyLabel || "暂无数据" }}</span>
    </div>
    <ProEChart
      v-else
      :option="option"
      use-bar
      use-line
      use-pie
      use-grid
      class="mt-3 w-full"
      style="height: 16rem"
      :aria-label="title"
    />
  </section>
</template>
