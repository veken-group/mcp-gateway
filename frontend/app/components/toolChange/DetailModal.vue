<script setup lang="ts">
import type { ToolChangeDetail } from "~/types/toolChange";
defineProps<{ revisionId: number }>();
const emit = defineEmits<{ close: [boolean] }>();
const detail = shallowRef<ToolChangeDetail>();
const publishing = ref(false);
</script>
<template>
  <UModal
    :title="
      detail
        ? `${detail.serverName} · 工具变更 #${revisionId}`
        : `工具变更 #${revisionId}`
    "
    description="工具定义差异与发布记录"
    :close="{ onClick: () => emit('close', false) }"
    :ui="{ content: 'sm:max-w-5xl', description: 'sr-only' }"
    :dismissible="!publishing"
  >
    <template #body>
      <ToolChangeDetailPanel
        :revision-id="revisionId"
        @loaded="detail = $event"
        @busy="publishing = $event"
        @published="emit('close', true)"
      >
        <template #actions>
          <UButton
            label="关闭"
            color="neutral"
            variant="subtle"
            :disabled="publishing"
            @click="emit('close', false)"
          />
        </template>
      </ToolChangeDetailPanel>
    </template>
  </UModal>
</template>
