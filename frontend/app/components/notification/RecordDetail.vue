<script setup lang="ts">
import type { NotificationRecord } from "~/types/notification";
import { notificationStatuses } from "~/types/notification";
defineProps<{ item?: NotificationRecord }>();
const open = defineModel<boolean>("open", { default: false });
</script>
<template>
  <UModal
    v-model:open="open"
    title="通知详情"
    :description="item?.subject"
    :ui="{ content: 'sm:max-w-3xl' }"
  >
    <template #body>
      <div v-if="item" class="space-y-4">
        <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt class="text-muted">发送状态</dt>
          <dd>{{ notificationStatuses[item.status] }}</dd>
          <dt class="text-muted">收件人</dt>
          <dd class="break-all">
            {{ item.recipients?.join("、") || "未配置" }}
          </dd>
          <dt class="text-muted">发送时间</dt>
          <dd>{{ formatBeijingTime(item.sentAt, "尚未发送") }}</dd>
          <dt class="text-muted">尝试次数</dt>
          <dd>{{ item.attempts }} / 3</dd>
          <template v-if="item.error">
            <dt class="text-muted">说明</dt>
            <dd>{{ item.error }}</dd>
          </template>
        </dl>
        <pre
          class="max-h-[55vh] overflow-auto whitespace-pre-wrap break-words rounded-lg bg-elevated p-4 text-sm"
          >{{ item.body }}</pre>
        <UButton
          v-if="item.revisionId"
          label="查看工具新版本"
          variant="outline"
          :to="`/tool-changes?revision=${item.revisionId}`"
        />
      </div>
    </template>
  </UModal>
</template>
