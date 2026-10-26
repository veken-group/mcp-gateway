<script setup lang="ts">
import { ToolCallDetails } from "#components";
import type { QueryTemplate } from "v-nuxt-ui/types";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import {
  serverCatalogQuery,
  virtualMcpCatalogQuery,
} from "~/utils/serverCatalogQuery";
const route = useRoute();
const columns = useToolCallColumns({ includeServer: true, includeEntry: true });
const api = useApi<ToolCall>("/tool-call-records");
function text(value: unknown) {
  return typeof value === "string" ? value : "";
}
function id(value: unknown) {
  const n = Number(text(value));
  return Number.isSafeInteger(n) && n > 0 ? n : 0;
}
function date(value: unknown) {
  const raw = text(value);
  return raw && Number.isFinite(Date.parse(raw))
    ? new Date(raw).toISOString()
    : "";
}
const scope = computed(() => ({
  server: id(route.query.server),
  virtualMcp: id(route.query.virtualMcp),
  tool: text(route.query.tool),
  from: date(route.query.from),
  to: date(route.query.to),
}));
const scoped = computed(() => Object.values(scope.value).some(Boolean));
const useRecordsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<ToolCall>) => {
    const s = scope.value;
    if (!scoped.value) return api.countAndList(query);
    const q: QueryTemplate<ToolCall> = s.virtualMcp
      ? virtualMcpCatalogQuery(query, s.virtualMcp)
      : s.server
        ? serverCatalogQuery(query, s.server)
        : {
            pagination: query.pagination,
            orderQuery: query.orderQuery,
            whereQuery: {
              items: [],
              groups: query.whereQuery
                ? [{ ...query.whereQuery, andOr: "and" as const }]
                : [],
            },
          };
    const items = q.whereQuery!.items!;
    if (s.from) items.push({ field: "startedAt", opr: "gte", value: s.from });
    if (s.to) items.push({ field: "startedAt", opr: "lt", value: s.to });
    if (s.tool)
      items.push({ field: "gatewayToolName", opr: "eq", value: s.tool });
    return api.countAndList(q);
  },
});
</script>
<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div
      v-if="scoped"
      class="flex flex-wrap items-center gap-2 border-b border-default px-4 py-2"
    >
      <UBadge
        v-if="scope.virtualMcp || scope.server"
        :label="
          scope.virtualMcp
            ? `虚拟 MCP #${scope.virtualMcp}`
            : `Server #${scope.server}`
        "
        variant="soft"
        color="neutral"
      />
      <UBadge
        v-if="scope.tool"
        :label="scope.tool"
        variant="soft"
        color="neutral"
        class="max-w-full break-all whitespace-normal"
      />
      <span v-if="scope.from || scope.to" class="text-xs text-muted"
        >{{ scope.from ? formatBeijingTime(scope.from) : "不限开始时间" }} —
        {{ scope.to ? formatBeijingTime(scope.to) : "不限结束时间" }}</span
      >
      <UButton
        label="清除跳转筛选"
        icon="i-lucide-x"
        variant="link"
        color="neutral"
        size="xs"
        to="/tool-call-records"
        class="ml-auto"
      />
    </div>
    <ProTablePage
      :key="route.fullPath"
      name="mcp-tool-call-records"
      cn-name="调用记录"
      class="mcp-call-records min-h-0 flex-1 [&>div:last-of-type>div.truncate]:hidden"
      :use-api-group="useRecordsApi"
      :biz-columns="columns"
      expandable
      :expand-v-node="(row: ToolCall) => h(ToolCallDetails, { row })"
      disable-creation
      disable-row-actions
      disable-row-selection
      disable-batch-deletion
      :export-excel="{ filename: '工具调用记录', filenameWithDateTime: true }"
    />
  </div>
</template>
