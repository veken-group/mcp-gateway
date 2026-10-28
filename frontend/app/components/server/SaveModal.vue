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
const notifications = useTemplateRef("notifications");
const savedServer = shallowRef<MCPServer>();
const template = useTemplateRef("template");
const connectionForm = useTemplateRef("connectionForm");
const healthForm = useTemplateRef("healthForm");
const headersText = ref("");
const clearHeaders = ref(false);
const testing = ref(false);
const tab = ref("basic");
const tabs = [
  { label: "基本", value: "basic", icon: "i-lucide-info" },
  { label: "连接", value: "connection", icon: "i-lucide-plug" },
  { label: "健康/发布", value: "health", icon: "i-lucide-heart-pulse" },
  { label: "保护", value: "protection", icon: "i-lucide-shield" },
  { label: "通知", value: "notifications", icon: "i-lucide-bell" },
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
const action = computed(() =>
  savedServer.value?.id || props.model.id ? "更新" : "创建",
);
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
      .url({ error: "请填写有效的 MCP 地址" })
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
const basicFields = computed(() =>
  fields.value.filter((f) =>
    ["name", "enabled", "namespace"].includes(f.name ?? ""),
  ),
);
const connectionFields = computed(() =>
  fields.value.filter((f) => ["url", "upstreamHeaders"].includes(f.name ?? "")),
);
const healthFields = computed(() =>
  fields.value.filter((f) =>
    ["healthCheckEnabled", "healthCheckMethod", "publishMode"].includes(
      f.name ?? "",
    ),
  ),
);
async function validateForms(onlyConnection = false) {
  for (const group of [
    { tab: "basic", fields: basicFields.value, form: template },
    { tab: "connection", fields: connectionFields.value, form: connectionForm },
    { tab: "health", fields: healthFields.value, form: healthForm },
  ]) {
    if (onlyConnection && group.tab !== "connection") continue;
    const shape: Record<string, z.ZodType> = {};
    for (const field of group.fields)
      if (field.name && !field.disabled && field.zodType)
        shape[field.name] =
          field.required === false ? field.zodType.optional() : field.zodType;
    const checked = z.object(shape).safeParse(newValues.value);
    if (!checked.success) {
      tab.value = group.tab;
      await nextTick();
      try {
        await group.form.value?.validate();
      } catch {
        /* Field errors are shown by the form. */
      }
      throw new Error(checked.error.issues[0]?.message || "请检查必填字段");
    }
  }
  try {
    payload();
  } catch (e) {
    tab.value = "connection";
    throw e;
  }
}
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
  if (value.id)
    command.version = savedServer.value?.version ?? props.model.version;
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
    await validateForms(true);
  } catch {
    error.value = "请检查必填字段";
    return;
  }
  try {
    testing.value = true;
    const connection = payload();
    const { data } = await useServersApi().test({
      id: connection.id,
      name: "连接测试",
      namespace: "connection-test",
      url: connection.url,
      ...(connection.headers === undefined
        ? {}
        : { headers: connection.headers }),
    });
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
    await validateForms();
  } catch (e) {
    error.value = (e as Error).message;
    return;
  }
  try {
    notifications.value?.validate();
  } catch (e) {
    tab.value = "notifications";
    error.value = (e as Error).message;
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
    savedServer.value = server;
    Object.assign(newValues.value, { id: server.id, version: server.version });
    try {
      await notifications.value?.save(`server:${server.id}`);
    } catch (e) {
      tab.value = "notifications";
      error.value = `服务已保存，但通知配置未保存：${(e as Error).message}`;
      return false;
    }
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
  <USlideover
    side="right"
    :title="`${action}MCP Server`"
    description="注册远程 Streamable HTTP 服务，保存后自动同步工具。上游协议版本自动协商。"
    :close="{ onClick: () => emit('close', false) }"
    :dismissible="false"
    :ui="{
      content: 'w-full sm:max-w-xl divide-y-0',
      header: 'shrink-0 border-b border-default',
      body: 'min-h-0 flex flex-1 flex-col overflow-hidden p-0 sm:p-0',
      footer: 'w-full shrink-0 border-t border-default',
    }"
  >
    <template #body>
      <DashboardSectionNav v-model="tab" :items="tabs" compact />
      <div class="min-h-0 flex-1 overflow-y-auto px-6 py-5">
        <section v-show="tab === 'basic'">
          <ProForm
            ref="template"
            :model-value="newValues"
            :fields="basicFields"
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
        </section>
        <section v-show="tab === 'connection'">
          <ProForm
            ref="connectionForm"
            :model-value="newValues"
            :fields="connectionFields"
            :loading="submitting"
            @update:model-value="
              (value: Partial<MCPServer>) => Object.assign(newValues, value)
            "
            @trigger-submit="save"
          />
          <div class="mt-5 flex items-center gap-3">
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
            <span v-if="testSucceeded" class="text-xs text-muted">{{
              testDetails
            }}</span>
          </div>
        </section>
        <section v-show="tab === 'health'">
          <ProForm
            ref="healthForm"
            :model-value="newValues"
            :fields="healthFields"
            :loading="submitting"
            @update:model-value="
              (value: Partial<MCPServer>) => Object.assign(newValues, value)
            "
            @trigger-submit="save"
          />
        </section>
        <section v-show="tab === 'notifications'">
          <NotificationSettings
            ref="notifications"
            :scope="model.id ? `server:${model.id}` : 'global'"
            :draft="!model.id"
            embedded
            :disabled="submitting"
          />
        </section>
        <section v-show="tab === 'protection'">
          <CallProtectionFields
            v-model="protection"
            :bordered="false"
            :collapsible="false"
          />
        </section>
      </div>
      <UAlert
        v-if="error"
        class="mx-6 mb-4 shrink-0"
        color="error"
        variant="soft"
        title="操作未完成"
        :description="error"
      />
    </template>
    <template #footer>
      <div class="flex w-full items-center justify-end gap-3">
        <div v-if="tab === 'notifications' && notifications?.ready" class="mr-auto flex min-w-0 items-center gap-1.5 text-xs text-muted">
          <template v-if="!notifications.overrideCount">
            <UIcon name="i-lucide-link" class="size-3.5 shrink-0" />
            <span>继承全局</span>
          </template>
          <NotificationConfirmReset v-else emphasized color="primary" label="恢复全局" action-label="恢复全局配置"
            :loading="notifications.resetting" :disabled="notifications.resetDisabled"
            @confirm="notifications.restoreGlobal()" />
        </div>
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
  </USlideover>
</template>
