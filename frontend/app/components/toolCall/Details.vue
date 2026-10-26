<script setup lang="ts">
import type { ToolCall } from "~/types/toolCall";
const props = defineProps<{
  row: Pick<ToolCall, "id" | "status" | "finishedAt">;
}>();
const nuxt = useNuxtApp();
const record = ref<ToolCall>();
const loading = ref(true);
const error = ref("");
const revision = ref(0);
function load() {
  revision.value++;
}
watch(
  () => [props.row.id, props.row.status, props.row.finishedAt, revision.value],
  async (_, __, onCleanup) => {
    let cancelled = false;
    onCleanup(() => {
      cancelled = true;
    });
    loading.value = true;
    error.value = "";
    try {
      const { data } = await nuxt.runWithContext(() =>
        useGetFetch<ToolCall>(`/tool-call-records/${props.row.id}`),
      );
      if (cancelled) return;
      if (data.value.error) error.value = data.value.error.message;
      else record.value = data.value.data;
    } catch (e) {
      if (!cancelled) error.value = (e as Error).message || "读取详情失败";
    } finally {
      if (!cancelled) loading.value = false;
    }
  },
  { immediate: true },
);
const items = [
  { label: "基本信息", slot: "summary" },
  { label: "参数", slot: "arguments" },
  { label: "结果", slot: "result" },
];
</script>
<template>
  <div
    class="min-w-0 overflow-hidden rounded-lg border border-default bg-default"
  >
    <p v-if="loading" class="py-8 text-center text-muted">加载中…</p>
    <UAlert v-else-if="error" color="error" :description="error"
      ><template #actions><UButton label="重试" @click="load" /></template
    ></UAlert>
    <UTabs
      v-else-if="record"
      :items="items"
      variant="link"
      :ui="{
        root: 'gap-0',
        list: 'mb-0 min-h-12 px-3 py-2 bg-muted/40',
        indicator: 'bottom-0',
        content: 'min-w-0 rounded-none',
      }"
    >
      <template #summary><ToolCallSummary :record="record" /></template>
      <template #arguments>
        <ToolCallPayload
          label="调用参数"
          :value="record.arguments"
          :captured="record.argumentsCaptured"
          :truncated="record.argumentsTruncated"
        />
      </template>
      <template #result>
        <ToolCallPayload
          label="调用结果"
          :value="record.result"
          :captured="record.resultCaptured"
          :truncated="record.resultTruncated"
        />
      </template>
    </UTabs>
  </div>
</template>
