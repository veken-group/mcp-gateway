<script setup lang="ts">
import type { ToolChange } from "~/types/toolChange";
import { changeKindLabels } from "~/utils/toolChanges";
const props = defineProps<{ changes: ToolChange[] }>();
const items = computed(() =>
  props.changes.map((change) => ({
    ...change,
    value: change.name,
    label: change.name,
  })),
);
function valueText(field: unknown) {
  return JSON.stringify(field, null, 2) ?? "（不存在）";
}
</script>
<template>
  <div class="rounded border border-default">
    <UAccordion
      :items="items"
      type="multiple"
      :ui="{
        trigger: 'px-4 py-3 hover:bg-elevated/50',
        label: 'flex min-w-0 flex-1 items-center gap-3',
        content: 'overflow-hidden',
        body: 'p-4 border-t border-default',
      }"
    >
      <template #default="{ item: change }">
        <UBadge
          :label="changeKindLabels[change.kind]"
          :color="
            change.kind === 'added'
              ? 'success'
              : change.kind === 'removed'
                ? 'error'
                : 'warning'
          "
          variant="soft"
          size="xs"
        />
        <span class="min-w-0 flex-1 break-all font-medium">{{
          change.name
        }}</span>
        <span class="text-xs text-muted"
          >{{ change.fields.length }} 处差异</span
        >
      </template>
      <template #body="{ item: change }">
        <div class="space-y-4">
          <section v-for="field in change.fields" :key="field.path">
            <div class="mb-2 flex items-center gap-2 text-xs">
              <UBadge
                :label="changeKindLabels[field.kind]"
                color="neutral"
                variant="soft"
                size="xs"
              /><code class="break-all">{{ field.path }}</code>
            </div>
            <div class="grid min-w-0 gap-3 md:grid-cols-2">
              <div class="min-w-0">
                <p class="mb-1 text-xs text-muted">当前版本</p>
                <ToolCallJsonCode :value="valueText(field.before)" />
              </div>
              <div class="min-w-0">
                <p class="mb-1 text-xs text-muted">所选版本</p>
                <ToolCallJsonCode :value="valueText(field.after)" />
              </div>
            </div>
          </section>
        </div>
      </template>
    </UAccordion>
    <div v-if="!changes.length" class="p-6 text-center text-sm text-muted">
      没有定义差异
    </div>
  </div>
</template>
