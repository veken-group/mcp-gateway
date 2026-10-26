<script setup lang="ts">
import type {
  CallProtection,
  CallProtectionPolicy,
} from "~/types/callProtection";
withDefaults(defineProps<{ bordered?: boolean; collapsible?: boolean }>(), {
  bordered: true,
  collapsible: true,
});
const model = defineModel<CallProtection>({ required: true });
const defaults = ref<CallProtectionPolicy>();
const error = ref("");
const fields: {
  key: keyof CallProtectionPolicy;
  label: string;
  min: number;
  max: number;
  help?: string;
}[] = [
  { key: "maxConcurrent", label: "最大并发", min: 1, max: 10000 },
  {
    key: "maxQueued",
    label: "最多排队",
    min: 0,
    max: 10000,
    help: "0 表示不排队",
  },
  { key: "queueTimeoutMs", label: "排队超时（ms）", min: 0, max: 60000 },
  { key: "connectTimeoutMs", label: "连接超时（ms）", min: 1, max: 3600000 },
  {
    key: "executeTimeoutMs",
    label: "工具执行超时（ms）",
    min: 1,
    max: 3600000,
  },
  {
    key: "totalTimeoutMs",
    label: "总超时（ms）",
    min: 1,
    max: 3600000,
    help: "覆盖校验、排队、连接和执行",
  },
  {
    key: "requestsPerSecond",
    label: "每秒请求数",
    min: 0,
    max: 100000,
    help: "0 表示不限频",
  },
];
function update(key: keyof CallProtectionPolicy, value: string | number) {
  model.value = { ...model.value, [key]: value === "" ? null : Number(value) };
}
async function load() {
  error.value = "";
  try {
    const { data } = await useGetFetch<CallProtectionPolicy>(
      "/call-protection/defaults",
    );
    if (data.value.error) {
      error.value = data.value.error.message;
      return;
    }
    defaults.value = data.value.data;
  } catch {
    error.value = "默认配置读取失败";
  }
}
onMounted(load);
</script>
<template>
  <component
    :is="collapsible ? 'details' : 'div'"
    class="group"
    :class="bordered ? 'rounded-lg border border-default' : ''"
  >
    <summary
      v-if="collapsible"
      :class="bordered ? 'px-4' : ''"
      class="flex cursor-pointer list-none items-center gap-2 py-3 text-sm font-medium text-highlighted"
    >
      <UIcon name="i-lucide-shield-check" class="size-4 text-muted" />
      调用保护
      <UBadge color="neutral" variant="subtle" size="sm">{{
        Object.values(model).some((v) => v != null) ? "已自定义" : "默认配置"
      }}</UBadge>
      <UIcon
        name="i-lucide-chevron-down"
        class="ml-auto size-4 text-muted transition-transform group-open:rotate-180"
      />
    </summary>
    <div class="space-y-4 pb-4" :class="bordered ? 'px-4' : ''">
      <p class="text-xs text-muted">
        留空继承后台配置。虚拟 MCP 调用还需满足上游 Server 的限制。
      </p>
      <div
        v-if="error"
        class="flex items-center justify-between gap-2 text-sm text-error"
      >
        {{ error }}<UButton label="重试" variant="link" @click="load" />
      </div>
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <UFormField
          v-for="field in fields"
          :key="field.key"
          :label="field.label"
          :help="field.help"
        >
          <UInput
            :model-value="
              model[field.key] == null ? '' : String(model[field.key])
            "
            type="number"
            :min="field.min"
            :max="field.max"
            :step="1"
            :placeholder="
              defaults ? `默认 ${defaults[field.key]}` : '继承后台配置'
            "
            class="w-full"
            @update:model-value="update(field.key, $event)"
          />
        </UFormField>
      </div>
      <UButton
        v-if="Object.values(model).some((v) => v != null)"
        label="全部恢复默认"
        color="neutral"
        variant="link"
        size="sm"
        class="p-0"
        @click="model = {}"
      />
    </div>
  </component>
</template>
