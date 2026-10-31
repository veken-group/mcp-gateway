<script setup lang="ts">
import { zh_cn } from "@nuxt/ui/locale";
</script>

<template>
  <UApp
    :locale="zh_cn"
    :toaster="{ position: 'bottom-right', progress: true, duration: 2000 }"
    :tooltip="{ delayDuration: 300, disableHoverableContent: true }"
  >
    <NuxtLayout><NuxtPage /></NuxtLayout>
  </UApp>
</template>
