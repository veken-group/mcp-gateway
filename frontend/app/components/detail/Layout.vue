<script setup lang="ts">
defineProps<{ title: string; icon: string; description?: string }>();
</script>
<template>
  <section :aria-label="`${title} 的详情`" class="min-w-0">
    <header
      class="flex flex-wrap items-start justify-between gap-4 border-b border-default p-4 sm:p-5"
    >
      <div class="flex min-w-0 flex-1 items-start gap-3">
        <div
          class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary"
        >
          <UIcon :name="icon" class="size-5" />
        </div>
        <div class="min-w-0 space-y-1">
          <h3
            class="break-words text-base leading-6 font-semibold text-highlighted"
          >
            {{ title }}
          </h3>
          <div class="break-words text-sm leading-6 text-muted">
            <slot name="description">{{ description }}</slot>
          </div>
        </div>
      </div>
      <div v-if="$slots.badges" class="flex flex-wrap items-center gap-2">
        <slot name="badges" />
      </div>
    </header>
    <dl
      class="grid min-w-0 grid-cols-1 gap-x-8 gap-y-6 p-4 text-sm sm:grid-cols-2 sm:p-5 xl:grid-cols-3"
    >
      <slot />
    </dl>
    <div v-if="$slots.footer" class="mx-4 mb-4 space-y-3 sm:mx-5 sm:mb-5">
      <slot name="footer" />
    </div>
  </section>
</template>
