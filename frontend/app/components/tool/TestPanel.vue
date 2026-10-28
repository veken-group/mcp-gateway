<script setup lang="ts">
import type { MCPTool } from "~/types/gateway";
import type { TestToolTarget, ToolTestOutput } from "~/types/toolTest";
import { toolCallStatuses, toolCallStatusColor } from "~/utils/toolCall";
const props = defineProps<{
  target: TestToolTarget;
  virtualMcpId?: number;
}>();
const emit = defineEmits<{ busy: [boolean]; loaded: [MCPTool] }>();
const request = useToolTestClient();
const parameters = useTemplateRef("parameters");
const tool = shallowRef<MCPTool>();
const loading = ref(true),
  error = ref(""),
  busy = ref(false);
const view = ref("params");
const output = shallowRef<ToolTestOutput>();
const identity = {
  serverId: props.target.serverId,
  toolName: props.target.name,
};
let controller: AbortController | undefined;
let disposed = false;
const setupController = new AbortController();
onBeforeUnmount(() => {
  disposed = true;
  setupController.abort();
  controller?.abort();
});
watch(busy, (value) => emit("busy", value));
onMounted(async () => {
  try {
    tool.value = await request<MCPTool>("/tool-tests/tool", {
      query: identity,
      signal: setupController.signal,
    });
    emit("loaded", tool.value);
  } catch (e) {
    if (!disposed) error.value = (e as Error).message;
  } finally {
    loading.value = false;
  }
});
async function execute() {
  if (busy.value) return;
  error.value = "";
  let args: Record<string, unknown>;
  try {
    if (!parameters.value) return;
    args = parameters.value.argumentsValue();
  } catch {
    view.value = "params";
    return;
  }
  busy.value = true;
  output.value = undefined;
  controller = new AbortController();
  try {
    output.value = await request<ToolTestOutput>("/tool-tests/execute", {
      method: "POST",
      body: {
        ...identity,
        virtualMcpId: props.virtualMcpId || 0,
        arguments: args,
      },
      signal: controller.signal,
    });
    view.value = "result";
  } catch (e) {
    if (!disposed)
      error.value = controller.signal.aborted
        ? "已停止等待。上游操作可能已执行，可在调用记录中确认。"
        : (e as Error).message;
  } finally {
    busy.value = false;
  }
}
const viewItems = computed(() => [
  { label: "参数", value: "params", icon: "i-lucide-sliders-horizontal" },
  {
    label: "结果",
    value: "result",
    icon: "i-lucide-terminal",
    badge: output.value
      ? {
          label:
            toolCallStatuses[output.value.call.status] ||
            output.value.call.status,
          color: toolCallStatusColor(output.value.call.status),
          variant: "subtle" as const,
          size: "xs" as const,
        }
      : undefined,
  },
  { label: "Schema", value: "schema", icon: "i-lucide-braces" },
]);
</script>
<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div v-if="loading" class="space-y-4 p-5">
      <USkeleton class="h-8 w-2/3" /><USkeleton class="h-32" />
    </div>
    <UAlert
      v-if="error"
      :title="error"
      color="error"
      variant="soft"
      class="m-4"
    />
    <template v-if="tool && !loading">
      <div class="flex h-9 shrink-0 items-stretch border-b border-default px-5">
        <UTabs
          v-model="view"
          :items="viewItems"
          :content="false"
          variant="link"
          size="sm"
          :ui="{
            root: 'gap-0 self-stretch',
            list: 'h-full m-0 border-0 p-0',
            trigger: 'h-full px-3 py-0',
            indicator: '-bottom-px',
          }"
        />
      </div>
      <div class="min-h-0 flex-1 px-5 py-4">
        <ToolTestParameters
          ref="parameters"
          v-show="view === 'params'"
          :schema="tool.definition.inputSchema"
          :busy="busy"
        />
        <ToolTestResult
          v-if="view === 'result'"
          :output="output"
          :busy="busy"
        />
        <section v-if="view === 'schema'" aria-label="输入 Schema">
          <ToolCallJsonCode
            :value="JSON.stringify(tool.definition.inputSchema, null, 2)"
          />
        </section>
      </div>
      <footer
        class="sticky bottom-0 z-10 flex h-(--ui-footer-height) shrink-0 items-center justify-end gap-2 bg-default px-5 shadow-[0_-1px_0_var(--ui-border)]"
      >
        <UButton
          v-if="busy"
          label="取消"
          color="neutral"
          variant="ghost"
          size="sm"
          @click="controller?.abort()"
        />
        <UButton
          label="执行"
          icon="i-lucide-play"
          size="sm"
          :loading="busy"
          :disabled="!tool.available"
          @click="execute"
        />
      </footer>
    </template>
  </div>
</template>
