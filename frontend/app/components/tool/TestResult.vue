<script setup lang="ts">
import type { ToolTestOutput } from "~/types/toolTest";
const props = defineProps<{ output?: ToolTestOutput; busy: boolean }>();
const output = computed(() => props.output);
const resultPreview = computed<{ code: string; language: "json" | "text" }>(
  () => {
    const result = output.value?.result;
    if (result?.structuredContent !== undefined)
      return {
        code: JSON.stringify(result.structuredContent, null, 2),
        language: "json",
      };
    const content = Array.isArray(result?.content)
      ? (result.content as Record<string, unknown>[])
      : [];
    if (content.length && content.every((item) => item.type === "text")) {
      const text = content.map((item) => String(item.text ?? "")).join("\n\n");
      try {
        return {
          code: JSON.stringify(JSON.parse(text), null, 2),
          language: "json",
        };
      } catch {
        return { code: text, language: "text" };
      }
    }
    return { code: JSON.stringify(content, null, 2), language: "json" };
  },
);
const timings = computed(() =>
  output.value
    ? [
        { label: "总耗时", value: output.value.call.durationMs, started: true },
        {
          label: "排队",
          value: output.value.call.queueDurationMs,
          started: output.value.call.queueStarted,
        },
        {
          label: "连接与协商",
          value: output.value.call.connectDurationMs,
          started: output.value.call.connectStarted,
        },
        {
          label: "工具执行",
          value: output.value.call.executeDurationMs,
          started: output.value.call.executeStarted,
        },
      ]
    : [],
);
</script>
<template>
  <section aria-label="测试结果" aria-live="polite">
    <UEmpty
      v-if="!output"
      :loading="busy"
      :title="busy ? '正在执行' : '尚未执行'"
      :description="
        busy ? '等待上游工具返回结果。' : '填写参数并执行，结果将显示在这里。'
      "
      icon="i-lucide-terminal"
      variant="naked"
      class="min-h-48"
    />
    <template v-else>
      <UAlert
        v-if="output.error"
        :title="output.error"
        color="error"
        variant="soft"
        class="mb-4"
      />
      <ContentTabs
        v-if="output.result"
        :key="output.call.callId"
        :items="[
          {
            label: '内容',
            value: 'content',
            slot: 'content',
            icon: 'i-lucide-file-code',
          },
          {
            label: '原始 JSON',
            value: 'raw',
            slot: 'raw',
            icon: 'i-lucide-braces',
          },
        ]"
        default-value="content"
        class="my-0 [&_pre]:max-h-96 [&_pre]:overflow-auto"
      >
        <template #content
          ><McpCodeBlock
            hide-header
            label="内容"
            icon="i-lucide-file-code"
            :code="resultPreview.code"
            :language="resultPreview.language"
          /> </template
        ><template #raw
          ><McpCodeBlock
            hide-header
            label="原始 JSON"
            icon="i-lucide-braces"
            :code="JSON.stringify(output.result, null, 2)"
            language="json"
          /> </template
      ></ContentTabs>
      <div class="mt-4 flex flex-wrap items-center gap-x-5 gap-y-2 text-xs">
        <div
          v-for="timing in timings"
          :key="timing.label"
          class="flex items-center gap-2"
        >
          <span class="text-muted">{{ timing.label }}</span
          ><span class="font-mono tabular-nums text-highlighted">{{
            timing.started ? `${timing.value} ms` : "—"
          }}</span>
        </div>
      </div>
      <div class="mt-4 flex items-center gap-2 text-xs text-muted">
        <span>调用 ID</span
        ><DetailCopyValue :value="output.call.callId" label="调用 ID" />
      </div>
    </template>
  </section>
</template>
