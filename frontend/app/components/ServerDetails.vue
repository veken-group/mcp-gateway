<script setup lang="ts">
import type { MCPServer } from "~/types/gateway";
defineProps<{ server: MCPServer; revision: number }>();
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
  { label: "同步记录", value: "history", slot: "history" },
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
        <div :id="toolbarId" class="ml-auto flex shrink-0 items-center pl-3" />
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
      <template #history
        ><ServerSyncRecords
          v-if="visited.has('history')"
          :server="server"
          :revision="revision"
          :toolbar-target="`#${toolbarId}`"
          :active="visible && tab === 'history'"
      /></template>
    </UTabs>
  </div>
</template>
