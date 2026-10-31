<script setup lang="ts">
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
import { notificationFlags } from "~/constants/notificationSettings";
import type { NotificationSettings } from "~/types/notification";
const props = defineProps<{ scope: string; active: boolean; revision: number }>();
const request = useMonitorClient();
const data = ref<NotificationSettings>();
const error = ref("");
const loading = ref(false);
let sequence = 0;
const events = computed(() => notificationFlags.filter((item) =>
  !['enabled', 'recovery'].includes(item.key) && (!props.scope.startsWith('virtual:') || item.key === 'queue'),
));
async function load() {
  const token = ++sequence;
  loading.value = true;
  error.value = "";
  try {
    const value = await request<NotificationSettings>(`/notifications/settings?scope=${encodeURIComponent(props.scope)}`);
    if (token === sequence) data.value = value;
  } catch (e) {
    if (token === sequence) error.value = (e as Error).message;
  } finally {
    if (token === sequence) loading.value = false;
  }
}
watch(() => [props.scope, props.active, props.revision], () => {
  if (props.active) void load();
  else { sequence++; loading.value = false; }
}, { immediate: true });
onBeforeUnmount(() => sequence++);
</script>
<template>
  <MonitorNotice v-if="error" :error="error" @retry="load" />
  <USkeleton v-else-if="loading && !data" class="h-40" />
  <DetailLayout v-else-if="data" compact title="通知" icon="i-lucide-bell" description="当前生效的邮件通知、事件与提醒策略，包含全局继承。">
    <DetailField label="邮件通知总开关"><DetailBoolean :value="data.effective.enabled" /></DetailField>
    <DetailField label="邮件地址" class="@[21rem]/detail-card:col-span-2"><span class="whitespace-pre-wrap">{{ data.effective.recipients?.join('、') || '未设置收件人' }}</span></DetailField>
    <DetailField v-for="item in events" :key="item.key" :label="item.label"><DetailBoolean :value="data.effective[item.key]" /></DetailField>
    <DetailField label="持续排队判定"><span class="tabular-nums">{{ data.effective.queueSeconds ?? '—' }} 秒</span></DetailField>
    <DetailField label="重复提醒间隔"><span class="tabular-nums">{{ data.effective.repeatSeconds ?? '—' }} 秒</span></DetailField>
    <DetailField label="恢复通知"><DetailBoolean :value="data.effective.recovery" /></DetailField>
    <DetailField label="稳定恢复时间"><span class="tabular-nums">{{ data.effective.recoverySeconds ?? '—' }} 秒</span></DetailField>
  </DetailLayout>
</template>
