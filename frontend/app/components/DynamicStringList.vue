<script setup lang="ts">
const props = defineProps<{ disabled?: boolean; delimiter?: string }>();
const modelValue = defineModel<string | string[] | undefined | null>(
  "modelValue",
  { required: true },
);
const items = computed<string[]>({
  get: () => {
    const rows =
      typeof modelValue.value === "string"
        ? modelValue.value.split(props.delimiter || ",")
        : (modelValue.value ?? []);
    return rows.length ? rows : [""];
  },
  set: (rows) => {
    modelValue.value =
      props.delimiter !== undefined || typeof modelValue.value === "string"
        ? rows.join(props.delimiter || ",")
        : rows;
  },
});
function update(index: number, value: string) {
  items.value = items.value.map((item, i) => (i === index ? value : item));
}
function remove(index: number) {
  items.value = items.value.filter((_, i) => i !== index);
}
function add(index: number) {
  const rows = [...items.value];
  rows.splice(index + 1, 0, "");
  items.value = rows;
}
</script>

<template>
  <div class="flex w-full flex-col gap-2">
    <UFieldGroup v-for="(value, index) in items" :key="index" class="w-full">
      <UInput
        :model-value="value"
        :disabled="disabled"
        aria-label="列表值"
        class="w-full"
        @update:model-value="update(index, $event)"
      />
      <UButton
        color="neutral"
        variant="outline"
        :disabled="disabled"
        icon="i-lucide-minus"
        aria-label="删除此行"
        @click="remove(index)"
      />
      <UButton
        color="neutral"
        variant="outline"
        :disabled="disabled"
        icon="i-lucide-plus"
        aria-label="添加一行"
        @click="add(index)"
      />
    </UFieldGroup>
  </div>
</template>
