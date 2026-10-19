<script setup lang="ts">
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
const tab = ref("info");
const toolbarId = `server-toolbar-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
// ProTable keeps collapsed expansion components alive. Defer refreshes until visible.
const visible = ref(true);
onActivated(() => {
  visible.value = true;
});
onDeactivated(() => {
  visible.value = false;
});
const visited = reactive(new Set(["info"]));
watch(tab, (value) => visited.add(value), { flush: "sync" });
const items = [
  {
    label: "基本信息",
    value: "info",
    slot: "info",
  },
  {
    label: "Tools",
    value: "tools",
    slot: "tools",
  },
  { label: "健康检查", value: "health", slot: "health" },
  { label: "同步记录", value: "history", slot: "history" },
  { label: "调用记录", value: "calls", slot: "calls" },
];
</script>
<template>
  <div
    class="min-w-0 overflow-hidden rounded-lg border border-default bg-default"
  >
    <UTabs
      v-model="tab"
      :items="items"
      :unmount-on-hide="false"
      variant="link"
      class="min-w-0"
      :ui="{
        root: 'gap-0',
        list: 'mb-0 min-h-12 flex-wrap gap-y-2 px-3 py-2 bg-muted/40',
        indicator: 'bottom-0',
        content: 'min-w-0 rounded-none',
      }"
    >
      <template #list-trailing>
        <div class="ml-auto flex flex-wrap items-center justify-end gap-3 pl-3">
          <span v-if="tab === 'health'" class="text-xs text-muted">
            {{ canCheck ? "默认每 3 小时自动检查" : "健康监测已暂停" }}
          </span>
          <span v-else-if="tab === 'history'" class="text-xs text-muted">
            {{ server.enabled ? "默认每 6 小时自动同步工具" : "服务已停用" }}
          </span>
          <UButton
            v-if="tab === 'health'"
            icon="i-lucide-heart-pulse"
            variant="subtle"
            size="md"
            :loading="checking"
            :disabled="!canCheck || syncing"
            @click="runAction('health')"
            >检查</UButton
          >
          <UButton
            v-if="tab === 'history'"
            icon="i-lucide-refresh-cw"
            variant="subtle"
            size="md"
            :loading="syncing"
            :disabled="!server.enabled || checking"
            @click="runAction('sync')"
            >同步</UButton
          >
          <div :id="toolbarId" class="flex items-center" />
        </div>
      </template>
      <template #info
        ><ServerBasicInfo v-if="visited.has('info')" :server="server"
      /></template>
      <template #tools
        ><ServerTools
          v-if="visited.has('tools')"
          :server="server"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'tools'"
      /></template>
      <template #health
        ><ServerHealth
          v-if="visited.has('health')"
          :server="server"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'health'"
      /></template>
      <template #history
        ><ServerSyncRecords
          v-if="visited.has('history')"
          :server="server"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'history'"
      /></template>
      <template #calls
        ><ToolCallRecords
          v-if="visited.has('calls')"
          :server-id="server.id"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'calls'"
      /></template>
    </UTabs>
  </div>
</template>
