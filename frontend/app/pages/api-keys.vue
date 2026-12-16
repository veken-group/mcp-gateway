<script setup lang="ts">
import { UBadge, USwitch } from "#components";
import type { DropdownMenuItem } from "@nuxt/ui";
import type { VColumn } from "v-nuxt-ui/types";
import type { APIKey, APIKeyCreateResult } from "~/types/gateway";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const client = useGatewayClient();
const api = client.resource<APIKey>("/api-keys", "api-keys");
const toast = useToast();
const table = useTemplateRef("table");

const editorOpen = ref(false);
const saving = ref(false);
const formError = ref("");
const editingId = ref<number | undefined>();
const editingVersion = ref<number | undefined>();
const draft = reactive({
  name: "",
  owner: "",
  team: "",
  description: "",
  enabled: true,
  allowedScopesText: "",
  allowedServerIdsText: "",
  allowedToolsText: "",
  rateLimitRps: 0,
  maxConcurrent: 0,
});

const createdSecretOpen = ref(false);
const createdSecret = ref("");

async function toggleEnabled(row: APIKey, next: boolean) {
  await client.request<boolean>(`/api-keys/${row.id}/enabled`, "PUT", {
    enabled: next,
  });
  await table.value?.refresh();
}

const columns: VColumn<APIKey>[] = [
  {
    accessorKey: "name",
    header: "密钥名称",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "keyPrefix",
    header: "前缀",
    cell: ({ row }) => h("code", { class: "text-xs" }, `${row.original.keyPrefix}…`),
  },
  {
    accessorKey: "owner",
    header: "归属人",
    filterOption: { type: "input" },
  },
  {
    accessorKey: "team",
    header: "所属团队",
    filterOption: { type: "input" },
  },
  {
    accessorKey: "enabled",
    header: "状态",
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
        "onUpdate:modelValue": (v: unknown) => void toggleEnabled(row.original, Boolean(v)),
      }),
  },
  {
    accessorKey: "allowedScopes",
    header: "授权范围",
    cell: ({ row }) =>
      row.original.allowedScopes?.length
        ? row.original.allowedScopes.join(", ")
        : "全部入口",
  },
  {
    accessorKey: "allowedTools",
    header: "工具白名单",
    cell: ({ row }) =>
      row.original.allowedTools?.length
        ? `${row.original.allowedTools.length} 条规则`
        : "全部工具",
  },
  {
    accessorKey: "rateLimitRps",
    header: "限流 (RPS / 并发)",
    cell: ({ row }) =>
      `${row.original.rateLimitRps || "默认"} / ${row.original.maxConcurrent || "默认"}`,
  },
  {
    accessorKey: "lastUsedAt",
    header: "最近使用",
    sortOption: true,
    cell: ({ row }) =>
      row.original.lastUsedAt
        ? formatBeijingTime(row.original.lastUsedAt)
        : "尚未使用",
  },
];

const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-api-keys", columns);

function openCreate() {
  editingId.value = undefined;
  editingVersion.value = undefined;
  Object.assign(draft, {
    name: "",
    owner: "",
    team: "",
    description: "",
    enabled: true,
    allowedScopesText: "",
    allowedServerIdsText: "",
    allowedToolsText: "",
    rateLimitRps: 0,
    maxConcurrent: 0,
  });
  formError.value = "";
  editorOpen.value = true;
}

function openEdit(row: APIKey) {
  editingId.value = row.id;
  editingVersion.value = row.version;
  Object.assign(draft, {
    name: row.name,
    owner: row.owner || "",
    team: row.team || "",
    description: row.description || "",
    enabled: row.enabled,
    allowedScopesText: (row.allowedScopes || []).join(", "),
    allowedServerIdsText: (row.allowedServerIds || []).join(", "),
    allowedToolsText: (row.allowedTools || []).join(", "),
    rateLimitRps: row.rateLimitRps || 0,
    maxConcurrent: row.maxConcurrent || 0,
  });
  formError.value = "";
  editorOpen.value = true;
}

async function save() {
  saving.value = true;
  formError.value = "";
  try {
    const payload = {
      id: editingId.value || 0,
      ...(editingId.value ? { version: editingVersion.value } : {}),
      name: draft.name,
      owner: draft.owner,
      team: draft.team,
      description: draft.description,
      enabled: draft.enabled,
      allowedScopes: draft.allowedScopesText
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean),
      allowedServerIds: draft.allowedServerIdsText
        .split(/[\s,]+/)
        .map((s) => Number(s.trim()))
        .filter((n) => Number.isSafeInteger(n) && n > 0),
      allowedTools: draft.allowedToolsText
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean),
      rateLimitRps: Number(draft.rateLimitRps) || 0,
      maxConcurrent: Number(draft.maxConcurrent) || 0,
    };
    const res = editingId.value
      ? await client.request<APIKeyCreateResult>(`/api-keys/${editingId.value}`, "PUT", payload)
      : await client.request<APIKeyCreateResult>("/api-keys", "POST", payload);
    editorOpen.value = false;
    await table.value?.refresh();
    if (res.secretKey) {
      createdSecret.value = res.secretKey;
      createdSecretOpen.value = true;
    } else {
      toast.add({ title: "访问密钥已更新", color: "success" });
    }
  } catch (e) {
    formError.value = (e as Error).message;
  } finally {
    saving.value = false;
  }
}

async function copySecret() {
  await navigator.clipboard.writeText(createdSecret.value);
  toast.add({ title: "已复制密钥", color: "success", icon: "i-lucide-check" });
}

function rowMenuItems(row: APIKey): DropdownMenuItem[] {
  return [
    {
      label: row.enabled ? "停用密钥" : "启用密钥",
      icon: row.enabled ? "i-lucide-pause" : "i-lucide-play",
      onSelect: () => void toggleEnabled(row, !row.enabled),
    },
  ];
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <ProResourceTable
      ref="table"
      title="访问密钥"
      settings-key="mcp-api-keys"
      :source="api"
      :columns="columns"
      :filter-choices="filterChoices"
      :search-fields="['name', 'keyPrefix', 'owner', 'team']"
      :row-menu-items="rowMenuItems"
      :display-fn-in-delete-modal="(row) => `${row.name} (${row.keyPrefix}…)`"
      row-dblclick-action="edit"
      @create="openCreate"
      @edit="openEdit"
    >
      <template #toolbar-start>
        <div class="flex w-4 shrink-0 justify-center">
          <ProLayoutButtonCollapse class="shrink-0" />
        </div>
      </template>
    </ProResourceTable>

    <UModal
      v-model:open="editorOpen"
      :title="editingId ? '编辑访问密钥' : '新建访问密钥'"
      description="配置 Virtual Key 的授权范围、工具白名单与独立限流阈值。"
      :ui="{ content: 'sm:max-w-xl' }"
    >
      <template #body>
        <div class="space-y-4">
          <UAlert v-if="formError" color="error" variant="soft" :title="formError" />
          <div class="grid grid-cols-2 gap-4">
            <UFormField label="密钥名称" required class="col-span-2">
              <UInput v-model="draft.name" placeholder="例如：研发团队只读密钥" />
            </UFormField>
            <UFormField label="归属人">
              <UInput v-model="draft.owner" placeholder="alice" />
            </UFormField>
            <UFormField label="所属团队">
              <UInput v-model="draft.team" placeholder="platform" />
            </UFormField>
            <UFormField label="允许入口范围（逗号分隔，留空不限）" class="col-span-2">
              <UInput v-model="draft.allowedScopesText" placeholder="global, virtual:1, server:2" />
            </UFormField>
            <UFormField label="允许 Server ID（逗号分隔，留空不限）" class="col-span-2">
              <UInput v-model="draft.allowedServerIdsText" placeholder="1, 2" />
            </UFormField>
            <UFormField label="工具白名单（支持通配符 *，逗号分隔）" class="col-span-2">
              <UInput v-model="draft.allowedToolsText" placeholder="nuxt-ui__*, docs__search" />
            </UFormField>
            <UFormField label="每秒请求限制（0 表示继承默认）">
              <UInput v-model.number="draft.rateLimitRps" type="number" :min="0" />
            </UFormField>
            <UFormField label="最大并发数（0 表示继承默认）">
              <UInput v-model.number="draft.maxConcurrent" type="number" :min="0" />
            </UFormField>
          </div>
        </div>
      </template>
      <template #footer>
        <UButton label="取消" color="neutral" variant="outline" @click="editorOpen = false" />
        <UButton label="保存" :loading="saving" @click="save" />
      </template>
    </UModal>

    <UModal
      v-model:open="createdSecretOpen"
      title="访问密钥已创建"
      description="明文密钥仅在创建时展示一次，请立即复制妥善保存。"
    >
      <template #body>
        <div class="flex items-center gap-2 rounded-md border border-default bg-muted p-3">
          <code class="flex-1 break-all text-xs text-highlighted">{{ createdSecret }}</code>
          <UButton icon="i-lucide-copy" label="复制" size="xs" @click="copySecret" />
        </div>
      </template>
      <template #footer>
        <UButton label="我已保存" @click="createdSecretOpen = false" />
      </template>
    </UModal>
  </div>
</template>
