<script setup lang="ts">
const props = defineProps<{ description?: string }>();
const preview = useTemplateRef<HTMLElement>("preview");
const truncated = ref(false);
function measure() {
  const element = preview.value;
  truncated.value = !!element && element.scrollWidth > element.clientWidth + 1;
}
useResizeObserver(preview, measure);
watch(
  () => props.description,
  async () => {
    await nextTick();
    measure();
  },
);
onMounted(measure);
const parts = computed(() => (props.description || "").split(/(`[^`\n]+`)/g));
</script>
<template>
  <UTooltip
    v-if="description"
    :disabled="!truncated"
    :delay-duration="250"
    :content="{
      align: 'start',
      side: 'bottom',
      sideOffset: 10,
      collisionPadding: 16,
    }"
    :ui="{
      content:
        'block h-auto w-[min(32rem,calc(100vw-2rem))] max-w-none rounded-lg p-4 shadow-lg select-text',
    }"
  >
    <p
      ref="preview"
      tabindex="0"
      class="truncate text-xs font-normal leading-4 text-muted outline-none focus-visible:rounded-sm focus-visible:ring-2 focus-visible:ring-primary/40"
    >
      {{ description }}
    </p>
    <template #content>
      <div
        class="mb-2 flex items-center gap-1.5 text-xs font-medium text-muted"
      >
        <UIcon name="i-lucide-info" class="size-3.5" />
        <span>工具说明</span>
      </div>
      <p
        class="max-h-60 overflow-y-auto whitespace-pre-wrap break-words text-[13px] leading-6 text-default"
      >
        <template v-for="(part, index) in parts" :key="index"
          ><code
            v-if="part.startsWith('`') && part.endsWith('`')"
            class="rounded bg-elevated px-1 py-0.5 font-mono text-xs text-highlighted"
            >{{ part.slice(1, -1) }}</code
          ><template v-else>{{ part }}</template></template
        >
      </p>
    </template>
  </UTooltip>
</template>
