<script setup lang="ts">
import * as z from "zod";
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
const props = defineProps<{ model: Partial<VirtualMCP> }>();
const emit = defineEmits<{ close: [boolean] }>();
const template = useTemplateRef("template");
const { oldValues, newValues } = useFormValues(
  toRef(() => props.model),
  {
    id: 0,
    name: "",
    slug: "",
    description: "",
    enabled: true,
  },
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
    name: "slug",
    label: "入口标识",
    required: false,
    type: "input",
    colSpan: "12",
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
    name: "enabled",
    label: "允许客户端访问",
    type: "switch",
    colSpan: "24",
    required: false,
    zodType: z.boolean(),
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
  return sources.value.map((source) => ({
    serverId: source.serverId,
    mode: source.mode,
    toolNames:
      source.mode === "selected"
        ? [
            ...new Set(
              source.toolNames.map((name) => name.trim()).filter(Boolean),
            ),
          ]
        : [],
  }));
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
      Object.assign(newValues.value, {
        id: value.id,
        name: value.name,
        slug: value.slug,
        description: value.description,
        enabled: value.enabled,
      });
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

async function submit() {
  error.value = "";
  if (submitting.value) return false;
  if (loading.value) {
    error.value = "正在读取入口配置，请稍候";
    return false;
  }
  if (loadError.value) {
    error.value = loadError.value;
    return false;
  }
  try {
    const value = newValues.value;
    const name = value.name?.trim() || "";
    if (!name) throw new Error("请填写名称");
    if (byteLength(value.description || "") > 2000)
      throw new Error("描述不能超过 2000 字节（中文约 666 个字符）");
    let slug = "";
    if (isEdit.value) slug = detail.value?.slug ?? props.model.slug ?? "";
    else {
      slug = value.slug?.trim() || "";
      if (slug && !SLUG_PATTERN.test(slug))
        throw new Error(
          "slug 需以小写字母开头，仅含小写字母、数字和短横线，最长 48 位",
        );
      if (!slug) {
        const derived = deriveSlug(name);
        if (!derived) throw new Error("名称无法派生 slug，请手动填写 slug");
        if (!SLUG_PATTERN.test(derived))
          throw new Error("生成的 slug 需以小写字母开头，请手动填写 slug");
      }
    }
    if (!sources.value.length) throw new Error("请至少添加一个来源");
    if (sources.value.length > 50) throw new Error("最多添加 50 个来源");
    const built = buildSources();
    const unique = new Set(built.map((source) => source.serverId));
    if (unique.size !== built.length)
      throw new Error("同一个 MCP Server 不能重复添加来源");
    for (const source of built) {
      if (!source.serverId) throw new Error("请为每个来源选择 MCP Server");
      if (source.mode === "selected" && !source.toolNames.length)
        throw new Error(
          `来源「${serverLabel(source.serverId)}」至少选择一个工具`,
        );
    }
    const command: VirtualMCPInput = {
      id: value.id || 0,
      name,
      slug,
      description: value.description?.trim() || "",
      enabled: value.enabled !== false,
      sources: built,
      ...(isEdit.value
        ? { version: detail.value?.version ?? props.model.version }
        : {}),
    };
    submitting.value = true;
    const { data } = await api.save(command);
    if (data.value.error) {
      error.value = data.value.error.message;
      return false;
    }
    const saved = data.value.data;
    toast.add({
      title: isEdit.value ? "虚拟 MCP 已更新" : "虚拟 MCP 已创建",
      description:
        saved.effectiveToolCount === 0
          ? `入口 /mcp/${saved.slug} 已保存，但当前没有可提供的工具`
          : `入口 /mcp/${saved.slug} 当前提供 ${saved.effectiveToolCount} 个工具`,
      color: saved.effectiveToolCount === 0 ? "warning" : "success",
    });
    return true;
  } catch (e) {
    error.value = (e as Error).message || "保存失败";
    return false;
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <ProFormSaveModalTemplate
    ref="template"
    title="虚拟 MCP"
    description="设置入口信息，选择要提供的工具。"
    :on-close="(ok) => emit('close', ok)"
    :on-submit="submit"
    :model-value="newValues"
    :old-model-value="oldValues"
    :fields="fields"
    @update:model-value="
      (value: Partial<VirtualMCP>) => Object.assign(newValues, value)
    "
  >
    <template #after-form>
      <div class="mt-6 space-y-4">
        <p v-if="loading" class="text-sm text-muted">正在读取入口配置…</p>
        <UAlert
          v-if="loadError"
          color="error"
          variant="soft"
          title="入口配置读取失败"
          :description="loadError"
        />
        <section v-else-if="!loading" class="space-y-4">
          <VirtualMcpSourcesEditor
            v-model="sources"
            :servers="servers"
            :existing="detail?.sources ?? []"
          />
          <UFormField label="描述" name="description">
            <UTextarea
              v-model="newValues.description"
              :rows="2"
              autoresize
              class="w-full"
              :disabled="submitting"
              aria-label="描述"
            />
          </UFormField>
          <UAlert
            v-if="error"
            color="error"
            variant="soft"
            title="操作未完成"
            :description="error"
          />
        </section>
      </div>
    </template>
  </ProFormSaveModalTemplate>
</template>
