<script setup lang="ts">
import {
  ToolDefinitionModal,
  ToolTestModal,
  DetailCopyValue,
  UButton,
  USwitch,
  UTooltip,
} from "#components";
import type { QueryTemplate, VColumn, TableSettings } from "v-nuxt-ui/types";
import type { MCPServer, MCPTool } from "~/types/gateway";
import { serverCatalogQuery } from "~/utils/serverCatalogQuery";
const props = withDefaults(
  defineProps<{
    server: MCPServer;
    revision: number;
    active?: boolean;
  }>(),
  { active: true },
);
const emit = defineEmits<{ changed: [] }>();

const publicationBusy = ref(false);
const table = useTemplateRef("table");
const modal = useOverlay().create(ToolDefinitionModal);
const testModal = useOverlay().create(ToolTestModal);
const api = useToolsApi();
const nuxt = useNuxtApp();
const toast = useToast();
const toolbarReady = ref(false);
onMounted(() => (toolbarReady.value = true));
const search = ref("");
const searchQuery = refDebounced(search, 300);
const localToolbarId = `server-tools-${useId().replace(/[^A-Za-z0-9_-]/g, "-")}`;
const tableName = `mcp-server-tools-${props.server.id}`;
const pending = reactive(new Set<number>());
const useServerToolsApi = () => ({
  ...api,
  countAndList: (query: QueryTemplate<MCPTool>) => {
    const scoped = serverCatalogQuery(query, props.server.id);
    if (searchQuery.value.trim())
      scoped.whereQuery!.items!.push({
        field: "gatewayName",
        opr: "like",
        value: searchQuery.value.trim(),
      });
    return api.countAndList(scoped);
  },
});
const columns = [
  {
    accessorKey: "enabled",
    header: "启用",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "启用", value: true },
        { label: "停用", value: false },
      ],
    },
    cell: ({ row }) =>
      h(USwitch, {
        modelValue: row.original.enabled,
        loading: pending.has(row.original.id),
        "aria-label": `${row.original.name} 工具开关`,
        "onUpdate:modelValue": (value: unknown) =>
          toggle(row.original, Boolean(value)),
      }),
  },

  {
    accessorKey: "name",
    header: "工具名称",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h("div", { class: "catalog-tool-identity" }, [
        h(UButton, {
          label: row.original.name,
          variant: "link",
          color: "neutral",
          class: "p-0 text-xs font-medium text-highlighted",
          onClick: () => modal.open({ tool: row.original }),
        }),
        h(
          "p",
          { class: "catalog-tool-description" },
          row.original.description ||
            row.original.definition?.description ||
            "暂无描述",
        ),
      ]),
  },
  {
    accessorKey: "gatewayName",
    header: "网关工具名",
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h(DetailCopyValue, {
        value: row.original.gatewayName,
        label: "网关工具名",
      }),
  },
  {
    accessorKey: "description",
    header: "描述",
    initHide: true,
    filterOption: { type: "input" },
    cell: ({ row }) =>
      h(
        UTooltip,
        {
          text: row.original.description || "暂无描述",
          ui: {
            content: "h-auto max-w-md",
            text: "whitespace-pre-wrap break-words",
          },
        },
        () =>
          h(
            "span",
            { class: "block min-w-40 max-w-80 truncate", tabindex: 0 },
            row.original.description || "暂无描述",
          ),
      ),
  },
  {
    accessorKey: "test",
    header: "测试",
    cell: ({ row }) =>
      h(UButton, {
        label: "测试",
        icon: "i-lucide-play",
        size: "xs",
        variant: "soft",
        onClick: () => testModal.open({ target: row.original }),
      }),
  },
] satisfies VColumn<MCPTool>[];
// Reconcile the old list's saved column order with this embedded table's fixed schema.
// Keep page size, filters, and stored widths while putting the tool switch first.
const settings = useLocalStorage<TableSettings<MCPTool> | null>(
  `${tableName}-table-settings`,
  null,
  { serializer: { read: JSON.parse, write: JSON.stringify } },
);
if (settings.value?.columns) {
  const stored = settings.value.columns;
  const ordered = columns.map((column) => ({
    ...stored.find((item) => item.accessorKey === column.accessorKey),
    accessorKey: String(column.accessorKey),
    fixed: "unfixed" as const,
    checked: column.accessorKey !== "description",
  }));
  if (JSON.stringify(stored) !== JSON.stringify(ordered)) {
    settings.value = { ...settings.value, columns: ordered };
  }
}
useLazyTableRefresh(
  () => props.active,
  () => [
    props.server.id,
    props.server.version,
    props.server.enabled,
    props.server.lastSyncedAt,
    props.server.publishedCatalogId,
    props.revision,
    searchQuery.value,
  ],
  // ProTable forwards to fetchList(fromStart); its published ref type omits the argument.
  () =>
    (table.value?.refresh as ((fromStart: boolean) => unknown) | undefined)?.(
      true,
    ),
);
async function toggle(tool: MCPTool, enabled: boolean) {
  if (pending.has(tool.id)) return;
  pending.add(tool.id);
  try {
    const { data } = await nuxt.runWithContext(() =>
      api.setEnabled(tool.id, enabled),
    );
    if (data.value.error) return;
    // Refresh so enabled filters and totals remain accurate.
    await table.value?.refresh();
  } catch (e) {
    toast.add({
      title: "工具开关更新失败",
      description: (e as Error).message,
      color: "error",
    });
  } finally {
    pending.delete(tool.id);
  }
}
</script>
<template>
  <div class="monitor-catalog space-y-3">
    <UAccordion
      :unmount-on-hide="false"
      :items="[
        { label: '工具发布', value: 'publication', disabled: publicationBusy },
      ]"
      class="monitor-section-card"
      :ui="{
        trigger: 'px-4 py-3 text-xs',
        content: 'overflow-hidden',
        body: 'p-0',
        label: 'flex items-center gap-2',
      }"
    >
      <template #leading>
        <span class="stat-icon"><UIcon name="i-lucide-upload" /></span>
      </template>
      <template #default>
        <span class="font-semibold">工具发布</span>
        <UBadge
          :label="server.publishMode === 'auto' ? '自动发布' : '手动发布'"
          color="neutral"
          variant="soft"
          size="xs"
        />
        <UBadge
          v-if="server.pendingCatalogId"
          label="未同步"
          color="warning"
          variant="soft"
          size="xs"
        />
      </template>
      <template #body>
        <ToolChangePublication
          :server-id="server.id"
          :revision-id="server.latestCatalogId"
          class="border-t border-default"
          @published="emit('changed')"
          @busy="publicationBusy = $event"
        />
      </template>
    </UAccordion>
    <section
      :aria-label="`${server.name} 的工具`"
      class="monitor-section-card catalog-card"
    >
      <header class="monitor-section-heading catalog-heading">
        <h4>
          <span class="stat-icon"><UIcon name="i-lucide-wrench" /></span
          >工具目录<UBadge
            :label="String(server.toolCount)"
            color="neutral"
            variant="soft"
            size="xs"
          />
        </h4>
        <div class="catalog-actions">
          <UInput
            v-model="search"
            icon="i-lucide-search"
            placeholder="搜索工具名称"
            aria-label="搜索服务工具"
            size="xs"
            class="catalog-search"
          />
          <div :id="localToolbarId" class="catalog-table-actions" />
        </div>
      </header>
      <ProTable
        ref="table"
        :name="tableName"
        cn-name="工具目录"
        class="catalog-table h-[26rem] min-w-0 [&>div:last-of-type>div.truncate]:hidden"
        :toolbar-portal="`#${localToolbarId}`"
        :toolbar-visible="active && toolbarReady"
        :use-api-group="useServerToolsApi"
        :biz-columns="columns"
        disable-creation
        disable-row-actions
        disable-row-selection
        disable-batch-deletion
        disable-order-query
        disable-settings
      />
    </section>
  </div>
</template>
