<script setup lang="ts">
import * as z from "zod";
import type { VFormFieldProps } from "v-nuxt-ui/types";
import type { MCPServer } from "~/types/gateway";

const toast = useToast();
const props = defineProps<{ model: Partial<MCPServer> }>();
const emit = defineEmits<{ close: [boolean] }>();
const { oldValues, newValues } = useFormValues(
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
  },
);
const template = useTemplateRef("template");
const headersText = ref("");
const clearHeaders = ref(false);
const testing = ref(false);
const error = ref("");
const testResult = ref("");
const testVersion = ref("");
const fields = computed<VFormFieldProps[]>(() => [
  {
    name: "name",
    label: "服务名称",
    type: "input",
    colSpan: "12",
    zodType: z.string().trim().min(1, "请填写服务名称").max(100),
  },
  {
    name: "namespace",
    label: "命名空间",
    type: "input",
    colSpan: "12",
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
    name: "description",
    label: "描述",
    type: "textarea",
    colSpan: "24",
    required: false,
    zodType: z.string().optional(),
  },
  {
    name: "enabled",
    label: "启用服务",
    type: "button-switch",
    colSpan: "24",
    zodType: z.boolean(),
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
  error.value = "";
  testResult.value = "";
  testVersion.value = "";
  try {
    await template.value?.validate();
    testing.value = true;
    const { data } = await useServersApi().test(payload());
    if (data.value.error) {
      error.value = data.value.error.message;
      return;
    }
    testResult.value = `连接成功，发现 ${data.value.data.toolCount} 个工具。`;
    testVersion.value = `上游协议：MCP ${data.value.data.protocolVersion}`;
  } catch (e) {
    error.value = (e as Error).message || "请检查必填字段";
  } finally {
    testing.value = false;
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
  <ProFormSaveModalTemplate
    ref="template"
    title="MCP Server"
    description="注册远程 Streamable HTTP 服务，保存后自动同步工具。上游协议版本自动协商。"
    :on-close="(ok) => emit('close', ok)"
    :on-submit="submit"
    :model-value="newValues"
    :old-model-value="oldValues"
    :fields="fields"
    @update:model-value="
      (value: Partial<MCPServer>) => Object.assign(newValues, value)
    "
  >
    <template #after-form>
      <div class="mt-5 space-y-4 border-t border-default pt-4">
        <UFormField
          label="上游请求头"
          help="使用 JSON 字符串键值对。已保存的凭证不会回显；留空表示保留。"
        >
          <UTextarea
            v-model="headersText"
            :rows="3"
            :disabled="clearHeaders"
            class="w-full font-mono"
            placeholder='{"Authorization":"Bearer your-token"}'
          />
        </UFormField>
        <UCheckbox
          v-if="model.hasHeaders"
          v-model="clearHeaders"
          label="清除已保存的请求头"
        />
        <UButton
          icon="i-lucide-plug-zap"
          variant="soft"
          :loading="testing"
          @click="test"
          >测试连接</UButton
        >
        <UAlert
          v-if="error"
          color="error"
          variant="soft"
          title="操作未完成"
          :description="error"
        />
        <UAlert
          v-if="testResult"
          color="success"
          variant="soft"
          :title="testResult"
          :description="testVersion"
        />
      </div>
    </template>
  </ProFormSaveModalTemplate>
</template>
