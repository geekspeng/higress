# ai-proxy 请求体 / 响应体缓冲判定梳理

> 分支：`feat/ai-proxy-buffering-minimization`
> 代码状态：提交 `a7ec45a3`（外部模式，cherry-pick 自 `feat/ai-proxy` 的 `a52259ec`，非本分支原创）+ `e092dae6`（缓冲最小化 + provider 缓冲判定补齐 + 测试与文档，squash 合入；原 `1495611e`、`18ce33f4` 与文档提交已并入）+ 工作树未提交后续优化（§1.4：移除 `RequestBodyNeedChecker`，内联 `providerNeedsRequestBody`；§1.5：移除 `ResponseBodyNeedChecker`，内联 `providerNeedsResponseBody`）。
> 文中 `file:line` 为 2026-12-23 工作树快照（含 §1.4 / §1.5 未提交改动）的行号，代码演进后以符号名为准；§1.2 / §1.3 叙述以 `e092dae6` 提交时状态为准。
> 优化前的基线分析见 [wasm-memory-and-buffering-analysis.md](./wasm-memory-and-buffering-analysis.md)。
> 面向测试的手动验证步骤见 [ai-proxy-body-buffering-manual-test.md](./ai-proxy-body-buffering-manual-test.md)。

## 1. 改动总览

### 1.1 两个提交

| 提交 | 范围 | 内容 |
|---|---|---|
| `a7ec45a3` | 6 文件，553+/8− | ai-proxy 外部模式（external mode），**cherry-pick 自 `feat/ai-proxy` 的 `a52259ec`**（原作者 wangpei，2026-12-11；非本分支原创）：按原协议转发、清理发往上游的入站认证头、注入上游凭证、已识别但未配置的接口返回 404。该模式最初依赖请求体回调执行入站头清理与上游凭证注入，因此曾是缓冲判定的一个强制输入；后续改为在请求头阶段完成，不再强制缓冲请求体 |
| `e092dae6` | 64 文件，3397+/158− | perf(ai-proxy)：跳过不必要的缓冲 + 消除多余的 body 拷贝（squash 提交，62 个 ai-proxy 插件文件 + 两篇 docs 文档）。涵盖 §1.2 的判定集中化 / 零拷贝优化 / 可观测与配置，§1.3 的 33 个 provider `NeedsRequestBody` 补齐、`RequestBodyHandler` 判定收敛、`NeedsClaudeResponseConversion` 抽取，以及 wasm host 端到端测试、过判注释与文档。拆分前的 `1495611e`（40 文件，2035+/129−）与 `18ce33f4`（42 文件，1376+/45−）已并入本提交 |

> `a7ec45a3` 来源核对：与 `feat/ai-proxy` `a52259ec` 的 561 行增删行逐行一致；3 个新文件（`provider/external.go`、`provider/external_test.go`、`test/external.go`）字节级相同；`main.go` / `main_test.go` / `provider.go` 仅差基线分支不同带来的上下文与行号偏移。`e092dae6` 未改动外部模式逻辑（`external.go` 自 `a7ec45a3` 起零 diff；`main.go` 外部模式代码块仅行号位移），后续优化将外部模式的凭证清理/注入前移到请求头阶段，并移除了 `body_policy.go` 的 `IsExternalMode()` 缓冲 gate。正确性验证：单测 `go test -count=1 -run TestExternalMode ./...` 通过；129 实机（`e092dae6` 构建）外部模式用例全部符合设计（见手动验证手册 §3.E）。

### 1.2 `e092dae6` 的三类改动

**① 判定集中化**

- 新增 `provider/body_policy.go`：可选接口 `RequestBodyNeedChecker`（body_policy.go:24，**§1.4 已移除，规则内联为 `providerNeedsRequestBody`**）/ `ResponseBodyNeedChecker`（31→24，**§1.5 已移除，规则内联为 `providerNeedsResponseBody`**），判定函数 `RequestBodyRequired`（40→33→26）/ `ResponseBodyRequired`（85→129→118），以及 SSE 判定 `IsSSEResponse()`（78→105→94）。（行号为 `e092dae6` 时 → §1.4 后 → §1.5 后工作树快照）`ResponseBodyRequired` 自包含：函数内部经 `IsSSEResponse()` 读响应头判定 SSE，不再接收 isSSE 入参；main.go 侧仅在判定为 true 后再用 `provider.IsSSEResponse()` 区分流式与整段缓冲。
- 请求 header 回调原来是「无条件 `HeaderStopIteration` 缓冲请求体」，现在改为 `needRequestBody := hasRequestBody && providerConfig.RequestBodyRequired(...)`（main.go:317-318），false 时 `DontReadRequestBody()` + `ActionContinue`（main.go:356-357）。provider 是否实现 `RequestBodyHandler` 的判定已收敛到 `RequestBodyRequired` 第一行（body_policy.go:41-43，先于所有 gate——coze 这类没有 `OnRequestBody` 的 provider 永不缓冲，见 §1.3）。
- 响应 header 回调原来是非 SSE 一律全量缓冲（旧 `checkStream`），现在由 `ResponseBodyRequired(...)`（main.go:527）决定：false 时 `DontReadResponseBody()` 透传（main.go:539）；true 时再经 `provider.IsSSEResponse()`（main.go:528）区分流式（只 `ActionContinue`）与整段缓冲。

**② 消除多余拷贝**

- `convertDeveloperRoleToSystem`（provider.go:1157）：改为 `unsafe.String` 零拷贝视图读 `messages`，仅当 `role == "developer"` 时才 `sjson.SetBytes` 逐条改写（修 46MiB 请求体三份拷贝的问题）。
- `defaultTransformRequestBody`（provider.go:1518）：`mappedModel == model` 时直接返回原切片（1540-1542）；multipart 分支同理（1561-1563）。
- `ReplaceByCustomSettings`（custom_setting.go）：无 `customSettings` 直接返回原切片；有配置时走 gjson/sjson 的 `[]byte` 链，不再转 string。
- `normalizeOpenAiRequestBody`（main.go:834）：流式请求缺失 `stream_options` 或 `include_usage` 时直接 `sjson.SetBytes` 补齐，不做 host-buffer 延迟插入。
- 日志只打印 body 长度而非内容（main.go:461、`request_helper.go`、`retry.go` 的 `truncateBodyForLog`）。

**③ 可观测与配置**

- 新增 provider 配置 `maxRequestBodyBytes`（provider.go:540）/ `maxResponseBodyBytes`（543），从 JSON 读取（822-823），getter 在 970 / 974；值为 0 时沿用默认 `defaultMaxBodyBytes = 100MiB`（main.go:31）。
- 请求体超限（且确实需要缓冲）→ 413 `request_payload_too_large`（main.go:323-332）；非 SSE 响应缓冲上限 `SetResponseBodyBufferLimit`（main.go:536）；上游错误响应体日志专用 `errorResponseBodyBufferLimit = 64KiB`（main.go:32、505）。
- `ReleaseRetryRequestBody`（body_policy.go:177→264）：2xx 响应时（main.go:516）释放 retryOnFailure 保存的请求体副本，避免随 ctx 驻留到流结束。
- README / README_EN 补充两个新配置项说明；新增 `docs/developers/wasm-memory-and-buffering-analysis.md`（优化前基线分析）。

### 1.3 provider 判定补齐（原独立提交 `18ce33f4`，已并入 `e092dae6`）

squash 前该提交共 42 文件变更（1376+/45−）：41 个 ai-proxy 文件 + 新增本文档。并入 `e092dae6` 后整个提交为 64 文件（3397+/158−）= 62 个 ai-proxy 插件文件 + 本文档与 `wasm-memory-and-buffering-analysis.md`（工作树中另有两个与 ai-proxy 无关的 dirty 子模块 `envoy/envoy`、`istio/istio`，不在提交内）：

- **33 个 provider 补了 `NeedsRequestBody`**（加上先已加入的 openai / generic，一共 35 个）：主体是标准形态 `!isSupportedAPI(apiName) → true；否则 !IsOriginal()`，例外集中在 §3.1 的表中。（**注：§1.4 的未提交优化已删除全部 35 个 `NeedsRequestBody` 与 `RequestBodyNeedChecker` 接口**；本节为 `e092dae6` 提交时的实现，现行规则见 §1.4 / §3.1。）
- **3 个例外**：bedrock 未实现 checker（SigV4 签名必须读 body，走保守默认 true）；kling 未实现 checker（original 模式在 `OnRequestHeaders` 里自行 `DontReadRequestBody`）；coze 没有 `OnRequestBody`（永不缓冲）。
- **qwen 判定迁移**：删除 `OnRequestHeaders` 里手写的 `if protocol == original { ctx.DontReadRequestBody() }`，改由 checker（qwen.go:182）表达。语义等价，但 checker 只在没有主流程 gate 命中时才被咨询，customSettings 等 gate 仍会强制缓冲。
- **抽取 `NeedsClaudeResponseConversion(ctx)`**（body_policy.go:16）：替换 main.go、provider.go:1310、claude.go、bedrock.go 中散落的 `ctx.GetContext("needClaudeResponseConversion")` 字符串取值。
- **`RequestBodyHandler` 判定收敛**：`ProviderConfig.RequestBodyRequired` 第一行加入 `p.(RequestBodyHandler)` 断言（body_policy.go:41-43，先于所有 gate），main.go 里删除 `hasRequestBodyHandler`，判定式简化为 `needRequestBody := hasRequestBody && providerConfig.RequestBodyRequired(...)`（main.go:317-318）。语义等价：coze（唯一没有 `OnRequestBody` 的 provider）仍在所有 gate 之前短路为 false；`onHttpRequestBody` 里的 `RequestBodyHandler` 断言（main.go:438）保留作为分发保护。`body_policy_test.go` 的 `stubRequestBodyNeedChecker` 补了 `OnRequestBody`、新增 `stubRequestBodyHandler` 桩与 coze 子用例（全 gate 置位时 coze 仍不缓冲）。
- **测试**：`body_policy_test.go` 新增 `standard_guarded_providers` 表驱动用例（25 个 provider）及 qwen / dify / hunyuan / minimax / vertex / claude+ollama+azure / bedrock 等行；`test/body_buffering.go` 新增 wasm host 端到端判定用例：qwen original（及 +customSettings）跳过/强制缓冲，vllm 请求侧 4 个（original 跳过、+customSettings 强制缓冲、OpenAI 协议 gate 6 强制缓冲、+disableStreamUsageStats 落到 checker）与响应侧 1 个（非 SSE 响应逐字节透传），coze（无 `OnRequestBody`，gate 0 先于 gate 6 短路）1 个，主流程 gate 3 个（generic 走 `/v1/messages` 触发 Claude 转换标记、retryOnFailure、firstByteTimeout），以及 `standard_providers_original_skip_request_body_buffering` 表驱动用例（24 个 provider，original 协议 chat 接口均跳过缓冲）；外部模式由 `test/external.go`（`TestExternalMode`）覆盖：请求头阶段完成凭证清理/注入并直接返回 `ActionContinue`，不再强制 `HeaderStopIteration`；关闭 externalMode 时保持原生行为。
- **过判注释与文档**：`firstByteTimeoutNeedsBody` / `streamUsageNormalizationApplies`（body_policy.go）及 main.go 对应调用处标注已知保守过判（见 §4.1）；新增本文档 `docs/developers/ai-proxy-body-buffering-decision.md`。

### 1.4 工作树后续优化（未提交）：移除 `RequestBodyNeedChecker`，内联 `providerNeedsRequestBody`

在 `e092dae6` 之上的工作树改动（未提交）：

- **删除 `RequestBodyNeedChecker` 接口与全部 35 个 `NeedsRequestBody` 方法**（openai、generic + 33 个 provider；bedrock / kling / coze 本就未实现）。原「provider 各自实现 checker」改为 `ProviderConfig.providerNeedsRequestBody(apiName)`（body_policy.go:79-99→68-88）按 `c.typ` 分派的 switch：
  - 默认 `!IsOriginal()`：ai360、azure、baichuan、baidu、claude、cloudflare、cohere、deepl、deepseek、dify、doubao、fireworks、galadriel、gemini、github、grok、groq、longcat、mistral、moonshot、ollama、openrouter、qwen、spark、stepfun、together_ai、triton、vllm、yi、zhipuai（30 个）；
  - 例外：openai `!IsOriginal() && needToProcessRequestBody(apiName)`（provider.go:1588）；generic 恒 false；hunyuan `len(hunyuanAuthId) != 0 || len(hunyuanAuthKey) != 0`（原生 TC3 签名读 body，兼容模式不读，两种协议都按凭据判定）；minimax Pro 恒 true；vertex `ApiNameVertexRaw` 恒 true；bedrock 恒 true（SigV4）；kling 走默认 `!IsOriginal()`（original 模式的 `klingProvider` 未实现 `RequestBodyHandler`，仍由 gate 0 短路）；coze 由 gate 0 短路。
- **相对 `e092dae6` 的行为差异**（均为「不再缓冲 → 上游纯透传」方向）：
  1. original 协议 + 不支持的 apiName：旧 checker 一律返回 true 以保留 `OnRequestBody` 的 `errUnsupportedApiName` 500 路径；现 tail 按 `!IsOriginal()` 判 false，直接透传（标准型 provider、qwen、dify 非 chat、minimax V2、vertex 同此）；
  2. hunyuan 兼容模式（未配置 `hunyuanAuthId` / `hunyuanAuthKey`）：任意 apiName、任意协议均判 false（此前不支持的 apiName 仍缓冲后 500）。
  - 其余组合等价（minimax Pro、vertex VertexRaw、bedrock、openai 白名单、generic 与旧 checker / 保守默认一致；dify 非 chat 非 original 仍缓冲保留 500 路径）。
  - 测试同步：`test/minimax.go`「minimax v2 basePath removePrefix with original protocol」与 `test/galadriel.go`「galadriel get api name unknown」（均为 original + 不支持的 apiName）断言由 `HeaderStopIteration` 改为 `ActionContinue`。
- **测试重构**：`body_policy_test.go` 删除 `stubRequestBodyNeedChecker` / `stubRequestBodyHandler` 桩；`TestRequestBodyRequired_gates` 改用 generic 配置基线（`providerNeedsRequestBody` 恒 false，证明 true 确由 gate 产生），stream usage 两条改用 hunyuan（无凭证）配置；`TestRequestBodyRequired_defaults` 改为 bedrock 双协议始终缓冲；原 `TestNeedsRequestBody` 重写为 `TestRequestBodyRequired_providerRules`（经 `RequestBodyRequired` 整链路），含 30 个标准型 provider 表驱动（original 对 chat 与 Files 均跳过、non-original 缓冲 chat）及 openai / generic / hunyuan / minimax / vertex / bedrock / qwen / deepseek 行。
- **未改动**：主流程 gate 1-6、响应侧 `ResponseBodyRequired` / `ResponseBodyNeedChecker` 及 13 个响应侧 checker、`ReleaseRetryRequestBody`（响应侧随后在 §1.5 一并集中化）。§1.2 / §1.3 中涉及 `RequestBodyNeedChecker` 的行号与描述以本节和 §2.2 / §3.1 为准。

### 1.5 工作树后续优化（未提交）：移除 `ResponseBodyNeedChecker`，内联 `providerNeedsResponseBody`

与 §1.4 对称的响应侧集中化（同样在工作树未提交）：

- **删除 `ResponseBodyNeedChecker` 接口与 13 个 `NeedsResponseBody` 方法**（bedrock、claude、deepl、dify、gemini、hunyuan、kling 的 `klingOpenAIProvider`、minimax、qwen、spark、triton、vertex、vllm）。`ResponseBodyRequired` 非 SSE 分支改为「接口断言 + 集中判定」两步（body_policy.go:137-142）：
  - 先做 `p.(TransformResponseBodyHandler)` 普通 Go 接口断言（零反射，与 `onHttpResponseBody` / retry 的调用门一致），回答「`TransformResponseBody` 会不会被调用」；未实现该回调的 provider 直接 `return false`（原「无 checker → true 保守默认」分支一并移除）。
  - **实现了 ≠ 需要缓冲**（vllm 的 `TransformResponseBody` 是 no-op）：断言成立后再由 `ProviderConfig.providerNeedsResponseBody(ctx, apiName)`（body_policy.go:166-202）按 `c.typ` 分派，规则逐项对齐原 checker（见 §3.2）。
- **相对 checker 实现的行为差异**（均为「不再缓冲 → 上游纯透传」方向，与 §1.4 请求侧口径对齐）：
  1. qwen 非兼容模式 + 不支持的 apiName（如 `ApiNameVideos`）：旧 checker `!isSupportedAPI → true` 保守缓冲以保留 `TransformResponseBody` 的 `errUnsupportedApiName` 响应错误路径；现判 false 直接透传（`errUnsupportedApiName` 响应错误路径随之移除，与 §1.4 请求侧第 1 条一致）；
  2. bedrock 未覆盖的 apiName（如 `ApiNameModels`）：旧 checker `default → true` 保守缓冲；现判 false 直接透传（同样不再保留 `errUnsupportedApiName` 响应错误路径）。
  - 其余组合等价（vllm、gemini、hunyuan、kling、vertex、qwen 支持的 chat / embeddings、bedrock 的 chat / image generation、默认 chat-only 六家均与原 checker 一致）。
- **测试重构**：`body_policy_test.go` 删除 `stubResponseBodyNeedChecker` 桩，`stubTransformOnlyProvider` 改为只实现 `TransformResponseBody`，新增 `stubNoResponseCallbackProvider`（无任何响应回调）；原 `TestResponseBodyRequired_checkerRules` 重写为 `TestResponseBodyRequired_providerRules`——`verdict` 直接调 `providerNeedsResponseBody`，逐 provider 子用例覆盖 vllm / default chat-only 六家表驱动 / gemini / hunyuan / qwen / kling / vertex markers / bedrock（qwen `ApiNameVideos` 与 bedrock `ApiNameModels` 断言由 true 翻转为 false），另含 `response_body_required_interface_gate`（断言门 + 集中判定：`ProviderConfig{}` + `stubTransformOnlyProvider` → true；`typ=vllm` → false；`stubNoResponseCallbackProvider` → false）与 `response_body_required_provider_rows`（vllm / deepl 整链路抽查）。`test/body_buffering.go` vllm 用例注释同步改为 `providerNeedsResponseBody` 口径。
- **未改动**：响应侧公式第 1-3 条（Claude 转换、SSE 流式 handler、`ShouldPromoteThinkingOnEmpty`）、main.go 响应侧调用点、`DefaultTransformResponseHeaders` / minimax 的 header 阶段 opt-out。§3.2 的结尾说明与 handler 分布对照继续有效。

## 2. 主框架：如何判断是否需要缓冲

### 2.1 底座：wasm-go wrapper 的标志语义

`github.com/higress-group/wasm-go@v1.2.1` 的 `pkg/wrapper/plugin_wrapper.go`：`NewHttpContext` 按注册的回调预设标志。ai-proxy 注册了 `ProcessRequestHeaders` / `ProcessRequestBody` / `ProcessResponseHeaders` / `ProcessStreamingResponseBody` / `ProcessResponseBody`（main.go:114-118），因此 `needRequestBody=true`、`needResponseBody=true`、`streamingResponseBody=true`、`streamingRequestBody=false`。

插件可改的开关：

| 调用 | 效果 |
|---|---|
| `DontReadRequestBody()` | `needRequestBody = false` |
| `DontReadResponseBody()` | `needResponseBody = false` |
| `BufferResponseBody()` | 只把 `streamingResponseBody = false`；**不会把已经 `DontReadResponseBody` 的 `needResponseBody` 翻回 true** |
| `BufferRequestBody()` | 只把 `streamingRequestBody = false` |

wrapper 还会自动 opt-out：binary body（`IsBinaryRequestBody()`，请求/响应各自）与 websocket 请求会置 `needRequestBody` / `needResponseBody = false`；CONNECT、`Expect: 100-continue`、`Upgrade` 请求走 `requiresRequestHandshake()`，不触发 header hold。

header 回调返回后（wrapper 约 1116-1136 行）：

```go
if action == types.ActionContinue && !endOfStream && ctx.shouldBufferRequestBody() &&
    !ctx.requiresRequestHandshake() {
    return types.HeaderStopIteration
}
// shouldBufferRequestBody() = onHttpRequestBody != nil &&
//     (requireRequestBody || (needRequestBody && !streamingRequestBody))
```

- 请求 data 阶段：`if !ctx.needRequestBody { return ActionContinue }`（不取 body）；否则按 streaming / 整段缓冲分发。
- 响应 data 阶段：`if !ctx.needResponseBody { return ActionContinue }`；`streamingResponseBody` 为 true 时逐 chunk 调 `onStreamingResponseBody`，否则收齐后调 `onHttpResponseBody`。

所以本插件里的「是否缓冲」最终等价于：**在 header 回调里让 `needRequestBody` / `needResponseBody` 保持 true（请求侧返回 `HeaderStopIteration`，响应侧调用 `BufferResponseBody()`）还是调用 `DontRead*` 关掉它**。provider 在 header 阶段自己 `DontRead*` 的 opt-out 会压过主流程随后的决定。

### 2.2 请求方向

入口 `onHttpRequestHeader`（main.go:227）。核心判定在 main.go:308-318：

```go
hasRequestBody := ctx.HasRequestBody()
needRequestBody := hasRequestBody &&
    providerConfig.RequestBodyRequired(ctx, activeProvider, apiName)
```

`ctx.HasRequestBody()` 在外层（无 body 的请求直接不缓冲）；provider 是否实现 `RequestBodyHandler` 的判定在 `RequestBodyRequired` 第一行（body_policy.go:34-36→27-29）——先于下表所有 gate，coze 以及 kling 的 original 模式（`klingProvider` 没有 `OnRequestBody`）永不缓冲。

`RequestBodyRequired(ctx, p, apiName)`（body_policy.go）按固定顺序短路：第 0 条是 provider 可消费性；原 gate 1（外部模式）已移除，剩余 5 条主流程强制需要（编号保留原 2-6），全部未命中时落到 provider 级判定 `providerNeedsRequestBody(apiName)`（§1.4）：

| # | Gate | 条件 | 为什么必须缓冲 |
|---|---|---|---|
| 0 | provider 可消费 | `p.(RequestBodyHandler)` 不成立 → **false**（body_policy.go:34-36→27-29） | 请求体阶段没有回调消费 body（coze；kling 的 original 模式），先于一切 gate |
| 1 | 外部模式（已移除） | 不再作为缓冲 gate | 外部模式改为在请求头阶段完成入站凭证清理与上游凭证注入，不再依赖请求体阶段回调；openai / generic 等 original 协议 provider 由 provider 级判定返回 false |
| 2 | Claude 转换 | `NeedsClaudeResponseConversion(ctx)` | `/v1/messages` 改写成 `/v1/chat/completions` 时要读原文并整段转 OpenAI 格式 |
| 3 | customSettings | `HasCustomSettings()` | `ReplaceByCustomSettings` 可能改任意 JSON |
| 4 | retryOnFailure | `IsRetryOnFailureEnabled()` | 要留副本做失败重试重放 |
| 5 | firstByteTimeout | `firstByteTimeoutNeedsBody(apiName)`（body_policy.go:166-183→214-231）：`firstByteTimeout != 0` 且 apiName ∈ Completion / ChatCompletion / ImageGeneration / ImageEdit / Responses / QwenAsyncAIGC / AnthropicMessages / AnthropicComplete / GeminiStreamGenerateContent | 超时挂在 `handleRequestBody` 的 `isStreamingAPI(apiName, body)` 上，需读 body 里的 `stream` |
| 6 | stream usage 归一化 | `streamUsageNormalizationApplies(apiName)`（body_policy.go:194-202→242-250）：OpenAI 协议（`protocol == "openai"`） && !generic && apiName ∈ {ChatCompletion, Completion} && `!IsStreamUsageStatsDisabled()` | 可能要补 `stream_options.include_usage` |
| 7 | provider 级 | `providerNeedsRequestBody(apiName)`（body_policy.go:79-99→68-88，§1.4）：按 `typ` 的 switch——默认 `!IsOriginal()`；openai 走 `needToProcessRequestBody` 白名单、generic false、hunyuan 按凭证、minimax Pro / vertex VertexRaw / bedrock 恒 true | 该 provider 自身是否真的会读/改 body（规则明细见 §3.1） |

判定之后：

- `needRequestBody && Content-Length > reqLimit` → 413 `request_payload_too_large`（main.go:323-332）。reqLimit = `maxRequestBodyBytes` 或默认 100MiB。
- 调 `handler.OnRequestHeaders(ctx, apiName)`（main.go:334-348）；provider 可在此再 `DontReadRequestBody` 收窄（kling original 模式）。
- `needRequestBody` → 删 `Content-Length`、`SetRequestBodyBufferLimit(reqLimit)`、返回 `HeaderStopIteration`（main.go:350-355）；否则 `DontReadRequestBody()` + `ActionContinue`（356-357）。

**请求体阶段**（`onHttpRequestBody`，main.go:397-471）：

1. 重复顶层 `"model"` 成员检查 → 400（main.go:413-426，原有逻辑）；
2. 非外部模式 `defer saveContextsToHeaders(ctx)`（main.go 请求体阶段）；外部模式已在请求头阶段完成凭证清理/注入，请求体阶段无外部模式专属处理；
3. provider 实现 `RequestBodyHandler` 才进入：retry 开启 → 存 `CtxRequestBody`（442-444）；`ReplaceByCustomSettings`（445）；
4. OpenAI 协议 && !generic && apiName ∈ {ChatCompletion, Completion} → `normalizeOpenAiRequestBody(newBody, disableStreamUsageStats)`（452）；
5. `handler.OnRequestBody(ctx, apiName, body)`（463）。

`normalizeOpenAiRequestBody`（main.go:834）：禁用统计 → 原样；非流式 → 原样；`stream_options` 整块缺失或缺少 `include_usage` → `sjson.SetBytes` 补齐；`stream_options` 已含 `include_usage`（含显式 false）→ 原样。

> 注意：Gate 6 对所有 OpenAI 协议、非 generic 的 ChatCompletion / Completion 一律命中，因此**这些接口即使 `stream: false` 也仍会缓冲请求体**（header 阶段看不到 `stream`）。能跳过请求体缓冲的典型场景：original 协议的 provider、generic 且无 customSettings、以及 `needToProcessRequestBody` 返回 false 的 API（Files / Batches / Models 等，仅 openai）。

### 2.3 响应方向

入口 `onHttpResponseHeaders`（main.go:473-541）：

1. 响应非来自 upstream（`!wrapper.IsResponseFromUpstream()`）→ `DontReadResponseBody`（474-478）；provider 为空 → 同样（482-486）。
2. `:status != "200"` → `OnRequestFailed`；若动作是 `ActionContinue`、开启 `GetLogUpstreamErrorResponseBody` 且状态需记录 → 设 `ctxUpstreamErrorResponseStatus` + `ctx.BufferResponseBody()` + 上限 64KiB（main.go:503-505）；否则 `DontReadResponseBody`（508）。→ 4xx/5xx 的响应体只在显式开启日志时缓冲。
3. 200 → `ResetApiTokenRequestFailureCount`（514）→ **`ReleaseRetryRequestBody(ctx)`（516）** → `TransformResponseHeaders` 或 `DefaultTransformResponseHeaders`（520-524）→ `util.ReplaceResponseHeaders`（525）。
   - `DefaultTransformResponseHeaders`（provider.go:1568）：`protocol original` → `DontReadResponseBody()`；否则删 `Content-Length`。
   - 只有 bedrock / minimax / vllm 自己实现了 `TransformResponseHeaders`，其余 provider 走默认。
4. `ResponseBodyRequired(ctx, activeProvider, apiName)`（527-541）自包含判定：SSE 在函数内由 `IsSSEResponse()`（body_policy.go:78→94，内容类型前缀 text/event-stream）判定，main.go 不再单独解析 Content-Type。
   - true 且 `provider.IsSSEResponse()`（main.go:528）→ 只 `ActionContinue`（保持 wrapper 逐 chunk 流式，不整包缓冲）；
   - true 且非 SSE → `ctx.BufferResponseBody()` + `SetResponseBodyBufferLimit(maxResponseBodyBytes or 100MiB)`（531-536）+ `ActionContinue`（wrapper 收齐后调 `onHttpResponseBody`）；
   - false → `ctx.DontReadResponseBody()` + `ActionContinue`（539-540，逐字节透传）。

`ResponseBodyRequired` 公式（body_policy.go:85-106→118-143）：

| 顺序 | 条件 | 结果 |
|---|---|---|
| 1 | `NeedsClaudeResponseConversion(ctx)` | true |
| 2 | `isSSE && hasStreamingHandler(p)` | true |
| 3 | `ShouldPromoteThinkingOnEmpty(apiName)`（`promoteThinkingOnEmpty && protocol=openai && apiName=ChatCompletion`） | true |
| 4 | 非 SSE && `p.(TransformResponseBodyHandler)` 断言成立 | `c.providerNeedsResponseBody(ctx, apiName)`（按 `typ` 分派，§1.5 / §3.2） |
| 5 | 其余（含未实现 `TransformResponseBody`） | false |

`hasStreamingHandler`（body_policy.go:158→254-260）= 实现 `StreamingResponseBodyHandler` 或 `StreamingEventHandler`。`ShouldPromoteThinkingOnEmpty(apiName)` 仅对 OpenAI 协议的 ChatCompletion 返回 true，不要求 provider 实现 response handler；`hasResponseHandler` 已随旧门控移除。第 4 条的 `p.(TransformResponseBodyHandler)` 接口断言只是「`TransformResponseBody` 会不会被调用」的调用门（与 `onHttpResponseBody` / retry 的调用门一致，零反射），真正的判定结果是 `providerNeedsResponseBody(ctx, apiName)`（§1.5）：实现了回调也不一定需要缓冲（vllm 的 `TransformResponseBody` 是 no-op，恒 false）。

响应体阶段：

- `onHttpResponseBody`（main.go:645）：`TransformResponseBody` → `promoteThinkingOnEmpty`（仅 `ShouldPromoteThinkingOnEmpty(apiName)` 为 true 时）→ `convertResponseBodyToClaude` → `ReplaceResponseBody`。
- `onStreamingResponseBody`（main.go:536）：`StreamingResponseBodyHandler` → `StreamingEventHandler` → 否则仅 Claude 转换 / promote 逻辑；promote 同样只对 OpenAI 协议的 ChatCompletion 生效。

即使判定为需要缓冲，只要非 SSE 路径上没有任何 handler 真正改体，输出仍与原文逐字节一致（旧行为如此）；新判定让这类路径直接不缓冲。

## 3. 各 provider 的判定

### 3.1 请求侧 `providerNeedsRequestBody`

`RequestBodyRequired` 的主流程 gate 1-6 全部未命中时，落到 `providerNeedsRequestBody(apiName)`（body_policy.go:79-99→68-88，§1.4）。历史实现（`e092dae6`：35 个 provider 各自实现 `RequestBodyNeedChecker.NeedsRequestBody`）见 §1.3；现内联为按配置 `typ` 分派的 switch。

**默认形态**：`!IsOriginal()`（original 协议纯透传，非 original 缓冲；不再区分 supported / 不支持的 apiName——original 下不支持的 apiName 直接透传上游，不再走 `OnRequestBody` 的 `errUnsupportedApiName` 错误路径，见 §1.4 行为差异）。

适用：ai360、azure、baichuan、baidu、claude、cloudflare、cohere、deepl、deepseek、dify、doubao、fireworks、galadriel、gemini、github、grok、groq、longcat、mistral、moonshot、ollama、openrouter、qwen、spark、stepfun、together_ai、triton、vllm、yi、zhipuai（30 个；其中 dify 非 chat 在 non-original 下仍缓冲以保留 `errUnsupportedApiName` 路径，original 下不再缓冲）。

| Provider | 规则 | 说明 |
|---|---|---|
| openai | `!IsOriginal() && needToProcessRequestBody(apiName)` | `needToProcessRequestBody`（provider.go:1588）为 true 的 API：ChatCompletion、Videos、VideoRemix、Completion、Embeddings、ImageGeneration、ImageEdit、ImageVariation、AudioSpeech、FineTuningJobs、Responses、GeminiGenerateContent、GeminiStreamGenerateContent、AnthropicMessages、AnthropicCountTokens；Files、Batches、Models、AudioTranscriptions、AudioTranslations 等为 false |
| generic | 永远 false | `OnRequestBody` 只是原样写回，自身从不读改 body；只有主流程 gate 才会让它缓冲 |
| hunyuan | `len(hunyuanAuthId) != 0 \|\| len(hunyuanAuthKey) != 0` | 原生 API 两种协议下都要读 body 算 TC3 签名；兼容模式（无凭证）`OnRequestBody` 不读 body 早退，任意 apiName / 协议均跳过 |
| minimax | Pro → true；否则默认 | Pro 模式任何协议都重写 body；V2 模式 original 纯透传 |
| vertex | `ApiNameVertexRaw` → true；否则默认 | VertexRaw 在 `OnRequestBody` 里置 marker 并处理 Express API Key / OAuth token |
| bedrock | 永远 true | SigV4 认证头要用 body 算签名（`setAuthHeaders` / `generateSignature`），即使 protocol original 也要读 body |
| kling | 默认（`!IsOriginal()`） | OpenAI 模式 `klingOpenAIProvider` 非 original 缓冲；original 模式的 `klingProvider` 未实现 `RequestBodyHandler`，由 gate 0 短路 |
| coze | gate 0 短路 | 没有 `OnRequestBody` → `RequestBodyRequired` 第一行 `RequestBodyHandler` 断言为 false → 永不缓冲（先于所有 gate） |

> gate 2-6 优先于 provider 级判定（gate 1 外部模式已移除）：任何 provider 开了 customSettings / retryOnFailure / firstByteTimeout（流式 API）/ Claude 转换，或走 OpenAI 协议（`protocol == "openai"`）的 ChatCompletion / Completion（未禁用统计）时，即使 `providerNeedsRequestBody` 判 false 也照常缓冲。

### 3.2 响应侧 `providerNeedsResponseBody`

`ResponseBodyRequired` 公式第 1-3 条未命中、且非 SSE、`p.(TransformResponseBodyHandler)` 断言成立时，落到 `providerNeedsResponseBody(ctx, apiName)`（body_policy.go:166-202，§1.5）：按配置 `typ` 分派的 switch，取代 13 个 provider 各自实现的 `NeedsResponseBody`（`e092dae6` 引入的 `ResponseBodyNeedChecker` 接口与 13 个方法已在 §1.5 移除）。

**默认形态**：`apiName == ApiNameChatCompletion`——协议不匹配时客户端按 OpenAI 协议发起、上游只认自家格式，仅 ChatCompletion 的响应会被转换回 OpenAI 格式。

适用：claude（`/v1/messages` 原生透传不缓冲）、deepl、dify、spark、triton、minimax（另有 header 阶段 opt-out，见下）六个 provider。

| Provider | 规则 | 备注 |
|---|---|---|
| vllm | 永远 false | `TransformResponseBody` 是 no-op 透传，缓冲纯开销 |
| gemini | ChatCompletion / Embeddings / ImageGeneration → true；其余 false | `GeminiGenerateContent` 原生路径不转换 |
| hunyuan | `!IsOriginal() &&（配置 hunyuanAuthId 或 hunyuanAuthKey）&& ChatCompletion` | 兼容模式（未配置 TC3 鉴权）与 original 协议 `TransformResponseBody` 原样返回 |
| kling | 仅 `ApiNameVideos` | 只有 OpenAI 模式的 `klingOpenAIProvider` 实现响应转换；original 模式的 `klingProvider` 不实现 `TransformResponseBodyHandler`，不经过本判定 |
| qwen | `!qwenEnableCompatible &&（ChatCompletion \|\| Embeddings）` | 兼容模式原样透传；其余 apiName 不再保守缓冲（`errUnsupportedApiName` 响应错误路径已移除，与请求侧口径一致） |
| vertex | AnthropicMessages → false；ctx `contextOpenAICompatibleMarker` → true（unicode 转义解码）；ctx `contextClaudeMarker` → 仅 `ChatCompletion`；原生 Gemini：ChatCompletion / Embeddings / ImageGeneration / ImageEdit / ImageVariation → true；其余 false | 依据请求阶段打的 ctx marker 决定模式 |
| bedrock | 仅 ChatCompletion / ImageGeneration → true；AnthropicMessages 透传 | 其余 apiName 不再保守缓冲（`errUnsupportedApiName` 响应错误路径已移除，与请求侧口径一致） |

没有 `TransformResponseBodyHandler` 的 provider 走公式第 4 / 5 条（接口断言不成立 → 直接 false，未实现回调也就无从改体）：

- **只有流式 handler**：`moonshot`（只实现 `OnStreamingEvent`）、`galadriel`（只实现 `OnStreamingResponseBody`）→ SSE 响应 true（流式回调），非 SSE 响应 **false**（原来会被全量缓冲再原样回写，现在直接透传）。
- **没有任何响应 body 回调**（ai360、azure、baichuan、baidu、cloudflare、cohere、deepseek、doubao、fireworks、generic、github、grok、groq、longcat、mistral、ollama、openai、openrouter、stepfun、together_ai、yi、zhipuai、coze 等）→ 常规判定下无论 SSE 与否都 **false**；除非该请求被主框架打了 Claude 转换标记（公式第 1 条强制 true），或命中 `ShouldPromoteThinkingOnEmpty(apiName)`（公式第 3 条）。
- **`promoteThinkingOnEmpty` 开启且 `protocol=openai`、`apiName=ChatCompletion`** → 非 SSE 也 true（读完 body 才能判断空 thinking），SSE 也 true；不再要求 provider 实现 response handler，`openai` / `deepseek` / `generic` 等透传型 provider 也会读取响应体并执行提升。非 ChatCompletion 或 `protocol=original` 不命中（original 由响应头 opt-out 保持原样透传）。

provider 自带、优先级更高的 opt-out：

- `DefaultTransformResponseHeaders`（provider.go:1562）：`protocol original` → `ctx.DontReadResponseBody()`；`ShouldPromoteThinkingOnEmpty` 本身要求 OpenAI 协议，因此 promote 不会与该 opt-out 冲突。
- minimax `TransformResponseHeaders`：`protocol original` 或 `minimaxApiType != Pro`（V2）默认 `ctx.DontReadResponseBody()`；但 OpenAI 协议 + ChatCompletion + `promoteThinkingOnEmpty` 时不再 opt-out，V2 的响应处理函数原样返回，由主流程执行提升。
- 由于 wrapper 的 `BufferResponseBody()` 不回翻 `needResponseBody`（§2.1），上述仍保留的 header opt-out 会压过 `ResponseBodyRequired == true` 的判定结果。

响应侧 handler 分布（供对照）：

- `TransformResponseBody` + 流式 handler 都有：bedrock、claude、dify、gemini、hunyuan、minimax、qwen、spark、triton、vertex、vllm。
- 仅 `TransformResponseBody`：deepl、kling（`klingOpenAIProvider`）。
- 仅流式：galadriel、moonshot。

## 4. 观察与边界

### 4.1 已知的保守过判（代码内已注释标注）

以下过判都只会多缓冲一次请求体，不影响正确性：

1. **Gate 5（firstByteTimeout）与 provider 无关**。真正需要读 body 的只有共享 `handleRequestBody`（在 `IsOriginal` 早退前按 `stream` 设超时头）和 gemini（gemini.go:103-109）。以下组合配置 `firstByteTimeout` 时会多缓冲一次请求体：
   - generic：在 `OnRequestHeaders` 阶段就写超时头（generic.go:45-50 `applyFirstByteTimeout`），不读 body；
   - hunyuan：`OnRequestBody` 自己实现，从不设置该头；兼容模式（`useOpenAICompatibleAPI()`）下 `providerNeedsRequestBody` 判 false，本可跳过缓冲；
   - vertex：`OnRequestBody` 同样不设置该头，`VertexRaw` 以外的 original 请求 `providerNeedsRequestBody` 判 false，本可跳过缓冲；
   - minimax Pro、bedrock 也不设置该头，但它们本就始终需要缓冲（Pro 恒 true；bedrock 恒 true），无实际影响。

   代码标注：`firstByteTimeoutNeedsBody` 注释（body_policy.go:156-183→204-231）、`RequestBodyRequired` 调用处（body_policy.go:54-56→42-45）、main.go:313-316。

2. **Gate 6（stream usage 归一化）与 provider 无关**。`normalizeOpenAiRequestBody` 只对 OpenAI 协议、非 generic 的 ChatCompletion / Completion（未禁用统计）命中，但其中两类 provider 不会消费归一化结果：
   - hunyuan 兼容模式 `OnRequestBody` 直接早退，normalize 结果和旧行为一样从未真正写回上游；
   - gemini、minimax Pro 走 OpenAI 协议时会把 body 转成非 OpenAI 格式（gemini request / minimax Pro request），`stream_options` 最终被丢弃。

   这些场景仍会因 header 阶段的判定多缓冲一次请求体。代码标注：`streamUsageNormalizationApplies` 注释（body_policy.go:185-193→233-250）、`RequestBodyRequired` 调用处（body_policy.go:58-60→46-49）、main.go:451-452。

   另外该 gate 排在 provider 级判定（`providerNeedsRequestBody`）之前，**OpenAI 协议非 generic 的 ChatCompletion / Completion 始终缓冲请求体，含 `stream: false`**（header 阶段拿不到 `stream`），provider 级判定在这条路径上基本没有机会生效；是否继续收缩取决于后续是否接受「先缓冲再判定」以外的方案。

### 4.2 其它边界与遗留

3. `onHttpRequestBody` 开头的「重复顶层 model key 检查 → 400」是既有逻辑（main.go:413-426）；现在只有被缓冲的请求才会经过该检查，跳过缓冲的请求不再触发。
4. `provider/README.md` 与 `README_EN.md` 记录了 `maxRequestBodyBytes` / `maxResponseBodyBytes` 的语义：默认 0 表示未配置、沿用内置 100MiB；413 预检仅对声明了 `Content-Length` 的请求生效，chunked 请求回退到缓冲上限兜底。
5. §1.2 / §1.3 的全部改动（含原 `1495611e`、`18ce33f4` 两个提交）已 squash 为 `e092dae6` 提交；§1.4 / §1.5 的改动尚在工作树未提交（改动文件：main.go 注释、`provider/body_policy.go`、`provider/body_policy_test.go`、35 个 provider 文件删除 `NeedsRequestBody`、13 个 provider 文件删除 `NeedsResponseBody`、`test/minimax.go`、`test/galadriel.go`、`test/body_buffering.go` 注释、本文档）。
