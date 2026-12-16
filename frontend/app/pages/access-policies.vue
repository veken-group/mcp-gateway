<script setup lang="ts">
import { UBadge, USwitch } from "#components";
import type { DropdownMenuItem } from "@nuxt/ui";
import type { VColumn } from "v-nuxt-ui/types";
import type { AccessPolicy } from "~/types/gateway";
import {
  extractFilterChoices,
  seedInitialColumnVisibility,
} from "~/utils/resourceTable";

const client = useGatewayClient();
const api = client.resource<AccessPolicy>("/access-policies", "access-policies");
const toast = useToast();
const table = useTemplateRef("table");

const editorOpen = ref(false);
const saving = ref(false);
const validating = ref(false);
const formError = ref("");
const validationOk = ref(false);
const editingId = ref<number | undefined>();
const editingVersion = ref<number | undefined>();
const draft = reactive({
  name: "",
  description: "",
  enabled: true,
  priority: 100,
  effect: "deny" as "allow" | "deny",
  scope: "",
  expression: "",
});

async function toggleEnabled(row: AccessPolicy, next: boolean) {
  await client.request<boolean>(`/access-policies/${row.id}/enabled`, "PUT", {
    enabled: next,
  });
  await table.value?.refresh();
}

const columns: VColumn<AccessPolicy>[] = [
  {
    accessorKey: "name",
    header: "策略名称",
    sortOption: true,
    filterOption: { type: "input" },
  },
  {
    accessorKey: "effect",
    header: "效果",
    filterOption: {
      type: "select",
      multiple: true,
      items: [
        { label: "允许 (allow)", value: "allow" },
        { label: "拒绝 (deny)", value: "deny" },
      ],
    },
    cell: ({ row }) =>
      h(UBadge, {
        label: row.original.effect === "allow" ? "允许" : "拒绝",
        color: row.original.effect === "allow" ? "success" : "error",
        variant: "soft",
      }),
  },
  {
    accessorKey: "priority",
    header: "优先级",
    sortOption: true,
    filterOption: { type: "input-number" },
  },
  {
    accessorKey: "scope",
    header: "作用范围",
    filterOption: { type: "input" },
    cell: ({ row }) => row.original.scope || "全部入口",
  },
  {
    accessorKey: "expression",
    header: "CEL 表达式",
    filterOption: { type: "input" },
    cell: ({ row }) => h("code", { class: "text-xs" }, row.original.expression),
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
];

const filterChoices = extractFilterChoices(columns);
seedInitialColumnVisibility("mcp-access-policies", columns);

function openCreate() {
  editingId.value = undefined;
  editingVersion.value = undefined;
  Object.assign(draft, {
    name: "",
    description: "",
    enabled: true,
    priority: 100,
    effect: "deny",
    scope: "",
    expression: "tool.destructive && principal.team != 'ops'",
  });
  formError.value = "";
  validationOk.value = false;
  editorOpen.value = true;
}

function openEdit(row: AccessPolicy) {
  editingId.value = row.id;
  editingVersion.value = row.version;
  Object.assign(draft, {
    name: row.name,
    description: row.description || "",
    enabled: row.enabled,
    priority: row.priority,
    effect: row.effect,
    scope: row.scope || "",
    expression: row.expression,
  });
  formError.value = "";
  validationOk.value = false;
  editorOpen.value = true;
}

async function validateExpression() {
  validating.value = true;
  formError.value = "";
  validationOk.value = false;
  try {
    await client.request("/access-policies/validate", "POST", {
      expression: draft.expression,
    });
    validationOk.value = true;
  } catch (e) {
    formError.value = (e as Error).message;
  } finally {
    validating.value = false;
  }
}

async function save() {
  saving.value = true;
  formError.value = "";
  try {
    const payload = {
      id: editingId.value || 0,
      ...(editingId.value ? { version: editingVersion.value } : {}),
      name: draft.name,
      description: draft.description,
      enabled: draft.enabled,
      priority: Number(draft.priority) || 0,
      effect: draft.effect,
      scope: draft.scope,
      expression: draft.expression,
    };
    if (editingId.value) {
      await client.request(`/access-policies/${editingId.value}`, "PUT", payload);
    } else {
      await client.request("/access-policies", "POST", payload);
    }
    editorOpen.value = false;
    await table.value?.refresh();
    toast.add({ title: "访问策略已保存", color: "success" });
  } catch (e) {
    formError.value = (e as Error).message;
  } finally {
    saving.value = false;
  }
}

function rowMenuItems(row: AccessPolicy): DropdownMenuItem[] {
  return [
    {
      label: row.enabled ? "停用策略" : "启用策略",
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
      title="访问策略 (CEL)"
      settings-key="mcp-access-policies"
      :source="api"
      :columns="columns"
      :filter-choices="filterChoices"
      :search-fields="['name', 'scope', 'expression']"
      :row-menu-items="rowMenuItems"
      :display-fn-in-delete-modal="(row) => row.name"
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
      :title="editingId ? '编辑访问策略' : '新建访问策略'"
      description="基于 CEL 表达式定义细粒度 RBAC 策略（可用变量：principal、entry、tool、action）。"
      :ui="{ content: 'sm:max-w-xl' }"
    >
      <template #body>
        <div class="space-y-4">
          <UAlert v-if="formError" color="error" variant="soft" :title="formError" />
          <UAlert v-else-if="validationOk" color="success" variant="soft" title="CEL 表达式校验通过" />
          <div class="grid grid-cols-2 gap-4">
            <UFormField label="策略名称" required class="col-span-2">
              <UInput v-model="draft.name" placeholder="例如：禁止非运维调用高危工具" />
            </UFormField>
            <UFormField label="策略效果" required>
              <USelect
                v-model="draft.effect"
                :items="[
                  { label: '拒绝 (deny)', value: 'deny' },
                  { label: '允许 (allow)', value: 'allow' },
                ]"
              />
            </UFormField>
            <UFormField label="优先级（越大越先匹配）">
              <UInput v-model.number="draft.priority" type="number" />
            </UFormField>
            <UFormField label="作用范围（留空全局生效）" class="col-span-2">
              <UInput v-model="draft.scope" placeholder="global / virtual:1 / server:2" />
            </UFormField>
            <UFormField label="CEL 表达式（须返回 bool）" required class="col-span-2">
              <UTextarea
                v-model="draft.expression"
                :rows="3"
                placeholder="tool.destructive && principal.team != 'ops'"
              />
            </UFormField>
          </div>
        </div>
      </template>
      <template #footer>
        <UButton
          label="校验表达式"
          color="neutral"
          variant="soft"
          :loading="validating"
          @click="validateExpression"
        />
        <UButton label="取消" color="neutral" variant="outline" @click="editorOpen = false" />
        <UButton label="保存" :loading="saving" @click="save" />
      </template>
    </UModal>
  </div>
</template>
