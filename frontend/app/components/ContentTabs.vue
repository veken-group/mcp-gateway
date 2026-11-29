<script setup lang="ts">
import navigationTheme from "#build/ui/navigation-menu";
import { tv } from "@nuxt/ui/utils/tv";
import { visibleTabCount } from "~/utils/tabOverflow";
import type { DropdownMenuItem, NavigationMenuItem, TabsItem } from "@nuxt/ui";
defineOptions({ inheritAttrs: false });
const props = withDefaults(
  defineProps<{
    items: TabsItem[];
    modelValue?: string | number;
    defaultValue?: string | number;
    unmountOnHide?: boolean;
    content?: boolean;
    navClass?: string;
    contentClass?: string;
    stickyNav?: boolean;
    hideNav?: boolean;
    overflowMenu?: boolean;
    compact?: boolean;
  }>(),
  { unmountOnHide: true, content: true, navClass: "", contentClass: "", overflowMenu: true },
);
const emit = defineEmits<{ "update:modelValue": [value: string | number] }>();
const icons: Record<string, string> = {
  基本信息: "i-lucide-info",
  基本配置: "i-lucide-info",
  接入: "i-lucide-plug",
  接入地址: "i-lucide-plug",
  搜索配置: "i-lucide-search",
  入口设置: "i-lucide-settings-2",
  入口配置: "i-lucide-settings-2",
  工具描述: "i-lucide-text-cursor-input",
  检索验证: "i-lucide-search-check",
  调用: "i-lucide-activity",
  事件: "i-lucide-history",
  工具: "i-lucide-wrench",
  邮件告警记录: "i-lucide-bell-ring",
  调用保护: "i-lucide-shield",
  "Embedding 模型": "i-lucide-network",
  生成模型: "i-lucide-brain-circuit",
  生成权限: "i-lucide-shield-check",
  "LLM 配置": "i-lucide-brain-circuit",
  调用分析: "i-lucide-chart-no-axes-combined",
  性能分析: "i-lucide-gauge",
  可用度分析: "i-lucide-heart-pulse",
  同步分析: "i-lucide-refresh-cw",
  参数: "i-lucide-sliders-horizontal",
  结果: "i-lucide-terminal",
  表单: "i-lucide-list",
  JSON: "i-lucide-braces",
  客户端配置: "i-lucide-braces",
  curl: "i-lucide-terminal",
};
const items = computed(() =>
  props.items.map((item) => ({
    ...item,
    icon: item.icon || icons[item.label || ""] || "i-lucide-file-text",
  })),
);
const localValue = ref<string | number>(props.defaultValue ?? props.items[0]?.value ?? "0");
const selected = computed({
  get: () => props.modelValue ?? localValue.value,
  set: (value: string | number) => {
    localValue.value = value;
    emit("update:modelValue", value);
  },
});
// Same navigation component and configuration as Nuxt UI's HeaderBottom.vue.
const navigationItems = computed<NavigationMenuItem[]>(() =>
  items.value.map((item, index) => ({
    label: item.label,
    icon: item.icon,
    badge: item.badge,
    disabled: item.disabled,
    active: String(selected.value) === String(item.value ?? index),
    onSelect: () => { selected.value = item.value ?? String(index); },
  })),
);
const defaultMenuUi = { linkLabel: "whitespace-nowrap overflow-visible", item: "shrink-0" };
const compactMenuUi = {
  root: "py-1",
  item: "py-0 shrink-0",
  list: "gap-0",
  link: "h-7 gap-1 px-2 py-1 text-xs after:-bottom-1",
  linkLeadingIcon: "size-3.5",
  linkLabel: "whitespace-nowrap overflow-visible",
};
const appConfig = useAppConfig();
// The dropdown trigger uses the very same theme slots as a native navigation item.
const moreUi = computed(() => tv({ extend: navigationTheme, ...appConfig.ui?.navigationMenu })({
  orientation: 'horizontal', variant: 'pill', highlight: true, color: 'primary', highlightColor: 'primary',
}));
const overflowArea = useTemplateRef<HTMLElement>("overflowArea");
const measurement = useTemplateRef<HTMLElement>("measurement");
const menuMeasurement = useTemplateRef<HTMLElement>("menuMeasurement");
const visibleCount = ref(items.value.length);
function measureOverflow() {
  if (!props.overflowMenu || !overflowArea.value || !measurement.value) return;
  const available = overflowArea.value.clientWidth;
  if (!available) return; // A hidden form section must retain its last layout.
  const links = [...measurement.value.querySelectorAll<HTMLElement>('[data-slot="link"]')];
  if (links.length !== items.value.length) return;
  const list = links[0]?.closest('ul');
  const gap = list ? Number.parseFloat(getComputedStyle(list).columnGap) || 0 : 0;
  const menuWidth = menuMeasurement.value?.getBoundingClientRect().width ?? 88;
  visibleCount.value = visibleTabCount(links.map((link) => link.getBoundingClientRect().width), available, menuWidth, gap);
}
useResizeObserver(overflowArea, measureOverflow);
useResizeObserver(measurement, measureOverflow);
watch([navigationItems, () => props.overflowMenu], async () => {
  await nextTick();
  measureOverflow();
}, { immediate: true });
const overflowItems = computed<DropdownMenuItem[]>(() => navigationItems.value.slice(visibleCount.value).map((item) => ({
  label: item.label,
  icon: item.icon,
  disabled: item.disabled,
  trailingIcon: item.active ? 'i-lucide-check' : undefined,
  onSelect: item.onSelect,
})));
const overflowSelection = computed(() => navigationItems.value.slice(visibleCount.value).find((item) => item.active));
</script>
<template>
  <div v-bind="$attrs" class="min-w-0 w-full">
    <div
      v-if="!hideNav"
      :class="[
        'flex min-w-0 w-full shrink-0 items-center justify-between',
        compact ? 'rounded-md border border-default bg-muted px-2' : 'border-b border-default',
        stickyNav ? 'sticky top-0 z-10 bg-default' : '',
        compact ? navClass : (navClass || 'px-2.5'),
      ]"
    >
      <slot name="list-leading" />
      <template v-if="overflowMenu">
        <div ref="overflowArea" :class="compact ? 'flex min-w-0 flex-1 items-center gap-1' : '-mx-2.5 flex min-w-0 flex-1 items-center gap-1'">
          <UNavigationMenu
            v-if="visibleCount"
            :items="navigationItems.slice(0, visibleCount)"
            variant="pill"
            highlight
            :class="compact ? 'shrink-0' : '-mb-px shrink-0'"
            :ui="compact ? compactMenuUi : defaultMenuUi"
          />
          <div v-if="overflowItems.length" :class="[moreUi.list(), moreUi.item(), compact ? '' : '-mb-px']" class="shrink-0">
            <UDropdownMenu :items="overflowItems" :content="{ align: 'end' }">
              <button type="button"
                :aria-label="overflowSelection ? `更多页签，当前：${overflowSelection.label}` : '更多页签'"
                :class="[moreUi.link({ active: !!overflowSelection, disabled: false, level: true }), compact ? 'h-7 gap-1 px-2 py-1 text-xs' : '']">
                <UIcon name="i-lucide-ellipsis" :class="[moreUi.linkLeadingIcon({ active: !!overflowSelection, disabled: false, level: true }), compact ? 'size-3.5' : '']" />
                <span :class="moreUi.linkLabel()">更多</span>
              </button>
            </UDropdownMenu>
          </div>
        </div>
        <div ref="measurement" aria-hidden="true" inert class="invisible fixed -left-[10000px] top-0 flex w-max pointer-events-none">
          <UNavigationMenu :items="navigationItems" variant="pill" highlight class="w-max"
            :ui="compact ? compactMenuUi : defaultMenuUi" />
        </div>
        <div ref="menuMeasurement" aria-hidden="true" inert class="invisible fixed -left-[10000px] top-0 w-max pointer-events-none">
          <button type="button" :class="[moreUi.link({ active: false, disabled: false, level: true }), compact ? 'h-7 gap-1 px-2 py-1 text-xs' : '']">
            <UIcon name="i-lucide-ellipsis" :class="[moreUi.linkLeadingIcon({ active: false, disabled: false, level: true }), compact ? 'size-3.5' : '']" />
            <span :class="moreUi.linkLabel()">更多</span>
          </button>
        </div>
      </template>
      <UNavigationMenu v-else
        :items="navigationItems"
        variant="pill"
        highlight
        :class="compact ? 'min-w-0 overflow-x-auto' : '-mx-2.5 -mb-px min-w-0 overflow-x-auto'"
        :ui="compact ? compactMenuUi : undefined"
      />
      <slot name="list-trailing" />
    </div>
    <UTabs
      v-if="content"
      v-model="selected"
      :items="items"
      :unmount-on-hide="unmountOnHide"
      variant="link"
      :ui="{
        root: 'min-w-0 w-full gap-0',
        list: 'hidden',
        content: `min-w-0 rounded-none ${contentClass}`,
      }"
    >
      <template
        v-for="(_, name) in $slots"
        :key="name"
        #[name]="slotProps"
      ><slot v-if="name !== 'list-leading' && name !== 'list-trailing'" :name="name" v-bind="slotProps || {}" /></template>
    </UTabs>
  </div>
</template>
