package provider

import (
	"testing"

	"github.com/higress-group/proxy-wasm-go-sdk/proxywasm/proxytest"
	"github.com/higress-group/proxy-wasm-go-sdk/proxywasm/types"
	"github.com/higress-group/wasm-go/pkg/wrapper"
	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"
)

func TestRequestBodyRequired_gates(t *testing.T) {
	// generic 类型的 providerNeedsRequestBody 恒 false，且 genericProvider 实现了
	// RequestBodyHandler（gate 0 通过），因此任一 gate 命中即 true 的行证明返回值
	// 确由该 gate 产生，而非 provider 级 tail 兜底。
	gen := &genericProvider{}
	baseline := &ProviderConfig{typ: providerTypeGeneric}
	assert.False(t, baseline.RequestBodyRequired(newMapCtx(), gen, ApiNameChatCompletion))
	assert.False(t, baseline.RequestBodyRequired(newMapCtx(), gen, ApiNameFiles))

	t.Run("provider_without_request_body_handler_never_buffers", func(t *testing.T) {
		// All main-flow gates set at once: a provider without OnRequestBody (coze
		// is the only one) has nothing in the body phase that could consume the
		// body, so it must not buffer.
		cfg := &ProviderConfig{
			externalMode:     true,
			customSettings:   []CustomSetting{{}},
			retryOnFailure:   &retryOnFailure{enabled: true},
			firstByteTimeout: 1000,
			protocol:         protocolOpenAI,
		}
		ctx := newMapCtx()
		ctx.SetContext(CtxKeyNeedClaudeResponseConversion, true)
		coze := &cozeProvider{}
		_, isBodyHandler := interface{}(coze).(RequestBodyHandler)
		assert.False(t, isBodyHandler, "coze gaining OnRequestBody requires revisiting this rule")
		assert.False(t, cfg.RequestBodyRequired(ctx, coze, ApiNameChatCompletion))
	})

	t.Run("claude_conversion_ctx", func(t *testing.T) {
		ctx := newMapCtx()
		ctx.SetContext(CtxKeyNeedClaudeResponseConversion, true)
		cfg := &ProviderConfig{typ: providerTypeGeneric}
		assert.True(t, cfg.RequestBodyRequired(ctx, gen, ApiNameFiles))
		assert.False(t, cfg.RequestBodyRequired(newMapCtx(), gen, ApiNameFiles))
	})

	t.Run("external_mode_does_not_force_body_buffering", func(t *testing.T) {
		genericCfg := &ProviderConfig{typ: providerTypeGeneric, externalMode: true}
		assert.False(t, genericCfg.RequestBodyRequired(newMapCtx(), gen, ApiNameChatCompletion))

		openaiCfg := &ProviderConfig{typ: providerTypeOpenAI, protocol: protocolOriginal, externalMode: true}
		assert.False(t, openaiCfg.RequestBodyRequired(newMapCtx(), &openaiProvider{}, ApiNameChatCompletion))
	})

	t.Run("custom_settings", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeGeneric, customSettings: []CustomSetting{{}}}
		assert.True(t, cfg.RequestBodyRequired(newMapCtx(), gen, ApiNameFiles))
	})

	t.Run("retry_on_failure_enabled", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeGeneric, retryOnFailure: &retryOnFailure{enabled: true}}
		assert.True(t, cfg.RequestBodyRequired(newMapCtx(), gen, ApiNameFiles))
	})

	t.Run("first_byte_timeout_streaming_api", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeGeneric, firstByteTimeout: 1000}
		assert.True(t, cfg.RequestBodyRequired(newMapCtx(), gen, ApiNameChatCompletion))
		// 白名单外的 apiName 不命中 gate，落到 provider 级 tail 判定（generic 恒 false）。
		assert.False(t, cfg.RequestBodyRequired(newMapCtx(), gen, ApiNameModels))
	})

	t.Run("stream_usage_normalization", func(t *testing.T) {
		// gate 6 要求显式 protocolOpenAI 且非 generic；hunyuan 兼容模式（无凭证）
		// 的 tail 判 false，用来证明返回值由 gate 产生。
		cfg := &ProviderConfig{typ: providerTypeHunyuan, protocol: protocolOpenAI}
		assert.True(t, cfg.RequestBodyRequired(newMapCtx(), &hunyuanProvider{}, ApiNameChatCompletion))
	})

	t.Run("stream_usage_disabled", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeHunyuan, protocol: protocolOpenAI, disableStreamUsageStats: true}
		assert.False(t, cfg.RequestBodyRequired(newMapCtx(), &hunyuanProvider{}, ApiNameChatCompletion))
	})
}

func TestRequestBodyRequired_defaults(t *testing.T) {
	// bedrock 无例外开关：SigV4 认证头从 body 算签名，两种协议都要读 body。
	p := &bedrockProvider{config: ProviderConfig{typ: providerTypeBedrock, protocol: protocolOriginal}}
	assert.True(t, p.config.RequestBodyRequired(newMapCtx(), p, ApiNameFiles))
	assert.True(t, p.config.RequestBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
}

// initResponseHost 启动 proxytest 的 host emulator，让 IsSSEResponse /
// ResponseBodyRequired 内部的 proxywasm.GetHttpResponseHeader 在离线单测里可用。
// 同一测试树内只能注册一个 emulator（RegisterMockWasmHost 持锁到 cleanup）。
func initResponseHost(t *testing.T) (proxytest.HostEmulator, uint32) {
	t.Helper()
	host, reset := proxytest.NewHostEmulator(proxytest.NewEmulatorOption().WithHttpContext(func(uint32) types.HttpContext {
		return &types.DefaultHttpContext{}
	}))
	t.Cleanup(reset)
	id := host.InitializeHttpContext()
	host.CallOnRequestHeaders(id, nil, false)
	return host, id
}

func setResponseContentType(host proxytest.HostEmulator, id uint32, contentType string) {
	host.CallOnResponseHeaders(id, [][2]string{{"content-type", contentType}}, false)
}

func TestResponseBodyRequired_defaults(t *testing.T) {
	host, id := initResponseHost(t)
	claudeConversionCtx := func() *mapCtx {
		ctx := newMapCtx()
		ctx.SetContext(CtxKeyNeedClaudeResponseConversion, true)
		return ctx
	}

	t.Run("openai_no_response_handler_promote", func(t *testing.T) {
		p := &openaiProvider{config: ProviderConfig{}}
		cfg := &ProviderConfig{}
		promote := &ProviderConfig{protocol: protocolOpenAI, promoteThinkingOnEmpty: true}
		setResponseContentType(host, id, "text/event-stream; charset=utf-8")
		assert.False(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		setResponseContentType(host, id, "application/json")
		assert.False(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, cfg.ResponseBodyRequired(claudeConversionCtx(), p, ApiNameChatCompletion))

		// promoteThinkingOnEmpty 仅对 OpenAI 协议的 ChatCompletion 生效。
		assert.False(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameCompletion))
		assert.False(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameModels))
		original := &ProviderConfig{protocol: protocolOriginal, promoteThinkingOnEmpty: true}
		assert.False(t, original.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
	})

	t.Run("moonshot_streaming_event_handler_only", func(t *testing.T) {
		p := &moonshotProvider{config: ProviderConfig{}}
		cfg := &ProviderConfig{}
		promote := &ProviderConfig{protocol: protocolOpenAI, promoteThinkingOnEmpty: true}
		setResponseContentType(host, id, "text/event-stream")
		assert.True(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		setResponseContentType(host, id, "application/json")
		assert.False(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		// 空/缺失 Content-Type 按非 SSE 处理
		setResponseContentType(host, id, "")
		assert.False(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
	})

	t.Run("deepl_transform_response_body_handler_only", func(t *testing.T) {
		p := &deeplProvider{config: ProviderConfig{}}
		cfg := &ProviderConfig{}
		promote := &ProviderConfig{protocol: protocolOpenAI, promoteThinkingOnEmpty: true}
		setResponseContentType(host, id, "text/event-stream")
		assert.False(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		setResponseContentType(host, id, "application/json")
		assert.True(t, cfg.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
		assert.True(t, promote.ResponseBodyRequired(newMapCtx(), p, ApiNameChatCompletion))
	})

	t.Run("promote_thinking_scope", func(t *testing.T) {
		cfg := &ProviderConfig{protocol: protocolOpenAI, promoteThinkingOnEmpty: true}
		assert.True(t, cfg.ShouldPromoteThinkingOnEmpty(ApiNameChatCompletion))
		assert.False(t, cfg.ShouldPromoteThinkingOnEmpty(ApiNameCompletion))
		assert.False(t, cfg.ShouldPromoteThinkingOnEmpty(ApiNameModels))
		assert.False(t, cfg.ShouldPromoteThinkingOnEmpty(ApiNameAnthropicMessages))

		original := &ProviderConfig{protocol: protocolOriginal, promoteThinkingOnEmpty: true}
		assert.False(t, original.ShouldPromoteThinkingOnEmpty(ApiNameChatCompletion))

		disabled := &ProviderConfig{protocol: protocolOpenAI}
		assert.False(t, disabled.ShouldPromoteThinkingOnEmpty(ApiNameChatCompletion))
	})
}

// stubTransformOnlyProvider implements TransformResponseBodyHandler on top of the
// bare Provider interface, so tests can exercise the interface-assertion gate in
// ResponseBodyRequired independently of any concrete provider type.
type stubTransformOnlyProvider struct {
	Provider
}

func (s stubTransformOnlyProvider) TransformResponseBody(ctx wrapper.HttpContext, apiName ApiName, body []byte) ([]byte, error) {
	return body, nil
}

// stubNoResponseCallbackProvider implements no body callbacks at all: the
// interface-assertion gate must reject it even when providerNeedsResponseBody
// would otherwise judge true.
type stubNoResponseCallbackProvider struct {
	Provider
}

func TestResponseBodyRequired_providerRules(t *testing.T) {
	// providerNeedsResponseBody 的逐 provider 分派表（§1.5 集中化后取代 13 个
	// provider 的 NeedsResponseBody）。verdict 直接调用集中判定；主流程 gate
	// （Claude 转换、promoteThinkingOnEmpty）由 TestResponseBodyRequired_defaults 覆盖。
	verdict := func(cfg *ProviderConfig, apiName ApiName) bool {
		return cfg.providerNeedsResponseBody(newMapCtx(), apiName)
	}
	host, id := initResponseHost(t)

	t.Run("vllm_always_false", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeVllm}
		assert.False(t, verdict(cfg, ApiNameChatCompletion))
		assert.False(t, verdict(cfg, ApiNameModels))
		assert.False(t, verdict(cfg, ApiNameEmbeddings))
	})

	t.Run("default_chat_only_providers", func(t *testing.T) {
		// claude / deepl / dify / spark / triton / minimax 走默认分支：仅 ChatCompletion。
		for _, typ := range []string{
			providerTypeClaude, providerTypeDeepl, providerTypeDify,
			providerTypeSpark, providerTypeTriton, providerTypeMinimax,
		} {
			cfg := &ProviderConfig{typ: typ}
			assert.True(t, verdict(cfg, ApiNameChatCompletion), typ)
			assert.False(t, verdict(cfg, ApiNameAnthropicMessages), typ)
			assert.False(t, verdict(cfg, ApiNameEmbeddings), typ)
			assert.False(t, verdict(cfg, ApiNameModels), typ)
		}
	})

	t.Run("gemini_chat_embeddings_image_generation", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeGemini}
		assert.True(t, verdict(cfg, ApiNameChatCompletion))
		assert.True(t, verdict(cfg, ApiNameEmbeddings))
		assert.True(t, verdict(cfg, ApiNameImageGeneration))
		assert.False(t, verdict(cfg, ApiNameGeminiGenerateContent))
		assert.False(t, verdict(cfg, ApiNameModels))
	})

	t.Run("hunyuan_native_chat_only", func(t *testing.T) {
		// 未配置鉴权 → OpenAI 兼容模式，TransformResponseBody 原样透传。
		compatible := &ProviderConfig{typ: providerTypeHunyuan}
		assert.False(t, verdict(compatible, ApiNameChatCompletion))

		// 配置鉴权后走原生 API，仅 ChatCompletion 会被转换。
		native := &ProviderConfig{typ: providerTypeHunyuan, hunyuanAuthKey: "sk-hunyuan"}
		assert.True(t, verdict(native, ApiNameChatCompletion))
		assert.False(t, verdict(native, ApiNameEmbeddings))

		// protocol original 原样透传。
		original := &ProviderConfig{typ: providerTypeHunyuan, hunyuanAuthKey: "sk-hunyuan", protocol: protocolOriginal}
		assert.False(t, verdict(original, ApiNameChatCompletion))
	})

	t.Run("qwen_chat_embeddings", func(t *testing.T) {
		// 非兼容模式仅 ChatCompletion / Embeddings 会被转换；其余 apiName 不再保守
		// 缓冲（与请求侧口径一致，errUnsupportedApiName 响应错误路径已移除）。
		native := &ProviderConfig{typ: providerTypeQwen}
		assert.True(t, verdict(native, ApiNameChatCompletion))
		assert.True(t, verdict(native, ApiNameEmbeddings))
		assert.False(t, verdict(native, ApiNameQwenV1Rerank))
		assert.False(t, verdict(native, ApiNameVideos))

		// 兼容模式原样透传。
		compatible := &ProviderConfig{typ: providerTypeQwen, qwenEnableCompatible: true}
		assert.False(t, verdict(compatible, ApiNameChatCompletion))
		assert.False(t, verdict(compatible, ApiNameEmbeddings))
	})

	t.Run("kling_openai_videos_only", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeKling}
		assert.True(t, verdict(cfg, ApiNameVideos))
		assert.False(t, verdict(cfg, ApiNameChatCompletion))
		assert.False(t, verdict(cfg, ApiNameRetrieveVideo))
	})

	t.Run("vertex_markers_and_api_names", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeVertex}

		// 无 marker 时按原生 Gemini 转换面：chat / embeddings / images。
		plain := newMapCtx()
		assert.True(t, cfg.providerNeedsResponseBody(plain, ApiNameChatCompletion))
		assert.True(t, cfg.providerNeedsResponseBody(plain, ApiNameEmbeddings))
		assert.True(t, cfg.providerNeedsResponseBody(plain, ApiNameImageGeneration))
		assert.True(t, cfg.providerNeedsResponseBody(plain, ApiNameImageEdit))
		assert.True(t, cfg.providerNeedsResponseBody(plain, ApiNameImageVariation))
		// Anthropic passthrough 与非转换 apiName 跳过缓冲。
		assert.False(t, cfg.providerNeedsResponseBody(plain, ApiNameAnthropicMessages))
		assert.False(t, cfg.providerNeedsResponseBody(plain, ApiNameVertexRaw))
		assert.False(t, cfg.providerNeedsResponseBody(plain, ApiNameModels))

		// OpenAI 兼容模式恒需读取（unicode 转义解码）。
		openaiCompatible := newMapCtx()
		openaiCompatible.SetContext(contextOpenAICompatibleMarker, true)
		assert.True(t, cfg.providerNeedsResponseBody(openaiCompatible, ApiNameChatCompletion))
		assert.True(t, cfg.providerNeedsResponseBody(openaiCompatible, ApiNameEmbeddings))

		// Claude marker 请求仅 ChatCompletion 响应需转回。
		claudeMarked := newMapCtx()
		claudeMarked.SetContext(contextClaudeMarker, true)
		assert.True(t, cfg.providerNeedsResponseBody(claudeMarked, ApiNameChatCompletion))
		assert.False(t, cfg.providerNeedsResponseBody(claudeMarked, ApiNameEmbeddings))
	})

	t.Run("bedrock_chat_and_image_generation", func(t *testing.T) {
		cfg := &ProviderConfig{typ: providerTypeBedrock}
		assert.True(t, verdict(cfg, ApiNameChatCompletion))
		assert.True(t, verdict(cfg, ApiNameImageGeneration))
		// Anthropic passthrough 跳过缓冲；其余 apiName 不再保守缓冲。
		assert.False(t, verdict(cfg, ApiNameAnthropicMessages))
		assert.False(t, verdict(cfg, ApiNameModels))
	})

	// 接口断言只是“TransformResponseBody 会不会被调用”的调用门；真正的判定来自
	// providerNeedsResponseBody（按 typ 分派）：实现了回调且 typ 命中 → true；
	// typ=vllm（no-op）→ false；未实现回调 → false。
	t.Run("response_body_required_interface_gate", func(t *testing.T) {
		setResponseContentType(host, id, "application/json")
		handler := stubTransformOnlyProvider{}
		assert.True(t, (&ProviderConfig{}).ResponseBodyRequired(newMapCtx(), handler, ApiNameChatCompletion))
		assert.False(t, (&ProviderConfig{typ: providerTypeVllm}).ResponseBodyRequired(newMapCtx(), handler, ApiNameChatCompletion))
		assert.False(t, (&ProviderConfig{}).ResponseBodyRequired(newMapCtx(), stubNoResponseCallbackProvider{}, ApiNameChatCompletion))
	})

	// Full-path spot checks: the provider verdict must survive the whole
	// ResponseBodyRequired formula for representative providers.
	t.Run("response_body_required_provider_rows", func(t *testing.T) {
		setResponseContentType(host, id, "application/json")
		vllmCfg := &ProviderConfig{typ: providerTypeVllm}
		vllm := &vllmProvider{config: ProviderConfig{typ: providerTypeVllm}}
		assert.False(t, vllmCfg.ResponseBodyRequired(newMapCtx(), vllm, ApiNameChatCompletion))
		setResponseContentType(host, id, "text/event-stream")
		assert.True(t, vllmCfg.ResponseBodyRequired(newMapCtx(), vllm, ApiNameChatCompletion))

		deeplCfg := &ProviderConfig{typ: providerTypeDeepl}
		deepl := &deeplProvider{config: ProviderConfig{typ: providerTypeDeepl}}
		setResponseContentType(host, id, "application/json")
		assert.True(t, deeplCfg.ResponseBodyRequired(newMapCtx(), deepl, ApiNameChatCompletion))
		assert.False(t, deeplCfg.ResponseBodyRequired(newMapCtx(), deepl, ApiNameModels))
	})
}

func TestRequestBodyRequired_providerRules(t *testing.T) {
	// provider 级 tail 判定（providerNeedsRequestBody）：经 RequestBodyRequired 整链路
	// 验证。protocol="" 在编排层 FromJson 中会被归一为 openai（非 original）。
	reqBody := func(typ, protocol string, p Provider, apiName ApiName) bool {
		cfg := &ProviderConfig{typ: typ, protocol: protocol}
		return cfg.RequestBodyRequired(newMapCtx(), p, apiName)
	}

	t.Run("openai_files_api_skips_body", func(t *testing.T) {
		p := &openaiProvider{}
		assert.False(t, reqBody(providerTypeOpenAI, "", p, ApiNameFiles))
	})

	t.Run("openai_chat_completion_needs_body", func(t *testing.T) {
		assert.True(t, reqBody(providerTypeOpenAI, "", &openaiProvider{}, ApiNameChatCompletion))
	})

	t.Run("openai_protocol_original_skips_body", func(t *testing.T) {
		assert.False(t, reqBody(providerTypeOpenAI, protocolOriginal, &openaiProvider{}, ApiNameChatCompletion))
	})

	t.Run("generic_never_needs_body_by_itself", func(t *testing.T) {
		p := &genericProvider{}
		assert.False(t, reqBody(providerTypeGeneric, "", p, ApiNameChatCompletion))
		assert.False(t, reqBody(providerTypeGeneric, "", p, ApiNameFiles))
	})

	// Standard providers: protocol original skips the body for any apiName;
	// non-original buffers (their OnRequestBody rewrites the body).
	t.Run("standard_providers_original_skip_non_original_buffer", func(t *testing.T) {
		type row struct {
			typ string
			new func() Provider
		}
		rows := map[string]row{
			"ai360":       {providerTypeAi360, func() Provider { return &ai360Provider{} }},
			"azure":       {providerTypeAzure, func() Provider { return &azureProvider{} }},
			"baichuan":    {providerTypeBaichuan, func() Provider { return &baichuanProvider{} }},
			"baidu":       {providerTypeBaidu, func() Provider { return &baiduProvider{} }},
			"claude":      {providerTypeClaude, func() Provider { return &claudeProvider{} }},
			"cloudflare":  {providerTypeCloudflare, func() Provider { return &cloudflareProvider{} }},
			"cohere":      {providerTypeCohere, func() Provider { return &cohereProvider{} }},
			"deepl":       {providerTypeDeepl, func() Provider { return &deeplProvider{} }},
			"deepseek":    {providerTypeDeepSeek, func() Provider { return &deepseekProvider{} }},
			"dify":        {providerTypeDify, func() Provider { return &difyProvider{} }},
			"doubao":      {providerTypeDoubao, func() Provider { return &doubaoProvider{} }},
			"fireworks":   {providerTypeFireworks, func() Provider { return &fireworksProvider{} }},
			"galadriel":   {providerTypeGaladriel, func() Provider { return &galadrielProvider{} }},
			"gemini":      {providerTypeGemini, func() Provider { return &geminiProvider{} }},
			"github":      {providerTypeGithub, func() Provider { return &githubProvider{} }},
			"grok":        {providerTypeGrok, func() Provider { return &grokProvider{} }},
			"groq":        {providerTypeGroq, func() Provider { return &groqProvider{} }},
			"longcat":     {providerTypeLongcat, func() Provider { return &longcatProvider{} }},
			"mistral":     {providerTypeMistral, func() Provider { return &mistralProvider{} }},
			"moonshot":    {providerTypeMoonshot, func() Provider { return &moonshotProvider{} }},
			"ollama":      {providerTypeOllama, func() Provider { return &ollamaProvider{} }},
			"openrouter":  {providerTypeOpenRouter, func() Provider { return &openrouterProvider{} }},
			"qwen":        {providerTypeQwen, func() Provider { return &qwenProvider{} }},
			"spark":       {providerTypeSpark, func() Provider { return &sparkProvider{} }},
			"stepfun":     {providerTypeStepfun, func() Provider { return &stepfunProvider{} }},
			"together_ai": {providerTypeTogetherAI, func() Provider { return &togetherAIProvider{} }},
			"triton":      {providerTypeTriton, func() Provider { return &tritonProvider{} }},
			"vllm":        {providerTypeVllm, func() Provider { return &vllmProvider{} }},
			"yi":          {providerTypeYi, func() Provider { return &yiProvider{} }},
			"zhipuai":     {providerTypeZhipuAi, func() Provider { return &zhipuAiProvider{} }},
		}
		for name, r := range rows {
			t.Run(name, func(t *testing.T) {
				p := r.new()
				assert.False(t, reqBody(r.typ, protocolOriginal, p, ApiNameChatCompletion), "original protocol skips body")
				assert.False(t, reqBody(r.typ, protocolOriginal, p, ApiNameFiles), "original protocol skips body for any apiName")
				assert.True(t, reqBody(r.typ, "", p, ApiNameChatCompletion), "non-original protocol buffers")
			})
		}
	})

	t.Run("hunyuan_compatible_skips_native_keeps", func(t *testing.T) {
		compatible := &hunyuanProvider{}
		assert.False(t, reqBody(providerTypeHunyuan, "", compatible, ApiNameChatCompletion))
		assert.False(t, reqBody(providerTypeHunyuan, "", compatible, ApiNameEmbeddings))

		// Native API signs the body with TC3 in both protocols.
		nativeCfg := &ProviderConfig{typ: providerTypeHunyuan, hunyuanAuthKey: "sk-hunyuan"}
		assert.True(t, nativeCfg.RequestBodyRequired(newMapCtx(), &hunyuanProvider{config: *nativeCfg}, ApiNameChatCompletion))
		nativeOriginalCfg := &ProviderConfig{typ: providerTypeHunyuan, hunyuanAuthKey: "sk-hunyuan", protocol: protocolOriginal}
		assert.True(t, nativeOriginalCfg.RequestBodyRequired(newMapCtx(), &hunyuanProvider{config: *nativeOriginalCfg}, ApiNameChatCompletion))
	})

	t.Run("minimax_pro_always_buffers", func(t *testing.T) {
		// Pro mode rewrites the body even under protocol original.
		proCfg := &ProviderConfig{typ: providerTypeMinimax, protocol: protocolOriginal, minimaxApiType: minimaxApiTypePro}
		assert.True(t, proCfg.RequestBodyRequired(newMapCtx(), &minimaxProvider{config: *proCfg}, ApiNameChatCompletion))

		assert.False(t, reqBody(providerTypeMinimax, protocolOriginal, &minimaxProvider{}, ApiNameChatCompletion))
		assert.False(t, reqBody(providerTypeMinimax, protocolOriginal, &minimaxProvider{}, ApiNameFiles))
		assert.True(t, reqBody(providerTypeMinimax, "", &minimaxProvider{}, ApiNameChatCompletion))
	})

	t.Run("vertex_raw_keeps_other_original_skips", func(t *testing.T) {
		p := &vertexProvider{}
		// VertexRaw sets its marker and performs auth work in OnRequestBody.
		assert.True(t, reqBody(providerTypeVertex, protocolOriginal, p, ApiNameVertexRaw))
		assert.False(t, reqBody(providerTypeVertex, protocolOriginal, p, ApiNameChatCompletion))
		assert.False(t, reqBody(providerTypeVertex, protocolOriginal, p, ApiNameFiles))

		assert.True(t, reqBody(providerTypeVertex, "", p, ApiNameChatCompletion))
		assert.True(t, reqBody(providerTypeVertex, "", p, ApiNameVertexRaw))
	})

	t.Run("bedrock_always_buffers", func(t *testing.T) {
		// bedrock 无 tail 例外开关：SigV4 认证头从 body 算签名，两种协议都要读 body。
		p := &bedrockProvider{}
		assert.True(t, reqBody(providerTypeBedrock, protocolOriginal, p, ApiNameChatCompletion))
		assert.True(t, reqBody(providerTypeBedrock, "", p, ApiNameFiles))
	})

	// Through RequestBodyRequired: rows without any main-flow gate must return the
	// provider-level verdict instead of a blanket conservative default.
	t.Run("request_body_required_applies_provider_verdict", func(t *testing.T) {
		openaiCfg := &ProviderConfig{typ: providerTypeOpenAI}
		assert.False(t, openaiCfg.RequestBodyRequired(newMapCtx(), &openaiProvider{config: *openaiCfg}, ApiNameFiles))
		assert.True(t, openaiCfg.RequestBodyRequired(newMapCtx(), &openaiProvider{config: *openaiCfg}, ApiNameChatCompletion))

		genericCfg := &ProviderConfig{typ: providerTypeGeneric}
		assert.False(t, genericCfg.RequestBodyRequired(newMapCtx(), &genericProvider{config: *genericCfg}, ApiNameChatCompletion))

		// qwen original: tail verdict honored; a main-flow gate (customSettings)
		// still forces buffering.
		assert.False(t, reqBody(providerTypeQwen, protocolOriginal, &qwenProvider{}, ApiNameChatCompletion))
		qwenWithSettingsCfg := &ProviderConfig{
			typ:            providerTypeQwen,
			protocol:       protocolOriginal,
			customSettings: []CustomSetting{{}},
		}
		assert.True(t, qwenWithSettingsCfg.RequestBodyRequired(newMapCtx(), &qwenProvider{config: *qwenWithSettingsCfg}, ApiNameChatCompletion))

		// deepseek original: a row without any gate returns the tail verdict too.
		assert.False(t, reqBody(providerTypeDeepSeek, protocolOriginal, &deepseekProvider{}, ApiNameChatCompletion))
	})
}

func TestMaxBodyBytes_FromJson(t *testing.T) {
	var configured ProviderConfig
	configured.FromJson(gjson.Parse(`{"maxRequestBodyBytes":1048576,"maxResponseBodyBytes":2097152}`))
	assert.Equal(t, uint32(1048576), configured.GetMaxRequestBodyBytes())
	assert.Equal(t, uint32(2097152), configured.GetMaxResponseBodyBytes())

	var unset ProviderConfig
	unset.FromJson(gjson.Parse(`{}`))
	assert.Zero(t, unset.GetMaxRequestBodyBytes())
	assert.Zero(t, unset.GetMaxResponseBodyBytes())
}

func TestReleaseRetryRequestBody(t *testing.T) {
	t.Run("clears_stored_request_body", func(t *testing.T) {
		ctx := newMapCtx()
		ctx.SetContext(CtxRequestBody, []byte(`{"model":"gpt-4"}`))
		ReleaseRetryRequestBody(ctx)
		assert.Nil(t, ctx.GetContext(CtxRequestBody))
	})

	t.Run("noop_when_nothing_stored", func(t *testing.T) {
		ctx := newMapCtx()
		ReleaseRetryRequestBody(ctx)
		assert.Nil(t, ctx.GetContext(CtxRequestBody))
	})
}
