<script setup lang="ts">
defineProps<{ title: string; icon: string; description?: string; compact?: boolean; descriptionTooltip?: boolean }>();
</script>
<template>
  <section :aria-label="`${title} 的详情`" class="min-w-0" :class="compact ? 'monitor-section-card @container/detail-card' : ''">
    <header
      :class="compact ? 'monitor-section-heading' : 'flex flex-wrap items-start justify-between gap-4 border-b border-default p-4 sm:p-5'"
    >
      <div class="flex min-w-0 flex-1" :class="compact ? 'items-center gap-2' : 'items-start gap-3'">
        <div
          :class="compact ? 'stat-icon' : 'flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary'"
        >
          <UIcon :name="icon" :class="compact ? 'size-4' : 'size-5'" />
        </div>
        <div class="min-w-0 space-y-1">
          <h3
            :class="compact ? 'text-xs font-semibold text-highlighted' : 'break-words text-base leading-6 font-semibold text-highlighted'"
          >
            {{ title }}
          </h3>
          <div v-if="!compact || !descriptionTooltip" :class="compact ? 'sr-only' : 'break-words text-sm leading-6 text-muted'">
            <slot name="description">{{ description }}</slot>
          </div>
        </div>
        <UTooltip v-if="compact && descriptionTooltip && description" :text="description" :ui="{ content: 'max-w-80 h-auto whitespace-normal' }">
          <UButton icon="i-lucide-circle-help" :aria-label="`${title}说明`" variant="link" color="neutral" size="xs" class="p-0 text-dimmed" />
        </UTooltip>
      </div>
      <div v-if="$slots.badges || $slots.actions" class="flex flex-wrap items-center gap-2">
        <slot name="badges" /><slot name="actions" />
      </div>
    </header>
    <slot name="body">
    <dl
      :class="compact ? 'grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(100%,9rem),1fr))] gap-x-5 gap-y-5 p-4 text-sm' : 'grid min-w-0 grid-cols-1 gap-x-8 gap-y-6 p-4 text-sm sm:grid-cols-2 sm:p-5 xl:grid-cols-3'"
    >
      <slot />
    </dl>
    </slot>
    <div v-if="$slots.footer" class="mx-4 mb-4 space-y-3 sm:mx-5 sm:mb-5">
      <slot name="footer" />
    </div>
  </section>
</template>
