# Veken MCP Gateway

集团 MCP 工具统一入口。管理后台注册远程 MCP Server，自动同步工具，然后通过一个 `/mcp` 地址向客户端提供工具发现和调用。

## 快速开始

需要 Go 1.26+、Node.js 22.12+、pnpm 11。`github.com/ronannnn/infra` 需要当前环境具有依赖读取权限。

```sh
pnpm install
cp backend/configs/config.example.toml backend/configs/config.default.toml
pnpm wire
pnpm dev
```

开发进程会同时启动：

| 服务              | 默认地址               |
| ----------------- | ---------------------- |
| 管理后台          | http://127.0.0.1:5178  |
| Go 管理 API / MCP | http://127.0.0.1:18080 |

如果前端端口被占用，Nuxt 会在启动输出中给出实际地址。默认后端只监听本机。按 Ctrl+C 结束整组进程。

1. 打开管理后台，点击 **新增**。
2. 填写实际 MCP Server 的名称、命名空间和 Streamable HTTP 地址，例如 Nuxt UI：`https://ui.nuxt.com/mcp`，命名空间为 `nuxt-ui`。
3. 可先测试连接，再保存。注册后自动同步上游公开的工具，默认每次成功同步后自动发布，也可配置为手动确认。
4. 在「MCP Server」点击工具数量或行首展开按钮，查看工具列表、定义和参数，并控制工具启停。
5. 客户端连接 `http://127.0.0.1:5178/mcp`，或直接连接后端 `http://127.0.0.1:18080/mcp`。
6. 需要按场景收敛工具时，在「虚拟 MCP」创建入口，选择来源 Server 与工具，客户端连接 `.../mcp/{slug}`。

虚拟 MCP 行展开区的「接入配置」会展示对应入口的地址、客户端配置和请求示例。

前端直接使用 veken-dsh 同款 `ProLayoutDefault`、`ProTablePage`、`ProFormSaveModalTemplate` 和 `useApi`，沿用 sky/zinc 主题、维科标识、侧边栏与主题设置。侧栏以一级菜单提供「分析看板」、「MCP Server」、「虚拟 MCP」和「运行记录」；「运行记录」下包含「健康检查」、「同步记录」和「调用记录」三个子菜单。健康检查页位于 `/health-checks`，展示全部 Server 的检查事件。Server 行展开区包含基本信息、Tools、健康检查和同步记录页签；虚拟 MCP 行展开区包含基本信息、工具、接入配置和调用记录页签。虚拟 MCP 编辑支持跨 Server 勾选工具、全选/全不选/反选与失效项保留。工具表格将启停开关置于首列，描述截断后可悬停查看，旧列配置自动迁移并保留分页、筛选与宽度；查询始终限定当前 Server；原 `/tools` 地址保留全局目录兼容访问。首页自动跳转至 MCP Server。表格自带查询、排序、列显隐/固定/拖拽、行菜单、勾选和分页；服务与虚拟 MCP 支持批量删除，各目录均可导出 Excel。筛选、排序、分页和导出查询都由后端数据库执行。

## 虚拟 MCP

「虚拟 MCP」把一个或多个 MCP Server 的工具组合成命名入口 `/mcp/{slug}`。管理界面先选择来源 Server，再显式勾选工具；全选只包含当前目录，未来新增工具需手动勾选。管理 API 另外支持 `all` 规则，可自动纳入新增工具。工具名继续沿用 `namespace__tool`，与统一 `/mcp` 完全一致，客户端切换入口时无需改工具名。

- 入口 slug 创建后可读但不可修改；留空由名称派生，纯中文名称需要手动填写。
- 停用入口返回 403，未知入口返回 404，空组合返回 200 与空工具列表；不会回退到 `/mcp`。
- 来源 Server 被删除、工具被上游删除或停用时，配置保留并显示失效/停用；其他有效来源继续服务。
- 调用时重新校验成员关系与启停状态，组合外工具即使猜中名称也无法调用。
- 虚拟 MCP 当前不是权限边界：网关没有认证，任何接入者都能调用任何启用入口。

## 同步记录

`mcp_tool_sync_records` 保存每次同步的服务 ID/名称/命名空间快照、触发来源、尝试次数、执行状态、开始/结束 UTC 时间、耗时、同步前后工具数、增改删数量和错误信息。状态包括执行中、成功、失败、已取消和已中断；管理后台按北京时间展示。删除 Server 后仍保留历史，记录默认长期保存。

工具发现、版本记录、服务状态和同步成功记录在同一事务提交；自动模式同时发布工具目录，手动模式保留最新待发布目录。失败保留上次成功目录、同步时间和工具启停设置，同时写失败记录；退出取消不会误报为上游失败。下次启动将残留的执行中记录标为已中断。工具定义未变化时跳过更新，保留工具更新时间。

## 后台工具同步与健康检查

工具目录默认每 **6 小时**自动同步一次，首次在后端启动 6 小时后执行；保留注册、编辑和手动同步入口，不补跑停机期间的任务。同步按轮次保存执行记录，失败项最多尝试 3 次；每次失败保留最后成功目录。

健康监测默认正常时每 **3 小时**检查一次，启动时打散首次探测，异常后短期退避复查，连续失败 3 次确认不可用、连续成功 2 次确认恢复。只做 MCP 协议检查，不执行任何业务工具。自动模式优先 Ping，只有明确不支持该方法时才读取目录第一页，并缓存当前配置的降级方式。

```toml
[tool-sync]
enabled = true
interval = "6h"
max-attempts = 3
retry-delay = "1m"

[health-check]
enabled = true
healthy-interval = "3h"
```

完整配置见 `backend/configs/config.example.toml`，修改后重启后端生效。原 `tool-sync.daily-at` 需替换为 `interval`；两项调度使用时长，不依赖 Docker 的 UTC 时区。

同步与健康分别记录状态：上游目录读取成功可复用为健康成功观测，不额外发 Ping；工具 Schema 校验或数据库保存失败不会误判为上游故障。同步观测不顺延独立健康检查计划。

Server 管理提供独立健康状态、按需加载的事件页签、手动检查及健康事件查询。刷新读取数据库，检查健康才访问上游。健康快照不修改 Server 编辑版本；配置代次和观测序号阻止旧结果覆盖新配置。重启或结果过期时不把历史成功当作当前健康。健康事件永久保存，删除 Server 后仍保留事件快照。

健康异常不隐藏工具，不改变人工启停，也不自动重放业务操作。进程退出会取消并等待后台任务，再释放数据库。当前只支持一个网关进程管理同一 SQLite 数据库。

## 工具调用记录与 OTel

工具调用默认保存到 `mcp_tool_call_records`，同时向 stdout 输出一条 JSON 完成日志。后台的「调用记录」及 Server 内页签支持筛选、分页和按需加载详情；虚拟 MCP 调用额外保存 `virtual_mcp_id/name/slug` 快照，并可按入口筛选。结果区分成功、工具错误、网关错误、超时、取消和中断；`isError=true` 不计为成功。记录永久保存，参数与结果默认不保存。Logs、Metrics、Traces 统一带 `entry.type=unified|virtual`，虚拟入口再带 `virtual_mcp.id/slug/name`；指标不使用客户端传入的任意 slug。

不配置 OTel 也可正常使用上述功能。启用 `[telemetry] enabled=true` 后，按信号开关导出 traces、logs、metrics。示例（Collector 地址按部署环境填写）：

```toml
[telemetry]
enabled = true
service-name = "veken-mcp-gateway"
traces-enabled = true
logs-enabled = true
metrics-enabled = true
endpoint = "http://alloy:4318"
protocol = "http/protobuf"
sampler = "parentbased_always_on"
sampler-arg = 1.0

[telemetry.resource-attributes]
"service.namespace" = "veken"
"deployment.environment.name" = "production"

[telemetry.headers]
# Authorization = "Basic <base64(instance-id:token)>"
```

地址、协议、认证请求头、资源属性及采样均可在 TOML 中配置，不需要写 Docker 环境变量。HTTP 共用 `endpoint` 是基础地址（允许 `/otlp` 前缀），自动追加 `/v1/{signal}`；gRPC 使用 `http://alloy:4317` 与 `protocol="grpc"`。`[telemetry.traces]`、`[telemetry.logs]`、`[telemetry.metrics]` 可分别覆盖地址、协议、请求头，其中 HTTP 信号地址需包含完整 `/v1/...` 路径。配置文件的显式值优先于环境变量；未指定的导出参数继续兼容标准 OTel 环境变量，`OTEL_SDK_DISABLED` 仍可禁用 SDK。配置在启动时读取，修改后需重启。

默认启用后的信号为 traces、metrics，OTLP logs 默认关闭，以便选择 stdout 采集或直发 OTLP，避免日志双份摄取。Trace 采样不影响数据库和本地日志；Collector 故障不重试业务工具、不改变调用结果。

完整配置见示例文件，错误摘要使用固定安全说明。可选内容保存只写数据库：参数做字段脱敏、截断，返回结果完整保存，不自动发往 OTel。实现与限制见 [工具调用记录](docs/mcp-tool-call-records.md)。

## 管理表格 API

原生 `useApi` 调用下列接口，统一响应为 `{success, code, showType, data}`：

| 接口                                                | 用途                                  |
| --------------------------------------------------- | ------------------------------------- |
| `POST /api/v1/servers/countlist`、`/list`、`/count` | 服务分页列表、列表、数量              |
| `POST /api/v1/tools/countlist`、`/list`、`/count`   | 工具分页列表、列表、数量              |
| `POST /api/v1/servers`                              | 创建服务并同步                        |
| `PUT /api/v1/servers`                               | 更新服务并同步，body 含 id 和 version |
| `POST /api/v1/servers/batch-delete`                 | 事务批量删除，body 为 `{ids: [...]}`  |
| `PUT /api/v1/servers/{id}/enabled`                  | 服务启停，body 为 `{enabled: true}`   |
| `PUT /api/v1/tools/{id}/enabled`                    | 工具启停，body 为 `{enabled: true}`   |
| `POST /api/v1/virtual-mcps/countlist`、`/list`、`/count` | 虚拟 MCP 分页列表、列表、数量         |
| `POST /api/v1/virtual-mcps`                         | 创建虚拟 MCP，body 含名称、来源与工具 |
| `PUT /api/v1/virtual-mcps`                          | 更新虚拟 MCP，body 含 id 与 version   |
| `POST /api/v1/virtual-mcps/batch-delete`            | 事务批量删除，body 为 `{ids: [...]}`  |
| `PUT /api/v1/virtual-mcps/{id}/enabled`             | 入口启停，body 为 `{enabled: true}`   |
| `GET /api/v1/virtual-mcps/{id}`                     | 入口详情、来源、失效项与计数          |
| `GET /api/v1/virtual-mcps/options`                  | 编辑器可选的 Server 与工具            |
| `POST /api/v1/virtual-mcps/preview`                 | 保存前预览有效工具与失效项            |
| `POST /api/v1/virtual-mcps/{id}/tools/countlist`、`/list`、`/count` | 入口工具表，含停用项与可用状态 |

同步记录通过 `POST /api/v1/sync-records/countlist`、`/list`、`/count` 查询，支持按 `serverId`、触发来源、状态和开始时间筛选。虚拟 MCP 的 `slug`、计数与失效项由后端计算，计数列不参与动态排序/筛选。

健康快照通过 `GET /api/v1/servers/{id}/health` 查询，`POST /api/v1/servers/{id}/health-check` 发起或共享手动检查。健康事件通过 `POST /api/v1/health-events/countlist`、`/list`、`/count` 查询。手动检查返回 HTTP 200 时仍需读取 `data.checkOutcome` 判断上游检查是否成功。

查询使用 go-infra `Query`：`pagination`、`whereQuery` 和 `orderQuery`。分页从 1 开始、每页最多 500 条；`pageNum: 0, pageSize: 0` 用于全量导出。列表返回 `{list,total,pageNum,pageSize}`，count 返回数量。允许嵌套条件组与公开目录字段，禁止查询凭证、任意 SQL 或自定义字段；列表只返回凭证是否已配置。

## 按需工具搜索

统一入口 `/mcp`、单 Server 入口 `/mcp/{namespace}` 与虚拟入口 `/mcp/{slug}` 可独立选择直接暴露或搜索模式。搜索模式仅暴露 `search_tools`、`describe_tool`、`execute_tool`，支持关键词 + 向量混合检索、工具增强与入口描述草稿审核；两个 AI 生成开关默认关闭。统一入口配置位于独立管理页面。模型接口、索引更新、范围隔离与管理 API 见 [按需工具搜索](docs/tool-search.md)。

## 协议范围

本版支持 **MCP 2026-07-28** 的 Streamable HTTP，通过官方 Go SDK v1.8.0 实现：

- `server/discover`、`tools/list`、`tools/call`。
- 统一入口 `/mcp` 与虚拟入口 `/mcp/{slug}` 都使用 2026-07-28 和同一套 Streamable HTTP 行为；虚拟入口只改变可见工具范围，不改变协议。
- 使用每次请求的 `_meta`、`MCP-Protocol-Version`、`Mcp-Method`、`Mcp-Name`，不需要旧版 `initialize` 握手。
- 接收上游 JSON 和请求级 SSE 响应，支持工具分页同步、结构化输出和工具错误。
- 工具 `x-mcp-header` 参数由 SDK 在网关入口校验，再转发到上游。
- 对上游 Streamable HTTP 自动协商 2026-07-28、2025-11-25、2025-06-18 或 2025-03-26，由官方 SDK 处理初始化和会话差异。后台连接测试与服务列表显示实际协商版本。

本期聚焦工具聚合，不聚合 Resources、Prompts，也不提供 stdio、本地进程管理、跨网关 sampling / elicitation、Tasks 或订阅能力。虚拟入口只组合 Tools，不提供调用方级授权。使用旧版协议的客户端需要先升级；客户端配置中的 `url` 字段格式应以各客户端文档为准。

协议参考：[2026-07-28 发布说明](https://blog.modelcontextprotocol.io/posts/2026-07-28/)、[Streamable HTTP 规范](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/transports/streamable-http.mdx)。

## 代码检查

```sh
pnpm check
```

执行前端类型检查及 Go 静态检查。项目仅保留正式网关和管理后台代码。

## 构建与运行

```sh
pnpm build
GATEWAY_STATIC="$PWD/frontend/.output/public" ./bin/gateway
```

构建后的 Go 进程同时提供管理页面、管理 API 和 MCP Endpoint。开发时由 Nuxt 转发 `/api`、`/mcp` 到 Go 服务。

后端沿用 veken-dsh 的 `cmd → base.WireSet / repo.WireSet / service.WireSet / handler.WireSet / router.WireSet` 组织方式。`cmd/main.go` 只负责初始化和运行；`InitHttpServer` 由 Wire 生成，启动失败及退出时会清理数据库和日志资源。`internal/base/server/http.go` 嵌入 infra 的 `BaseHttpServer`，保留 MCP 入口需要的 HTTP 头部限制、超时和优雅退出。

配置在启动时读取一次，修改后重启服务。默认读取 `configs/config.default.toml`，从仓库根目录运行时也会查找 `backend/configs/config.default.toml`；通过 `VEKEN_MCP_GATEWAY_CONFIG` 指定配置文件。配置包含 `[sys]`、`[log]`、SQLite `[db]`、静态文件 `[web]`，路径相对于进程工作目录。既有 `GATEWAY_ADDR`、`GATEWAY_DB`、`GATEWAY_STATIC` 环境变量优先于 TOML。

新增构造函数或修改 WireSet 后，在仓库根目录执行：

```sh
pnpm wire
```

生成工具已由 `backend/go.mod` 固定版本，无需全局安装 Wire。`wire_gen.go` 应与源码一起保存，不手动编辑。也可在 backend 内执行 `go tool wire ./cmd`。部署时将 `configs/config.example.toml` 复制为部署配置，再用 `VEKEN_MCP_GATEWAY_CONFIG` 指向它。

| 环境变量                   | 默认值             | 用途                               |
| -------------------------- | ------------------ | ---------------------------------- |
| `VEKEN_MCP_GATEWAY_CONFIG` | 默认配置文件       | 指定 TOML 配置文件                 |
| `GATEWAY_ADDR`             | `127.0.0.1:18080`  | Go 监听地址                        |
| `GATEWAY_DB`               | `.data/gateway.db` | SQLite 路径，相对于启动目录        |
| `GATEWAY_STATIC`           | 空                 | 构建后的前端静态目录，建议绝对路径 |

直接运行构建产物与使用 `pnpm dev` 的工作目录不同。如需复用开发数据，设置 `GATEWAY_DB="$PWD/backend/.data/gateway.db"`。若改变后端端口，同时修改或配置前端开发代理目标。

当前按首期约定不提供登录、API Key 或授权；所有接入者都能管理服务并调用已启用工具。虚拟 MCP 只收敛工具范围，不是权限边界。上游固定凭证保存在 SQLite 中，仅供本地或受控内网试用；接口不会回显已保存的请求头。请求头编辑留空表示保留，勾选清除表示删除。

## 目录与设计

```text
backend/
  cmd/main.go       网关入口
  cmd/wire.go       Wire 注入声明
  cmd/wire_gen.go   Wire 生成的装配与清理
  configs/          TOML 默认配置与示例
  internal/base/    配置 Provider、日志、数据库、HTTP Server
  internal/model/   infra Base 实体、虚拟 MCP 与请求 DTO
  internal/repo/    GORM / SQLite，组合 infra 泛型 Repo、虚拟 MCP 解析
  internal/service/ 注册、同步、健康调度、调用路由与虚拟 MCP 校验
  internal/handler/ 管理 API 与 MCP HTTP 接入（统一入口和虚拟入口）
  internal/router/  Chi 路由
frontend/
  app/layouts/      ProLayoutDefault 原生布局（无认证环境页脚）
  app/constants/    静态菜单定义
  app/plugins/      菜单初始化
  app/components/server/      Server 详情、页签表格与保存弹窗
  app/components/virtualMcp/  虚拟 MCP 列表、编辑、详情与接入配置
  app/components/health/      健康状态徽标
  app/components/tool/        工具定义弹窗
  app/pages/        MCP Server、虚拟 MCP、健康检查、记录与分析页面
  app/composables/         管理 API 与表格列定义
  app/composables/server/  行菜单和详情页共享的检查、同步操作
scripts/dev.mjs     本地进程启动与退出
```

后端采用 go-infra 的实体基础字段、泛型 Repo、日志能力以及 Router → Handler → Service → Repo 分层。连接和同步涉及外部副作用，使用专门的业务接口，避免通用 CRUD 绕开同步流程。

工具目录保存在 SQLite，`tools/list` 不访问上游。发布时整批事务替换目录，保留仍存在工具的 ID 和启停状态，移除上游已删除的工具。失败保留上次成功目录及同步时间。修改上游地址或凭证时先清除旧来源目录，防止旧工具被路由至新服务。

每次调用重新检查启停状态，通过官方 SDK 创建短时上游连接并发起调用；连接、同步和执行均有超时，客户端取消会传播至上游。当前优先正确性，不包含连接池、多实例配置协调和高可用调度。

命名空间创建后不可修改。常见工具名为 `namespace__name`；特殊字符使用 UTF-8 十六进制编码，超长名称使用 SHA-256 摘要，避免名称映射冲突。虚拟 MCP 复用同一工具名，并按 `server_id + 上游工具名` 保存选择，因此工具删除再出现时可以恢复匹配；Server 删除后旧来源保持失效，不会误绑新 Server。

使用发布版 `v-nuxt-ui 0.3.33`，直接复用其 footer 插槽、`toolbarPortal` / `toolbarVisible` 和模态查询按钮修复，不再使用本地路径依赖或补丁。`pnpm-workspace.yaml` 补充该版本运行时导入但尚未声明的 Vue Flow 依赖。

功能模块设计见 [文档目录](docs/README.md)，包括健康检测与恢复、[虚拟 MCP](docs/virtual-mcp.md) 和工具调用记录。管理交互的参考与取舍见 [MCP 管理设计](docs/mcp-console-design.md)。

## 工具调用保护

Server 与虚拟 MCP 均可单独设置并发、有限排队、连接/执行/总超时及每秒请求数；未填写的字段继承后台 `[call-protection]` 配置。虚拟入口同时受上游与入口两层限制，不自动重试。同一上游连续 5 次连接失败或执行超时后暂停 30 秒，随后放行一次试调用确认恢复。调用记录分别显示排队、连接与工具执行耗时，并记录熔断拒绝。详见 [调用保护](docs/call-protection.md)。

## MCP 分析看板

后台 `/analysis` 提供调用、性能、可用度、同步四类分析，直接查询现有数据库实时计算，支持时间与 Server/工具筛选、等长前期对比、精确耗时分位数及服务与工具排行，不依赖 OTel，不新增汇总表或分析缓存。健康观测现保存每次检查的原始结果，旧状态事件不冒充完整探测样本；可用度是检查观测结果，不代表连续 SLA。详细口径见 [分析看板](docs/mcp-analysis-dashboard.md)。

## 展开区运行监控

Server 与虚拟 MCP 展开区统一提供接入、调用、事件、工具四个页签。支持当前执行/排队快照、历史调用图表、异常与确认恢复历史、健康检查和工具同步记录；按页签懒加载、手动刷新，时间范围在本地保存。所有历史永久入库。详见 [运行监控](docs/mcp-runtime-monitor.md)。

## 工具变更、发布与通知

Server 支持自动或手动整版发布，新服务默认自动发布，也可设置为手动确认。每次发现工具新增、删除或定义修改，保存字段前后差异与目录快照；只保留最新待发布目录，历史仍可查看。Server 工具页及「工具变更」页面均可查看并发布，客户端仅使用已发布目录。

可配置统一 `[notification-email]` SMTP（兼容旧 `[tool-change-email]`），在后台管理收件人和通知规则：首次同步不通知，后续发现变化时发送，注明已自动发布或待手动发布，手动发布后不另发邮件。邮件默认关闭，后台独立发送并有限重试，不影响同步结果。详见 [工具变更记录、发布与通知](docs/tool-catalog-changes.md)。

## 工具测试台

后台「工具测试台」支持选择 Server 或虚拟 MCP，按 Schema 填写参数或使用 JSON 输入，真实执行工具并查看结果、错误及排队/连接/执行耗时。工具列表中的「测试」可直接打开独立弹窗。详情见 [工具测试台](docs/tool-playground.md)。

## 告警与恢复通知

「告警与通知」统一管理健康异常、同步失败、熔断开启、持续排队与工具新版本邮件，提供告警状态、通知历史和发送结果。默认持续排队 1 分钟告警，同类问题 30 分钟内去重并冷却，熔断关闭与排队清空稳定 1 分钟后通知恢复；健康、同步沿用确认恢复结果，仅对成功发出告警的问题发送恢复邮件。

SMTP 留在 TOML，其余开关、收件人和阈值可在后台即时配置。支持全局默认及 Server、虚拟 MCP 逐字段覆盖；虚拟入口配置自身排队通知，上游事件归对应 Server。原工具变更邮件并入统一持久化队列，保留发现时发布状态和差异，有限重试并兼容原页面发送状态。详见 [告警与恢复通知](docs/notifications.md)。
