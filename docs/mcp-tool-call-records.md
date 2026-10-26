# MCP 工具调用记录

状态：首版代码已实现；隔离环境验证通过，已有运行进程需重启生效。更新日期：2026-10-16。

## 目标与记录边界

记录 AI 经过网关执行工具的目标、时间、结果和错误，支持排查失败、慢调用与虚拟 MCP 路由问题。

现有同步记录回答“工具目录是否更新”，本模块回答“工具实际调用发生了什么”。两者使用独立数据表和后台入口；健康检查、目录发现、`tools/list` 等协议操作不计入业务工具调用量。

当前代码通过 `mcp_tool_call_records` 保存记录。MCP 工具入口位于 `backend/internal/service/gateway.go` 的 `MCPServer` 方法，创建上游会话后调用 `CallTool`。首版同时设计本地调用记录、结构化日志与可选 OpenTelemetry 导出；不配置 Collector 时仍可完整使用后台查询。下文包含调研依据、当前实现及后续扩展设计。

## 当前实现

- `internal/observation/` 统一管理 MCP 采集、JSON stdout、内容限制与 OTel 装配，Wire 负责清理。
- SDK 接收中间件记录工具方法；HTTP 包装补充 SDK 在中间件之前拒绝的可识别 `Mcp-Method: tools/call` 请求，避免重复记录。完全不可识别的输入不伪装成工具调用。
- 使用 SDK 原始工具处理函数，沿用上游参数校验行为，不额外改变已有工具的 Schema 执行规则。可解析请求进入方法层后产生的拒绝也能记录。
- 默认保存摘要和单行 JSON；参数、结果默认不保存。开启内容后仅写数据库：参数做关键字字段脱敏、二进制省略并限制 UTF-8 字节长度；结果完整保存 MCP 返回对象，不脱敏、不省略二进制、不截断。参数处理不保证识别任意自由文本中的秘密。
- OTel traces、logs、metrics 独立开关，HTTP/protobuf 与 gRPC 使用官方 exporter。OTel 导出固定为元数据，不导出参数和结果。
- 采样默认 ParentBased + AlwaysOn；优先使用 TOML 的 `sampler` / `sampler-arg`，未设置时兼容标准 `OTEL_TRACES_SAMPLER` / `OTEL_TRACES_SAMPLER_ARG`，并尊重 `OTEL_SDK_DISABLED`。零采样仍有本地记录。
- 后台提供 `/tool-call-records` 全局入口及 Server 行内的调用记录页签。全局列表点击工具名或展开箭头懒加载行内详情，使用基本信息、参数、结果页签；Server 内嵌列表只展示摘要，不再提供二级展开。
- `POST /api/v1/tool-call-records/countlist`、`/list`、`/count` 查询摘要；`GET /api/v1/tool-call-records/{id}` 读取详情。内容列不参与列表查询或导出。
- 记录永久保存在数据库，不自动清理；启动时将残留执行中记录标为 interrupted，删除来源 Server 后历史仍可查询。
- 仅为已识别工具调用统计业务次数，健康检查、目录同步与 tools/list 不混入。

OTel 指标：`veken.mcp.tool.calls` 为完成调用次数；`mcp.server.operation.duration` 为秒制耗时直方图；`veken.mcp.observation.failures` 为观测写入/导出失败次数。SDK 批量队列上限 2048，满时不阻塞业务；SDK 批量队列丢弃诊断映射至 `veken.mcp.observation.dropped`（按信号区分），单独于失败次数；进程崩溃或 Collector 丢弃无法由此精确统计。

## 产品调研

调研范围：agentgateway 官方 latest 文档（页面标识 1.6）；Bifrost 开源仓库 dev 分支。调研事实与下文的本项目设计分开描述，不把企业审计、LLM 调用关联或费用数据假定为纯 MCP 网关自带能力。

| 方面     | Bifrost                                                     | agentgateway                                             | 本项目取舍                                                |
| -------- | ----------------------------------------------------------- | -------------------------------------------------------- | --------------------------------------------------------- |
| 本地日志 | Logging 插件使用独立 MCPToolLog 模型                        | 默认 stdout；可配置 JSON 格式与数据库持久化              | 默认 JSON stdout + SQLite，支持无 OTel 部署               |
| 采集入口 | PreMCPHook / PostMCPHook；排除 Ping、ListTools 等非执行请求 | MCP 协议字段补充访问日志、指标与追踪                     | MCP 方法中间件统一采集，调用服务补充路由和阶段信息        |
| 可查字段 | 工具、来源 Server、请求关联、参数、结果、错误、延迟及状态   | MCP 方法、目标、工具、会话、Trace 等字段；可配置扩展字段 | 保存本项目实际可获得的字段，不推测用户、模型或费用        |
| OTel     | 独立 OTel 插件，可输出 MCP 调用 Span，支持 HTTP/gRPC        | OTLP traces 与 OTLP access logs；日志导出可单独过滤      | OTel 为独立输出，不作为本地记录开关                       |
| 历史查询 | 数据模型供日志查询使用，内容受保存策略控制                  | 访问日志可写入 SQLite / PostgreSQL，支持 UI 历史查询     | 沿用当前 SQLite 与 go-infra 查询，不从 Trace 后端反查列表 |

Bifrost 的日志采集和 OTel 插件是不同模块；MCP 日志钩子声明日志失败不改变原始响应。其模型还包含 LLMRequestID 等可选关联字段，纯 MCP 网关没有来源时应留空。依据：[日志模型](https://github.com/maximhq/bifrost/blob/be42cb8a0591ffd94dfe0ff836c46d34ee040945/framework/logstore/tables.go)、[日志钩子](https://github.com/maximhq/bifrost/blob/be42cb8a0591ffd94dfe0ff836c46d34ee040945/plugins/logging/main.go)、[OTel 文档](https://github.com/maximhq/bifrost/blob/be42cb8a0591ffd94dfe0ff836c46d34ee040945/docs/features/observability/otel.mdx)。

agentgateway 默认写 stdout，JSON 格式需要配置；配置存储数据库存在时可复用为访问日志库，也可以指定独立日志库。OTLP 日志过滤可以独立于本地日志。依据：[日志格式](https://agentgateway.dev/docs/standalone/latest/documentation/observability/access-logs/view/)、[数据库日志](https://agentgateway.dev/docs/standalone/latest/documentation/observability/access-logs/database/)、[OTLP 日志](https://agentgateway.dev/docs/standalone/latest/documentation/observability/access-logs/export/)。

注意：这里的网关访问日志不是 MCP 的 `notifications/message` 协议日志，工具调用记录不依赖上游声明 logging capability。

## 同时支持 OTel 与无 OTel 的方式

采用“一次采集，独立输出”，不实现两套工具执行逻辑：

```text
AI tools/call
  → MCP 方法中间件：生成 call_id，记录开始与入站 Trace 上下文
  → 统一调用服务：校验目录 → 建连 → 调用上游
  → 形成同一份调用结果
      ├─ SQLite：执行中记录 → 最终状态，供后台查询
      ├─ JSON stdout：一条调用完成日志，供容器日志查看/采集
      └─ 可选 OTel：Span、日志事件、指标 → OTLP Collector
```

| 部署情况         | 后台调用记录               | 本地 JSON 日志 | OTel                               |
| ---------------- | -------------------------- | -------------- | ---------------------------------- |
| 未配置 OTel      | 默认保存                   | 默认输出       | 不创建 exporter，不连接 Collector  |
| 配置 OTel        | 继续保存                   | 继续输出       | 按信号开关导出                     |
| OTel 未采样      | 继续保存                   | 继续输出       | Trace 可缺失，不影响本地记录       |
| Collector 中断   | 继续保存                   | 继续输出       | 有界缓冲与重试，耗尽后可丢弃并报告 |
| 日志库暂时不可写 | 写入失败需报告，可能缺记录 | 仍尝试输出     | 已启用时仍独立导出                 |

OTel 是额外观测能力，不在“Collector 挂了以后才启用”本地日志。因此不存在切换窗口，也不会因导出失败重复补打一份完成日志。stdout 能独立使用，但不等同于应用管理的持久化；容器删除后能否保留取决于宿主日志采集。后台查询只读数据库，不解析 stdout 文件。

所有输出共享 call_id、结果分类和阶段耗时。数据库记录默认不采样；本地完成日志默认不采样，不能意外受普通运行日志的 warn 级别或采样器过滤。Trace 采样与日志导出过滤独立。日志数据库、stdout 和 OTel 三个输出无法保证跨系统事务一致，页面也不能保证每条记录都能找到远端 Trace。

## OTel 接入设计

### 信号与调用关联

首版设计三个独立开关：traces、logs、metrics。traces 用于调用链，logs 用于外部检索，metrics 用于次数和耗时聚合。默认全部关闭；启用 OTel 不自动关闭数据库或 stdout。OTLP 支持 HTTP/protobuf 与 gRPC，使用标准 endpoint、资源属性和凭证配置；不得将 exporter 凭证写入调用记录。

- 网关接收工具调用，建立一个 MCP SERVER Span，覆盖网关校验、连接和调用等待。
- 实际发出上游 tools/call 时，建立一个 MCP CLIENT Span。未知工具、已停用等未发出请求的情况不虚构上游 Span。
- 建连/初始化耗时单独记录为 connect_duration_ms；可以追加内部阶段 Span，但不能把初始化伪装成业务工具执行。
- 本地记录保存 call_id；有效 SpanContext 存在时再保存 trace_id、span_id、trace_sampled。仅有远程父上下文时，保存 trace_id 和可选 parent_span_id，不把父 Span ID 冒充本地 span_id；没有有效上下文时，Trace 字段为空，仍能按 call_id 定位。
- Trace 存在不代表已导出；未采样、队列丢弃、后端保留期到期均可能导致追踪页不存在。首版不提供“已送达 Collector”的虚假状态。
- 一个观察对象只能结束一次；自动 HTTP instrumentation 与 MCP Span 可以体现不同层次，但不能再为同一 MCP 操作重复创建两个相同角色的 Span。

MCP / GenAI 语义约定目前为 Development，属性映射集中在单独适配文件，实施时固定依赖版本。依据：[OTel MCP 约定](https://github.com/open-telemetry/semantic-conventions-genai/blob/f3c6d0c9bb66ebd474668a3a0be25c61226f02c2/docs/gen-ai/mcp.md)。

### 上下文传播

优先从 MCP `params._meta` 提取 traceparent / tracestate；HTTP traceparent 仅作兼容来源。MCP 与 HTTP 上下文都存在时，MCP 消息上下文作为父级，HTTP 上下文可作为 link，不混拼两个 Trace。无有效父级且启用 tracing 时创建新根；禁用 tracing 时不生成伪造 Span ID。

向上游发送的是当前 CLIENT Span 的上下文，而不是原样复制入站 traceparent。通过 MCP `_meta` 注入，HTTP 传播作为上游兼容支持；保留与追踪无关的允许字段，不覆盖 SDK 必须管理的协议元数据。baggage 首版默认不转发，自由业务关联 ID 不作为身份。

当前 `mcpclient.UpstreamContext` 的 Value 方法对所有键返回 nil，会连 OTel SpanContext 一并清除。实施时不能直接删除这个隔离层，否则可能把 SDK 入站传输配置带到上游；应先提取追踪上下文，在隔离后的 context 上重新挂载，再为上游 CLIENT Span 注入载体。这是现有代码接入 OTel 的必要改造点。

### 字段、错误和采样

| 本地字段                | OTel 映射 / 规则                                                  |
| ----------------------- | ----------------------------------------------------------------- |
| call_id                 | 自定义 `veken.mcp.call.id`；供关联，不作指标标签                  |
| 网关工具名 / 上游工具名 | 各自 Span 的 `gen_ai.tool.name`；本地保留两者                     |
| MCP 方法                | `mcp.method.name=tools/call`                                      |
| 工具操作                | `gen_ai.operation.name=execute_tool`                              |
| JSON-RPC 错误码         | `rpc.response.status_code`，不能拿 HTTP 200 代替                  |
| 错误类别                | 按约定生成 `error.type`，本地结果分类单独保留                     |
| trace_id / span_id      | OTLP LogRecord 的顶层 TraceId / SpanId；stdout 使用明确的关联字段 |
| 参数 / 结果             | 默认不记录；开启后再按内容策略映射                                |

`result.isError=true` 必须分类为 tool_error，并将相应 Span 标记错误，不能因 HTTP 200 显示成功。业务“未完成”与 Span 状态并非始终相同：例如无效参数等调用方问题仍要落本地失败记录，但 SERVER Span 是否标记 ERROR 按固定版本的 MCP 约定处理；上游 CLIENT Span 的 JSON-RPC 失败也单独判断。

Trace 建议 ParentBased + 比例采样，首版可默认 100% 便于验证，生产按量调整。若要求“所有错误 Trace 都保留”，头部概率采样无法保证，应让 SDK 发送全部候选 Span，再由 Collector 做尾采样；数据库失败记录不依赖此策略。指标只使用受控的工具/Server 标识、方法和结果类别等维度，不放调用 ID、Trace ID、参数、用户文本或任意未知工具名。

虚拟 MCP 入口在 Logs、Metrics、Traces 中统一增加 `entry.type=unified|virtual`；虚拟入口再增加 `virtual_mcp.id`、`virtual_mcp.slug`，Trace 与日志额外带 `virtual_mcp.name`。指标维度只来自后台配置的入口，不使用客户端传入的任意 slug；统一入口不写 `virtual_mcp.*`。

OTel 日志与 stdout 默认使用相同元数据摘要。若 Collector 同时采集 stdout 又接收应用直发 OTLP logs，会产生双份日志；部署时为调用日志选择一种远端采集路径，应用仍可保留本地 stdout。该选择不影响 traces 或数据库记录。

## 数据模型与结果分类

已新增 `mcp_tool_call_records`，保留 Server、工具和虚拟 MCP 名称快照，避免实体改名或删除后历史不可读。入口字段为 `virtual_mcp_id`、`virtual_mcp_name`、`virtual_mcp_slug`；统一入口为 `0` 和空字符串。已建立 `(virtual_mcp_id, started_at)` 复合索引。

| 类别     | 建议字段                                                                     |
| -------- | ---------------------------------------------------------------------------- |
| 标识     | 内部记录 ID、网关生成的调用 ID；JSON-RPC ID 单独保存且不作为全局唯一键       |
| 关联     | 可选 Trace ID、Span ID、Trace 采样标志及业务关联 ID；有来源时再保存父请求 ID |
| 入口     | 统一入口 / 虚拟 MCP、`virtual_mcp_id`、slug 与名称快照                       |
| 来源     | 客户端名称和版本、User-Agent；字段长度受限                                   |
| 目标     | Server ID、名称与命名空间快照、上游工具名、网关工具名                        |
| 时间     | UTC 开始及结束时间、总耗时、排队/连接/执行阶段耗时与阶段开始标记                     |
| 状态     | 执行中、成功、工具错误、网关错误、保护拒绝、超时、取消、中断                           |
| 错误     | 失败阶段、错误类别、协议错误码、错误摘要、是否取得明确上游结果               |
| 可选内容 | 参数、结果、截断标记、保存策略、内容大小                                     |

结果分类不能只依据 HTTP 状态：

| 情况                                         | 建议分类                       |
| -------------------------------------------- | ------------------------------ |
| 正常返回且结果无错误标记                     | 成功                           |
| 返回 `result.isError: true`                  | 工具执行错误，即使 HTTP 是 200 |
| 建连失败、协议错误、工具不存在或入口校验失败 | 网关错误，并标明具体阶段       |
| 网关截止时间耗尽                             | 超时，区别于客户端取消         |
| 客户端取消请求                               | 取消                           |
| 进程重启后遗留执行中记录                     | 中断，表示网关没有取得最终结果 |

“中断”“超时”“取消”不能证明上游没有执行操作，页面不能据此自动重试。若协议返回异步任务或非最终结果，需识别其实际语义，不能直接标记业务执行成功；异步任务全生命周期跟踪不在初版范围内。

## 采集与持久化

建议将实际执行抽成统一调用服务，普通 `/mcp`、虚拟 MCP 入口及调试入口都经过该服务，避免分别实现记录逻辑。使用 Go MCP SDK v1.8.0 的 `AddReceivingMiddleware` 包裹 `tools/call`，观察方法分派和业务回调结果；统一调用服务只补充当前目标和阶段，不能再创建第二条主记录。

已核对 SDK `handleReceive`：方法检查和基础参数反序列化发生在接收中间件之前。额外的 HTTP 包装会为声明 tools/call 且被 SDK 提前拒绝的请求补记拒绝结果，只保存有界请求头名称，不为读取 JSON-RPC ID 重读请求体；此时追踪父级只能取 HTTP 载体。没有可识别工具方法的损坏输入不计入工具调用统计。JSON-RPC ID 若 SDK 当前钩子无法提供，保持可选，不能重新解析请求体只为补齐它。

总耗时从工具调用处理开始计时，包含网关校验、准入排队、上游连接和执行等待，使用进程内单调时钟计算；开始与结束时刻使用 UTC 保存。当前按次创建上游会话，只统计 `CallTool` 会低估总等待时间。

初版生命周期：短事务尝试写入执行中记录 → 在事务外执行上游调用 → 使用独立、短时收尾上下文写最终结果。启动时将本进程支持范围内遗留的执行中记录标为中断，沿用当前单进程 SQLite 部署约束。

- 网络等待不能持有数据库事务或目录同步全局锁。
- 一次调用只对应一条主记录；若未来允许重试，单独保存尝试明细，避免重复统计调用量。
- 记录失败不改变工具原始返回结果；上游已成功时不能因日志失败对客户端报执行失败。
- 入库失败写运行日志并计数，不能无声丢失。
- 退出时等待有界收尾，再关闭数据库；非正常退出仍可能遗失记录，不能宣称绝对完整。
- 未来采用异步写入时，必须有有界队列、溢出策略和丢弃指标，并明确未落库记录在崩溃时可能丢失；单纯内存队列不是可靠持久化。

## 内容保存、查询与统计

元数据与内容保存分开配置。建议默认保存目标、时间、状态和错误摘要，按需开启参数及结果记录；凭证请求头不保存，错误摘要也需经过清理。

启用参数记录时，按 `max-content-bytes` 限制大小并做字段脱敏，省略二进制正文；截断后明确标记。启用结果记录时，完整保存 MCP 返回对象（包含 content、structuredContent 和二进制正文），不脱敏、不截断，`max-content-bytes` 仅作用于参数。历史截断记录仍保留其标记。清理按时间分批进行，避免长事务影响 SQLite 正常调用。

列表接口只返回摘要；详情接口再读取已保存的参数和结果。查询沿用现有 go-infra 分页和字段白名单，支持开始时间、Server、工具、虚拟 MCP、结果、调用 ID 及耗时筛选。已建立时间、Server+时间、Virtual MCP+时间等必要索引，按实际查询量再扩展。

统计独立区分工具错误、网关错误、超时和取消。成功率明确分母，执行中记录不计入已完成成功率；P95 等耗时统计说明时间窗口与纳入状态。初版不推算 LLM Token 或费用。

导出指标时，调用 ID、Trace ID 和自由文本错误不作为指标标签，避免高基数；Trace ID 可用于日志与追踪关联。

## 本地日志和配置建议

以下配置已接入代码。任务参数与观测参数分开，工具调用记录不写入健康事件表。

```toml
[tool-call-records]
enabled = true
retention-days = 0 # 兼容字段，不再清理历史
capture-arguments = false
capture-results = false
max-content-bytes = 16384

[tool-call-log]
stdout-enabled = true

[telemetry]
enabled = false
service-name = "veken-mcp-gateway"
traces-enabled = true
logs-enabled = false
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

telemetry.enabled 为总开关；信号开关只在启用后生效。默认保留本地数据库与 JSON 日志；OTel 场景优先启用 traces 和 metrics，logs 根据集中采集路径选择。traces、logs 的内容记录不能自动继承数据库的开启决定，应独立且默认关闭，防止本地调试内容自动外发。

本地完成日志字段建议：event、schema_version、call_id、started_at、finished_at、duration_ms、server_id、namespace、gateway_tool_name、upstream_tool_name、status、phase、error_type、error_summary，以及存在时的 trace_id / span_id。error_summary 长度受限并清理凭证；工具参数和结果不混入普通运行错误日志。

调用结束事件默认仅一条；启动可写独立 started 事件供实时诊断，但不得计为第二次调用。数据库以 call_id 唯一并幂等完成；开始记录失败时，收尾仍可尝试补写完整记录。重启恢复只更新 DB 为 interrupted，需要输出恢复事件时标明 recovered_record，不能再次统计工具执行。

日志库、stdout 与 exporter 的错误不会改变工具结果；OTel 网络发送在批量线程内执行。初版数据库采用有界短时写入，上游网络调用始终在事务外；OTel 采用有界批量处理，应用写入/导出失败通过限频运行告警及计数报告；SDK 队列丢弃诊断另计入 dropped 指标，与应用失败次数分开。导出线程不得自动重试业务工具。关闭进程时先停止接收新调用、等待有界调用收尾，再 flush 观测组件，最后关闭数据库与 logger。

## 后台交互与验收

新增全局“调用记录”菜单，并在 Server、虚拟 MCP 详情中复用按来源/入口限定的记录组件。表格支持刷新和查询；详情按需加载基本信息、参数、结果与错误。

保留已有同步记录页签，不将两类记录合并为含义模糊的操作流水。后台时间统一显示北京时间，数据以 UTC 保存。

验收场景：

- 成功、`isError`、连接失败、协议错误、超时、取消均得到正确分类。
- 校验失败、工具移除和入口成员失效等情况有可定位记录。
- 客户端取消后仍能完成有界记录收尾；重启后中断记录不被误报为业务未执行。
- 工具调用成功但日志写入失败时，客户端仍取得原始成功结果。
- 来源被删除或改名后，历史目标与入口仍可阅读。
- 查询列表不加载完整大结果，关闭内容记录时详情明确显示未保存。
- 不同客户端使用相同 JSON-RPC ID 时，记录不冲突。
- 完全不配置 OTel 时，数据库和 stdout 均能定位成功与失败调用，无 Collector 连接尝试。
- 开启 OTel 后沿 AI → 网关 → MCP Server 关联；`_meta` 与 HTTP 父级冲突时按约定处理。
- Trace 采样率为零时，本地记录数量不变；Collector 中断时业务响应和本地记录不受导出队列阻塞。
- `isError=true` 不被记录为成功；调用方无效参数与服务端故障的 Span 状态分开验证。
- 同时部署 stdout 采集与 OTLP logs 时，明确选择远端采集路径，避免重复计数。
- 普通入口、虚拟 MCP 与调试调用复用同一执行及采集链路；健康探测不污染业务统计。

## 后续扩展顺序

1. 统一 tools/call 观测入口与结果分类，打通 SQLite、JSON stdout 和后台列表/详情。
2. 同一入口接入 OTel tracing、上下文提取/隔离/注入及关联字段。
3. 增加可选 OTLP logs、调用次数/耗时指标与 exporter 退出收尾，验证无 OTel 和 Collector 故障场景。

上述首版已接通。后续可进一步增加分位耗时统计、失败筛选面板及 Trace 后端跳转配置。虚拟 MCP 已复用调用服务和入口快照字段，当前不提前实现权限、LLM 费用或异步任务全生命周期。

## 参考与关联

- [agentgateway MCP 可观测性](https://agentgateway.dev/docs/standalone/latest/documentation/mcp/mcp-observability/)
- [agentgateway 数据库日志](https://agentgateway.dev/docs/standalone/latest/documentation/observability/access-logs/database/)
- [agentgateway OTLP 日志导出](https://agentgateway.dev/docs/standalone/latest/documentation/observability/access-logs/export/)
- [agentgateway 追踪与采样](https://agentgateway.dev/docs/standalone/latest/documentation/observability/traces/setup/)
- [OpenTelemetry MCP 语义约定](https://github.com/open-telemetry/semantic-conventions-genai/blob/f3c6d0c9bb66ebd474668a3a0be25c61226f02c2/docs/gen-ai/mcp.md)
- [OpenTelemetry 日志数据模型](https://opentelemetry.io/docs/specs/otel/logs/data-model/)
- [agentgateway 工具错误返回](https://agentgateway.dev/docs/standalone/latest/documentation/mcp/spec-compatibility/#tool-call-error-results)
- [Bifrost 日志模型源码](https://github.com/maximhq/bifrost/blob/dev/framework/logstore/tables.go)
- [Bifrost 日志插件源码](https://github.com/maximhq/bifrost/blob/dev/plugins/logging/main.go)
- [虚拟 MCP](virtual-mcp.md)
- [健康检测与恢复](mcp-health-recovery.md)

OTel 接入参数统一在 TOML 配置：共用 `endpoint` 是基础地址，HTTP 自动追加信号路径；`[telemetry.traces]`、`[telemetry.metrics]`、`[telemetry.logs]` 支持独立 `endpoint`（HTTP 完整路径）、`protocol` 与 `headers`。信号请求头覆盖同名共用请求头，显式配置优先于标准环境变量。资源属性以 TOML 中的值覆盖同名环境属性，`service-name` 决定服务名。地址协议错误在启动时拒绝，错误消息不回显凭证。修改配置后重启生效。

分阶段超时、限流拒绝和排队未执行的结果语义以 [调用保护](call-protection.md) 为准。
