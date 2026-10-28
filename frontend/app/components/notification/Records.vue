<script setup lang="ts">
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
import type { NotificationRecord } from "~/types/notification";
import { notificationStatuses } from "~/types/notification";
const props = defineProps<{
  scope: string;
  active: boolean;
  revision: number;
}>();
const request = useMonitorClient();
const items = ref<NotificationRecord[]>([]),
  total = ref(0),
  page = ref(1),
  status = ref("all");
const loading = ref(false),
  error = ref(""),
  selected = ref<NotificationRecord>(),
  detailOpen = ref(false);
let sequence = 0;
const statuses = [
  { label: "全部发送状态", value: "all" },
  ...["queued", "sending", "sent", "failed", "disabled", "cancelled"].map(
    (value) => ({ value, label: notificationStatuses[value] ?? value }),
  ),
];
async function load() {
  if (!props.active) return;
  const seq = ++sequence;
  loading.value = true;
  error.value = "";
  items.value = [];
  try {
    const result = await request<{
      items: NotificationRecord[];
      total: number;
    }>("/notifications/records", {
      scope: props.scope,
      page: page.value,
      pageSize: 10,
      status: status.value === "all" ? "" : status.value,
    });
    if (seq !== sequence) return;
    items.value = result.items;
    total.value = result.total;
  } catch (e) {
    if (seq === sequence) error.value = (e as Error).message;
  } finally {
    if (seq === sequence) loading.value = false;
  }
}
function inspect(row: NotificationRecord) {
  selected.value = row;
  detailOpen.value = true;
}
watch(status, () => {
  page.value = 1;
});
watch(
  () => props.scope,
  () => {
    page.value = 1;
  },
);
watch(
  () => [props.active, props.scope, props.revision, page.value, status.value],
  () => {
    if (props.active) void load();
    else sequence++;
  },
  { immediate: true },
);
onBeforeUnmount(() => sequence++);
</script>
<template>
  <div class="mx-auto flex w-full max-w-2xl flex-col gap-4 px-4 py-6 sm:px-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="font-medium">邮件告警记录</h3>
        <p class="mt-1 text-xs text-muted">
          当前服务的告警、恢复及工具新版本邮件
        </p>
      </div>
      <div class="flex items-center gap-2">
        <USelect
          v-model="status"
          :items="statuses"
          aria-label="邮件发送状态"
        /><UButton
          label="刷新"
          icon="i-lucide-refresh-cw"
          variant="ghost"
          color="neutral"
          :loading="loading"
          @click="load"
        />
      </div>
    </div>
    <UAlert
      v-if="error"
      title="邮件记录读取失败"
      :description="error"
      color="error"
      variant="subtle"
    />
    <NotificationList v-if="loading">
      <NotificationListItem v-for="i in 3" :key="i"><USkeleton class="h-16 w-full" /></NotificationListItem>
    </NotificationList>
    <NotificationList v-else>
      <NotificationListItem v-for="item in items" :key="item.id">
        <NotificationRecordSummary :item="item" @inspect="inspect(item)" />
      </NotificationListItem>
      <NotificationListItem v-if="!items.length && !error">
        <p class="py-5 text-center text-sm text-muted">该服务暂无邮件告警记录</p>
      </NotificationListItem>
    </NotificationList>
    <div
      v-if="total > 0"
      class="flex flex-wrap items-center justify-between gap-3"
    >
      <span class="text-xs text-muted">共 {{ total }} 条 · 北京时间</span
      ><UPagination
        v-model:page="page"
        :total="total"
        :items-per-page="10"
        size="sm"
      />
    </div>
    <NotificationRecordDetail v-model:open="detailOpen" :item="selected" />
  </div>
</template>
