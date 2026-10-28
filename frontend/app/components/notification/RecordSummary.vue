<script setup lang="ts">
import type { NotificationRecord } from '~/types/notification';
import { notificationPresentation } from '~/utils/notificationPresentation';
const props = defineProps<{ item: NotificationRecord }>();
const emit = defineEmits<{ inspect: [] }>();
const event = computed(() => notificationPresentation(props.item));
</script>
<template>
  <div class="flex items-center justify-between gap-4">
    <div class="min-w-0 flex-1">
      <UButton :label="event.title" color="neutral" variant="link"
        class="max-w-full justify-start whitespace-normal p-0 text-left text-sm font-semibold leading-5 text-highlighted"
        :ui="{ label: 'line-clamp-2' }" @click="emit('inspect')" />
      <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs leading-4 text-muted">
        <span class="max-w-40 truncate text-toned" :title="item.name">{{ item.name }}</span>
        <NotificationTime :value="item.createdAt" />
        <NotificationMeta v-if="item.attempts > 1" icon="i-lucide-refresh-cw"
          label="发送尝试次数" :value="`${item.attempts} 次`" />
        <span v-if="event.changes">{{ event.changes }}</span>
      </div>
    </div>
    <div class="flex shrink-0 items-center gap-2">
      <NotificationStatus :status="item.status" :detail="item.error || undefined" />
      <UTooltip text="查看详情">
        <UButton icon="i-lucide-chevron-right" aria-label="查看通知详情" color="neutral"
          variant="ghost" size="xs" class="shrink-0" @click="emit('inspect')" />
      </UTooltip>
    </div>
  </div>
</template>
