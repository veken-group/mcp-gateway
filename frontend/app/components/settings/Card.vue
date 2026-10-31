<template>
  <UPageCard
    variant="subtle"
    :ui="{ container: 'flex flex-col gap-0 p-6 sm:p-6 lg:flex' }"
  >
    <div class="divide-y divide-default" data-settings-card>
      <slot />
    </div>
    <div v-if="$slots.footer" class="mt-4 flex justify-end">
      <slot name="footer" />
    </div>
  </UPageCard>
</template>
