<script setup lang="ts">
import * as z from "zod";
import {
  ServerHeadersInput,
  ProFormSaveModalTemplateConfirmUpdateModal,
} from "#components";
import type { VFormFieldProps } from "v-nuxt-ui/types";
import type { MCPServer } from "~/types/gateway";

const toast = useToast();
const props = defineProps<{ model: Partial<MCPServer> }>();
const emit = defineEmits<{ close: [boolean] }>();
const { newValues } = useFormValues(
  toRef(() => props.model),
  {
    id: 0,
    name: "",
    namespace: "",
    url: "",
    description: "",
    enabled: true,
    healthCheckEnabled: true,
    healthCheckMethod: "auto",
    publishMode: "auto",
  },
);
const protection = ref(props.model.protection ?? {});
const template = useTemplateRef("template");
const headersText = ref("");
const clearHeaders = ref(false);
const testing = ref(false);
const tab = ref("basic");
const tabs = [
  { label: "基本配置", value: "basic", slot: "basic" },
  { label: "调用保护", value: "protection", slot: "protection" },
];
const testSucceeded = ref(false);
const testDetails = ref("");
const { start: resetTestSuccess, stop: stopTestReset } = useTimeoutFn(
  () => {
    testSucceeded.value = false;
  },
  3000,
  { immediate: false },
);
function clearTestSuccess() {
  stopTestReset();
  testSucceeded.value = false;
  testDetails.value = "";
}
watch([() => newValues.value.url, headersText, clearHeaders], clearTestSuccess);
const submitting = ref(false);
const confirmModal = useOverlay().create(
  ProFormSaveModalTemplateConfirmUpdateModal,
);
const action = computed(() => (props.model.id ? "更新" : "创建"));
const initialValues: typeof newValues.value = JSON.parse(
  JSON.stringify(newValues.value),
);
const error = ref("");
const fields = computed<VFormFieldProps[]>(() => [
  {
    name: "publishMode",
    label: "工具发布模式",
    type: "select",
    colSpan: "24",
    zodType: z.enum(["manual", "auto"]),
    items: [
      { label: "手动发布（首次同步自动发布）", value: "manual" },
      { label: "自动发布", value: "auto" },
    ],
    help: "手动模式同步后保留最新待发布目录，客户端继续使用已发布定义。改为自动模式后，下次成功同步将发布最新目录。",
  },
  {
    name: "name",
    label: "服务名称",
    type: "input",
    colSpan: "12",
    zodType: z.string().trim().min(1, "请填写服务名称").max(100),
  },
  {
    name: "enabled",
    label: "启用服务",
    type: "button-switch",
    colSpan: "12",
    zodType: z.boolean(),
  },
  {
    name: "namespace",
    label: "命名空间",
    type: "input",
    colSpan: "24",
    disabled: !!props.model.id,
    help: "用于区分同名工具，例如 demo__echo。小写字母开头，可含数字和短横线，创建后不可修改。",
    zodType: z.string().regex(/^[a-z][a-z0-9-]{0,31}$/, "请输入有效的命名空间"),
  },
  {
    name: "url",
    label: "MCP 地址",
    type: "input",
    colSpan: "24",
    placeholder: "https://ui.nuxt.com/mcp",
    zodType: z
      .url()
      .refine((v) => /^https?:\/\//.test(v), "仅支持 HTTP(S) 地址"),
  },
  {
    name: "upstreamHeaders",
    label: "上游请求头",
    type: "custom",
    colSpan: "24",
    required: false,
    help: "使用 JSON 字符串键值对。已保存的凭证不会回显；留空表示保留。",
    component: h(ServerHeadersInput, {
      text: headersText.value,
      "onUpdate:text": (value: string) => {
        headersText.value = value;
      },
      clear: clearHeaders.value,
      "onUpdate:clear": (value: boolean) => {
        clearHeaders.value = value;
      },
      hasHeaders: !!props.model.hasHeaders,
      disabled: submitting.value,
    }),
  },
  {
    name: "healthCheckEnabled",
    label: "启用健康监测",
    type: "button-switch",
    colSpan: "12",
    zodType: z.boolean(),
    help: "默认每 3 小时检查，不执行业务工具。",
  },
  {
    name: "description",
    label: "描述",
    type: "textarea",
    hidden: true,
    required: false,
    zodType: z.string().optional(),
  },
  {
    name: "healthCheckMethod",
    label: "健康检查方式",
    type: "select",
    colSpan: "12",
    zodType: z.enum(["auto", "ping", "list_tools"]),
    items: [
      { label: "自动（优先 Ping）", value: "auto" },
      { label: "Ping", value: "ping" },
      { label: "读取工具目录", value: "list_tools" },
    ],
  },
]);
function payload() {
  const value = newValues.value;
  const command: Record<string, unknown> = {
    id: value.id || 0,
    name: value.name,
    namespace: value.namespace,
    url: value.url,
    description: value.description || "",
    enabled: value.enabled,
    healthCheckEnabled: value.healthCheckEnabled,
    healthCheckMethod: value.healthCheckMethod,
    protection: protection.value,
    publishMode: value.publishMode,
  };
  if (value.id) command.version = props.model.version;
  if (clearHeaders.value) command.headers = {};
  else if (headersText.value.trim()) {
    let headers: unknown;
    try {
      headers = JSON.parse(headersText.value);
    } catch {
      throw new Error("请求头需为有效的 JSON 对象");
    }
    if (
      !headers ||
      typeof headers !== "object" ||
      Array.isArray(headers) ||
      Object.values(headers).some((v) => typeof v !== "string")
    )
      throw new Error("请求头需为字符串键值对");
    command.headers = headers;
  }
  return command;
}
async function test() {
  if (testing.value || submitting.value) return;
  error.value = "";
  clearTestSuccess();
  try {
    await template.value?.validate();
  } catch {
    tab.value = "basic";
    error.value = "请检查必填字段";
    return;
  }
  try {
    testing.value = true;
    const { data } = await useServersApi().test(payload());
    if (data.value.error) {
      error.value = data.value.error.message;
      return;
    }
    testDetails.value = `发现 ${data.value.data.toolCount} 个工具 · MCP ${data.value.data.protocolVersion}`;
    testSucceeded.value = true;
    resetTestSuccess();
  } catch (e) {
    error.value = (e as Error).message || "请检查必填字段";
  } finally {
    testing.value = false;
  }
}
async function save(event: Event) {
  event.preventDefault();
  if (submitting.value || testing.value) return;
  try {
    await template.value?.validate();
  } catch {
    tab.value = "basic";
    return;
  }
  submitting.value = true;
  try {
    if (props.model.id) {
      const current = newValues.value as Record<string, unknown>;
      const initial = initialValues as Record<string, unknown>;
      const diffItems = fields.value
        .filter(
          (field) => field.name && current[field.name] !== initial[field.name],
        )
        .map((field) => ({
          fieldName: field.name!,
          oldValue: initial[field.name!],
          newValue: current[field.name!],
        }));
      if (
        diffItems.length &&
        !(await confirmModal.open({
          fields: fields.value,
          diffItems,
          oldModelValue: initialValues,
          newModelValue: newValues.value,
        }).result)
      )
        return;
    }
    if (await submit()) emit("close", true);
  } finally {
    submitting.value = false;
  }
}
async function submit() {
  error.value = "";
  try {
    const command = payload();
    const api = useServersApi();
    const { data } = await (command.id
      ? api.update(command as unknown as MCPServer)
      : api.create(command as unknown as MCPServer));
    if (data.value.error) {
      error.value = data.value.error.message;
      return false;
    }
    const server = data.value.data;
    toast.add({
      title:
        server.status === "error"
          ? "服务已保存，同步未成功"
          : "服务已保存并同步",
      description:
        server.status === "error"
          ? server.lastError
          : server.pendingCatalogId
            ? `发现工具变更，目录 #${server.pendingCatalogId} 待手动发布`
            : `已同步 ${server.toolCount} 个工具`,
      color: server.status === "error" ? "warning" : "success",
    });
    return true;
  } catch (e) {
    error.value = (e as Error).message || "保存失败";
    return false;
  }
}
</script>

<template>
  <UModal
    :title="`${action}MCP Server`"
    description="注册远程 Streamable HTTP 服务，保存后自动同步工具。上游协议版本自动协商。"
    :close="{ onClick: () => emit('close', false) }"
    :dismissible="false"
  >
    <template #body>
      <UTabs
        v-model="tab"
        :items="tabs"
        size="sm"
        :unmount-on-hide="false"
        class="w-full"
        :ui="{ content: 'pt-4' }"
      >
        <template #basic>
          <ProForm
            ref="template"
            :model-value="newValues"
            :fields="fields"
            :loading="submitting"
            @update:model-value="
              (value: Partial<MCPServer>) => Object.assign(newValues, value)
            "
            @trigger-submit="save"
          />
          <UFormField label="描述" name="description" class="mt-4">
            <UTextarea
              v-model="newValues.description"
              :rows="2"
              class="w-full"
              :disabled="submitting"
            />
          </UFormField>
        </template>
        <template #protection>
          <CallProtectionFields
            v-model="protection"
            :bordered="false"
            :collapsible="false"
          />
        </template>
      </UTabs>
      <UAlert
        v-if="error"
        class="mt-4"
        color="error"
        variant="soft"
        title="操作未完成"
        :description="error"
      />
    </template>
    <template #footer>
      <div class="flex w-full items-center justify-between gap-3">
        <UButton
          :icon="testSucceeded ? 'i-lucide-check' : 'i-lucide-plug-zap'"
          :color="testSucceeded ? 'success' : 'primary'"
          :title="testSucceeded ? testDetails : undefined"
          variant="soft"
          class="min-w-28 justify-center"
          :loading="testing"
          :disabled="submitting"
          @click="test"
          ><span aria-live="polite">{{
            testSucceeded ? "连接成功" : "测试连接"
          }}</span></UButton
        >
        <div class="flex items-center gap-2">
          <UButton
            label="取消"
            color="neutral"
            variant="subtle"
            icon="i-lucide-x"
            @click="emit('close', false)"
          />
          <UButton
            :label="action"
            :icon="
              model.id
                ? 'i-lucide-clipboard-pen-line'
                : 'i-lucide-clipboard-plus'
            "
            :loading="submitting"
            :disabled="testing"
            @click="save"
          />
        </div>
      </div>
    </template>
  </UModal>
</template>
