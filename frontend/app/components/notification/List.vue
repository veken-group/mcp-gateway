<template>
  <UPageCard variant="subtle" class="overflow-hidden" :ui="{ container: 'flex flex-col gap-0 p-0 sm:p-0 lg:flex' }">
    <ul class="m-0 list-none divide-y divide-default p-0">
      <slot />
    </ul>
  </UPageCard>
</template>
