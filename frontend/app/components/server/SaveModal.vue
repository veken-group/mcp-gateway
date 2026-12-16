<script setup lang="ts">
import * as z from "zod";
import { serverConfigurationTabs } from "~/constants/serverTabs";
import {
  ServerHeadersInput,
  ConfirmUpdateModal,
} from "#components";
import type { VFormFieldProps } from "v-nuxt-ui/types";
import type { SearchEntry } from "~/types/toolSearch";
import type { MCPServer } from "~/types/gateway";

type ServerFormModel = Partial<MCPServer> & {
  oauthTokenUrl?: string;
  oauthClientId?: string;
  oauthClientSecret?: string;
  oauthScopesText?: string;
  oauthAudience?: string;
  allowedParamHeadersText?: string;
};

const toast = useToast();
const props = defineProps<{ model: Partial<MCPServer>; initialTab?: string }>();
const emit = defineEmits<{ close: [boolean] }>();
const { newValues } = useFormValues(
  toRef(() => props.model as ServerFormModel),
  {
    id: 0,
    name: "",
    namespace: "",
    mcpPath: "",
    url: "",
    description: "",
    enabled: true,
    toolMode: "direct" as "direct" | "search",
    toolModeVersion: 0,
    healthCheckEnabled: true,
    healthCheckMethod: "auto",
    publishMode: "auto",
    authType: props.model.authType || "static_headers",
    transportType: props.model.transportType || "streamable_http",
    openapiBaseUrl: props.model.openapiBaseUrl || "",
    openapiSpec: props.model.openapiSpec || "",
    oauthTokenUrl: props.model.oauthConfig?.tokenUrl || "",
    oauthClientId: props.model.oauthConfig?.clientId || "",
    oauthClientSecret: "",
    oauthScopesText: (props.model.oauthConfig?.scopes || []).join(", "),
    oauthAudience: props.model.oauthConfig?.audience || "",
    allowedParamHeadersText: (props.model.allowedParamHeaders || []).join(", "),
  },
);
const protection = ref(props.model.protection ?? {});
const notifications = useTemplateRef("notifications");
const savedServer = shallowRef<MCPServer>();
const template = useTemplateRef("template");
const entryForm = useTemplateRef("entryForm");
const toolForm = useTemplateRef("toolForm");
const entryChanged = ref(false);
const entryBusy = ref(false);
function applyEntry(value: SearchEntry) {
  Object.assign(newValues.value, { toolMode: value.mode, toolModeVersion: value.version });
  Object.assign(initialValues, { toolMode: value.mode, toolModeVersion: value.version });
  if (savedServer.value) Object.assign(savedServer.value, { toolMode: value.mode, toolModeVersion: value.version });
}
function entrySaved(value: SearchEntry) {
  applyEntry(value);
  entryChanged.value = true;
}
function close() {
  if (!entryBusy.value) emit("close", entryChanged.value);
}
const connectionForm = useTemplateRef("connectionForm");
const healthForm = useTemplateRef("healthForm");
const headersText = ref("");
const clearHeaders = ref(false);
const testing = ref(false);
const initialTabs: Record<string, string> = { connection: 'basic', protection: 'health' };
const tab = ref(initialTabs[props.initialTab || ''] || props.initialTab || "basic");
const activePath = computed(() => savedServer.value?.mcpPath || props.model.mcpPath || `/mcp/${newValues.value.namespace}`);
const pathChanged = computed(() => ((newValues.value.mcpPath || "").trim() || `/mcp/${newValues.value.namespace}`) !== activePath.value);
const tabs = serverConfigurationTabs;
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
const confirmModal = useOverlay().create(ConfirmUpdateModal);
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
    type: "switch",
    colSpan: "12",
    zodType: z.boolean(),
  },
  {
    name: "namespace",
    label: "命名空间",
    type: "input",
    colSpan: "24",
    disabled: !!props.model.id,
    help: "用于区分同名工具，例如 demo__echo；也用于生成默认接入路径 /mcp/demo。创建后工具命名空间不可修改，入口路径可单独设置。",
    zodType: z.string().regex(/^[a-z][a-z0-9-]{0,31}$/, "请输入有效的命名空间"),
  },
  {
    name: "mcpPath",
    label: "入口路径",
    type: "input",
    colSpan: "24",
    placeholder: `/mcp/${newValues.value.namespace || 'my-server'}`,
    required: false,
    zodType: z.string().trim().refine((value) => value === '' || /^\/mcp\/[a-z][a-z0-9-]{0,47}$/.test(value), "请填写 /mcp/标识，标识使用小写字母、数字或短横线"),
    help: "留空使用 /mcp/命名空间，也可自定义为 /mcp/my-server。不能与其他 Server 或虚拟 MCP 重名；修改后保存 Server 生效，不改变工具命名空间。",
  },
  {
    name: "toolMode",
    label: "工具提供方式",
    type: "select",
    colSpan: "12",
    zodType: z.enum(["direct", "search"]),
    items: [
      { label: "直接提供", value: "direct" },
      { label: "按需搜索", value: "search" },
    ],
    help: "仅作用于本 Server 的独立入口，不继承统一 /mcp 的设置。直接提供返回全部工具定义；按需搜索通过搜索、查看定义和执行三个固定工具调用。",
  },
  {
    name: "transportType",
    label: "上游协议类型",
    type: "select",
    colSpan: "24",
    zodType: z.enum(["streamable_http", "auto", "sse", "openapi"]),
    items: [
      { label: "Streamable HTTP (推荐)", value: "streamable_http" },
      { label: "自动协商 (Streamable HTTP / HTTP+SSE)", value: "auto" },
      { label: "传统 HTTP+SSE (2024-11-05)", value: "sse" },
      { label: "OpenAPI 3.x REST 自动转换", value: "openapi" },
    ],
  },
  {
    name: "url",
    label: newValues.value.transportType === "openapi" ? "OpenAPI 文档 URL (可选)" : "上游 MCP 地址",
    type: "input",
    colSpan: "24",
    required: newValues.value.transportType !== "openapi" || !String(newValues.value.openapiSpec || "").trim(),
    placeholder: newValues.value.transportType === "openapi" ? "https://api.example.com/openapi.json" : "https://ui.nuxt.com/mcp",
    help:
      newValues.value.transportType === "openapi"
        ? "填写 OpenAPI 3.x JSON/YAML 远程地址；若已在下方粘贴内联规范且指定基础 URL，此项可留空。"
        : "网关连接远程 MCP Server 的地址，用于同步工具和转发调用。客户端应使用“客户端接入”中的网关地址。",
    zodType: z
      .string()
      .trim()
      .refine(
        (v) => {
          if (newValues.value.transportType === "openapi" && String(newValues.value.openapiSpec || "").trim() && !v) {
            return true;
          }
          return /^https?:\/\/.+/.test(v);
        },
        "请填写完整的 HTTP(S) 地址",
      ),
  },
  {
    name: "openapiBaseUrl",
    label: "OpenAPI 服务基础地址 (可选)",
    type: "input",
    colSpan: "24",
    required: false,
    placeholder: "https://api.example.com/v1",
    hidden: newValues.value.transportType !== "openapi",
    help: "留空时自动读取 OpenAPI 规范中的 servers[0].url 或来源文档地址。",
    zodType: z
      .string()
      .trim()
      .refine((v) => !v || /^https?:\/\/.+/.test(v), "请填写完整的 HTTP(S) 地址")
      .optional(),
  },
  {
    name: "openapiSpec",
    label: "内联 OpenAPI 3.x 规范 (JSON/YAML，可选)",
    type: "textarea",
    colSpan: "24",
    required: false,
    placeholder: "{\"openapi\":\"3.0.3\",\"paths\":{...}}",
    hidden: newValues.value.transportType !== "openapi",
    help: "可直接粘贴 OpenAPI 3.0 / 3.1 JSON 或 YAML 文本；留空则从上方 URL 拉取。",
    zodType: z.string().optional(),
  },
  {
    name: "upstreamHeaders",
    label: "上游认证请求头",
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
    name: "authType",
    label: "上游认证方式",
    type: "select",
    colSpan: "24",
    zodType: z.enum(["none", "static_headers", "oauth2_client_credentials"]),
    items: [
      { label: "静态请求头", value: "static_headers" },
      { label: "OAuth2 Client Credentials（自动换票）", value: "oauth2_client_credentials" },
      { label: "无认证", value: "none" },
    ],
  },
  {
    name: "oauthTokenUrl",
    label: "OAuth2 Token URL",
    type: "input",
    colSpan: "24",
    required: false,
    placeholder: "https://auth.example.com/oauth/token",
    hidden: newValues.value.authType !== "oauth2_client_credentials",
    zodType: z.string().optional(),
  },
  {
    name: "oauthClientId",
    label: "Client ID",
    type: "input",
    colSpan: "12",
    required: false,
    hidden: newValues.value.authType !== "oauth2_client_credentials",
    zodType: z.string().optional(),
  },
  {
    name: "oauthClientSecret",
    label: "Client Secret",
    type: "input",
    colSpan: "12",
    required: false,
    placeholder: props.model.hasOAuthSecret ? "已保存密钥，留空保持不变" : "请输入 Client Secret",
    hidden: newValues.value.authType !== "oauth2_client_credentials",
    zodType: z.string().optional(),
  },
  {
    name: "oauthScopesText",
    label: "OAuth2 Scopes",
    type: "input",
    colSpan: "12",
    required: false,
    placeholder: "mcp:tools, mcp:read",
    hidden: newValues.value.authType !== "oauth2_client_credentials",
    zodType: z.string().optional(),
  },
  {
    name: "oauthAudience",
    label: "OAuth2 Audience",
    type: "input",
    colSpan: "12",
    required: false,
    placeholder: "https://upstream.example.com",
    hidden: newValues.value.authType !== "oauth2_client_credentials",
    zodType: z.string().optional(),
  },
  {
    name: "allowedParamHeadersText",
    label: "允许透传的 mcp-param-* 请求头",
    type: "input",
    colSpan: "24",
    required: false,
    placeholder: "mcp-param-tenant, mcp-param-region",
    help: "仅允许列在此白名单中的 mcp-param-* 请求头向该上游透传，多个使用逗号分隔。",
    zodType: z.string().optional(),
  },
  {
    name: "healthCheckEnabled",
    label: "启用健康监测",
    type: "switch",
    colSpan: "12",
    zodType: z.boolean(),
    help: "默认每 3 小时检查，不执行业务工具。",
  },
  {
    name: "description",
    label: "描述",
    type: "textarea",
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
    ["name", "enabled", "namespace", "description"].includes(f.name ?? ""),
  ),
);
const entryFields = computed(() => fields.value.filter((field) => field.name === "mcpPath"));
const toolFields = computed(() =>
  [...(!newValues.value.id ? ["toolMode"] : []), "publishMode"].flatMap((name) => fields.value.filter((field) => field.name === name)),
);
const connectionFields = computed(() =>
  fields.value.filter((f) =>
    [
      "transportType",
      "url",
      "openapiBaseUrl",
      "openapiSpec",
      "authType",
      "oauthTokenUrl",
      "oauthClientId",
      "oauthClientSecret",
      "oauthScopesText",
      "oauthAudience",
      "upstreamHeaders",
      "allowedParamHeadersText",
    ].includes(f.name ?? ""),
  ),
);
const healthFields = computed(() =>
  ["healthCheckEnabled", "healthCheckMethod"].flatMap((name) =>
    fields.value.filter((field) => field.name === name),
  ),
);
async function validateForms(onlyConnection = false) {
  for (const group of [
    { tab: "basic", fields: basicFields.value, form: template },
    { tab: "basic", fields: connectionFields.value, form: connectionForm },
    { tab: "entry", fields: toolFields.value, form: toolForm },
    { tab: "access", fields: entryFields.value, form: entryForm },
    { tab: "health", fields: healthFields.value, form: healthForm },
  ]) {
    if (onlyConnection && group.form !== connectionForm) continue;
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
    tab.value = "basic";
    throw e;
  }
}
function payload() {
  const value = newValues.value;
  const command: Record<string, unknown> = {
    id: value.id || 0,
    name: value.name,
    namespace: value.namespace,
    mcpPath: value.mcpPath,
    url: value.url,
    description: value.description || "",
    enabled: value.enabled,
    toolMode: value.toolMode,
    toolModeVersion: savedServer.value?.toolModeVersion ?? value.toolModeVersion,
    healthCheckEnabled: value.healthCheckEnabled,
    healthCheckMethod: value.healthCheckMethod,
    protection: protection.value,
    publishMode: value.publishMode,
  };
  if (value.id)
    command.version = savedServer.value?.version ?? props.model.version;
  command.authType = value.authType || "static_headers";
  command.transportType = value.transportType || "streamable_http";
  if (command.transportType === "openapi") {
    command.openapiBaseUrl = String(value.openapiBaseUrl || "").trim();
    command.openapiSpec = String(value.openapiSpec || "");
    if (!String(value.url || "").trim() && !String(command.openapiSpec).trim()) {
      throw new Error("OpenAPI 模式须提供规范 URL 或内联规范内容");
    }
  }
  if (command.authType === "oauth2_client_credentials") {
    const tokenUrl = String(value.oauthTokenUrl || "").trim();
    const clientId = String(value.oauthClientId || "").trim();
    if (!tokenUrl || !clientId) {
      throw new Error("启用 OAuth2 Client Credentials 时须填写 Token URL 与 Client ID");
    }
    command.oauthConfig = {
      tokenUrl,
      clientId,
      ...(String(value.oauthClientSecret || "").trim()
        ? { clientSecret: String(value.oauthClientSecret || "").trim() }
        : {}),
      scopes: String(value.oauthScopesText || "")
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean),
      audience: String(value.oauthAudience || "").trim(),
    };
  }
  const paramHeaders = String(value.allowedParamHeadersText || "")
    .split(/[\s,]+/)
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  command.allowedParamHeaders = paramHeaders;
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
    const result = await useServersApi().test({
      id: connection.id,
      name: "连接测试",
      namespace: "connection-test",
      url: connection.url,
      ...(connection.headers === undefined
        ? {}
        : { headers: connection.headers }),
      ...(connection.authType === undefined
        ? {}
        : { authType: connection.authType }),
      ...(connection.oauthConfig === undefined
        ? {}
        : { oauthConfig: connection.oauthConfig }),
    });
    testDetails.value = `发现 ${result.toolCount} 个工具 · MCP ${result.protocolVersion}`;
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
    const server = await (command.id
      ? api.updateServer(command)
      : api.createServer(command));
    savedServer.value = server;
    Object.assign(newValues.value, { id: server.id, version: server.version, toolModeVersion: server.toolModeVersion, mcpPath: server.mcpPath });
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
    :title="`${action} MCP Server`"
    description="注册远程 Streamable HTTP 服务，保存后自动同步工具。上游协议版本自动协商。"
    :close="{ onClick: close, disabled: entryBusy }"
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
        <section v-show="tab === 'basic'" class="space-y-8">
          <SettingsSection title="基本信息" description="设置服务身份、启用状态和说明。">
          <SettingsForm
            ref="template"
            :model-value="newValues"
            :fields="basicFields"
            :loading="submitting"
            @update:model-value="
              (value: Partial<MCPServer>) => Object.assign(newValues, value)
            "
            @trigger-submit="save"
          />
          </SettingsSection>
          <SettingsSection title="上游连接" description="设置网关访问远程 MCP Server 的地址和认证信息。">
          <SettingsForm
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
          </SettingsSection>
        </section>
        <section v-show="tab === 'entry'" class="space-y-6">
          <SearchEntry v-if="newValues.id" :scope="`server:${newValues.id}`" embedded
            @loaded="applyEntry" @saved="entrySaved" @pending="entryBusy = $event">
            <template #before-mode>
              <SettingsSection title="工具发布" description="选择同步后的目录发布策略，点击“更新”保存。">
              <SettingsForm ref="toolForm" :model-value="newValues" :fields="toolFields" :loading="submitting"
                @update:model-value="(value: Partial<MCPServer>) => Object.assign(newValues, value)" @trigger-submit="save" />
              </SettingsSection>
            </template>
          </SearchEntry>
          <SettingsSection v-else title="工具提供与发布" description="设置当前 Server 的工具提供方式与目录发布策略。">
            <SettingsForm ref="toolForm" :model-value="newValues" :fields="toolFields" :loading="submitting"
              @update:model-value="(value: Partial<MCPServer>) => Object.assign(newValues, value)" @trigger-submit="save" />
            <p class="text-sm text-muted">创建后同步工具；按需搜索的索引、说明生成和检索测试可在保存后配置。</p>
          </SettingsSection>
        </section>
        <section v-show="tab === 'access'" class="space-y-8">
          <SettingsSection title="接入路径" description="设置客户端通过网关访问当前 Server 的独立路径。">
          <SettingsForm ref="entryForm" :model-value="newValues" :fields="entryFields" :loading="submitting"
            @update:model-value="(value: Partial<MCPServer>) => Object.assign(newValues, value)" @trigger-submit="save" />
          </SettingsSection>
          <SettingsSection v-if="newValues.id" title="当前客户端接入地址" description="由网关地址和已保存路径生成，供客户端复制使用；修改路径后点击“更新”生效。">
            <template #title><span class="inline-flex items-center gap-2">当前客户端接入地址 <UBadge label="只读" color="neutral" variant="soft" size="sm" /></span></template>
            <p v-if="pathChanged" class="text-sm text-warning">入口路径尚未保存，下方仍显示当前生效地址。</p>
            <McpConnectCard :path="activePath" bare />
          </SettingsSection>
          <p v-else class="text-sm text-muted">创建后会在这里展示可复制的客户端接入地址和配置示例。</p>
        </section>
        <section v-show="tab === 'health'" class="space-y-8">
          <SettingsSection title="健康监测" description="控制健康检查及检查方式，不执行业务工具。">
          <SettingsForm
            ref="healthForm"
            :model-value="newValues"
            :fields="healthFields"
            :loading="submitting"
            @update:model-value="
              (value: Partial<MCPServer>) => Object.assign(newValues, value)
            "
            @trigger-submit="save"
          />
          </SettingsSection>
          <SettingsSection title="调用保护" description="设置并发、排队、超时与限频；留空继承后台默认值。">
            <CallProtectionFields v-model="protection" :bordered="false" :collapsible="false" settings />
          </SettingsSection>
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
        </div>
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
      <div class="mx-auto flex w-full max-w-2xl items-center justify-end gap-3">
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
            :disabled="entryBusy"
            color="neutral"
            variant="subtle"
            icon="i-lucide-x"
            @click="close"
          />
          <UButton
            :label="action"
            :icon="
              model.id
                ? 'i-lucide-clipboard-pen-line'
                : 'i-lucide-clipboard-plus'
            "
            :loading="submitting"
            :disabled="testing || entryBusy"
            @click="save"
          />
        </div>
      </div>
    </template>
  </USlideover>
</template>
