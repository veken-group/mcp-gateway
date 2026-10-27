<script setup lang="ts">
import type { ToolCatalogRevision } from "~/types/toolChange";
import { useMonitorClient } from "~/composables/monitor/useMonitorClient";
const props = defineProps<{ serverId: number; revisionId: number }>();
const emit = defineEmits<{ published: []; busy: [boolean] }>();
const request = useMonitorClient();
const revisions = shallowRef<ToolCatalogRevision[]>([]);
const selected = ref(0);
const loading = ref(false);
const busy = ref(false);
const error = ref("");
const hasMore = ref(false);
let generation = 0;
const timeline = computed(() =>
  revisions.value.map((revision) => ({
    ...revision,
    value: String(revision.id),
    icon:
      revision.status === "published"
        ? "i-lucide-check"
        : "i-lucide-git-commit-horizontal",
  })),
);
async function loadMore(reset = false) {
  if (loading.value && !reset) return;
  const token = reset ? ++generation : generation;
  if (reset) {
    revisions.value = [];
    selected.value = 0;
  }
  loading.value = true;
  error.value = "";
  try {
    const cursor = revisions.value.at(-1)?.id;
    const result = await request<{
      list: ToolCatalogRevision[];
      total: number;
    }>("/tool-changes/countlist", {
      pagination: { pageNum: 1, pageSize: 10 },
      whereQuery: {
        items: [
          { field: "serverId", opr: "eq", value: props.serverId },
          ...(cursor ? [{ field: "id", opr: "lt", value: cursor }] : []),
        ],
      },
    });
    if (token !== generation) return;
    revisions.value = [...revisions.value, ...result.list];
    hasMore.value = result.total > result.list.length;
    if (!selected.value) selected.value = revisions.value[0]?.id ?? 0;
  } catch (e) {
    if (token === generation) error.value = (e as Error).message;
  } finally {
    if (token === generation) loading.value = false;
  }
}
function setBusy(value: boolean) {
  busy.value = value;
  emit("busy", value);
}
async function onPublished() {
  setBusy(false);
  emit("published");
  await loadMore(true);
}
watch(
  () => [props.serverId, props.revisionId],
  () => loadMore(true),
  { immediate: true },
);
</script>
<template>
  <div class="grid min-w-0 lg:grid-cols-[17rem_minmax(0,1fr)]">
    <aside
      class="min-w-0 border-b border-default p-4 lg:border-r lg:border-b-0"
    >
      <h4 class="mb-4 text-sm font-medium text-highlighted">变更记录</h4>
      <UAlert
        v-if="error"
        title="记录加载失败"
        :description="error"
        color="error"
        variant="soft"
        class="mb-3"
      />
      <ProScrollArea
        class="h-auto!"
        viewport-class="h-auto! max-h-[32rem] [&>div]:block! [&>div]:w-full! [&>div]:min-w-0!"
      >
        <UTimeline
          :model-value="String(selected)"
          :items="timeline"
          size="xs"
          :ui="{
            root: 'w-full min-w-0 py-1 pl-1 pr-4',
            item: 'min-w-0 gap-2',
            wrapper: 'w-0 min-w-0 flex-1 pb-2',
            container: 'pt-1.5',
            indicator: 'size-5 shrink-0',
          }"
        >
          <template #wrapper="{ item }">
            <button
              type="button"
              class="w-full min-w-0 rounded px-2 py-1.5 text-left text-xs leading-5 transition-colors disabled:opacity-60"
              :class="
                selected === item.id
                  ? 'bg-primary/10 hover:bg-primary/10 ring-1 ring-primary/30'
                  : 'hover:bg-elevated'
              "
              :aria-pressed="selected === item.id"
              :disabled="busy"
              @click="selected = item.id"
            >
              <span class="flex min-w-0 items-center justify-between gap-2">
                <span class="truncate font-medium text-highlighted"
                  >版本 #{{ item.id }}</span
                >
                <UBadge
                  :label="item.status === 'published' ? '已同步' : '未同步'"
                  :color="item.status === 'published' ? 'success' : 'warning'"
                  variant="soft"
                  size="xs"
                  class="shrink-0"
                />
              </span>
              <span
                class="mt-0.5 block break-words text-xs leading-5 text-muted tabular-nums"
                >{{ formatBeijingTime(item.detectedAt) }}</span
              >
            </button>
          </template>
        </UTimeline>
      </ProScrollArea>
      <USkeleton v-if="loading && !revisions.length" class="h-32" />
      <p
        v-else-if="!loading && !revisions.length && !error"
        class="text-sm text-muted"
      >
        暂无变更记录
      </p>
      <UButton
        v-if="hasMore || error"
        :label="error ? '重试' : '加载更多'"
        color="neutral"
        variant="ghost"
        class="mt-2 w-full justify-center"
        :loading="loading"
        :disabled="busy"
        @click="loadMore()"
      />
    </aside>
    <div class="min-w-0 p-4">
      <ToolChangeDetailPanel
        v-if="selected"
        :key="`${selected}-${revisionId}`"
        :revision-id="selected"
        @busy="setBusy"
        @published="onPublished"
      />
      <p v-else-if="!loading" class="py-8 text-center text-sm text-muted">
        暂无版本差异
      </p>
    </div>
  </div>
</template>
