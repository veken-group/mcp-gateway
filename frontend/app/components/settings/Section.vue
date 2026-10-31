<script setup lang="ts">
defineProps<{ title: string; description?: string }>();
</script>
<template>
  <section class="space-y-4">
    <UPageCard :title="title" :description="description" variant="naked"
      ><template v-if="$slots.title" #title><slot name="title" /></template
    ></UPageCard>
    <slot />
  </section>
</template>
