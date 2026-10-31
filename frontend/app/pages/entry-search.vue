<script setup lang="ts">
const route = useRoute();
const scope = computed(() =>
  typeof route.query.scope === "string" ? route.query.scope : "",
);
const valid = computed(() => /^(server|virtual):[1-9]\d*$/.test(scope.value));
const back = computed(() =>
  scope.value.startsWith("virtual:") ? "/virtual-mcps" : "/servers",
);
</script>
<template>
  <GatewayPage
    title="搜索配置"
    icon="i-lucide-search"
    description="管理当前入口的工具提供方式、描述与检索。"
  >
    <template #actions
      ><UButton
        :to="back"
        label="返回列表"
        icon="i-lucide-arrow-left"
        color="neutral"
        variant="ghost"
    /></template>
    <div class="mx-auto w-full max-w-5xl">
      <SearchEntry v-if="valid" :key="scope" :scope="scope" />
      <UAlert
        v-else
        title="请选择一个有效入口"
        description="请从 MCP Server 或虚拟 MCP 列表的行操作进入搜索配置。"
        color="warning"
        variant="soft"
      />
    </div>
  </GatewayPage>
</template>
