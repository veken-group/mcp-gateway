<script setup lang="ts">
import type { VirtualMCP, VirtualMCPDetail } from "~/types/virtualMcp";

const props = defineProps<{ virtualMcp: VirtualMCP; revision: number }>();
const api = useVirtualMcpApi();
const nuxt = useNuxtApp();
const detail = ref<VirtualMCPDetail>();
const loadingDetail = ref(true);
const detailError = ref("");
const tab = ref("info");
const toolbarId = `virtual-mcp-toolbar-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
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
  { label: "基本信息", value: "info", slot: "info" },
  { label: "工具", value: "tools", slot: "tools" },
  { label: "接入配置", value: "connect", slot: "connect" },
  { label: "调用记录", value: "calls", slot: "calls" },
];
async function loadDetail() {
  loadingDetail.value = true;
  detailError.value = "";
  try {
    const { data } = await nuxt.runWithContext(() =>
      api.getById(props.virtualMcp.id),
    );
    if (data.value.error) detailError.value = data.value.error.message;
    else detail.value = data.value.data;
  } catch (e) {
    detailError.value = (e as Error).message || "读取入口详情失败";
  } finally {
    loadingDetail.value = false;
  }
}
watch(
  () => [
    props.virtualMcp.id,
    props.virtualMcp.version,
    props.virtualMcp.enabled,
    props.revision,
  ],
  loadDetail,
  { immediate: true },
);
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
          <span v-if="tab === 'tools'" class="text-xs text-muted">
            工具仅来自入口内的来源 Server
          </span>
          <span v-else-if="tab === 'calls'" class="text-xs text-muted">
            仅显示经过此入口的调用
          </span>
          <div :id="toolbarId" class="flex items-center" />
        </div>
      </template>
      <template #info>
        <p v-if="loadingDetail" class="py-8 text-center text-muted">
          加载中…
        </p>
        <UAlert
          v-else-if="detailError"
          color="error"
          :description="detailError"
        >
          <template #actions>
            <UButton label="重试" @click="loadDetail" />
          </template>
        </UAlert>
        <VirtualMcpBasicInfo
          v-else-if="detail"
          :virtual-mcp="virtualMcp"
          :detail="detail"
        />
      </template>
      <template #tools>
        <VirtualMcpTools
          v-if="visited.has('tools')"
          :virtual-mcp="virtualMcp"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'tools'"
        />
      </template>
      <template #connect>
        <VirtualMcpConnect
          v-if="visited.has('connect')"
          :virtual-mcp="virtualMcp"
        />
      </template>
      <template #calls>
        <ToolCallRecords
          v-if="visited.has('calls')"
          :virtual-mcp-id="virtualMcp.id"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'calls'"
        />
      </template>
    </UTabs>
  </div>
</template>
