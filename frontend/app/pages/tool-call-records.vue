<script setup lang="ts">
import { ToolCallDetails } from "#components";
import type { Filter } from "v-nuxt-ui/infra";
import type { ToolCall } from "~/types/toolCall";
import { useToolCallColumns } from "~/composables/toolCall/useToolCallColumns";
import { withScopedSource } from "~/utils/serverCatalogQuery";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const route = useRoute();
const table = useTemplateRef("table");
const columns = useToolCallColumns({ includeServer: true, includeEntry: true });
const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-tool-call-records", columns);

const api = useGatewayClient().resource<ToolCall>(
  "/tool-call-records",
  "tool-call-records",
);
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

const scopedSource = withScopedSource(api, () => {
  const s = scope.value;
  const filters: Filter[] = [];
  if (s.virtualMcp) {
    filters.push({ field: "virtualMcpId", op: "eq", value: s.virtualMcp });
  } else if (s.server) {
    filters.push({ field: "serverId", op: "eq", value: s.server });
  }
  if (s.from) filters.push({ field: "startedAt", op: "gte", value: s.from });
  if (s.to) filters.push({ field: "startedAt", op: "lt", value: s.to });
  if (s.tool) filters.push({ field: "gatewayToolName", op: "eq", value: s.tool });
  return filters;
});

function toggleExpand(row: ToolCall) {
  const tableRow = table.value?.table?.tableApi
    ?.getRowModel()
    .rows.find((item) => item.original.id === row.id);
  tableRow?.toggleExpanded();
}
</script>
<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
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
    <ProResourceTable
      ref="table"
      :key="route.fullPath"
      settings-key="mcp-tool-call-records"
      title="调用记录"
      class="mcp-call-records min-h-0 flex-1"
      :source="scopedSource"
      :columns="columns"
      :fill="true"
      expandable
      read-only
      :search-fields="[
        'gatewayToolName',
        'serverName',
        'virtualMcpName',
        'callId',
        'traceId',
      ]"
      :filter-choices="filterChoices"
      @detail="toggleExpand"
    >
      <template #toolbar-start>
        <div class="flex w-4 shrink-0 justify-center">
          <ProLayoutButtonCollapse class="shrink-0" />
        </div>
      </template>
      <template #expanded="{ row }">
        <ToolCallDetails :row="row.original" />
      </template>
    </ProResourceTable>
  </div>
</template>
