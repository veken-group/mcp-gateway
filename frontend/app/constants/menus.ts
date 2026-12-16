import type { NavigationMenuItem } from "@nuxt/ui";

export const globalBizMenus = [
  {
    label: "服务管理",
    triggerTo: "/entry-search",
    icon: "i-lucide-boxes",
    children: [
      { label: "MCP Server", icon: "i-lucide-server", to: "/servers" },
      { label: "虚拟 MCP", icon: "i-lucide-layers", to: "/virtual-mcps" },
      { label: "工具变更", icon: "i-lucide-git-compare", to: "/tool-changes" },
      {
        label: "工具测试台",
        icon: "i-lucide-flask-conical",
        to: "/tool-playground",
      },
    ],
  },
  {
    label: "运行观测",
    icon: "i-lucide-activity",
    children: [
      {
        label: "分析看板",
        icon: "i-lucide-chart-no-axes-combined",
        to: "/analysis",
      },
      {
        label: "调用记录",
        icon: "i-lucide-list-checks",
        to: "/tool-call-records",
      },
      { label: "同步记录", icon: "i-lucide-history", to: "/sync-records" },
      { label: "异步任务", icon: "i-lucide-list-todo", to: "/tasks" },
      { label: "健康检查", icon: "i-lucide-heart-pulse", to: "/health-checks" },
      { label: "告警与通知", icon: "i-lucide-bell-ring", to: "/notifications" },
    ],
  },
  {
    label: "系统配置",
    icon: "i-lucide-settings-2",
    children: [
      { label: "统一入口", icon: "i-lucide-route", to: "/unified-entry" },
      { label: "访问密钥", icon: "i-lucide-key-round", to: "/api-keys" },
      { label: "访问策略", icon: "i-lucide-shield-check", to: "/access-policies" },
    ],
  },
] satisfies NavigationMenuItem[];
