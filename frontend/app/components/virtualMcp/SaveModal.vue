<script setup lang="ts">
import * as z from "zod";
import { ProFormSaveModalTemplateConfirmUpdateModal } from "#components";
import type { VFormFieldProps } from "v-nuxt-ui/types";
import type {
  VirtualMCP,
  VirtualMCPDetail,
  VirtualMCPInput,
  VirtualMCPOptionServer,
  VirtualMCPSourceInput,
} from "~/types/virtualMcp";

const SLUG_PATTERN = /^[a-z][a-z0-9-]{0,47}$/;
const textEncoder = new TextEncoder();
const byteLength = (value: string) => textEncoder.encode(value).length;

const toast = useToast();
const api = useVirtualMcpApi();
const props = defineProps<{
  model: Partial<VirtualMCP>;
  initialTab?: string;
}>();
const emit = defineEmits<{ close: [boolean] }>();
const template = useTemplateRef("template");
const { newValues } = useFormValues(
  toRef(() => props.model),
  {
    id: 0,
    name: "",
    slug: "",
    description: "",
    enabled: true,
  },
);
const protection = ref(props.model.protection ?? {});
const entryChanged = ref(false);
const entryBusy = ref(false);
function close() {
  if (!entryBusy.value && !submitting.value) emit("close", entryChanged.value);
}
const tab = ref(props.initialTab || "basic");
const tabs = [
  { label: "基本配置", value: "basic", icon: "i-lucide-info" },
  { label: "工具来源", value: "sources", icon: "i-lucide-layers" },
  { label: "工具提供", value: "entry", icon: "i-lucide-wrench" },
  { label: "客户端接入", value: "access", icon: "i-lucide-plug" },
  { label: "调用保护", value: "protection", icon: "i-lucide-shield" },
];
const initialValues = ref<Partial<VirtualMCP>>(
  JSON.parse(JSON.stringify(newValues.value)),
);
const confirmModal = useOverlay().create(
  ProFormSaveModalTemplateConfirmUpdateModal,
);
const isEdit = computed(() => !!props.model.id);
const detail = ref<VirtualMCPDetail>();
const servers = ref<VirtualMCPOptionServer[]>([]);
const sources = ref<VirtualMCPSourceInput[]>([]);
const loading = ref(true);
const loadError = ref("");
const submitting = ref(false);
const error = ref("");

function deriveSlug(name: string) {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 48)
    .replace(/-+$/g, "");
}
const slugHelp = computed(() => {
  if (isEdit.value) return "入口地址创建后不可修改。";
  const explicit = newValues.value.slug?.trim();
  if (explicit) return `接入地址 /mcp/${explicit}，创建后不可修改。`;
  const name = newValues.value.name?.trim() || "";
  const derived = deriveSlug(name);
  if (SLUG_PATTERN.test(derived)) return `留空自动生成 /mcp/${derived}。`;
  return name
    ? "请手动填写入口标识，创建后不可修改。"
    : "用于接入地址 /mcp/{入口标识}，创建后不可修改。";
});
const fields = computed<VFormFieldProps[]>(() => [
  {
    name: "name",
    label: "名称",
    type: "input",
    colSpan: "12",
    placeholder: "用于识别入口的业务名称",
    zodType: z
      .string()
      .trim()
      .min(1, "请填写名称")
      .refine(
        (value) => byteLength(value) <= 100,
        "名称不能超过 100 字节（中文约 33 个字符）",
      ),
  },
  {
    name: "enabled",
    label: "允许客户端访问",
    type: "switch",
    colSpan: "12",
    zodType: z.boolean(),
  },
  {
    name: "slug",
    label: "入口标识",
    required: false,
    type: "input",
    colSpan: "24",
    placeholder: "留空自动派生",
    disabled: isEdit.value,
    help: slugHelp.value,
    zodType: z
      .string()
      .trim()
      .refine(
        (value) => {
          if (isEdit.value) return true;
          if (!value)
            return SLUG_PATTERN.test(
              deriveSlug(newValues.value.name?.trim() || ""),
            );
          return SLUG_PATTERN.test(value);
        },
        {
          message:
            "slug 需以小写字母开头，仅含小写字母、数字和短横线，最长 48 位；纯中文名称请手动填写",
        },
      ),
  },
  {
    name: "description",
    label: "描述",
    type: "textarea",
    required: false,
    zodType: z.string().refine(
      (value) => byteLength(value) <= 2000,
      "描述不能超过 2000 字节",
    ),
  },
]);

function serverLabel(serverId: number) {
  return (
    servers.value.find((server) => server.id === serverId)?.name ||
    detail.value?.sources.find((source) => source.serverId === serverId)
      ?.serverName ||
    `Server #${serverId}`
  );
}
function buildSources(): VirtualMCPSourceInput[] {
  if (!sources.value.length) throw new Error("请至少添加一个来源");
  if (sources.value.length > 50) throw new Error("最多添加 50 个来源");
  const seen = new Set<number>();
  return sources.value.map((source) => {
    if (!source.serverId) throw new Error("请为每个来源选择 MCP Server");
    if (seen.has(source.serverId))
      throw new Error("同一个 MCP Server 不能重复添加来源");
    seen.add(source.serverId);
    const toolNames = source.mode === "selected"
      ? [...new Set(source.toolNames.map((name) => name.trim()).filter(Boolean))]
      : [];
    if (source.mode === "selected" && !toolNames.length)
      throw new Error(`来源「${serverLabel(source.serverId)}」至少选择一个工具`);
    return { serverId: source.serverId, mode: source.mode, toolNames };
  });
}
async function load() {
  loading.value = true;
  loadError.value = "";
  try {
    if (isEdit.value) {
      const { data } = await api.getById(props.model.id!);
      if (data.value.error) {
        loadError.value = data.value.error.message;
        return;
      }
      const value = data.value.data;
      detail.value = value;
      protection.value = value.protection ?? {};
      Object.assign(newValues.value, {
        id: value.id,
        name: value.name,
        slug: value.slug,
        description: value.description,
        enabled: value.enabled,
      });
      initialValues.value = JSON.parse(JSON.stringify(newValues.value));
      sources.value = value.sources.map((source) => ({
        serverId: source.serverId,
        mode: source.mode,
        toolNames: source.tools.map((tool) => tool.name),
      }));
    }
    const { data: optionsData } = await api.options();
    if (optionsData.value.error) {
      loadError.value = optionsData.value.error.message;
      return;
    }
    servers.value = optionsData.value.data.servers || [];
    // The editor uses explicit selections; expand older all-mode sources once.
    sources.value = sources.value.map((source) => ({
      ...source,
      mode: "selected",
      toolNames:
        source.mode === "all"
          ? (
              servers.value.find((server) => server.id === source.serverId)
                ?.tools ?? []
            ).map((tool) => tool.name)
          : source.toolNames,
    }));
  } catch (e) {
    loadError.value = (e as Error).message || "读取入口配置失败";
  } finally {
    loading.value = false;
  }
}
onMounted(load);

async function save(event: Event) {
  event.preventDefault();
  if (submitting.value || entryBusy.value || loading.value || loadError.value) return;
  error.value = "";
  // Own the entire validation/confirmation/request lifecycle, including early returns.
  submitting.value = true;
  let saved = false;
  try {
    if (!template.value) {
      error.value = "表单尚未就绪，请重试";
      return;
    }
    try {
      await template.value.validate();
    } catch {
      tab.value = "basic";
      return;
    }
    let built: VirtualMCPSourceInput[];
    try {
      built = buildSources();
    } catch (e) {
      tab.value = "sources";
      error.value = (e as Error).message;
      return;
    }
    if (isEdit.value && !(await confirmChanges())) return;
    const value = newValues.value;
    const command: VirtualMCPInput = {
      id: value.id || 0,
      name: value.name?.trim() || "",
      slug: isEdit.value
        ? detail.value?.slug ?? props.model.slug ?? ""
        : value.slug?.trim() || "",
      description: value.description?.trim() || "",
      enabled: value.enabled !== false,
      sources: built,
      protection: protection.value,
      ...(isEdit.value
        ? { version: detail.value?.version ?? props.model.version }
        : {}),
    };
    saved = await submit(command);
  } catch (e) {
    error.value = (e as Error).message || "保存失败";
  } finally {
    submitting.value = false;
  }
  // Release pending before the parent refresh can unmount this editor.
  if (saved) emit("close", true);
}
async function confirmChanges() {
  const current = newValues.value as Record<string, unknown>;
  const initial = initialValues.value as Record<string, unknown>;
  const diffItems = fields.value.flatMap((field) => {
    const name = field.name;
    return name && current[name] !== initial[name]
      ? [{ fieldName: name, oldValue: initial[name], newValue: current[name] }]
      : [];
  });
  if (!diffItems.length) return true;
  return Boolean(await confirmModal.open({
    fields: fields.value,
    diffItems,
    oldModelValue: initialValues.value,
    newModelValue: newValues.value,
  }).result);
}
async function submit(command: VirtualMCPInput) {
  const { data } = await api.save(command);
  if (data.value.error) {
    error.value = data.value.error.message;
    return false;
  }
  const saved = data.value.data;
  toast.add({
    title: isEdit.value ? "虚拟 MCP 已更新" : "虚拟 MCP 已创建",
    description: saved.effectiveToolCount === 0
      ? `入口 /mcp/${saved.slug} 已保存，但当前没有可提供的工具`
      : `入口 /mcp/${saved.slug} 当前提供 ${saved.effectiveToolCount} 个工具`,
    color: saved.effectiveToolCount === 0 ? "warning" : "success",
  });
  return true;
}
</script>

<template>
  <USlideover
    side="right"
    :title="`${isEdit ? '更新' : '创建'}虚拟 MCP`"
    description="组合多个 MCP Server 的工具，提供独立的客户端入口。"
    :close="{ onClick: close, disabled: entryBusy || submitting }"
    :dismissible="false"
    :ui="{
      content: 'w-full sm:max-w-4xl divide-y-0',
      header: 'shrink-0 border-b border-default',
      body: 'min-h-0 flex flex-1 flex-col overflow-hidden p-0 sm:p-0',
      footer: 'w-full shrink-0 border-t border-default',
    }"
  >
    <template #body>
      <DashboardSectionNav v-model="tab" :items="tabs" compact />
      <div class="min-h-0 flex-1 overflow-y-auto px-6 py-6 sm:px-8 [scrollbar-gutter:stable]">
        <div class="mx-auto w-full max-w-2xl">
          <p v-if="loading" class="text-sm text-muted">正在读取入口配置…</p>
          <UAlert v-if="loadError" color="error" variant="soft" title="入口配置读取失败" :description="loadError" />
          <section v-show="tab === 'basic'">
            <SettingsSection title="基本信息" description="设置虚拟 MCP 的名称、入口标识、启用状态和说明。">
              <SettingsForm ref="template" :model-value="newValues" :fields="fields" :loading="loading || submitting"
                @update:model-value="(value: Partial<VirtualMCP>) => Object.assign(newValues, value)" @trigger-submit="save" />
            </SettingsSection>
          </section>
          <section v-show="tab === 'sources'" v-if="!loading && !loadError">
            <SettingsSection title="工具来源" description="选择来源 Server 及其工具；保存后更新此虚拟 MCP 的可用范围，不改变来源 Server 的配置。">
              <SettingsCard>
                <VirtualMcpSourcesEditor v-model="sources" :servers="servers" :existing="detail?.sources ?? []" />
              </SettingsCard>
            </SettingsSection>
          </section>
          <section v-show="tab === 'entry'">
            <SearchEntry v-if="isEdit && !loading && !loadError" :scope="`virtual:${model.id}`" embedded
              @saved="entryChanged = true" @pending="entryBusy = $event" />
            <SettingsSection v-else-if="!isEdit" title="工具提供" description="创建后可独立选择直接提供或按需搜索，并配置索引、客户端工具说明和检索测试。">
              <p class="text-sm text-muted">请先设置基本信息并选择工具来源，创建虚拟 MCP 后配置。</p>
            </SettingsSection>
          </section>
          <section v-show="tab === 'access'">
            <SettingsSection title="客户端接入" description="客户端通过此地址访问已保存的工具范围；提供方式由“工具提供”独立配置，不影响统一 /mcp 或来源 Server。">
              <McpConnectCard v-if="isEdit" :path="`/mcp/${detail?.slug || model.slug}`" bare :disabled="newValues.enabled === false" />
              <p v-else class="text-sm text-muted">创建后展示可复制的接入地址、客户端配置与 curl 示例。</p>
            </SettingsSection>
          </section>
          <section v-show="tab === 'protection'">
            <SettingsSection title="调用保护" description="设置当前虚拟入口的并发、排队、超时与限频；留空继承后台默认值。">
              <CallProtectionFields v-model="protection" :bordered="false" :collapsible="false" settings />
            </SettingsSection>
          </section>
        </div>
      </div>
      <UAlert v-if="error" class="mx-6 mb-4 shrink-0" color="error" variant="soft" title="操作未完成" :description="error" />
    </template>
    <template #footer>
      <div class="mx-auto flex w-full max-w-2xl items-center justify-end gap-2">
        <UButton label="取消" color="neutral" variant="subtle" icon="i-lucide-x" :disabled="entryBusy || submitting" @click="close" />
        <UButton :label="isEdit ? '更新' : '创建'" :icon="isEdit ? 'i-lucide-clipboard-pen-line' : 'i-lucide-clipboard-plus'"
          :loading="submitting" :disabled="loading || !!loadError || entryBusy" @click="save" />
      </div>
    </template>
  </USlideover>
</template>
