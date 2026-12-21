package provider

import (
	"strings"

	"github.com/alibaba/higress/plugins/wasm-go/extensions/ai-proxy/util"
	"github.com/higress-group/proxy-wasm-go-sdk/proxywasm"
	"github.com/higress-group/wasm-go/pkg/wrapper"
)

// CtxKeyNeedClaudeResponseConversion 是 main.go 写入的上下文键，标记一个 Claude 协议
// 请求需要被转换为 OpenAI 协议（请求方向），其响应需要转换回 Claude 协议（响应方向）。
const CtxKeyNeedClaudeResponseConversion = "needClaudeResponseConversion"

// NeedsClaudeResponseConversion 报告 Claude 协议转换标记是否已置位。
func NeedsClaudeResponseConversion(ctx wrapper.HttpContext) bool {
	needClaudeConversion, _ := ctx.GetContext(CtxKeyNeedClaudeResponseConversion).(bool)
	return needClaudeConversion
}

// RequestBodyRequired 在请求 header 阶段判定是否需要缓冲/处理请求体。
// 不实现 RequestBodyHandler 的 provider 在请求体阶段没有任何回调消费 body，
// 一律不缓冲（先于主流程 gate 判断；coze，以及 kling 的 original 模式）；
// 实现者则任一主流程 gate 命中即返回 true；全部未命中时按 provider 类型与
// 配置判定该 provider 自身是否真的会读/改 body（见 providerNeedsRequestBody）。
func (c *ProviderConfig) RequestBodyRequired(ctx wrapper.HttpContext, p Provider, apiName ApiName) bool {
	if _, ok := p.(RequestBodyHandler); !ok {
		return false
	}
	// Claude 协议请求要读原文并整段转换
	if NeedsClaudeResponseConversion(ctx) {
		return true
	}
	// ReplaceByCustomSettings 可能改任意 JSON
	if c.HasCustomSettings() {
		return true
	}
	// 需要留副本做失败重试重放
	if c.IsRetryOnFailureEnabled() {
		return true
	}
	// 首包超时需要读 stream 字段判定是否流式（provider 无关，过判见 firstByteTimeoutNeedsBody）
	if c.firstByteTimeoutNeedsBody(apiName) {
		return true
	}
	// stream_options.include_usage 归一化需要读 stream 字段并可能改写 body（provider 无关，过判见 streamUsageNormalizationApplies）
	if c.streamUsageNormalizationApplies(apiName) {
		return true
	}
	return c.providerNeedsRequestBody(apiName)
}

// providerNeedsRequestBody 回答“该 apiName 在当前配置下，本 provider 的请求体
// 处理是否真的会读/改 body”（原 RequestBodyNeedChecker 接口规则的内联版）。
// 默认：非 original 协议下各 provider 的 OnRequestBody 都会改写 body，需要缓冲；
// original 协议下纯透传（handleRequestBody / gemini.OnRequestBody 在读 body 前
// 早退），不需要缓冲。不适用默认规则的例外：
//   - bedrock：SigV4 认证头从 body 计算签名（bedrock.go setAuthHeaders），
//     即使 protocol original 也要读 body；
//   - minimax Pro：任何协议都重写 body（handleRequestBodyByChatCompletionPro）；
//   - vertex VertexRaw：OnRequestBody 置 marker 并处理 Express API Key / OAuth
//     token，必须保留 body 回调；
//   - hunyuan 原生 API：TC3 签名需读 body（配置了 hunyuanAuthId/hunyuanAuthKey），
//     兼容模式 OnRequestBody 早退不读 body；
//   - openai：只处理 needToProcessRequestBody 白名单内的 API（与 OnRequestBody
//     入口判定一致），其余 API 不读 body；
//   - generic：OnRequestBody 只把 body 原样回写、从不读改。
func (c *ProviderConfig) providerNeedsRequestBody(apiName ApiName) bool {
	switch c.typ {
	case providerTypeGeneric:
		return false
	case providerTypeOpenAI:
		return !c.IsOriginal() && c.needToProcessRequestBody(apiName)
	case providerTypeHunyuan:
		return len(c.hunyuanAuthId) != 0 || len(c.hunyuanAuthKey) != 0
	case providerTypeMinimax:
		if c.minimaxApiType == minimaxApiTypePro {
			return true
		}
	case providerTypeVertex:
		if apiName == ApiNameVertexRaw {
			return true
		}
	case providerTypeBedrock:
		return true
	}
	return !c.IsOriginal()
}

// IsSSEResponse 报告上游响应是否为 SSE（响应头 Content-Type 前缀 text/event-stream）。
// 必须在响应头重写（TransformResponseHeaders / ReplaceResponseHeaders）之后调用：
// bedrock 会把 application/vnd.amazon.eventstream 改写成 text/event-stream，
// 改写结果参与这里的判定。
func IsSSEResponse() bool {
	contentType, err := proxywasm.GetHttpResponseHeader(util.HeaderContentType)
	return err == nil && strings.HasPrefix(contentType, "text/event-stream")
}

// ShouldPromoteThinkingOnEmpty 报告当前配置是否需要对该 apiName 的响应执行
// reasoning_content -> content 提升。
//
// 仅对 OpenAI 协议的 ChatCompletion 生效：
//   - ChatCompletion 是唯一具有 choices[].message / choices[].delta 结构的 API，
//     提升逻辑依赖 message.content 与 message.reasoning_content（流式还兼容 reasoning）；
//   - original 协议要求保持上游原始响应格式不变，不应在网关改写响应体；
//   - 与 normalizeOpenAiRequestBody / mergeConsecutiveMessages 等 OpenAI 协议
//     专用能力保持同一作用域。
//
// 该判定不要求 provider 实现 response handler：onHttpResponseBody 与
// onStreamingResponseBody 都有无 handler 时的 promote 路径，openai / deepseek /
// generic 等透传型 provider 也可以生效。
func (c *ProviderConfig) ShouldPromoteThinkingOnEmpty(apiName ApiName) bool {
	return c.promoteThinkingOnEmpty && c.IsOpenAIProtocol() && apiName == ApiNameChatCompletion
}

// ResponseBodyRequired 在响应 header 阶段判定是否需要缓冲/读取响应体。
// isSSE（是否 text/event-stream，走逐 chunk 流式路径）在函数内由 IsSSEResponse() 判定。
func (c *ProviderConfig) ResponseBodyRequired(ctx wrapper.HttpContext, p Provider, apiName ApiName) bool {
	if NeedsClaudeResponseConversion(ctx) {
		return true
	}
	isSSE := IsSSEResponse()
	if isSSE && hasStreamingHandler(p) {
		return true
	}
	// promoteThinkingOnEmpty 只作用于 OpenAI 协议的 ChatCompletion 响应：
	// 不再要求 provider 实现 response handler（openai / deepseek / generic 等
	// 透传型 provider 同样需要读取响应体），同时避免 original 协议被改写或对
	// 非 ChatCompletion 接口做无意义的整包缓冲。
	if c.ShouldPromoteThinkingOnEmpty(apiName) {
		return true
	}
	// TransformResponseBody 只在非 SSE 整段缓冲路径上被调用，SSE 不进入本分支。
	// 是否实现该回调由接口断言判断（与 onHttpResponseBody / retry 的调用门一致）；
	// “实现了”不等于“需要缓冲”（vllm 的 TransformResponseBody 是 no-op），
	// 再由 providerNeedsResponseBody 按 provider 类型与 apiName 精确判定。
	if !isSSE {
		if _, ok := p.(TransformResponseBodyHandler); ok {
			return c.providerNeedsResponseBody(ctx, apiName)
		}
	}
	return false
}

// providerNeedsResponseBody 回答“该 apiName 在当前配置下，本 provider 的
// TransformResponseBody 是否真的会改 body”（原 ResponseBodyNeedChecker 接口
// 规则的内联版；仅当 p 实现 TransformResponseBodyHandler 时才会被咨询）。
// 需要转换的都是协议不匹配的接口：客户端按 OpenAI / Anthropic 协议发起，上游
// 只认自家格式（deepl、dify、spark 等），响应必须转回客户端协议；上游原生就
// 支持该协议的接口（如 Claude 的 /v1/messages、bedrock 的 Anthropic Messages）
// 响应原样透传，无需缓冲。
// 默认：仅 ChatCompletion 的响应会被转换为 OpenAI 格式（claude / deepl / dify /
// spark / triton / minimax 六个 provider 都是这一形态）。不适用默认规则的例外：
//   - vllm：TransformResponseBody 对任何 apiName 都原样返回 body，无需缓冲；
//   - gemini：仅 ChatCompletion / Embeddings / ImageGeneration 会被转换，
//     GeminiGenerateContent 原生路径不转换；
//   - hunyuan：protocol original 与 OpenAI 兼容模式（未配置 TC3 鉴权）原样透传，
//     原生 API 仅 ChatCompletion 会被转换；
//   - kling（非 original 时的 klingOpenAIProvider）：仅 Videos 会被改写 task id；
//   - qwen：兼容模式原样透传；非兼容模式仅 ChatCompletion / Embeddings 会被转换。
//     其余 apiName 不再保守缓冲（不再保留 errUnsupportedApiName 错误路径，与请求侧口径一致）；
//   - vertex：依据请求阶段打的 ctx marker 区分模式，见函数内注释；
//   - bedrock：仅 ChatCompletion / ImageGeneration 会被转换，Anthropic Messages
//     原生协议原样透传；其余 apiName 不再保守缓冲（不再保留 errUnsupportedApiName
//     错误路径，与请求侧口径一致）。
func (c *ProviderConfig) providerNeedsResponseBody(ctx wrapper.HttpContext, apiName ApiName) bool {
	switch c.typ {
	case providerTypeVllm:
		return false
	case providerTypeGemini:
		return apiName == ApiNameChatCompletion || apiName == ApiNameEmbeddings || apiName == ApiNameImageGeneration
	case providerTypeHunyuan:
		// 兼容模式（未配置 TC3 鉴权）与 original 协议均原样透传
		native := len(c.hunyuanAuthId) != 0 || len(c.hunyuanAuthKey) != 0
		return !c.IsOriginal() && native && apiName == ApiNameChatCompletion
	case providerTypeKling:
		return apiName == ApiNameVideos
	case providerTypeQwen:
		return !c.qwenEnableCompatible && (apiName == ApiNameChatCompletion || apiName == ApiNameEmbeddings)
	case providerTypeVertex:
		// Anthropic Messages API: vertex 的 :rawPredict 已经返回标准 Anthropic JSON, 原样透传
		if apiName == ApiNameAnthropicMessages {
			return false
		}
		// OpenAI 兼容模式（请求阶段打了 marker）会做 unicode 转义解码，任何响应都要读
		if openAICompatible, _ := ctx.GetContext(contextOpenAICompatibleMarker).(bool); openAICompatible {
			return true
		}
		// Claude 协议转换请求只有 ChatCompletion 的响应需要转回
		if claudeRequest, _ := ctx.GetContext(contextClaudeMarker).(bool); claudeRequest {
			return apiName == ApiNameChatCompletion
		}
		switch apiName {
		case ApiNameChatCompletion, ApiNameEmbeddings, ApiNameImageGeneration, ApiNameImageEdit, ApiNameImageVariation:
			return true
		}
		return false
	case providerTypeBedrock:
		return apiName == ApiNameChatCompletion || apiName == ApiNameImageGeneration
	}
	return apiName == ApiNameChatCompletion
}

// firstByteTimeoutNeedsBody 报告 firstByteTimeout 开启时该 apiName 是否需要读请求体。
// 与 isStreamingAPI 的 switch 集合一致，只是不读 body 里的 stream 字段（header 阶段拿不到）。
//
// 已知保守过判（判定与 provider 无关，只会多缓冲一次请求体，不影响正确性）：
//   - generic 在 OnRequestHeaders 阶段就写入超时头（applyFirstByteTimeout），不读 body；
//   - hunyuan 的 OnRequestBody 自己实现，从不设置该头；兼容模式下 providerNeedsRequestBody 判 false，本可跳过缓冲；
//   - vertex 的 OnRequestBody 同样不设置该头，VertexRaw 以外的 original 请求 providerNeedsRequestBody 判 false，本可跳过缓冲；
//   - minimax Pro、bedrock 也不设置该头，但它们本就始终需要缓冲（Pro 恒 true；bedrock 恒 true），无实际影响。
// 真正依赖本条 gate 的是共享 handleRequestBody（在 IsOriginal 早退前按 stream 设头）
// 和 gemini（gemini.go OnRequestBody 同样在早退前按 stream 设头）。
func (c *ProviderConfig) firstByteTimeoutNeedsBody(apiName ApiName) bool {
	if c.firstByteTimeout == 0 {
		return false
	}
	switch apiName {
	case ApiNameCompletion,
		ApiNameChatCompletion,
		ApiNameImageGeneration,
		ApiNameImageEdit,
		ApiNameResponses,
		ApiNameQwenAsyncAIGC,
		ApiNameAnthropicMessages,
		ApiNameAnthropicComplete,
		ApiNameGeminiStreamGenerateContent:
		return true
	}
	return false
}

// streamUsageNormalizationApplies 报告该 apiName 是否会走 stream_options.include_usage
// 归一化（需要读 stream 字段并可能改写 body）。
//
// 已知保守过判（判定与 provider 无关，只会多缓冲一次请求体，不影响正确性）：
//   - hunyuan 兼容模式 OnRequestBody 直接早退，normalize 结果和旧行为一样从未真正写回上游；
//   - gemini、minimax Pro 走 OpenAI 协议时会把 body 转成非 OpenAI 格式，
//     stream_options 最终被丢弃。
// 另外该判定排在 providerNeedsRequestBody 之前，OpenAI 协议非 generic 的
// ChatCompletion / Completion 始终缓冲（含 stream:false，header 阶段拿不到 stream）。
func (c *ProviderConfig) streamUsageNormalizationApplies(apiName ApiName) bool {
	if !c.IsOpenAIProtocol() || c.IsGeneric() {
		return false
	}
	if apiName != ApiNameChatCompletion && apiName != ApiNameCompletion {
		return false
	}
	return !c.IsStreamUsageStatsDisabled()
}

// hasStreamingHandler 报告 provider 是否实现了任一流式响应回调
// （onStreamingResponseBody / onStreamingEvent 的消费方）。
func hasStreamingHandler(p Provider) bool {
	if _, ok := p.(StreamingResponseBodyHandler); ok {
		return true
	}
	_, ok := p.(StreamingEventHandler)
	return ok
}

// ReleaseRetryRequestBody 释放在 retryOnFailure 开启时保存在 ctx 中的请求体副本。
// 重试已落定（成功、重试耗尽或出错返回）后调用，避免 body 随 ctx 驻留到流结束。
func ReleaseRetryRequestBody(ctx wrapper.HttpContext) {
	ctx.SetContext(CtxRequestBody, nil)
}
