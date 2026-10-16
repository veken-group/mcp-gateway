import type { NavigationMenuItem } from "@nuxt/ui";

export const globalBizMenus = [
  {
    label: "MCP 管理",
    icon: "i-lucide-network",
    defaultOpen: true,
    children: [
      { label: "MCP Server", icon: "i-lucide-server", to: "/servers" },
      { label: "同步记录", icon: "i-lucide-history", to: "/sync-records" },
      { label: "接入指南", icon: "i-lucide-plug-zap", to: "/connect" },
    ],
  },
] satisfies NavigationMenuItem[];
