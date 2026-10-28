<template>
  <UPageCard variant="subtle" :ui="{ container: 'flex flex-col gap-0 p-6 sm:p-6 lg:flex' }">
    <div class="divide-y divide-default" data-notification-card>
      <slot />
    </div>
  </UPageCard>
</template>
