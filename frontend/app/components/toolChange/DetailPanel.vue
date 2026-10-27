<script setup lang="ts">
import type { ToolChangeDetail } from "~/types/toolChange";
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const props = defineProps<{ revisionId: number }>();
const emit = defineEmits<{
  published: [];
  loaded: [ToolChangeDetail];
  busy: [boolean];
}>();
const request = useMonitorClient();
const toast = useToast();
const data = shallowRef<ToolChangeDetail>();
const loading = ref(false),
  publishing = ref(false),
  error = ref("");
async function load() {
  loading.value = true;
  error.value = "";
  try {
    data.value = await request<ToolChangeDetail>(
      `/tool-changes/${props.revisionId}`,
    );
    emit("loaded", data.value);
  } catch (e) {
    error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
}
async function publish() {
  if (!data.value?.canPublish || publishing.value) return;
  publishing.value = true;
  emit("busy", true);
  let succeeded = false;
  error.value = "";
  try {
    await request(`/servers/${data.value.serverId}/publish-tools`, {
      revisionId: props.revisionId,
    });
    toast.add({ title: "工具目录已同步", color: "success" });
    succeeded = true;
  } catch (e) {
    await load();
    error.value = (e as Error).message;
  } finally {
    publishing.value = false;
    // Release parent controls before publication refresh can unmount this panel.
    emit("busy", false);
  }
  if (succeeded) emit("published");
}
onMounted(load);
onBeforeUnmount(() => emit("busy", false));
</script>
<template>
  <div class="min-w-0">
    <UAlert
      v-if="error"
      :description="error"
      title="操作未完成"
      color="error"
      variant="soft"
      class="mb-4"
    />
    <USkeleton v-if="loading" class="h-40" />
    <template v-else-if="data">
      <h4 class="mb-4 text-sm font-medium text-highlighted">相对当前版本</h4>
      <ToolChangeDiff :changes="data.currentChanges" />
    </template>
    <div
      v-if="data?.canPublish || $slots.actions || (!data && !loading)"
      class="mt-4 flex flex-wrap items-center justify-end gap-3"
    >
      <slot name="actions" :publishing="publishing" />
      <UButton
        v-if="data?.canPublish"
        label="同步"
        icon="i-lucide-upload"
        :loading="publishing"
        @click="publish"
      />
      <UButton v-if="!data && !loading" label="重试" @click="load" />
    </div>
  </div>
</template>
