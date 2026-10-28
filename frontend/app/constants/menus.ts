import type { NavigationMenuItem } from "@nuxt/ui";

export const globalBizMenus = [
  {
    label: "分析看板",
    icon: "i-lucide-chart-no-axes-combined",
    to: "/analysis",
  },
  { label: "MCP Server", icon: "i-lucide-server", to: "/servers" },
  { label: "虚拟 MCP", icon: "i-lucide-boxes", to: "/virtual-mcps" },
  {
    label: "工具测试台",
    icon: "i-lucide-flask-conical",
    to: "/tool-playground",
  },
  { label: "告警与通知", icon: "i-lucide-bell-ring", to: "/notifications" },
  { label: "工具变更", icon: "i-lucide-git-compare", to: "/tool-changes" },
  {
    label: "运行记录",
    icon: "i-lucide-activity",
    defaultOpen: true,
    children: [
      { label: "健康检查", icon: "i-lucide-heart-pulse", to: "/health-checks" },
      { label: "同步记录", icon: "i-lucide-history", to: "/sync-records" },
      {
        label: "调用记录",
        icon: "i-lucide-list-checks",
        to: "/tool-call-records",
      },
    ],
  },
] satisfies NavigationMenuItem[];
