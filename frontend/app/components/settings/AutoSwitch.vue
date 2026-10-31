<script setup lang="ts">
const props = defineProps<{
  modelValue: boolean;
  save: (value: boolean) => Promise<boolean>;
  disabled?: boolean;
  label: string;
}>();
const pending = ref(false);
const loading = ref(false);
const status = ref<"saved" | "failed">();
let spinnerTimer: ReturnType<typeof setTimeout> | undefined;
let feedbackTimer: ReturnType<typeof setTimeout> | undefined;
const icon = computed(() => status.value === "saved" ? "i-lucide-check" : status.value === "failed" ? "i-lucide-x" : undefined);
const color = computed(() => status.value === "saved" ? "success" : status.value === "failed" ? "error" : "primary");
const ui = computed(() => ({
  root: "opacity-100",
  ...(status.value === "saved" ? {
    base: "data-[state=unchecked]:bg-success data-[state=checked]:bg-success",
    icon: "group-data-[state=unchecked]:text-success",
  } : status.value === "failed" ? {
    base: "data-[state=unchecked]:bg-error data-[state=checked]:bg-error",
    icon: "group-data-[state=unchecked]:text-error",
  } : {}),
}));
async function update(value: boolean) {
  if (pending.value || props.disabled) return;
  clearTimeout(feedbackTimer);
  pending.value = true;
  status.value = undefined;
  // Fast requests should not flash a spinner or fade the switch.
  spinnerTimer = setTimeout(() => { loading.value = true; }, 150);
  try {
    status.value = await props.save(value) ? "saved" : "failed";
  } catch {
    status.value = "failed";
  } finally {
    clearTimeout(spinnerTimer);
    loading.value = false;
    pending.value = false;
    feedbackTimer = setTimeout(() => { status.value = undefined; }, status.value === "saved" ? 1800 : 3000);
  }
}
onBeforeUnmount(() => {
  clearTimeout(spinnerTimer);
  clearTimeout(feedbackTimer);
});
</script>

<template>
  <USwitch
    :model-value="modelValue"
    :aria-label="label"
    :disabled="disabled || pending"
    :loading="loading"
    :color="color"
    :checked-icon="icon"
    :unchecked-icon="icon"
    :ui="ui"
    @update:model-value="update"
  />
</template>
