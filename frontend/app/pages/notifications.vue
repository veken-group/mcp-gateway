<script setup lang="ts">
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
import type { AlertState, NotificationRecord } from "~/types/notification";
import { notificationKinds, notificationStatuses } from "~/types/notification";
const route = useRoute(),
  router = useRouter();
const request = useMonitorClient();
const scope = ref(
  typeof route.query.scope === "string" ? route.query.scope : "global",
);
const tab = ref(
  route.query.tab === "settings"
    ? "settings"
    : route.query.tab === "records"
      ? "records"
      : "alerts",
);
const scopeItems = ref([{ label: "全局", value: "global" }]);
const serviceItems = computed(() => scopeItems.value.map((item) => ({
  ...item,
  label: item.value === 'global' ? '全部服务' : item.label.replace(/^Server · /, ''),
  icon: item.value.startsWith('virtual:') ? 'i-lucide-layers' : item.value === 'global' ? 'i-lucide-list-filter' : 'i-lucide-server',
})));
const optionError = ref(""),
  error = ref(""),
  loading = ref(false);
const kind = ref("all"),
  status = ref("all"),
  page = ref(1),
  total = ref(0);
const alerts = ref<AlertState[]>([]),
  records = ref<NotificationRecord[]>([]);
const selected = ref<NotificationRecord>(),
  detailOpen = ref(false);
let sequence = 0;
const navItems = [
  { label: "当前告警", value: "alerts", icon: "i-lucide-activity" },
  { label: "通知记录", value: "records", icon: "i-lucide-mail" },
  { label: "通知配置", value: "settings", icon: "i-lucide-settings-2" },
];
const kindItems = [
  { label: "全部类型", value: "all" },
  ...Object.entries(notificationKinds).map(([value, label]) => ({
    value,
    label,
  })),
];
const statusItems = computed(() => [
  { label: "全部状态", value: "all" },
  ...(tab.value === "alerts"
    ? ["active", "pending", "resolved", "interrupted"]
    : ["queued", "sending", "sent", "failed", "disabled", "cancelled"]
  ).map((value) => ({ value, label: notificationStatuses[value] ?? value })),
]);
const titles = {
  alerts: {
    title: "当前告警",
    description: "查看各对象最近的问题状态与恢复情况。",
  },
  records: {
    title: "通知记录",
    description: "查看告警、恢复和工具新版本邮件的发送情况。",
  },
};
const heading = computed(() =>
  tab.value === "records" ? titles.records : titles.alerts,
);
function inspect(record: NotificationRecord) {
  selected.value = record;
  detailOpen.value = true;
}
async function loadOptions() {
  optionError.value = "";
  const results = await Promise.allSettled([
    request<{ id: number; name: string }[]>("/servers"),
    request<{ id: number; name: string }[]>("/virtual-mcps"),
  ]);
  const items = [{ label: "全局", value: "global" }];
  for (const [index, result] of results.entries()) {
    if (result.status === "fulfilled")
      for (const item of result.value)
        items.push({
          label: `${index === 0 ? "Server" : "虚拟 MCP"} · ${item.name}`,
          value: `${index === 0 ? "server" : "virtual"}:${item.id}`,
        });
    else optionError.value = "部分对象列表读取失败，可重试加载。";
  }
  if (!items.some((item) => item.value === scope.value))
    items.push({ label: scope.value, value: scope.value });
  scopeItems.value = items;
}

async function load() {
  const seq = ++sequence;
  error.value = "";
  if (tab.value === "settings") {
    loading.value = false;
    return;
  }
  loading.value = true;
  total.value = 0;
  alerts.value = [];
  records.value = [];
  try {
    const result = await request<{
      items: AlertState[] | NotificationRecord[];
      total: number;
    }>(`/notifications/${tab.value === "alerts" ? "alerts" : "records"}`, {
      scope: scope.value === "global" ? "" : scope.value,
      kind: kind.value === "all" ? "" : kind.value,
      status: status.value === "all" ? "" : status.value,
      page: page.value,
      pageSize: 20,
    });
    if (seq !== sequence) return;
    total.value = result.total;
    if (tab.value === "alerts") alerts.value = result.items as AlertState[];
    else records.value = result.items as NotificationRecord[];
  } catch (e) {
    if (seq === sequence) error.value = (e as Error).message;
  } finally {
    if (seq === sequence) loading.value = false;
  }
}
watch(scope, (value) => {
  void router.replace({ query: { ...route.query, scope: value } });
  page.value = 1;
  void load();
});
watch(
  () => route.query.scope,
  (value) => {
    scope.value = typeof value === "string" ? value : "global";
  },
);
watch(tab, (value) => {
  void router.replace({ query: { ...route.query, tab: value } });
  status.value = "all";
  page.value = 1;
  void load();
});
watch([kind, status], () => {
  page.value = 1;
  void load();
});
watch(page, load);
onMounted(() => {
  void loadOptions();
  void load();
});
onBeforeUnmount(() => sequence++);
</script>
<template>
  <GatewayPage
    title="告警与通知"
    flush
    class="w-full min-w-0"
  >
    <template #actions
      ><USelectMenu v-if="tab === 'settings'"
        v-model="scope"
        value-key="value"
        :items="scopeItems"
        class="w-48 sm:w-64"
        aria-label="通知配置与查询范围"
    /></template>
    <DashboardSectionNav v-model="tab" :items="navItems" />
    <div class="min-h-0 w-full flex-1 overflow-auto [scrollbar-gutter:stable]">
      <div
        class="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-6 sm:px-6 lg:px-0 lg:py-8"
      >
        <UAlert
          v-if="optionError"
          color="warning"
          variant="subtle"
          :title="optionError"
          :actions="[{ label: '重新加载', onClick: loadOptions }]"
        />
        <NotificationSettings v-if="tab === 'settings'" :scope="scope" />
        <template v-else>
          <section>
            <UPageCard
              :title="heading.title"
              :description="heading.description"
              variant="naked"
              class="mb-4"
            />
            <div class="flex flex-wrap items-center gap-3">
              <USelectMenu
                :model-value="scope"
                @update:model-value="(value) => scope = value || 'global'"
                :items="serviceItems" value-key="value"
                icon="i-lucide-search"
                :search-input="{ placeholder: '输入服务名搜索…' }"
                :clear="scope !== 'global'"
                @clear="scope = 'global'"
                placeholder="全部服务"
                aria-label="搜索服务"
                class="w-full min-w-0 sm:w-56"
              >
                <template #empty>没有匹配的服务</template>
              </USelectMenu>
              <USelect
                v-model="kind"
                :items="kindItems"
                aria-label="通知类型"
                class="min-w-32"
              />
              <USelect
                v-model="status"
                :items="statusItems"
                aria-label="通知状态"
                class="min-w-32"
              />
              <UButton
                label="刷新"
                icon="i-lucide-refresh-cw"
                color="neutral"
                variant="ghost"
                class="ml-auto"
                :loading="loading"
                @click="load"
              />
            </div>
          </section>
          <UAlert
            v-if="error"
            color="error"
            variant="subtle"
            title="记录读取失败"
            :description="error"
          />
          <NotificationList v-if="loading">
            <NotificationListItem v-for="i in 3" :key="i">
              <USkeleton class="h-16 w-full" />
            </NotificationListItem>
          </NotificationList>
          <NotificationList v-else-if="tab === 'alerts'">
            <NotificationListItem v-for="item in alerts" :key="item.key">
              <div class="flex items-center justify-between gap-4">
                <div class="min-w-0 flex-1">
                  <div class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                    <UTooltip :text="item.summary">
                      <h2 class="break-words text-sm font-semibold leading-5 text-highlighted">{{ item.name }}</h2>
                    </UTooltip>
                    <span class="text-xs leading-4 text-muted">{{ notificationKinds[item.kind] || item.kind }}</span>
                  </div>
                  <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs leading-4 text-muted">
                    <NotificationTimeRange :start="item.startedAt" :end="item.resolvedAt" />
                  </div>
                </div>
                <NotificationStatus :status="item.status" :detail="item.summary" />
              </div>
            </NotificationListItem>
            <NotificationListItem v-if="!alerts.length">
              <div class="py-5 text-center">
                <UIcon name="i-lucide-circle-check" class="mb-2 size-6 text-muted" />
                <h2 class="text-sm font-medium">暂无告警</h2>
                <p class="mt-1 text-sm text-muted">当前范围内没有符合条件的告警记录。</p>
              </div>
            </NotificationListItem>
          </NotificationList>
          <NotificationList v-else>
            <NotificationListItem v-for="item in records" :key="item.id">
              <NotificationRecordSummary :item="item" @inspect="inspect(item)" />
            </NotificationListItem>
            <NotificationListItem v-if="!records.length">
              <div class="py-5 text-center">
                <UIcon name="i-lucide-mail" class="mb-2 size-6 text-muted" />
                <h2 class="text-sm font-medium">暂无通知</h2>
                <p class="mt-1 text-sm text-muted">邮件通知及发送结果会显示在这里。</p>
              </div>
            </NotificationListItem>
          </NotificationList>
          <div
            v-if="total > 0"
            class="flex flex-wrap items-center justify-between gap-4 border-t border-default pt-6"
          >
            <span class="text-xs text-muted">共 {{ total }} 条 · 北京时间</span
            ><UPagination
              v-model:page="page"
              :total="total"
              :items-per-page="20"
              size="sm"
            />
          </div>
        </template>
      </div>
    </div>
    <NotificationRecordDetail v-model:open="detailOpen" :item="selected" />
  </GatewayPage>
</template>
