<script setup lang="ts">
import type { Schema } from "~/utils/toolTestSchema";
import { useToolTestArguments } from "~/composables/toolTest/useToolTestArguments";
const props = defineProps<{ schema: Schema; busy: boolean }>();
const fieldId = useId();
const {
  mode,
  raw,
  fields,
  drafts,
  edited,
  inputError,
  argumentsValue,
  changeMode,
  reset,
} = useToolTestArguments(() => props.schema);
defineExpose({ argumentsValue });
</script>
<template>
  <section aria-label="工具参数" class="space-y-4">
    <div class="flex items-center justify-between gap-3">
      <UTabs
        :model-value="mode"
        :items="[
          { label: '表单', value: 'form', disabled: !fields || busy },
          { label: 'JSON', value: 'json', disabled: busy },
        ]"
        :content="false"
        size="xs"
        :ui="{ list: 'p-0.5', trigger: 'px-3' }"
        @update:model-value="changeMode"
      />
      <UTooltip text="恢复默认参数"
        ><UButton
          label="重置"
          icon="i-lucide-rotate-ccw"
          color="neutral"
          variant="ghost"
          size="xs"
          :disabled="busy"
          @click="reset"
      /></UTooltip>
    </div>
    <p v-if="!fields" class="text-xs text-muted">
      此工具使用复杂参数定义，请填写 JSON。
    </p>
    <p v-if="mode === 'json'" class="text-xs text-muted">
      可选字段已注释，填写时取消该行注释即可。
    </p>
    <UTextarea
      v-if="mode === 'json'"
      v-model="raw"
      :rows="10"
      :disabled="busy"
      aria-label="JSON 参数"
      class="w-full font-mono"
      spellcheck="false"
    />
    <div v-else class="space-y-4">
      <UEmpty
        v-if="!fields?.length"
        title="无需参数"
        description="可以直接执行此工具。"
        icon="i-lucide-check"
        variant="naked"
        size="sm"
      />
      <UFormField
        v-for="field in fields"
        :key="field.name"
        :label="field.label"
        :required="field.required"
        :description="field.description"
        :help="field.kind === 'json' ? '使用 JSON 格式填写' : undefined"
      >
        <template #hint>
          <span class="text-xs text-dimmed"
            >{{ field.required ? "" : "可选 · "
            }}<span class="font-mono">{{
              field.schema.type || field.kind
            }}</span></span
          >
        </template>
        <USelect
          v-if="field.kind === 'enum'"
          v-model="drafts[field.name]"
          @update:model-value="edited[field.name] = true"
          :id="`${fieldId}-value-${encodeURIComponent(field.name)}`"
          :items="
            (field.schema.enum as unknown[]).map((v, i) => ({
              label: typeof v === 'string' ? v : JSON.stringify(v),
              value: String(i),
            }))
          "
          placeholder="选择一个值"
          :disabled="busy"
          class="w-full"
        />
        <USelect
          v-if="field.kind === 'boolean'"
          v-model="drafts[field.name]"
          @update:model-value="edited[field.name] = true"
          :id="`${fieldId}-value-${encodeURIComponent(field.name)}`"
          :items="[
            { label: 'true', value: 'true' },
            { label: 'false', value: 'false' },
          ]"
          placeholder="选择 true 或 false"
          :disabled="busy"
          class="w-full"
        />
        <UTextarea
          v-if="field.kind === 'json'"
          v-model="drafts[field.name]"
          @update:model-value="edited[field.name] = true"
          :id="`${fieldId}-value-${encodeURIComponent(field.name)}`"
          :rows="3"
          :disabled="busy"
          :placeholder="field.schema.type === 'array' ? '[]' : '{}'"
          class="w-full font-mono"
        />
        <UInput
          v-else
          v-model="drafts[field.name]"
          @update:model-value="edited[field.name] = true"
          :id="`${fieldId}-value-${encodeURIComponent(field.name)}`"
          :type="field.kind === 'string' ? 'text' : 'number'"
          :step="field.kind === 'integer' ? '1' : 'any'"
          :disabled="busy"
          :placeholder="field.required ? '请输入' : '可选参数'"
          class="w-full"
        />
      </UFormField>
    </div>
    <UAlert
      v-if="inputError"
      :title="inputError"
      color="error"
      variant="soft"
    />
  </section>
</template>
