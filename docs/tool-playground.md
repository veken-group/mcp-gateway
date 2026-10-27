# 工具测试台

独立入口 `/tool-playground` 支持选择 Server 或虚拟 MCP。Server、虚拟 MCP 的工具目录，以及兼容的 `/tools` 页面均可直接打开测试弹窗，不跳转。页面与弹窗复用 `ToolTestPanel`。独立页使用无外边距的分栏布局，通过可搜索的分组选择器统一选择 Server / 虚拟 MCP 入口，工具搜索与数量合并为紧凑的一行。旧虚拟 MCP 表格的列配置会自动补入测试按钮。

## 参数与执行

- 基础字符串、数字、整数、布尔值和枚举生成 Nuxt UI 控件，必填字段直接显示。可选字段直接填写，留空时自动省略（已加载且未修改的显式空字符串保留），保留空字符串、0、false 和 null 的区别。
- 对象、数组及复杂属性使用字段级 JSON 输入。复杂根 Schema 使用完整 JSON 模式；模式切换会保留额外字段，编辑器支持 JSONC 注释和尾逗号，非法参数会阻止切换和执行。未填写的可选字段显示为注释示例，取消注释后才提交，注释不会发给上游。参数、结果和 Schema 分页展示；底部仅保留执行按钮，运行期间可取消等待。工具头部展示名称，描述默认显示一行并截断，悬停或聚焦可查看完整内容，不撑高布局。入口选择器与工具标题固定同高，工具搜索与参数页签也保持同高。
- 默认值初始化参数；重置重新应用当前已发布定义的默认值。必填字段以星号标记，服务端权威校验必填、类型、嵌套结构及其他 Schema 约束。
- `POST /api/v1/tool-tests/execute` 通过来源 Server ID 和上游工具名定位当前已发布工具，重新检查工具/Server 启停、虚拟 MCP 启停和成员关系，校验参数后复用原有排队、限流、熔断、连接、执行及超时逻辑。不自动重试业务调用，不提供停用/范围绕过。
- 返回 MCP 结果与已完成调用摘要，区分成功、工具错误、网关错误、拒绝、超时等状态，显示总耗时、排队、连接与协商、执行耗时；未到达的阶段显示“—”。结果使用 Nuxt UI Code Group 展示内容和原始 JSON，耗时与调用 ID 位于代码下方。
- 测试是实际业务调用，产生正常调用记录并影响现有调用统计与保护状态。参数/结果是否入调用记录仍遵循原有配置。即使关闭调用记录，测试响应仍含内存中采集的耗时。
- 取消等待会传播请求取消，但上游可能已经执行，取消后的业务结果需在调用记录或上游系统确认。

API：

- `GET /api/v1/tool-tests/tool?serverId=...&toolName=...`：读取当前定义。
- `POST /api/v1/tool-tests/execute`：`{ serverId, toolName, virtualMcpId?, arguments }`。

## 参考与取舍

- [agentgateway Tool Playground](https://agentgateway.dev/docs/standalone/latest/documentation/quickstart/mcp/)：参考选择入口、工具与调用结果的流程。
- [Bodhi MCP Playground](https://getbodhi.app/docs/features/mcps/playground/)：参考表单/JSON 双模式，以及对象和数组使用 JSON 输入。
- [MCP Inspector](https://github.com/modelcontextprotocol/inspector)：参考按工具定义填写参数、直接调用的调试方式。
- [Bifrost MCP 架构](https://github.com/maximhq/bifrost/blob/dev/docs/architecture/core/mcp.mdx)：参考调用治理与观测；本实现复用当前项目的同类能力，不引入额外网关运行依赖。

## 代码结构与验证

`ToolTestPanel` 负责定义加载、执行和取消；`ToolTestParameters` 与 `useToolTestArguments` 管理参数编辑，`ToolTestResult` 展示结果。切换页签时保留编辑状态。`useToolTestCatalog` 管理目录和入口查询，切换入口或离开页面时取消旧请求，虚拟工具成员关系在目录变化时统一计算。

- `pnpm --dir frontend test`：验证 JSONC、字段顺序、可选字段以及显式空值、布尔值和数字的保留。
- `pnpm --dir frontend typecheck`、`pnpm --dir frontend generate`：检查类型与生产构建。
- 在 `backend` 目录执行 `go test ./...`、`go vet ./...`：覆盖接口调用、Schema 拦截、虚拟入口范围、停用状态、共享限流、工具错误/超时、关闭记录时的计时及记录器停止场景。
