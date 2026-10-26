<script setup lang="ts">
import {
  monitorRangeItems,
  useMonitorRange,
} from "~/composables/monitor/useMonitorRange";
const { range } = useMonitorRange();
const open = ref(false);
const custom = ref(false);
const draftFrom = ref("");
const draftTo = ref("");
const label = computed(
  () =>
    monitorRangeItems.find((item) => item.value === range.value.preset)
      ?.label || "今天",
);
watch(open, (value) => {
  if (value) {
    custom.value = range.value.preset === "custom";
    draftFrom.value = range.value.from;
    draftTo.value = range.value.to;
  }
});
function choose(value: string) {
  if (value === "custom") {
    custom.value = true;
    return;
  }
  range.value.preset = value;
  open.value = false;
}
function apply() {
  range.value = { preset: "custom", from: draftFrom.value, to: draftTo.value };
  open.value = false;
}
</script>
<template>
  <UPopover v-model:open="open" :content="{ align: 'end', sideOffset: 8 }">
    <UButton
      :label="label"
      icon="i-lucide-calendar-days"
      trailing-icon="i-lucide-chevron-down"
      aria-label="统计时间范围"
      variant="ghost"
      color="neutral"
      size="sm"
      class="rounded-md"
    />
    <template #content>
      <div class="w-72 max-w-[calc(100vw-2rem)] p-2">
        <div class="grid grid-cols-2 gap-1">
          <UButton
            v-for="item in monitorRangeItems"
            :key="item.value"
            :label="item.label"
            :variant="range.preset === item.value ? 'soft' : 'ghost'"
            color="neutral"
            size="sm"
            @click="choose(item.value)"
          />
        </div>
        <div v-if="custom" class="mt-2 grid gap-2 border-t border-default pt-3">
          <MonitorDateTimeInput v-model="draftFrom" label="开始时间" />
          <MonitorDateTimeInput v-model="draftTo" label="结束时间" />
          <UButton label="应用时间范围" block @click="apply" />
        </div>
      </div>
    </template>
  </UPopover>
</template>
