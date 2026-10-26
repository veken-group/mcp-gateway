<script setup lang="ts">
const model = defineModel<string>({ required: true });
defineProps<{ label: string }>();
const dates = useDate();
const calendarOpen = ref(false);
const value = computed({
  get() {
    const timestamp = Date.parse(`${model.value}:00+08:00`);
    return Number.isFinite(timestamp)
      ? dates.isoUtcStringToDateValue(new Date(timestamp).toISOString())
      : undefined;
  },
  set(next) {
    model.value =
      dates.dateValueToDayjs(next)?.format("YYYY-MM-DDTHH:mm") || "";
  },
});
</script>
<template>
  <UFormField :label="label" class="min-w-0">
    <UInputDate
      v-model="value"
      granularity="minute"
      :hour-cycle="24"
      hide-time-zone
      :aria-label="`${label}（北京时间）`"
      class="w-full"
      size="sm"
      :ui="{ trailing: 'pe-1' }"
    >
      <template #trailing>
        <UPopover v-model:open="calendarOpen" :content="{ align: 'end' }">
          <UButton
            icon="i-lucide-calendar-days"
            color="neutral"
            variant="ghost"
            size="xs"
            :aria-label="`选择${label}日期`"
          />
          <template #content>
            <UCalendar
              v-model="value"
              size="sm"
              class="p-2"
              @update:model-value="calendarOpen = false"
            />
          </template>
        </UPopover>
      </template>
    </UInputDate>
  </UFormField>
</template>
