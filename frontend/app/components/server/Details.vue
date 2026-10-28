<script setup lang="ts">
import { useExpansionWidth } from "~/composables/monitor/useExpansionWidth";
const expansion = useTemplateRef<HTMLElement>("expansion");
const expansionWidth = useExpansionWidth(expansion);
import type { MCPServer } from "~/types/gateway";
import { useServerActions } from "~/composables/server/useServerActions";
const props = defineProps<{ server: MCPServer; revision: number }>();
const emit = defineEmits<{ changed: [] }>();
const actions = useServerActions();
const toast = useToast();
const checking = ref(false);
const syncing = ref(false);
const localRevision = ref(0);
const revision = computed(() => props.revision + localRevision.value);
const canCheck = computed(
  () =>
    props.server.enabled &&
    props.server.healthCheckEnabled &&
    props.server.healthDisplayReason !== "monitor_paused",
);
async function runAction(action: "health" | "sync") {
  if (checking.value || syncing.value) return;
  if (action === "health" && !canCheck.value) return;
  if (action === "sync" && !props.server.enabled) return;
  const pending = action === "health" ? checking : syncing;
  pending.value = true;
  try {
    if (action === "health") await actions.checkHealth(props.server.id);
    else await actions.syncTools(props.server.id);
  } catch (error) {
    toast.add({
      title: "操作未完成",
      description: (error as Error).message,
      color: "error",
    });
  } finally {
    pending.value = false;
    localRevision.value++;
    emit("changed");
  }
}
const tab = ref("config");
const toolbarId = `server-toolbar-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
const visible = ref(true);
onActivated(() => (visible.value = true));
onDeactivated(() => (visible.value = false));
const visited = reactive(new Set(["config"]));
watch(tab, (value) => visited.add(value), { flush: "sync" });
const awaitingManualSync = computed(
  () =>
    props.server.publishMode === "manual" && !!props.server.pendingCatalogId,
);
const items = computed(() => [
  { label: "接入", value: "config", slot: "config" },
  { label: "调用", value: "calls", slot: "calls" },
  { label: "事件", value: "events", slot: "events" },
  {
    label: "工具",
    value: "tools",
    slot: "tools",
    badge: {
      label: awaitingManualSync.value ? "待同步" : props.server.toolCount,
      color: awaitingManualSync.value
        ? ("warning" as const)
        : ("neutral" as const),
      variant: "soft" as const,
      size: "xs" as const,
    },
  },
  { label: "邮件告警记录", value: "notifications", slot: "notifications" },
]);
</script>
<template>
  <div
    ref="expansion"
    :style="{
      maxWidth: expansionWidth == null ? undefined : `${expansionWidth}px`,
    }"
    class="monitor-expansion min-w-0 overflow-hidden bg-default"
  >
    <UTabs
      v-model="tab"
      :items="items"
      :unmount-on-hide="false"
      variant="link"
      class="min-w-0"
      :ui="{
        root: 'gap-0',
        list: 'monitor-expansion-tabs mb-0 min-h-11 items-center flex-wrap gap-x-1 gap-y-1 p-1 bg-default',
        indicator: 'hidden',
        trigger: 'monitor-expansion-tab px-3 text-sm font-medium',
        content: 'monitor-expansion-content min-w-0 rounded-none',
      }"
    >
      <template #list-trailing>
        <div
          class="ml-auto flex flex-wrap items-center justify-end gap-2 pl-3 pr-2"
        >
          <template v-if="tab === 'events'">
            <UButton
              label="检查健康"
              icon="i-lucide-heart-pulse"
              variant="ghost"
              color="neutral"
              size="xs"
              :loading="checking"
              :disabled="!canCheck || syncing"
              @click="runAction('health')"
            />
            <UButton
              label="同步工具"
              icon="i-lucide-arrow-right-left"
              variant="ghost"
              color="neutral"
              size="xs"
              :loading="syncing"
              :disabled="!server.enabled || checking"
              @click="runAction('sync')"
            />
          </template>
          <div :id="toolbarId" class="flex items-center" />
          <MonitorRange v-if="tab === 'calls' || tab === 'events'" />
        </div>
      </template>
      <template
        v-for="mode in ['calls', 'events'] as const"
        :key="mode"
        #[mode]
      >
        <MonitorPanel
          v-if="visited.has(mode)"
          :server-id="server.id"
          :mode="mode"
          :active="visible && tab === mode"
          :revision="revision"
        />
      </template>
      <template #notifications>
        <NotificationRecords
          v-if="visited.has('notifications')"
          :scope="`server:${server.id}`"
          :active="visible && tab === 'notifications'"
          :revision="revision"
        />
      </template>
      <template #tools
        ><ServerTools
          v-if="visited.has('tools')"
          :server="server"
          :revision="revision"
          :active="visible && tab === 'tools'"
          @changed="emit('changed')"
      /></template>
      <template #config
        ><MonitorPanel
          v-if="visited.has('config')"
          :server-id="server.id"
          mode="config"
          :active="visible && tab === 'config'"
          :revision="revision"
          ><ServerBasicInfo :server="server" /></MonitorPanel
      ></template>
    </UTabs>
  </div>
</template>
