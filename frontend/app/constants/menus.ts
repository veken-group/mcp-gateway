import type { NavigationMenuItem } from "@nuxt/ui";

export const globalBizMenus = [
  {
    label: "MCP 管理",
    icon: "i-lucide-network",
    defaultOpen: true,
    children: [
      {
        label: "分析看板",
        icon: "i-lucide-chart-no-axes-combined",
        to: "/analysis",
      },
      { label: "MCP Server", icon: "i-lucide-server", to: "/servers" },
      { label: "虚拟 MCP", icon: "i-lucide-boxes", to: "/virtual-mcps" },
      {
        label: "调用记录",
        icon: "i-lucide-list-checks",
        to: "/tool-call-records",
      },
      { label: "同步记录", icon: "i-lucide-history", to: "/sync-records" },
      { label: "接入指南", icon: "i-lucide-plug-zap", to: "/connect" },
    ],
  },
] satisfies NavigationMenuItem[];
