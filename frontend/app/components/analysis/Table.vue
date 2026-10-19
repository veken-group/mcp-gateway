<script setup lang="ts" generic="T">
import type { VColumn } from "v-nuxt-ui/types";
defineProps<{ data: T[]; columns: VColumn<T>[]; empty?: string }>();
</script>
<template>
  <div class="min-w-0 overflow-hidden rounded-lg border border-default">
    <UTable
      :data="data"
      :columns="columns"
      :empty="empty || '暂无记录'"
      :ui="{
        root: 'w-full overflow-x-auto',
        base: 'w-full',
        thead: 'bg-muted/40',
        tbody: '[&>tr:last-child>td]:border-b-0',
        th: 'h-11 border-b border-default whitespace-nowrap px-4 py-3 text-xs font-medium text-muted',
        td: 'h-13 border-b border-default whitespace-nowrap px-4 py-3 text-sm text-default',
        empty: 'py-12 text-sm text-muted',
      }"
    />
    <slot name="footer" />
  </div>
</template>
