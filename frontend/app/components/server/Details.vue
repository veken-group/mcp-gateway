<script setup lang="ts">
import { customCallProtectionFields } from "~/constants/callProtection";
import { useExpansionWidth } from "~/composables/monitor/useExpansionWidth";
const expansion = useTemplateRef<HTMLElement>("expansion");
const expansionWidth = useExpansionWidth(expansion);
import type { MCPServer } from "~/types/gateway";
import { useServerActions } from "~/composables/server/useServerActions";
const props = defineProps<{ server: MCPServer; revision: number }>();
const hasCustomProtection = computed(() => customCallProtectionFields(props.server.protection).length > 0);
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
const availableToolCount = ref<number>();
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
  { label: "配置", value: "config", slot: "config", icon: "i-lucide-settings-2" },
  {
    label: "工具", value: "tools", slot: "tools", icon: "i-lucide-wrench",
    badge: {
      label: awaitingManualSync.value ? "待同步" : props.server.toolCount,
      color: awaitingManualSync.value ? ("warning" as const) : ("neutral" as const),
      variant: "soft" as const, size: "xs" as const,
    },
  },
  { label: "调用", value: "calls", slot: "calls", icon: "i-lucide-activity" },
  { label: "事件", value: "events", slot: "events", icon: "i-lucide-history" },
  { label: "邮件记录", value: "notifications", slot: "notifications", icon: "i-lucide-bell" },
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
    <ContentTabs
      nav-class="rounded-md border border-default bg-muted px-4"
      content-class="monitor-expansion-content"
      v-model="tab"
      :items="items"
      :unmount-on-hide="false"
      class="min-w-0"
    >
      <template #list-trailing>
        <div
          class="ml-auto flex flex-wrap items-center justify-end gap-2 pl-3 pr-2"
        >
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
        <div v-if="visited.has('notifications')" class="space-y-6 p-4">
          <NotificationRecords :scope="`server:${server.id}`" :active="visible && tab === 'notifications'" :revision="revision" />
        </div>
      </template>
      <template #tools
        ><ServerTools
          v-if="visited.has('tools')"
          :server="server"
          :revision="revision"
          :active="visible && tab === 'tools'"
          @changed="emit('changed')"
      /></template>
      <template #config>
        <div v-if="visited.has('config')" class="grid gap-3 pb-3">
          <div class="grid gap-3 xl:grid-cols-2">
            <ServerBasicInfo :server="server" section="basic" :available-tool-count="availableToolCount" compact />
            <ServerBasicInfo :server="server" section="connection" compact />
          </div>
          <div class="grid items-start gap-3 xl:grid-cols-2">
          <DetailLayout compact description-tooltip title="客户端接入" icon="i-lucide-route" description="客户端 → 网关；使用下方地址接入，仅提供当前 Server 的工具，提供方式可独立配置。">
            <template #body>
            <div class="p-4">
              <McpConnectCard :path="server.mcpPath || `/mcp/${server.namespace}`" bare compact />
            </div>
            <SearchSummary @loaded="availableToolCount = $event.toolCount" :scope="`server:${server.id}`" :active="visible && tab === 'config'" :revision="revision" compact />
            </template>
          </DetailLayout>
            <NotificationSettingsSummary :scope="`server:${server.id}`" :active="visible && tab === 'config'" :revision="revision" />
          </div>
          <div class="grid gap-3" :class="hasCustomProtection ? 'xl:grid-cols-2' : ''">
            <ServerBasicInfo :server="server" section="health" compact>
              <template #actions>
                <UButton label="检查健康" icon="i-lucide-heart-pulse" variant="ghost" color="neutral" size="xs" :loading="checking" :disabled="!canCheck || syncing" @click="runAction('health')" />
                <UButton label="同步工具" icon="i-lucide-arrow-right-left" variant="ghost" color="neutral" size="xs" :loading="syncing" :disabled="!server.enabled || checking" @click="runAction('sync')" />
              </template>
            </ServerBasicInfo>
            <CallProtectionSummary v-if="hasCustomProtection" :policy="server.protection" compact />
          </div>
        </div>
      </template>
    </ContentTabs>
  </div>
</template>
