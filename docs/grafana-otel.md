# Grafana OTel 接入与确认

## 配置与数据路径

网关使用 `backend/configs/config.default.toml` 的 `[telemetry]`，不需要 Docker 环境变量：

```toml
[telemetry]
enabled = true
service-name = "veken-mcp-gateway"
traces-enabled = true
logs-enabled = true
metrics-enabled = true
endpoint = "http://192.168.100.63:4318"
protocol = "http/protobuf"
sampler = "parentbased_always_on"

[telemetry.resource-attributes]
"service.namespace" = "veken"
"deployment.environment.name" = "development"
```

Grafana `http://192.168.100.63:3000` 是查询界面，不能当作 OTLP 接收地址。共用 HTTP endpoint 自动追加 `/v1/traces`、`/v1/logs`、`/v1/metrics`；接收端再分别转发 Tempo、Loki 与 Prometheus/Mimir。若三类信号接收地址不同，在 `[telemetry.traces]`、`[telemetry.logs]`、`[telemetry.metrics]` 配置完整路径。认证仍放在配置的 `headers` 中。

已有配置修改后需要重启网关；检查命令读取当前文件，并不能证明已有进程已经加载了它。

## 可重复执行的接入检查

从仓库根目录进入 `backend`：

```sh
cd backend
go run ./cmd/otelcheck -config configs/config.default.toml
```

可用 `-timeout 30s` 设置总发送超时。命令沿用实际 SDK、TOML 资源属性、协议、请求头和三类信号覆盖配置，发送后强制刷新，输出 JSON 中的 `checkId`、`traceId`、`spanId`、服务名、UTC 起始时间及每类信号状态。

- `receiver_accepted`：OTLP 接收端确认接收，尚未证明最终存储落库。
- `failed`：该信号刷新发送失败。
- `unconfirmed`：SDK 另行报告导出异常、部分拒绝或队列丢弃，不能宣称接入成功。因为 SDK 异步诊断可能没有信号信息，此时保守撤回其余成功确认。
- 任意失败退出码为 1；错误摘要不打印认证头或原始导出错误。

检查仅为自身的诊断 Span 强制采样，不修改网关配置，也不改变实际业务采样。不会打开数据库、调用上游工具、制造调用记录或累加业务调用指标。诊断指标为 `veken.mcp.telemetry.checks`，不携带每次唯一的检查 ID 标签；检查 ID 只出现在日志和追踪中。

## Grafana 查询确认

登录 Grafana → Explore，选择相应数据源，时间范围覆盖命令输出的 `startedAt`。本地默认北京时间，输出时间为 UTC（加 8 小时）。接收成功后给采集端留出刷新时间。

### 日志：Loki

先查询服务，找到 `MCP Gateway telemetry connectivity check`：

```logql
{service_name="veken-mcp-gateway"} |= "telemetry connectivity check"
```

展开日志详情，应能看到检查 ID，且内置 Trace ID、Span ID 与命令一致。原生 OTLP 日志属性通常存为 structured metadata，不能假定正文是 JSON 后直接 `| json`；按实际 Loki 字段名进一步筛选。若接收端自定义了标签映射，先从标签浏览器确定服务标签。

### 追踪：Tempo

直接使用命令输出的 Trace ID 查询最明确，或运行：

```traceql
{ resource.service.name = "veken-mcp-gateway" && name = "veken.mcp.telemetry.check" }
```

找到检查 Span，检查 ID 与日志一致。业务调用使用 `tools/call ...` 的 Server Span 与上游 Client Span，W3C traceparent 可继续传播到上游。

### 指标：Prometheus / Mimir

传统 Prometheus 名称映射通常为：

```promql
veken_mcp_telemetry_checks_total
```

如未命中，用指标浏览器搜索 `veken`；不同接收端的名称翻译、后缀及资源标签策略可能不同。默认并不保证 `service_name` 出现在所有指标上，可能映射为 `job` 或 `target_info`。命中后确认资源、采集时间和本次检查后的新样本；仅看到旧序列不能作为本次发送的证据。

## 实际工具调用包含的三类信息

| 信号    | 内容                                                                                          | 关联与边界                                                                       |
| ------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Logs    | `mcp.tool_call.completed`，调用 ID、Server、工具、状态、耗时、阶段及错误分类；`entry_type` 与 `virtual_mcp_*` 标识入口 | OTel 原生 trace/span 关联；参数和返回正文仍保存在本地调用记录，不自动外发        |
| Traces  | 入站工具调用、上游工具调用、父子关系、耗时、错误与工具属性；HTTP/tool Span 带 `entry.type` 与 `virtual_mcp.*` | 采样会影响能否在 Tempo 找到；有 Trace ID 不等于一定已采样或成功落库              |
| Metrics | 调用计数 `veken.mcp.tool.calls`、耗时分布 `mcp.server.operation.duration`、观测失败与丢弃计数 | 标签按 Server ID、已识别工具、状态、`entry_type` 与虚拟入口聚合，不将调用 ID、Trace ID 或正文作为指标标签 |

工具完成、同步、健康、HTTP 和数据库诊断事件共用结构化日志输出，覆盖范围见下文。应用原有 Zap 启动/运行诊断仍由原日志系统输出。若采集 stdout，同一事件应选择 OTLP 或 stdout 一条路径，避免重复入库；`[tool-call-log].stdout-enabled` 可独立控制本地 JSON 输出。

## 存储与查询排障

OTLP 接收成功、后端落库、Grafana 查询成功需要分别确认：

- Loki 使用检查 ID 筛选日志，Tempo 按同一 Trace ID 查询，并核对 Span ID。
- Prometheus 查询诊断指标的新样本，不能只凭历史序列判断本次接入成功。
- Grafana 与存储容器处于同一 Docker 网络时，查询地址使用服务 DNS 和容器端口，例如 `http://loki:3100`、`http://tempo:3200`、`http://prometheus:9090`。宿主机映射端口用于容器外访问；4318 只是 OTLP 接收端口。
- 数据源测试出现 DNS 错误时，检查目标容器是否已启动、网络是否相通。该错误不能证明存储中没有数据。

### Drilldown 兼容性

2026-10-19 环境核验：Grafana 13.1.3 下，旧 Traces/Profiles Drilldown 插件出现 React 19 `ReactCurrentOwner` 错误；更新到官方 3.0.0 后插件可加载。后续升级应核对插件声明的 Grafana 版本依赖并保留签名校验。

Traces Drilldown 的 TraceQL metrics 需要 Tempo 开启 `local-blocks`：

```yaml
metrics_generator:
  processor:
    local_blocks:
      filter_server_spans: false
      flush_to_storage: true
  traces_storage:
    path: /var/tempo/metrics-generator/traces
overrides:
  defaults:
    metrics_generator:
      processors: [span-metrics, service-graphs, local-blocks]
```

调整配置前，用部署版本执行 `-config.verify=true` 校验。新增处理器从新接收的 Span 生成分析数据，不保证补齐历史曲线。

该环境仍使用 Tempo 2.7.0，能查询追踪列表与 Trace ID，但不支持新插件的 `with(sample=true)` 统计查询；该语法需要 Tempo 2.9。已验证官方 2.9.4 镜像在当前虚拟机因缺少 x86-64-v2 指令退出，因此没有替换在线版本。升级前需解决 CPU 兼容性，或维护兼容指令集的构建。

Profiles 还需要 Pyroscope 后端、数据源和应用 profiling 采集；Tempo 追踪不能替代 Profile。当前未接入 Pyroscope，也未创建 Grafana 看板。

参考：[Grafana 13 升级说明](https://grafana.com/docs/grafana/latest/upgrade-guide/upgrade-v13.0/)、[Tempo local-blocks](https://grafana.com/docs/tempo/latest/release-notes/version-2/v2-6/#operational-change-for-traceql-metrics)、[Tempo 2.9 sampling](https://grafana.com/docs/tempo/latest/release-notes/version-2/v2-9/#traceql-metrics-sampling)。

## 网关观测深化（2026-10-19）

一次正常工具调用仍写一条 `mcp.tool_call.completed` 摘要日志。更细的步骤放在同一 Trace 的子 Span 中，参数和结果仍由后台调用记录按原采集配置保存（返回结果完整保留；参数沿用现有敏感字段处理与大小上限）。OTLP Logs/Traces 不复制参数、返回正文、SQL、请求头或带查询参数的 URL。数据库慢查询/错误、健康状态改变和 Server 运维属于独立事件，不机械地为每个成功阶段再写一条日志。

### 配置

在现有 TOML `[telemetry]` 下增加以下开关，默认均启用。仍由 `enabled` 和各信号的 `*-enabled` 控制实际 OTLP 导出，修改后重启后端：

```toml
http-enabled = true
database-enabled = true
runtime-enabled = true
operations-enabled = true
slow-threshold = "1s"
```

`slow-threshold` 用于数据库慢操作告警日志、工具慢调用 Trace 事件，不改变业务超时或自动重试。`[tool-call-log].stdout-enabled` 为保持兼容沿用原名，同时控制新增结构化事件的本地 JSON 输出；OTLP Logs 独立受 `logs-enabled` 控制。关闭 OTel 仍可保留本地结构化日志和后台记录。应用原有 Zap 启动/运行诊断继续使用 `[log]` 配置；本次没有把所有第三方依赖日志无差别复制到 Loki。

### 三类数据的覆盖范围

| 操作       | Logs                                                                   | Traces                                                                             | Metrics                                                                                       |
| ---------- | ---------------------------------------------------------------------- | ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| 工具调用   | 一条完成摘要，含状态、错误分类、总/连接/执行耗时、Call/Trace/Span ID   | HTTP → 调用服务 → 连接 → initialize；独立上游 tools/call；关联数据库操作           | 次数、总延迟直方图、连接/执行延迟直方图、正在调用数                                           |
| 同步       | 每次实际尝试一条摘要，含触发来源、尝试次数、工具数量与增删改           | sync → discover_tools → initialize / 分页 tools/list → 数据库                      | 尝试数、耗时、成功/失败、工具增删改数                                                         |
| 健康与恢复 | 每次探测摘要；状态真正改变且提交数据库后写 health.changed，含故障时长  | health_check → probe → initialize → ping / tools/list；手动检查关联入口 HTTP Trace | 探测次数/耗时/结果、状态转换次数、已确认故障的恢复耗时                                        |
| 网关 HTTP  | 管理 API 的请求摘要，MCP 正常调用不重复写访问摘要；HTTP 传输失败仍记录 | 路由模板、方法、响应状态；保留流式响应能力                                         | 请求延迟直方图（含 count）、进行中请求数                                                      |
| 数据库     | 仅错误或达到阈值的慢操作；record-not-found 不当作数据库故障            | GORM Create/Query/Update/Delete/Raw/Row 回调耗时、受限表名、操作、结果行数         | 操作耗时及结果、连接池使用/空闲数、等待次数和累计等待时长                                     |
| 运行时     | gateway.started / gateway.stopped                                      | 运行时指标不虚构业务 Span                                                          | Go 堆对象字节、goroutine 数、累计 GC 暂停 CPU 时间、估计 Go CPU 时间、进程观测启动后的 uptime |

健康检查成功率表示探测成功比例，不等同于精确的持续可用时长；恢复耗时只统计已被现有健康状态机确认的故障。原始健康记录仍用于后台可用度分析。运行时 CPU 来自 Go runtime 估算，堆对象字节不等同于进程 RSS；这不是 Pyroscope profile 采集。

GORM 回调不覆盖绕过 GORM 的原生 `database/sql` 调用、事务 commit/rollback 单独耗时；Row 回调测到获取 rows 为止，后续调用方扫描不单独计时。数据库观测不采集 SQL 文本及绑定值。

### Metrics 名称与查询

以下是当前 Alloy → Prometheus 中实际转换后的名称：

| 名称                                                                                                                                          | 用途                                                   |
| --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| `veken_mcp_tool_calls_total`                                                                                                                  | 按 Server、命名空间、Tool、status、error_type、entry_type、virtual_mcp 聚合调用 |
| `mcp_server_operation_duration_seconds_{bucket,sum,count}`                                                                                    | 工具总延迟，保留原名称兼容                             |
| `veken_mcp_tool_stage_duration_seconds_{bucket,sum,count}`                                                                                    | `phase=connect/execute` 的阶段延迟                     |
| `veken_mcp_tool_active`                                                                                                                       | 正在执行的调用数量                                     |
| `veken_mcp_server_operations_total`                                                                                                           | `operation=sync/health_check` 的次数与结果             |
| `veken_mcp_server_operation_duration_seconds_{bucket,sum,count}`                                                                              | Server 运维耗时                                        |
| `veken_mcp_sync_tool_changes_total`                                                                                                           | `change=added/updated/removed` 的工具数量              |
| `veken_mcp_server_health_transitions_total`                                                                                                   | 状态变化次数，含 from_status/to_status/source          |
| `veken_mcp_server_recovery_duration_seconds_{bucket,sum,count}`                                                                               | 已确认故障的恢复时长                                   |
| `http_server_request_duration_seconds_{bucket,sum,count}`                                                                                     | HTTP 请求耗时、次数、状态                              |
| `http_server_active_requests`                                                                                                                 | 当前 HTTP 请求数                                       |
| `db_client_operation_duration_seconds_{bucket,sum,count}`                                                                                     | 数据库耗时、次数、操作结果                             |
| `veken_db_pool_connections` / `veken_db_pool_waits_total` / `veken_db_pool_wait_duration_seconds_total`                                       | 连接池与等待                                           |
| `go_memory_used_bytes` / `go_goroutine_count` / `go_gc_pause_cpu_time_seconds_total` / `go_cpu_time_seconds_total` / `process_uptime_seconds` | 运行时                                                 |

示例（已有 service.namespace 映射为 job，按实际组织/数据源选择）：

```promql
# 每秒调用量
sum by (veken_mcp_server_id, gen_ai_tool_name) (
  rate(veken_mcp_tool_calls_total{job="veken/veken-mcp-gateway"}[5m])
)

# 已完成调用的成功比例；无调用时保持空值，不伪装成 100%
sum(rate(veken_mcp_tool_calls_total{job="veken/veken-mcp-gateway",status="success"}[5m]))
/
sum(rate(veken_mcp_tool_calls_total{job="veken/veken-mcp-gateway"}[5m]))

# 各工具 P95 总耗时（秒）
histogram_quantile(0.95,
  sum by (le, veken_mcp_server_id, gen_ai_tool_name) (
    rate(mcp_server_operation_duration_seconds_bucket{job="veken/veken-mcp-gateway"}[5m])
  )
)

# Server 健康探测失败次数（与目录同步分开）
sum by (veken_mcp_server_id) (
  increase(veken_mcp_server_operations_total{operation="health_check",status!="success"}[1h])
)

# 统一入口与虚拟入口的调用量对比
sum by (veken_mcp_entry_type) (
  rate(veken_mcp_tool_calls_total{job="veken/veken-mcp-gateway"}[5m])
)

# 各虚拟 MCP 的调用量（统一入口没有 virtual_mcp 标签）
sum by (veken_mcp_virtual_mcp_slug) (
  rate(veken_mcp_tool_calls_total{job="veken/veken-mcp-gateway",veken_mcp_entry_type="virtual"}[5m])
)

# 单个虚拟 MCP 的 P95 总耗时（秒）
histogram_quantile(0.95,
  sum by (le, veken_mcp_virtual_mcp_slug) (
    rate(mcp_server_operation_duration_seconds_bucket{job="veken/veken-mcp-gateway",veken_mcp_entry_type="virtual"}[5m])
  )
)
```

`entry_type` 只有 `unified` / `virtual` 两个值。`virtual_mcp.id`、`virtual_mcp.slug` 只来自后台配置，不使用客户端传入的任意 slug；统一入口不写这两个标签。HTTP 指标仍用 `http.route=/mcp/{slug}` 模板，不加入口 slug，避免基数膨胀。

Loki 查询全部网关事件：`{service_name="veken-mcp-gateway"}`。按 `mcp.tool_call.completed`、`mcp.server.sync.completed`、`mcp.server.health_check.completed`、`mcp.server.health.changed`、`db.operation.completed` 或 `http.request.completed` 过滤。Trace ID 可与后台调用记录关联，再在 Tempo Explore 打开；这不依赖新版 Traces Drilldown 统计查询。

按虚拟入口筛选调用日志：`{service_name="veken-mcp-gateway"} | json | virtual_mcp_slug="frontend"`。统一入口的 `virtual_mcp_id=0`、`virtual_mcp_slug=""`；`entry_type` 为 `unified` 或 `virtual`。未知或停用入口的 HTTP 4xx 日志额外带 `veken.mcp.virtual_mcp.requested_slug`，只用于排查，不进入业务调用指标。

实例默认生成独立 `service.instance.id`，避免多个网关进程的累计指标互相覆盖；显式 TOML 资源属性或 OTel 资源环境设置可覆盖。Prometheus 中映射为 `instance`，多副本应使用 sum 聚合。

指标使用目录中的 Server/Tool 维度，HTTP 采用路由模板，数据库只采用已知表名白名单。Call ID、Trace ID、未知客户端工具名、错误全文、SQL、实际 URL 不进入指标标签。非法工具名称统一归入 server_id=0，不为每个输入创建序列。阶段状态只表示该阶段是否成功，与最终工具状态分别计算。

### 验证范围

自动化回归覆盖 payload 不进入遥测、取消后的记录保存、Trace/日志/数据库关联、在途计数归零、HTTP 路由基数与流式响应、数据库 Span 父级与 SQL 不泄漏、超时分类和运行时采集，并运行 race 检查。

2026-10-19 通过隔离数据库和真实 Nuxt UI MCP Server 验证同步、健康检查、成功调用与工具错误：成功和错误各产生一条完成日志，Tempo 可查询 HTTP、数据库、initialize、连接和执行子 Span；Loki 查询到工具及运维事件，Prometheus 查询到阶段延迟、运维、HTTP、数据库和运行时指标，完成后的 active=0。该验证未依靠 OTLP 接收响应推断最终落库。
