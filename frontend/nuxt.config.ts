export default defineNuxtConfig({
  compatibilityDate: "2026-10-01",
  ssr: false,
  devtools: { enabled: false },
  modules: ["@nuxt/ui", "@vueuse/nuxt", "@nuxtjs/i18n", "v-nuxt-ui"],
  css: ["~/assets/css/main.css"],
  vNuxtUI: { prefix: "Pro", features: { flow: false, code: false } },
  ui: { fonts: false, prose: true },
  // Include the library's icons in the static bundle as well as app icons.
  icon: {
    provider: "none",
    clientBundle: {
      scan: {
        globInclude: [
          "app/**/*.{vue,ts}",
          "node_modules/v-nuxt-ui/dist/runtime/**/*.{vue,js}",
        ],
        globExclude: [".nuxt/**", ".output/**"],
      },
    },
  },
  colorMode: { preference: "light" },
  i18n: {
    defaultLocale: "zh-CN",
    locales: [{ code: "zh-CN", language: "zh-CN" }],
    strategy: "no_prefix",
  },
  nitro: {
    devProxy: {
      "/api": { target: "http://127.0.0.1:18080/api", changeOrigin: false },
      "/mcp": { target: "http://127.0.0.1:18080/mcp", changeOrigin: false },
    },
  },
  app: {
    head: {
      title: "Veken · MCP Gateway",
      htmlAttrs: { lang: "zh-CN" },
      meta: [
        { name: "description", content: "集团 MCP 服务管理与工具统一接入" },
      ],
    },
  },
});
