# 虚拟 MCP

状态：已实现。更新日期：2026-10-19。

验证：`go test ./...`、`pnpm check`、`pnpm build` 通过；隔离数据库 + 真实 Nuxt UI 来源的 `/mcp/{slug}` 目录与统一入口冒烟通过。

## 目标

把一个或多个 MCP Server 的工具按规则组合成命名入口，发布到 `/mcp/{slug}`。虚拟 MCP 是现有 `/mcp` 统一入口的子集视图：只暴露组合内、当前可用的工具，不复制上游目录，不改变统一入口行为。

全系统统一使用「虚拟 MCP」命名：菜单、页面、API、表名、代码类型和文档使用同一实体。

参考：

- [Bifrost Virtual MCPs](https://docs.getbifrost.ai/mcp/virtual-mcps)
- [agentgateway Virtual MCP](https://agentgateway.dev/docs/standalone/latest/integrations/mcp/servers/virtual/)

## 参考结论

| 维度 | Bifrost | agentgateway | 本项目 |
| --- | --- | --- | --- |
| 形态 | 命名工具集合，发布 `/mcp/<slug>` | 多个 target 聚合为一个虚拟 MCP 后端 | 单实体虚拟 MCP + `/mcp/{slug}` |
| 选择粒度 | 每来源 `*` 或指定工具 | 主要按 target 聚合，结合策略过滤 | 每来源 `all` / `selected` |
| 标识 | slug 由名称派生，创建后不可变 | 通过路由/后端配置发布 | 可选显式 slug，派生兜底，创建后不可变 |
| 工具命名 | `<server>-<tool>` | 默认 target 前缀，可配 `prefixMode` | 保持现有 `namespace__tool` |
| 访问控制 | 绑定 Virtual Key | 目标条件、认证策略 | 本期不做 |
| 失效来源 | 静默不贡献，其余继续 | 条件不满足时不参与 | 保留配置、提示修复，其余继续 |
| 缓存 | 进程内索引 | 运行时配置 | 每次请求查 SQLite |

采用：命名入口、每来源全量/子集、不可变 slug、入口级启停、失效来源降级、聚合后的 serverInfo/instructions。

不做/延后：Virtual Key 授权、config.json 对账、CEL target 条件、Resources/Prompts 聚合、负载均衡、连接池/多实例协调。

虚拟 MCP 当前不是权限边界：网关没有认证，任何接入者都能调用任何启用入口。后续可在入口之上叠加认证或 Virtual Key。

## 关键决策

| 决策 | 结论 |
| --- | --- |
| 实体 | `VirtualMCP`，表 `mcp_virtual_mcps`，API `/api/v1/virtual-mcps`，菜单“虚拟 MCP” |
| 路由 | `/mcp/{slug}`；`/mcp` 不变。未知 slug 404，停用 403，空组合 200 + 空目录 |
| 工具名 | 继续 `GatewayName(namespace, upstreamName)`，同一工具跨入口名称一致 |
| slug | 小写 kebab，1–48 位；创建可显式指定，留空由名称派生；创建后不可变；派生冲突自动 `-2..-99`，显式冲突 409；派生结果需以小写字母开头，纯中文或纯数字开头需手填 |
| 删除 | 硬删除，slug 可重新创建；删除前提示旧客户端会连到新配置 |
| 配置来源 | 仅数据库/管理 API，不做配置文件对账 |
| 能力 | 仅 tools；Resources、Prompts、sampling、elicitation、Tasks 不做 |
| 缓存 | 不做；每次请求从 SQLite 解析 |
| 计数排序 | 列表计数分页后由服务端补齐；计数列只展示，不排序/筛选 |

## 数据模型

### mcp_virtual_mcps

嵌入 `infraModel.Base`（id、created_at、updated_at、deleted_at、version、created_by、updated_by）；实际删除使用硬删除。

| 字段 | 说明 |
| --- | --- |
| `name` | 必填，≤100，唯一 |
| `slug` | 必填，唯一，创建后不可变 |
| `description` | ≤2000 |
| `enabled` | 默认 true |

### mcp_virtual_mcp_sources

| 字段 | 说明 |
| --- | --- |
| `id` | 主键 |
| `virtual_mcp_id` | 所属入口，索引 |
| `server_id` | 来源 Server |
| `server_namespace` | 保存时快照，仅用于来源删除后的展示 |
| `mode` | `all` / `selected` |

唯一索引 `(virtual_mcp_id, server_id)`。

### mcp_virtual_mcp_source_tools

| 字段 | 说明 |
| --- | --- |
| `id` | 主键 |
| `virtual_mcp_id` | 所属入口，索引 |
| `server_id` | 来源 Server |
| `tool_name` | 上游工具名，不是 gatewayName |

唯一索引 `(virtual_mcp_id, server_id, tool_name)`。

工具身份是 `server_id + 上游工具名`，不引用 `mcp_tools.id`。工具删除再出现时按名称恢复。Server id 是 SQLite `AUTOINCREMENT`，不会复用；删除后重新注册会得到新 id，旧来源保持失效。

### 调用记录扩展

`mcp_tool_call_records` 新增 `virtual_mcp_id`（索引，统一入口为 0）、`virtual_mcp_name`、`virtual_mcp_slug`，以及复合索引 `(virtual_mcp_id, started_at)`。删除入口不删除历史记录，记录保留快照。

### 迁移

- `backend/internal/base/infra/db/db.go` 的 `AutoMigrate` 加入三个新模型。
- 不修改 `mcp_servers`、`mcp_tools`。
- 不新增 TOML 配置。
- 不新增 Wire 构造函数；实现落在现有 `service.Gateway` / `handler.Gateway` 方法上。

## 工具解析

有效工具查询：

```sql
SELECT t.*
FROM mcp_tools t
JOIN mcp_servers s
  ON s.id = t.server_id AND s.deleted_at IS NULL AND s.enabled = 1
JOIN mcp_virtual_mcp_sources vs
  ON vs.virtual_mcp_id = ? AND vs.server_id = t.server_id
WHERE t.deleted_at IS NULL AND t.enabled = 1
  AND (
    vs.mode = 'all'
    OR (vs.mode = 'selected' AND EXISTS (
      SELECT 1 FROM mcp_virtual_mcp_source_tools st
      WHERE st.virtual_mcp_id = vs.virtual_mcp_id
        AND st.server_id = vs.server_id
        AND st.tool_name = t.name
    ))
  )
ORDER BY t.gateway_name
```

调用时重新校验入口存在且启用、成员规则仍包含 `(virtual_mcp_id, server_id, upstream_name)`、Server/Tool 均启用；通过后再连接上游。回调按 `(server_id, name)` 重新读取 Tool 行，不依赖构建时的行 id。

| 场景 | 行为 |
| --- | --- |
| `all` 模式新增工具 | 下一次成功同步后自动纳入 |
| `selected` 模式新增工具 | 不自动纳入 |
| 已选工具被删除 | 保留选择，标记失效，不出现在 `tools/list` |
| 工具重新出现 | 同 Server、同上游名自动恢复，使用最新定义 |
| Server 被删除 | 保留来源和选择，展示失效；其他来源继续 |
| Server 或 Tool 停用 | 不对外提供，保留配置 |
| 同步失败 | 使用最后成功目录 |
| 入口停用/不存在 | 403/404，不回退 `/mcp` |

## MCP 入口

- 新增 `r.HandleFunc("/mcp/{slug}", h.VirtualMCP)`，保留 `/mcp`。
- `VirtualMCP` 先解析 slug 和启用状态，把入口信息写入请求 context，再进入 `Calls.HTTP` 与 SDK `StreamableHTTPHandler`。
- 统一入口和虚拟入口共用协议版本校验、`Stateless`、请求体限制、取消传播、`server/discover` / `tools/list` / `tools/call` 处理。
- 从现有 `MCPServer` 闭包抽出 `routeToolCall`，两种入口共用上游连接、追踪和调用逻辑。
- 虚拟入口 `Implementation`：`Name=veken-mcp-gateway`，`Title=虚拟 MCP 名称`，`Description/Instructions` 使用描述或默认说明。
- 未知 slug：HTTP 404 + JSON-RPC 错误；停用：HTTP 403 + JSON-RPC 错误；不进入 SDK。
- 有效工具为 0 时仍返回合法 MCP Server，`tools/list` 为空。

## 管理 API

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| POST | `/api/v1/virtual-mcps/countlist`、`/list`、`/count` | 分页列表 |
| GET | `/api/v1/virtual-mcps` | 全部入口摘要 |
| POST | `/api/v1/virtual-mcps` | 创建 |
| PUT | `/api/v1/virtual-mcps`、`/virtual-mcps/{id}` | 更新，body 带 id 与 version |
| DELETE | `/api/v1/virtual-mcps/{id}` | 单条删除 |
| POST | `/api/v1/virtual-mcps/batch-delete` | 批量删除，≤100 |
| PUT/PATCH | `/api/v1/virtual-mcps/{id}/enabled` | 启停 |
| GET | `/api/v1/virtual-mcps/{id}` | 详情 |
| GET | `/api/v1/virtual-mcps/options` | 编辑器 Server + 紧凑工具选项 |
| POST | `/api/v1/virtual-mcps/preview` | 保存前预览 |
| POST | `/api/v1/virtual-mcps/{id}/tools/countlist`、`/list`、`/count` | 详情页工具表 |

### 输入

```json
{
  "id": 0,
  "version": 1,
  "name": "前端工具",
  "slug": "frontend",
  "description": "Nuxt UI 与前端规范",
  "enabled": true,
  "sources": [
    { "serverId": 1, "mode": "all", "toolNames": [] },
    { "serverId": 2, "mode": "selected", "toolNames": ["get_page", "query"] }
  ]
}
```

- `toolNames` 使用上游工具名，不是 gatewayName。
- `mode=all` 时 `toolNames` 必须为空；`mode=selected` 时至少 1 个且去重。
- 来源数 1–50；每来源选择数 ≤5000；工具名任意非空 UTF-8，≤256 字节。

### 响应

列表项：

```json
{
  "id": 1,
  "version": 3,
  "createdAt": "2026-10-19T08:00:00Z",
  "updatedAt": "2026-10-19T08:10:00Z",
  "name": "前端工具",
  "slug": "frontend",
  "description": "Nuxt UI 与前端规范",
  "enabled": true,
  "sourceCount": 2,
  "configuredToolCount": 12,
  "effectiveToolCount": 10,
  "invalidCount": 1
}
```

详情额外包含：

```json
{
  "invalidSourceCount": 0,
  "invalidToolCount": 1,
  "sources": [
    {
      "serverId": 1,
      "serverName": "Nuxt UI",
      "serverNamespace": "nuxt-ui",
      "serverEnabled": true,
      "serverExists": true,
      "mode": "selected",
      "toolCount": 2,
      "tools": [
        { "name": "get_page", "gatewayName": "nuxt-ui__get_page", "enabled": true, "available": true, "exists": true }
      ]
    }
  ]
}
```

`mode=all` 的 `tools` 返回空数组，`toolCount` 表示当前工具数；`mode=selected` 的 `tools` 返回已选工具及状态。

选项：

```json
{
  "servers": [
    {
      "id": 1,
      "name": "Nuxt UI",
      "namespace": "nuxt-ui",
      "enabled": true,
      "tools": [{ "name": "get_page", "gatewayName": "nuxt-ui__get_page", "enabled": true }]
    }
  ]
}
```

预览：

```json
{
  "toolCount": 10,
  "truncated": false,
  "tools": [{ "gatewayName": "nuxt-ui__get_page", "serverName": "Nuxt UI" }],
  "invalidSourceCount": 0,
  "invalidToolCount": 1,
  "invalid": [{ "serverId": 2, "serverName": "Ops", "toolName": "query_logs", "reason": "上游工具已删除" }],
  "warnings": ["来源 Ops 已停用，其工具暂不提供"]
}
```

工具表行：

```json
{
  "id": 11,
  "serverId": 1,
  "serverName": "Nuxt UI",
  "namespace": "nuxt-ui",
  "name": "get_page",
  "gatewayName": "nuxt-ui__get_page",
  "description": "读取页面",
  "enabled": true,
  "available": true,
  "reason": ""
}
```

- `configuredToolCount`：`all` 来源当前工具数 + `selected` 来源保存的选择数（含失效）。
- `effectiveToolCount`：当前真正可调用的工具数。
- `invalidSourceCount`：Server 已不存在的来源数。
- `invalidToolCount`：Server 仍存在、但所选工具已不存在的数量。
- `invalidCount = invalidSourceCount + invalidToolCount`。

### 校验与事务

- 创建：名称唯一、slug 唯一；派生冲突自动后缀，显式冲突 409。
- 更新：slug 必须与现有值一致；`version` 必填，用 `WHERE id=? AND version=?` + `version=version+1` 做 CAS，冲突 409。
- 保存：主表、来源、选择工具同一事务替换，先删旧子行再插入；选择工具每批 500 条写入，避免大量选择超过 SQLite 参数上限。
- 派生 slug 添加冲突后缀时为后缀预留长度，最终保持在 48 位以内；前后端均按 ASCII 规则派生，不做 Unicode 归一化。
- 删除：同一事务硬删除主表、来源、选择工具。
- 新建来源必须引用存在的 Server；新建选择必须引用当前存在的工具。
- 编辑允许保留已存在但当前失效的来源/工具；只有新引入的失效引用拒绝。
- 不校验来源 Server 是否启用；停用只产生警告。
- 创建允许有效工具为 0，但返回警告。

错误映射：`ValidationError` 400；`ErrNotFound`/`ErrVirtualMCPNotFound` 404；新增 `ConflictError` 409；现有 `ErrConflict`（Server namespace）保持；其他 500。

## Logs / Metrics / Traces

| 信号 | 新增 |
| --- | --- |
| Logs | `mcp.tool_call.completed` 增加 `entry_type`、`virtual_mcp_id`、`virtual_mcp_name`、`virtual_mcp_slug`；OTel log attrs 增加 `veken.mcp.entry.type`、`veken.mcp.virtual_mcp.id/slug/name` |
| Metrics | 复用现有指标名；`veken.mcp.tool.calls`、`veken.mcp.tool.active`、`veken.mcp.tool.stage.duration`、`mcp.server.operation.duration` 增加 `veken.mcp.entry.type`（`unified`/`virtual`）；虚拟入口再增加 `veken.mcp.virtual_mcp.id`、`veken.mcp.virtual_mcp.slug` |
| Traces | HTTP span 增加 `veken.mcp.virtual_mcp.requested_slug`，解析成功后增加 `veken.mcp.virtual_mcp.id/slug/name`；`tools/call` server span 与上游 client span 增加 `veken.mcp.entry.type`、`veken.mcp.virtual_mcp.id/slug/name` |
| DB | `mcp_tool_call_records` 增加 `virtual_mcp_id/name/slug` 与 `(virtual_mcp_id, started_at)` 索引 |

实现要点：

- `callAttributes` 统一输出 `veken.mcp.entry.type`；虚拟入口追加 id/slug。
- `HTTPRequests` 对 `/mcp` 与 `/mcp/{slug}` 的成功请求不输出重复 access 摘要；4xx/5xx 仍记录，并为 `/mcp/{slug}` 增加 requested slug（截断）。
- HTTP 指标只保留 `http.route` 模板，不把任意请求 slug 作为指标维度。
- span name 保持 `tools/call <gatewayName>`，不加入口名。
- `docs/grafana-otel.md` 增加 PromQL/LogQL/TraceQL 示例。

## 前端

- 菜单新增“虚拟 MCP”，页面 `/virtual-mcps`。
- 列表复用 `ProTablePage`：名称、slug、来源数、配置/有效/失效工具数、启用、描述、更新时间；展开详情；编辑弹窗；批量删除；导出 Excel；启停与复制入口。
- 编辑弹窗使用默认宽度：先选择 Server，再通过双栏工具选择器（沿用 Transfer 交互，左侧使用 `UTree`）勾选工具、右侧核对并可点击 × 取消选择；新来源默认全不选，提供全选、全不选、反选，批量操作针对当前 Server 的全部工具。搜索及来源切换保留已选工具，失效引用保留并标注。编辑时只统计本地已选数量，不自动请求预览 API；保存时由后端校验。界面仅保存显式工具选择，全选不会自动包含未来新增工具；旧 `all` 来源打开编辑器时展开为当前工具名单。
- 上方表单包含“允许客户端访问”；描述位于最下方。来源标签通过 badge 显示已选工具数量，选中/取消后本地更新，不显示底部汇总与重复说明。
- 详情页签：基本信息、工具、接入配置、调用记录。
- 虚拟 MCP 详情内提供接入配置，复用连接卡片；侧栏不单独提供接入指南。
- 调用记录增加“入口”列和 `virtualMcpId` 过滤。

## 验收

1. 跨 Server `all + selected` 的目录、名称、调用路由一致。
2. 组合外工具不能被猜测调用，且不访问上游。
3. 同一工具经 `/mcp` 与 `/mcp/{slug}` 到达同一上游，调用记录区分入口。
4. `all` 自动纳入新工具；`selected` 不纳入。
5. 已选工具删除后保留配置、不暴露；重新出现后恢复。
6. 来源 Server 删除后其他来源继续，后台显示失效。
7. 停用入口 403，停用来源/工具被排除，不回退 `/mcp`。
8. slug 规则、不可修改、纯中文需手填符合预期。
9. 保存事务完整，并发编辑 409，批量删除清理子表。
10. 列表/详情/接入/调用记录可用，`go test ./...`、`pnpm check`、`pnpm build` 通过。

## 非目标

认证/授权、Virtual Key、按用户/团队分配、负载均衡、CEL 目标条件、跨入口自动编排、连接池/持久会话、Resources/Prompts 聚合、分析和计费按入口拆分。
