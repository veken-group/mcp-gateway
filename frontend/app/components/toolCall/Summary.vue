<script setup lang="ts">
import type { ToolCall } from "~/types/toolCall";
import { toolCallStatuses, toolCallStatusColor } from "~/utils/toolCall";
defineProps<{ record: ToolCall }>();
</script>
<template>
  <DetailLayout
    :title="record.gatewayToolName || '未知工具'"
    icon="i-lucide-code-xml"
  >
    <template #description
      ><span class="inline-flex flex-wrap items-center gap-1.5"
        ><UIcon name="i-lucide-server" class="size-4 shrink-0" />{{
          record.serverName || "未解析来源"
        }}<span v-if="record.namespace" class="font-mono"
          >· {{ record.namespace }}</span
        ><span
          class="inline-flex items-center gap-1 text-muted"
          aria-hidden="true"
          >·</span
        ><span class="inline-flex items-center gap-1"
          ><UIcon name="i-lucide-boxes" class="size-4 shrink-0" />{{
            record.virtualMcpId
              ? record.virtualMcpName || "虚拟 MCP"
              : "统一入口"
          }}<span
            v-if="record.virtualMcpId && record.virtualMcpSlug"
            class="font-mono"
            >· {{ record.virtualMcpSlug }}</span
          ></span
        ></span
      ></template
    >
    <template #badges
      ><UBadge
        :color="toolCallStatusColor(record.status)"
        variant="subtle"
        size="sm"
        >{{ toolCallStatuses[record.status] || record.status }}</UBadge
      ></template
    >
    <DetailField
      v-for="metric in [
        { label: '总耗时', value: record.durationMs, started: true },
        {
          label: '排队耗时',
          value: record.queueDurationMs,
          started: record.timingVersion ? record.queueStarted : false,
        },
        {
          label: '连接耗时',
          value: record.connectDurationMs,
          started: record.timingVersion
            ? record.connectStarted
            : ['connect', 'execute'].includes(record.phase),
        },
        {
          label: '执行耗时',
          value: record.executeDurationMs,
          started: record.timingVersion
            ? record.executeStarted
            : record.phase === 'execute',
        },
      ]"
      :key="metric.label"
      :label="metric.label"
    >
      <span class="font-semibold text-highlighted tabular-nums">{{
        !metric.started ? "未执行" : record.finishedAt ? metric.value : "—"
      }}</span
      ><span
        v-if="record.finishedAt && metric.started"
        class="ml-1 text-xs text-muted"
        >ms</span
      >
    </DetailField>
    <DetailField label="开始时间 · 北京时间" icon="i-lucide-history"
      ><span class="tabular-nums">{{
        formatBeijingTime(record.startedAt)
      }}</span></DetailField
    >
    <DetailField label="结束时间 · 北京时间" icon="i-lucide-check"
      ><span class="tabular-nums">{{
        formatBeijingTime(record.finishedAt, "尚未结束")
      }}</span></DetailField
    >
    <DetailField label="客户端" icon="i-lucide-monitor"
      ><span class="break-all">{{
        record.userAgent || "未提供"
      }}</span></DetailField
    >
    <DetailField label="调用 ID"
      ><DetailCopyValue :value="record.callId" label="调用 ID"
    /></DetailField>
    <DetailField label="入口" icon="i-lucide-boxes">
      <span
        v-if="record.virtualMcpId"
        class="flex min-w-0 flex-wrap items-center gap-2"
      >
        <span class="break-all">{{ record.virtualMcpName || "虚拟 MCP" }}</span>
        <DetailCopyValue
          v-if="record.virtualMcpSlug"
          :value="record.virtualMcpSlug"
          label="入口 slug"
        />
      </span>
      <span v-else class="text-muted">统一入口 /mcp</span>
    </DetailField>
    <DetailField label="Trace ID">
      <div v-if="record.traceId" class="space-y-2">
        <DetailCopyValue :value="record.traceId" label="Trace ID" /><UTooltip
          text="有 Trace ID 不代表已导出或仍可查询。"
          ><UBadge color="neutral" variant="subtle" size="sm">{{
            record.traceSampled ? "已采样" : "未采样或未创建本地 Span"
          }}</UBadge></UTooltip
        >
      </div>
      <span v-else class="text-muted">无追踪上下文</span>
    </DetailField>
    <DetailField label="Span ID"
      ><DetailCopyValue
        v-if="record.spanId"
        :value="record.spanId"
        label="Span ID"
      /><span v-else class="text-muted">—</span></DetailField
    >
    <template
      v-if="
        record.errorSummary ||
        (!record.outcomeKnown && record.status !== 'running')
      "
      #footer
    >
      <UAlert
        v-if="record.errorSummary"
        color="warning"
        :description="record.errorSummary"
      />
      <p
        v-if="!record.outcomeKnown && record.status !== 'running'"
        class="text-sm text-warning"
      >
        网关没有取得最终执行结果，不能据此判断上游未执行，请勿盲目重试。
      </p>
    </template>
  </DetailLayout>
</template>
