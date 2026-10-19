<template>
  <div class="gateway-layout flex h-dvh min-h-0 overflow-hidden">
    <ProLayoutDefault class="min-w-0">
      <slot />
      <template #footer="{ state }">
        <div
          class="flex min-w-0 flex-1 items-center gap-2 px-1.5 text-sm text-muted"
        >
          <UIcon name="i-lucide-monitor" class="size-5 shrink-0" />
          <span v-if="state !== 'collapsed'" class="truncate"
            >本地开发 · 未启用认证</span
          >
        </div>
      </template>
    </ProLayoutDefault>
  </div>
</template>
