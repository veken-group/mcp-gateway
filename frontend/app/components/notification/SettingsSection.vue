<script setup lang="ts">
defineProps<{ title: string; description: string }>();
</script>
<template>
  <section class="space-y-4">
    <UPageCard :title="title" :description="description" variant="naked" />
    <slot />
  </section>
</template>
