<script setup lang="ts">
const props = defineProps<{ error: string }>();
defineEmits<{ retry: [] }>();
const missing = computed(() => /404|Not Found/.test(props.error));
</script>
<template>
  <div
    role="alert"
    class="flex flex-wrap items-start gap-3 rounded-md border border-warning/20 bg-warning/5 px-3 py-3 text-sm"
  >
    <UIcon
      name="i-lucide-circle-alert"
      class="mt-0.5 size-4 shrink-0 text-warning"
    />
    <div class="min-w-0 flex-1">
      <p class="font-medium text-highlighted">
        {{ missing ? "监控接口尚未就绪" : "暂时无法读取数据" }}
      </p>
      <p class="mt-0.5 text-xs leading-5 text-muted">
        {{
          missing
            ? "请重启后台服务后重试；接口暂不可用不代表 MCP 故障。"
            : "请稍后重试，已有数据仍保留。"
        }}
      </p>
      <details class="mt-1 text-xs text-muted">
        <summary class="cursor-pointer">技术详情</summary>
        <p class="mt-1 break-all">{{ error }}</p>
      </details>
    </div>
    <UButton
      label="重试"
      color="neutral"
      variant="ghost"
      size="xs"
      icon="i-lucide-rotate-ccw"
      @click="$emit('retry')"
    />
  </div>
</template>
