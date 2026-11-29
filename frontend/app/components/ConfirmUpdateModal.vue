<script setup lang="ts">
import type { VFormFieldProps } from "v-nuxt-ui/types";

export interface ConfirmDiffItem {
  fieldName: string;
  oldValue: unknown;
  newValue: unknown;
}

const props = defineProps<{
  fields: VFormFieldProps[];
  diffItems: ConfirmDiffItem[];
  oldModelValue: Record<string, unknown>;
  newModelValue: Record<string, unknown>;
}>();

const emit = defineEmits<{
  close: [boolean];
}>();

const { diffedItems } = useConfirmDiff(
  () => props.fields,
  () => props.diffItems,
  () => props.oldModelValue,
  () => props.newModelValue,
);
</script>

<template>
  <UModal
    title="确认修改"
    :close="{ onClick: () => emit('close', false) }"
    :dismissible="false"
  >
    <template #description>
      <div class="flex w-full items-center gap-3">
        <span>请确认以下 {{ diffedItems.length }} 处修改内容</span>
      </div>
    </template>
    <template #body>
      <div class="max-h-96 overflow-y-auto">
        <div class="space-y-4">
          <UFormField
            v-for="item in diffedItems"
            :key="item.fieldName"
            :label="item.field!.label || item.fieldName"
          >
            <div
              v-if="item.field!.diffable ?? diffEligibleTypes.has(item.field!.type)"
              class="flex flex-wrap items-center gap-2"
            >
              <span
                class="rounded-md bg-muted px-2 py-1 text-sm text-dimmed"
                :title="item.oldDisplay"
              >
                <span v-if="!item.parts.filter((part: any) => !part.added).length">{{
                  "\xa0"
                }}</span>
                <template v-for="(part, idx) in item.parts" :key="idx">
                  <span
                    v-if="!part.added"
                    :class="{
                      'rounded-sm bg-red-200 px-0.5 text-red-800 line-through dark:bg-red-800 dark:text-red-200':
                        part.removed,
                    }"
                    >{{ isEmptyString(part.value) ? "\xa0" : part.value }}</span
                  >
                </template>
              </span>
              <UIcon
                name="i-lucide-arrow-right"
                class="size-4 shrink-0 text-dimmed"
              />
              <span
                class="rounded-md bg-elevated px-2 py-1 text-sm font-bold text-highlighted"
                :title="item.newDisplay"
              >
                <span
                  v-if="!item.parts.filter((part: any) => !part.removed).length"
                  >{{ "\xa0" }}</span
                >
                <template v-for="(part, idx) in item.parts" :key="idx">
                  <span
                    v-if="!part.removed"
                    :class="{
                      'rounded-sm bg-green-200 px-0.5 text-green-800 dark:bg-green-800 dark:text-green-200':
                        part.added,
                    }"
                    >{{ isEmptyString(part.value) ? "\xa0" : part.value }}</span
                  >
                </template>
              </span>
            </div>
            <div v-else class="flex flex-wrap items-center gap-2">
              <span
                class="rounded-md bg-muted px-2 py-1 text-sm text-dimmed"
                :title="item.oldDisplay"
              >
                {{ isEmptyString(item.oldDisplay) ? "\xa0" : item.oldDisplay }}
              </span>
              <UIcon
                name="i-lucide-arrow-right"
                class="size-4 shrink-0 text-dimmed"
              />
              <span
                class="rounded-md bg-elevated px-2 py-1 text-sm font-medium text-highlighted"
                :title="item.newDisplay"
              >
                {{ isEmptyString(item.newDisplay) ? "\xa0" : item.newDisplay }}
              </span>
            </div>
          </UFormField>
        </div>
      </div>
    </template>
    <template #footer>
      <UButton
        label="取消"
        color="neutral"
        variant="subtle"
        icon="i-lucide-x"
        @click="emit('close', false)"
      />
      <UButton
        :label="`确认 ${diffedItems.length} 处修改`"
        color="primary"
        variant="solid"
        icon="i-lucide-check"
        @click="emit('close', true)"
      />
    </template>
  </UModal>
</template>
