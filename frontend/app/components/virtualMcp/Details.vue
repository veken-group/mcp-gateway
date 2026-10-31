<script setup lang="ts">
import { useExpansionWidth } from "~/composables/monitor/useExpansionWidth";
const expansion = useTemplateRef<HTMLElement>("expansion");
const expansionWidth = useExpansionWidth(expansion);
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const monitorRequest = useMonitorClient();
import type { VirtualMCP, VirtualMCPDetail } from "~/types/virtualMcp";
const props = defineProps<{ virtualMcp: VirtualMCP; revision: number }>();
const tab = ref("config"),
  visible = ref(true);
onActivated(() => (visible.value = true));
onDeactivated(() => (visible.value = false));
const visited = reactive(new Set(["config"]));
watch(tab, (value) => visited.add(value), { flush: "sync" });
const toolbarId = `virtual-mcp-toolbar-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
const detail = ref<VirtualMCPDetail>();
const loading = ref(false),
  error = ref("");
let sequence = 0;
async function loadDetail() {
  const request = ++sequence;
  loading.value = true;
  error.value = "";
  try {
    const data = await monitorRequest<VirtualMCPDetail>(
      `/virtual-mcps/${props.virtualMcp.id}`,
    );
    if (request !== sequence) return;
    detail.value = data;
  } catch (e) {
    if (request === sequence) error.value = (e as Error).message;
  } finally {
    if (request === sequence) loading.value = false;
  }
}
const dirty = ref(true);
watch(
  () => [props.virtualMcp.version, props.revision],
  () => {
    dirty.value = true;
    if (visible.value && tab.value === "config") {
      dirty.value = false;
      void loadDetail();
    }
  },
);
watch(
  () => visible.value && tab.value === "config",
  (active) => {
    if (active && dirty.value) {
      dirty.value = false;
      void loadDetail();
    }
  },
  { immediate: true },
);
onBeforeUnmount(() => sequence++);
const items = computed(() => [
  { label: "接入", value: "config", slot: "config" },
  { label: "搜索配置", value: "search", slot: "search" },
  { label: "调用", value: "calls", slot: "calls" },
  { label: "事件", value: "events", slot: "events" },
  {
    label: "工具",
    value: "tools",
    slot: "tools",
    badge: {
      label: props.virtualMcp.effectiveToolCount,
      color: "neutral" as const,
      variant: "soft" as const,
      size: "xs" as const,
    },
  },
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
      <template #list-trailing
        ><div class="ml-auto flex items-center gap-3 pl-3 pr-2">
          <span v-if="tab === 'calls'" class="text-xs text-muted"
            >仅统计当前入口调用</span
          >
          <div :id="toolbarId" />
          <MonitorRange v-if="tab === 'calls' || tab === 'events'" /></div
      ></template>
      <template v-for="mode in ['calls', 'events'] as const" :key="mode" #[mode]
        ><MonitorPanel
          v-if="visited.has(mode)"
          :virtual-mcp-id="virtualMcp.id"
          :mode="mode"
          :active="visible && tab === mode"
          :revision="revision"
      /></template>
      <template #tools
        ><VirtualMcpTools
          v-if="visited.has('tools')"
          :virtual-mcp="virtualMcp"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'tools'"
      /></template>
      <template #search
        ><SearchSummary
          v-if="visited.has('search')"
          :scope="`virtual:${virtualMcp.id}`"
          :active="visible && tab === 'search'"
          :revision="revision"
      /></template>
      <template #config>
        <MonitorPanel
          v-if="visited.has('config')"
          :virtual-mcp-id="virtualMcp.id"
          mode="config"
          :active="visible && tab === 'config'"
          :revision="revision"
        >
          <div class="monitor-config-layout">
            <div v-if="loading" class="monitor-section-card p-4">
              <USkeleton class="h-44 w-full" />
            </div>
            <MonitorNotice
              v-else-if="error"
              :error="error"
              @retry="loadDetail"
            />
            <VirtualMcpBasicInfo
              v-else-if="detail"
              :virtual-mcp="virtualMcp"
              :detail="detail"
            />
            <VirtualMcpConnect :virtual-mcp="virtualMcp" />
          </div>
        </MonitorPanel>
      </template>
    </ContentTabs>
  </div>
</template>
