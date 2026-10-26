# 工具调用保护

保护只应用于 `tools/call`。统一入口 `/mcp` 与虚拟入口 `/mcp/{slug}` 共用调用链；健康检查、同步、工具目录读取不占业务调用名额。没有自动重试和故障转移。

## 配置与默认值

后台 Server 与虚拟 MCP 编辑弹窗均有可折叠的「调用保护」字段。每个字段留空表示继承启动时读取的 `[call-protection]`；填写 `0` 是显式值，不表示继承。恢复默认会保存空对象。

| 字段 | 默认值 | 含义 |
| --- | --- | --- |
| `max-concurrent` / `maxConcurrent` | 10 | 同时连接或执行的调用数 |
| `max-queued` / `maxQueued` | 20 | 等待名额的请求数，0 表示不排队 |
| `queue-timeout-ms` / `queueTimeoutMs` | 2000 | 最长等待时间，0 表示不等待 |
| `connect-timeout-ms` / `connectTimeoutMs` | 8000 | HTTP 建连和 MCP 初始化/能力协商的完整时间 |
| `execute-timeout-ms` / `executeTimeoutMs` | 30000 | 从发起工具调用到取得完整结果，包含流式响应读取 |
| `total-timeout-ms` / `totalTimeoutMs` | 30000 | 从方法中间件开始计时，覆盖校验、目录解析、排队、连接和执行 |
| `requests-per-second` / `requestsPerSecond` | 0 | 0 不限频；其他值启用令牌桶，容量为该值，按每秒该值补充 |

示例见 `backend/configs/config.example.toml`。配置文件修改后重启生效；单个 Server/虚拟 MCP 的覆盖值从数据库逐次读取，新调用立即生效，进行中的请求保留已解析的策略。

管理 API 的 `protection` 是可选对象。省略或 `null` 保留原有配置，`{}` 清除覆盖值，各字段 `null` 或省略均继承配置文件。`GET /api/v1/call-protection/defaults` 返回实际启动默认值，表单占位提示使用它。

默认数值是本项目的初始运行设置，部署时应根据上游容量和实际延迟调整，非行业统一标准。

## 两层名额与排队

统一入口只受上游 Server 限制。虚拟入口同时受其虚拟 MCP 和上游 Server 限制，两层都满足才开始连接；所有阶段超时采用两层较短值。

例如上游最大并发 10、虚拟 MCP 最大并发 3，该虚拟入口执行 3 个调用时，其他入口仍可使用上游剩余 7 个名额。虚拟入口跨多个上游时，其虚拟 MCP 并发额度由所有来源共同使用。

入队同时检查两层等待上限，队列中的请求同时计入两层等待数；等待期间不持有任何执行名额。同一限制下优先放行前面已经可执行的请求；如果前面的虚拟请求因另一个限制尚不能执行，允许其他可执行请求利用空闲名额，避免队头阻塞。等待超时或客户端取消会移除等待项并唤醒后续请求。释放名额是幂等操作。

限频在进入执行或等待队列时一起扣除两层令牌。任一层限频或队列满则两层均不扣令牌。已经入队而后超时/取消的请求不退令牌，避免取消重入绕过请求频率限制。令牌桶允许初始容量大小的瞬时突发，不等同于滑动窗口内严格 N 次。

限制按单进程执行，多实例各自计数；未引入 Redis 或跨实例协调。超时和取消会中断网关等待并向上游传递，但上游工具是否实际停止取决于其实现；名额代表网关仍在处理的调用，不能保证上游忽略取消后仍占用的资源数。

## 记录与结果

每次调用仍只有一条记录。新增 `queueDurationMs`、`timingVersion=1` 及三个阶段是否开始的标记：`queueStarted`、`connectStarted`、`executeStarted`。未发生的阶段显示「未执行」，真正发生且不足 1ms 的阶段可显示 0ms，旧记录保持兼容。

- 排队包含调用准入的检查和等待时间；无等待时可能为 0ms。
- 连接时间包括 HTTP 建连及 MCP 协商，不是单独 TCP 握手时间。
- 工具执行时间包含读取完整结果，不以收到 HTTP 响应头作为完成。
- 总耗时还包括网关校验、数据库操作和会话清理，不能简单等于三个阶段之和。
- `queue_full`、`rate_limited` 记为 `rejected`；`queue_timeout` 记为 `timeout`，阶段是 `queue`。
- 排队拒绝、超时、取消的 `outcomeKnown=true`，可确认工具未发起；连接失败也未发起工具调用。
- 执行期间超时/取消的 `outcomeKnown=false`，不能确认工具是否产生副作用。

数据库、完成日志和调用 Trace 均带各阶段耗时与是否开始；阶段直方图增加 `queue`。分析看板显示保护拒绝次数及平均排队时间。OTel 是可选输出，不依赖 Collector 才能进行限制或记录。

## 开源实践的取舍

- [Envoy circuit breaking](https://www.envoyproxy.io/docs/envoy/latest/intro/arch_overview/upstream/circuit_breaking) 提供活动请求和等待请求的容量上限。本项目采用有界活动数、有界队列思路；Envoy 此处的 circuit breaking 容量限制不等同于连续失败触发的熔断状态机。
- [APISIX limit-conn](https://apisix.apache.org/docs/apisix/plugins/limit-conn/) 有并发、突发与延迟控制。这里直接等待执行名额，不把估算延迟等同于严格排队。
- [agentgateway timeouts](https://agentgateway.dev/docs/standalone/latest/documentation/configuration/resiliency/timeouts/) 区分请求、后端、连接及流式空闲超时。这里以 MCP 初始化完整完成作为连接阶段终点，以完整工具结果作为执行阶段终点。
- [AWS Timeouts, retries and backoff with jitter](https://aws.amazon.com/builders-library/timeouts-retries-and-backoff-with-jitter/) 说明重试放大负载和副作用风险。工具可能写入数据，因此按本项目要求禁用自动重试。

## 熔断（已实现）

同一个上游 Server 连续 5 次连接失败或工具执行超时，暂停新调用 30 秒；之后只放行 1 次试调用，成功恢复，失败再暂停 30 秒。业务错误、参数错误、限频、队列满、排队超时及主动取消不累计。虚拟 MCP 共享对应上游 Server 的故障状态。健康检查状态不会直接开启或解除熔断。

首期按已确认的固定规则执行：阈值为 5 次，暂停时间为 30 秒。未发生上游执行的排队失败不计入熔断；被排除的结果不增加也不清零失败计数，正常完成的工具调用清零计数。并发调用按完成顺序计数。

暂停期间直接拒绝新调用，不进入并发队列，也不访问上游，记录为 `status=rejected`、`errorType=circuit_open`、`phase=queue`、`outcomeKnown=true`。已经在排队的请求获取名额后会再次检查熔断，不会绕过暂停。已经发出的调用继续按原有超时处理，旧调用的晚到结果不能解除后来开启的熔断。

30 秒后由下一次实际调用触发试调用，不自动发起业务工具。只有一个试调用可以连接上游，其余请求暂时拒绝。试调用正常完成则恢复；连接失败或执行超时则重新暂停 30 秒；业务错误、取消或需要后续输入的非最终结果不证明恢复，释放试调用资格，保留一次只放行一个试调用的状态。

熔断开启和恢复会产生 `mcp.circuit.opened` / `mcp.circuit.recovered` 观测事件，并附到触发调用的 Trace；这些事件不重复统计工具调用。

熔断状态只存在当前进程内，重启后重新累计。虚拟 MCP 共享上游状态，健康探测、同步结果不会改变熔断状态。
