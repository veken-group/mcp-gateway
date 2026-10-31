# MCP 工具发现与搜索实现调研

核对日期：2026-10-31。区分官方公开行为、源码证据与本项目建议；未公开的模型、重排器、阈值不作推断。

## 官方实现

| 项目 | 已确认的发现方式 | 对本项目的意义 |
| --- | --- | --- |
| Maxim Bifrost Code Mode | `listToolFiles` 列虚拟目录，`readToolFile` 读精简签名，`getToolDocs` 获取详情，`executeToolCode` 执行；可按 Server 或单工具组织文件 | 这是由调用方模型逐步阅读目录的发现机制，不能将其描述成已有 BM25/向量检索 |
| Solo agentgateway 企业版 Search | 两个元工具 `get_tool`、`invoke_tool`；官方示例通过 name 查询工具定义，再按名称调用 | 说明渐进披露机制；所查官方资料不足以证明它采用向量模型或重排算法。该配置属于企业版 |
| FastMCP Search Transform | Regex 或 BM25；搜索后返回完整工具定义，另有 `call_tool` 代理。默认最多 5 个，可配置 | 最适合直接对照可审查的搜索实现；无需猜测检索算法 |
| AWS AgentCore Gateway | 启用 SEMANTIC 后通过 `x_amz_bedrock_agentcore_search(query)` 按自然语言发现相关工具 | 可以参照功能契约，但公开页面没有提供可照搬的底层排序算法 |

官方资料：

- [Bifrost Code Mode](https://docs.getbifrost.ai/mcp/code-mode)
- [Solo MCP progressive disclosure](https://www.solo.io/blog/mcp-progressive-disclosure)
- [FastMCP Tool Search](https://gofastmcp.com/servers/transforms/tool-search)
- [AWS semantic tool search](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/gateway-using-mcp-semantic-search.html)

## FastMCP 源码核对

固定版本：`ffccd325f99b44626ddca0e86681f599dd462bb5`。

- [`base.py`](https://github.com/PrefectHQ/fastmcp/blob/ffccd325f99b44626ddca0e86681f599dd462bb5/fastmcp_slim/fastmcp/server/transforms/search/base.py)：`_extract_searchable_text` 拼接工具名、说明、顶层参数名和参数说明。
- [`bm25.py`](https://github.com/PrefectHQ/fastmcp/blob/ffccd325f99b44626ddca0e86681f599dd462bb5/fastmcp_slim/fastmcp/server/transforms/search/bm25.py)：Unicode NFKC/casefold 后分词；BM25 Okapi，k1=1.5、b=0.75；仅返回正分数的前 max_results 个，默认 5。
- 可检索文本的目录哈希变化时，惰性重建内存索引。不是每次都重新构造统计量。
- 搜索先经过当前可见工具管线，调用仍走正常认证与执行管线。
- 没有硬编码中英文翻译表，也没有“不确定就扩大一倍”的逻辑。词面 BM25 本身无法保证跨语言匹配。
- 官方另有实验性 Jev 策略：候选粗筛后结合完整描述、参数细读，并可拒绝不适用的工具。它需要外部服务，不应误说成普通 BM25 的内置能力。

Bifrost 也核对了[固定版本的目录实现](https://github.com/maximhq/bifrost/blob/fe3c54082939ecc54a77083b5eab255daf06ecb5/core/mcp/codemode/starlark/listfiles.go)：对外提供虚拟文件树，而不是自然语言相关度结果。

## 调研时的项目差距（现已实施基础修正）

以下来自本地代码审查，不是供应商能力声明：

1. 当前已有 BM25 风格词面分数、向量余弦、RRF 融合；这套组合不能声称是复制 Bifrost 或 agentgateway。
2. 搜索文档只取了参数名称，遗漏参数说明；可检索正文又整体截断到 2400 字，长说明的有效信息可能丢失。
3. 当前不确定判断使用 RRF 名次分数的相邻比例，再扩大候选数量。该分数不等于置信度；名次接近也不直接代表工具不适用。
4. UI 折叠到前 5 个没有改变 MCP 实际返回的候选数量，不能当作解决上下文开销。
5. 刚才为“属性→props”等查询补的固定词表及偏向词面的并列排序规则已撤回。单个查询变好，不等于通用检索质量提高。

## 实施依据与进度

- 以 FastMCP 的可检索字段、目录哈希与严格 top-K 作为基础对照；先补参数说明，区分完整索引文本与简短返回摘要。
- 保留现有三个元工具契约以兼容客户端，不因为其他项目用两个工具就强行更换接口。这是本项目的兼容性判断。
- 将词面与多语言语义检索明确分开评测；中文查询、英文定义应验证所配 embedding 模型的实际跨语言召回能力，而不是补固定翻译表。
- 如需细分近似工具，先建立真实评测集，再决定是否接入可配置重排器。Jev 可作为两阶段设计参考，不默认绑定该厂商，也不照抄其概率阈值。
- 至少覆盖：精确工具名、参数名、中文对英文、相似工具区分、完全无关查询、停用/越权工具；记录首位命中、Recall@K、空结果与延迟。现有 Nuxt UI 例子只是一条样例，不能代表整体效果。


## 2026-10-31 实施结果

- 已实现参数说明与完整索引文本、按可见目录哈希的 BM25 缓存、严格 top-K；移除 RRF 分数比例置信判断及自动扩容。
- BM25 的 k1=1.5、b=0.75 参照 FastMCP；保留本项目的中文 bigram 与现有三个元工具契约。Unicode NFKC 归一化使用现有 x/text 依赖。
- 已保留可选语义召回和 RRF 融合，并提供独立测试策略。它们属于本项目既有实现，不能称为 Bifrost 的搜索算法。
- 已实现可选“模型复核”：参考候选细读设计，使用配置的 OpenAI 兼容生成模型，仅从最多 3×limit 的当前可见候选中选择和排序，可返回空结果；参数与说明分别限长供细读。它不是 Jev 模型，也不输出或照抄 Jev 的概率阈值。
- 复核默认关闭，需要单独开启；失败返回基础候选并提示。测试开关只影响当前请求。最终 MCP 返回仍不超过 limit；复核不执行工具、不生成/发布元数据。
- 验收结果和完整可复现数据见 [评测报告](evaluations/tool-search-results.md)。实际新索引已更新至 25/25。

## 复核延迟优化

模型只返回候选整数编号，服务端仍验证编号范围与重复项，再映射到当前真实工具名。校验成功的复核（包括空集合）缓存五分钟，最多保留 128 项。缓存键包含入口、原查询、完整可见目录的工具定义指纹、可检索文本、当前候选及顺序和模型配置版本；定义、范围或配置变化会失效，不缓存失败结果，也不作语义近似缓存。首次仍需模型请求，复用复核后仍需完成原有查询向量化。


## 思考模式与输出预算修正

2026-10-31 排查“使用正确的icon”时，实际服务返回 finish_reason=length、最终 content 为空、512 个 completion token 全用于 reasoning。此前将短答案等同于少量总输出预算不适用于思考模型。

- 参考 [DeepSeek 官方思考模式文档](https://api-docs.deepseek.com/guides/thinking_mode/)，新增独立复核思考配置：服务默认、开启、关闭。仅明确选择开启/关闭时发送 thinking 参数，保持其他服务的兼容性。
- 当前已验证服务支持关闭思考，并已对复核配置为 disabled；不影响元数据草稿生成的思考设置。
- 关闭思考时使用 512 token；服务默认/开启时预留 4096 token。收到 length 时拒绝信任截断结果，给出明确提示，而不是笼统 JSON 格式错误；不缓存失败。
- UI 使用非空 default 哨兵映射空配置，避免原生 Select 禁止空选项的运行时错误。
