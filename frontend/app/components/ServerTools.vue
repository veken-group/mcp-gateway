<script setup lang="ts">
import { ToolDefinitionModal } from "#components";
import type { MCPServer, MCPTool } from "~/types/gateway";

const props = defineProps<{ server: MCPServer; revision: number }>();
const modal = useOverlay().create(ToolDefinitionModal);
const api = useToolsApi();
const nuxt = useNuxtApp();
const tools = ref<MCPTool[]>([]);
const total = ref(0);
const page = ref(0);
const loading = ref(false);
const error = ref("");
const pending = reactive(new Set<number>());
let requestId = 0;

async function load(reset = false) {
  const currentRequest = ++requestId;
  const nextPage = reset ? 1 : page.value + 1;
  loading.value = true;
  error.value = "";
  if (reset) {
    tools.value = [];
    total.value = 0;
    page.value = 0;
  }
  try {
    const { data } = await nuxt.runWithContext(() =>
      api.countAndList({
        pagination: { pageNum: nextPage, pageSize: 20 },
        whereQuery: {
          items: [{ field: "serverId", opr: "eq", value: props.server.id }],
        },
        orderQuery: [{ field: "name", order: "asc" }],
      }),
    );
    if (currentRequest !== requestId) return;
    if (data.value.error) throw new Error(data.value.error.message);
    const result = data.value.data;
    tools.value = reset ? result.list : [...tools.value, ...result.list];
    total.value = result.total;
    page.value = nextPage;
  } catch (e) {
    if (currentRequest === requestId)
      error.value = (e as Error).message || "工具加载失败";
  } finally {
    if (currentRequest === requestId) loading.value = false;
  }
}
watch(
  () => [
    props.server.id,
    props.server.version,
    props.server.enabled,
    props.server.lastSyncedAt,
    props.revision,
  ],
  () => load(true),
  { immediate: true },
);
async function toggle(tool: MCPTool, enabled: boolean) {
  if (pending.has(tool.id)) return;
  pending.add(tool.id);
  error.value = "";
  try {
    const { data } = await nuxt.runWithContext(() =>
      api.setEnabled(tool.id, enabled),
    );
    if (data.value.error) throw new Error(data.value.error.message);
    tool.enabled = enabled;
    tool.available = props.server.enabled && enabled;
  } catch (e) {
    error.value = (e as Error).message || "工具开关更新失败";
  } finally {
    pending.delete(tool.id);
  }
}
</script>

<template>
  <div class="min-w-0">
    <section :aria-label="`${server.name} 的工具`" class="min-w-0">
      <p v-if="!server.enabled" class="mb-3 text-sm text-warning">
        此 Server 已停用，其工具不会通过统一入口提供。
      </p>
      <UAlert
        v-if="error"
        color="error"
        variant="soft"
        title="操作未完成"
        :description="error"
        class="mb-3"
      >
        <template #actions
          ><UButton
            label="重试加载"
            color="error"
            variant="soft"
            @click="load(page === 0)"
        /></template>
      </UAlert>
      <ul class="divide-y divide-default" :aria-busy="loading">
        <li
          v-for="tool in tools"
          :key="tool.id"
          class="flex min-w-0 items-start gap-3 py-3 first:pt-0 last:pb-0"
        >
          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
              <UButton
                :label="tool.name"
                variant="link"
                class="max-w-full break-all p-0 text-left font-mono whitespace-normal"
                @click="modal.open({ tool })"
              />
              <span v-if="!tool.available" class="text-xs text-muted">{{
                tool.enabled ? "Server 已停用" : "工具已停用"
              }}</span>
            </div>
            <p
              class="line-clamp-2 text-sm text-muted break-words"
              :title="tool.description"
            >
              {{ tool.description || "暂无描述" }}
            </p>
            <p class="font-mono text-xs text-dimmed break-all">
              {{ tool.gatewayName }}
            </p>
          </div>
          <USwitch
            :model-value="tool.enabled"
            :loading="pending.has(tool.id)"
            :aria-label="`${tool.name} 工具开关`"
            class="mt-1 shrink-0"
            @update:model-value="(value: boolean) => toggle(tool, value)"
          />
        </li>
      </ul>
      <p
        v-if="loading && !tools.length"
        role="status"
        class="py-3 text-sm text-muted"
      >
        正在加载工具…
      </p>
      <p
        v-else-if="!loading && !error && !tools.length"
        class="py-3 text-sm text-muted"
      >
        暂无工具，可在 Server 行菜单中同步工具。
      </p>
      <div v-if="tools.length < total" class="mt-3 flex items-center gap-3">
        <UButton
          label="加载更多工具"
          variant="ghost"
          size="sm"
          :loading="loading"
          @click="load()"
        />
        <span class="text-xs text-muted"
          >已显示 {{ tools.length }} / {{ total }}</span
        >
      </div>
    </section>
  </div>
</template>
