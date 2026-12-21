package test

import (
	"encoding/json"
	"testing"

	"github.com/higress-group/proxy-wasm-go-sdk/proxywasm/types"
	"github.com/higress-group/wasm-go/pkg/test"
	"github.com/stretchr/testify/require"
)

// 测试配置：openai 默认配置（chat 需要缓冲，files 不需要）
var bodyBufferingOpenAIConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "openai",
			"apiTokens": []string{"sk-openai-body-buffering"},
			"modelMapping": map[string]string{
				"*": "gpt-3.5-turbo",
			},
		},
	})
	return data
}()

// 测试配置：openai + disableStreamUsageStats（chat 仍需缓冲）
var bodyBufferingOpenAIDisableStreamUsageConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "openai",
			"apiTokens": []string{"sk-openai-body-buffering-no-usage"},
			"modelMapping": map[string]string{
				"*": "gpt-3.5-turbo",
			},
			"disableStreamUsageStats": true,
		},
	})
	return data
}()

// 测试配置：generic 基础配置（自身从不读改 body，跳过缓冲）
var bodyBufferingGenericConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":        "generic",
			"apiTokens":   []string{"sk-generic-body-buffering"},
			"genericHost": "generic.body-buffering.internal",
		},
	})
	return data
}()

// 测试配置：generic + customSettings（主流程 gate 兜底，仍需缓冲）
var bodyBufferingGenericCustomSettingsConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":        "generic",
			"apiTokens":   []string{"sk-generic-body-buffering-custom"},
			"genericHost": "generic.body-buffering-custom.internal",
			"customSettings": []map[string]string{
				{"name": "temperature", "value": "0.5", "mode": "raw"},
			},
		},
	})
	return data
}()

// 测试配置：qwen original 协议（原生路径映射到 ChatCompletion，请求体纯透传）
var bodyBufferingQwenOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "qwen",
			"apiTokens": []string{"sk-qwen-body-buffering"},
			"protocol":  "original",
		},
	})
	return data
}()

// 测试配置：qwen original + customSettings（主流程 gate 兜底，仍需缓冲）
var bodyBufferingQwenOriginalCustomSettingsConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "qwen",
			"apiTokens": []string{"sk-qwen-body-buffering-custom"},
			"protocol":  "original",
			"customSettings": []map[string]string{
				{"name": "temperature", "value": "0.5", "mode": "raw"},
			},
		},
	})
	return data
}()

// 测试配置：deepseek original 协议（/v1/chat/completions 映射到 ChatCompletion，请求体纯透传）
var bodyBufferingDeepseekOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "deepseek",
			"apiTokens": []string{"sk-deepseek-body-buffering"},
			"protocol":  "original",
		},
	})
	return data
}()

// 测试配置：gemini original 协议（generateContent 路径映射到 ChatCompletion，请求体纯透传）
var bodyBufferingGeminiOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "gemini",
			"apiTokens": []string{"sk-gemini-body-buffering"},
			"protocol":  "original",
		},
	})
	return data
}()

// 测试配置：hunyuan 兼容接口模式（未配置 hunyuanAuthId/Key，OnRequestBody 不读 body 直接早退）。
// disableStreamUsageStats 用于跳过非 original 协议的流式用量统计 gate，让决策落到 provider checker。
var bodyBufferingHunyuanCompatibleConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":                    "hunyuan",
			"apiTokens":               []string{"sk-hunyuan-body-buffering"},
			"disableStreamUsageStats": true,
		},
	})
	return data
}()

// 测试配置：minimax Pro 模式 + original（Pro 模式任何协议下都重写 body，仍需缓冲）
var bodyBufferingMinimaxProOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":           "minimax",
			"apiTokens":      []string{"sk-minimax-body-buffering-pro"},
			"minimaxApiType": "pro",
			"minimaxGroupId": "test-group-id",
			"protocol":       "original",
		},
	})
	return data
}()

// 测试配置：minimax V2 模式 + original（纯透传，跳过缓冲）
var bodyBufferingMinimaxV2OriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":           "minimax",
			"apiTokens":      []string{"sk-minimax-body-buffering-v2"},
			"minimaxApiType": "v2",
			"protocol":       "original",
		},
	})
	return data
}()

// 测试配置：vllm original 协议（/v1/chat/completions 映射到 ChatCompletion，请求体纯透传）
var bodyBufferingVllmOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "vllm",
			"apiTokens": []string{"sk-vllm-body-buffering"},
			"protocol":  "original",
		},
	})
	return data
}()

// 测试配置：vllm original + customSettings（主流程 gate 兜底，仍需缓冲）
var bodyBufferingVllmOriginalCustomSettingsConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "vllm",
			"apiTokens": []string{"sk-vllm-body-buffering-custom"},
			"protocol":  "original",
			"customSettings": []map[string]string{
				{"name": "temperature", "value": "0.5", "mode": "raw"},
			},
		},
	})
	return data
}()

// 测试配置：vllm 默认 OpenAI 协议（gate 6 stream usage 归一化命中，chat 请求缓冲）
var bodyBufferingVllmOpenAIConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "vllm",
			"apiTokens": []string{"sk-vllm-body-buffering-openai"},
		},
	})
	return data
}()

// 测试配置：vllm OpenAI 协议 + disableStreamUsageStats（gate 6 关闭，落到 provider checker：!IsOriginal() → true）
var bodyBufferingVllmDisableStreamUsageConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":                    "vllm",
			"apiTokens":               []string{"sk-vllm-body-buffering-no-usage"},
			"disableStreamUsageStats": true,
		},
	})
	return data
}()

// 测试配置：generic + retryOnFailure（gate 4：要留副本做失败重试重放，仍需缓冲）
var bodyBufferingGenericRetryOnFailureConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":        "generic",
			"apiTokens":   []string{"sk-generic-body-buffering-retry"},
			"genericHost": "generic.body-buffering-retry.internal",
			"retryOnFailure": map[string]interface{}{
				"enabled": true,
			},
		},
	})
	return data
}()

// 测试配置：generic + firstByteTimeout（gate 5：流式 API 要读 body 里的 stream 字段）
var bodyBufferingGenericFirstByteTimeoutConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":             "generic",
			"apiTokens":        []string{"sk-generic-body-buffering-timeout"},
			"genericHost":      "generic.body-buffering-timeout.internal",
			"firstByteTimeout": 1000,
		},
	})
	return data
}()

// 测试配置：coze（没有 OnRequestBody，RequestBodyRequired 第一行 RequestBodyHandler 断言直接判 false）
var bodyBufferingCozeConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":      "coze",
			"apiTokens": []string{"sk-coze-body-buffering"},
		},
	})
	return data
}()

// 测试配置：openai + promoteThinkingOnEmpty（仅 OpenAI 协议 ChatCompletion 响应生效）
var bodyBufferingOpenAIPromoteConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":                   "openai",
			"apiTokens":              []string{"sk-openai-body-buffering-promote"},
			"protocol":               "openai",
			"promoteThinkingOnEmpty": true,
		},
	})
	return data
}()

// 测试配置：openai + promoteThinkingOnEmpty + protocol original（original 保持原协议透传）
var bodyBufferingOpenAIPromoteOriginalConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":                   "openai",
			"apiTokens":              []string{"sk-openai-body-buffering-promote-original"},
			"protocol":               "original",
			"promoteThinkingOnEmpty": true,
		},
	})
	return data
}()

// 测试配置：minimax V2（响应与 OpenAI 兼容）+ promoteThinkingOnEmpty
var bodyBufferingMinimaxV2PromoteConfig = func() json.RawMessage {
	data, _ := json.Marshal(map[string]interface{}{
		"provider": map[string]interface{}{
			"type":                   "minimax",
			"apiTokens":              []string{"sk-minimax-body-buffering-promote"},
			"minimaxApiType":         "v2",
			"protocol":               "openai",
			"promoteThinkingOnEmpty": true,
		},
	})
	return data
}()

// RunBodyBufferingDecisionTests 断言请求/响应 header 阶段的 body 缓冲决策：
// 请求方向：需要读/改请求体 → HeaderStopIteration（缓冲）；无需变换 → ActionContinue（跳过缓冲）。
// 响应方向：走完整请求+响应流程，缓冲 + 变换时 GetResponseBody() 与原文不同，
// 跳过缓冲时 GetResponseBody() 与原文逐字节一致。
func RunBodyBufferingDecisionTests(t *testing.T) {
	test.RunTest(t, func(t *testing.T) {
		t.Run("openai chat buffers request body", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("openai files skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/files"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("openai chat buffers with disableStreamUsageStats", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIDisableStreamUsageConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("generic chat skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGenericConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("generic chat buffers with customSettings", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGenericCustomSettingsConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("qwen original skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingQwenOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/api/v1/services/aigc/text-generation/generation"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("qwen original buffers with customSettings", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingQwenOriginalCustomSettingsConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/api/v1/services/aigc/text-generation/generation"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("deepseek original skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingDeepseekOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("gemini original skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGeminiOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1beta/models/gemini-pro:generateContent"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("hunyuan compatible chat skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingHunyuanCompatibleConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("minimax pro original still buffers request body", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingMinimaxProOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/text/chatcompletion_pro"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("minimax v2 original skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingMinimaxV2OriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/text/chatcompletion_v2"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("vertex raw original still buffers request body", func(t *testing.T) {
			host, status := test.NewTestHost(vertexRawModeExpressConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/projects/test-project/locations/us-central1/publishers/google/models/gemini-2.0-flash:generateContent"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("bedrock original still buffers request body", func(t *testing.T) {
			host, status := test.NewTestHost(bedrockOriginalAkSkConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/model/anthropic.claude-3-5-haiku-20241022-v1%3A0/converse-stream"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("vllm original skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingVllmOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		t.Run("vllm original buffers with customSettings", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingVllmOriginalCustomSettingsConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("vllm openai chat buffers request body", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingVllmOpenAIConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("vllm openai chat buffers with disableStreamUsageStats", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingVllmDisableStreamUsageConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("generic messages buffers request body via claude conversion", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGenericConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			// generic 未声明 AnthropicMessages capability：非 original 协议下
			// /v1/messages 自动转 OpenAI 协议并打 Claude 转换标记，gate 2 强制缓冲。
			// 对照上一用例：同一配置的 chat 请求跳过缓冲。
			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/messages"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("generic chat buffers request body with retryOnFailure", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGenericRetryOnFailureConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("generic chat buffers request body with firstByteTimeout", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingGenericFirstByteTimeoutConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
		})

		t.Run("coze chat skips request body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingCozeConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			// coze 没有 OnRequestBody：RequestBodyRequired 第一行 RequestBodyHandler 断言
			// 先于所有 gate 短路为 false。同路径同协议下 vllm 会被 gate 6 强制缓冲，
			// coze 即便 gate 6 条件满足也不缓冲。
			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			})
			require.Equal(t, types.ActionContinue, action)
		})

		// 标准形态 checker（!isSupportedAPI → true；否则 !IsOriginal()）的 provider
		// 在 original 协议下对已支持的 chat 接口跳过请求体缓冲。
		t.Run("standard providers original skip request body buffering", func(t *testing.T) {
			cases := []struct {
				name  string
				typ   string
				path  string
				extra map[string]interface{}
			}{
				{"ai360", "ai360", "/v1/chat/completions", nil},
				{"baichuan", "baichuan", "/v1/chat/completions", nil},
				{"baidu", "baidu", "/v2/chat/completions", nil},
				{"cloudflare", "cloudflare", "/v1/chat/completions", nil},
				{"cohere", "cohere", "/v1/chat", nil},
				{"deepl", "deepl", "/v2/translate", map[string]interface{}{"targetLang": "en"}},
				{"doubao", "doubao", "/api/v3/chat/completions", nil},
				{"fireworks", "fireworks", "/v1/chat/completions", nil},
				{"galadriel", "galadriel", "/v1/chat/completions", nil},
				{"github", "github", "/v1/chat/completions", nil},
				{"grok", "grok", "/v1/chat/completions", nil},
				{"groq", "groq", "/openai/v1/chat/completions", nil},
				{"longcat", "longcat", "/v1/chat/completions", nil},
				{"mistral", "mistral", "/v1/chat/completions", nil},
				{"moonshot", "moonshot", "/v1/chat/completions", nil},
				{"ollama", "ollama", "/v1/chat/completions", map[string]interface{}{"ollamaServerHost": "127.0.0.1", "ollamaServerPort": 11434}},
				{"openrouter", "openrouter", "/api/v1/chat/completions", nil},
				{"spark", "spark", "/v1/chat/completions", nil},
				{"stepfun", "stepfun", "/v1/chat/completions", nil},
				{"together-ai", "together-ai", "/v1/chat/completions", nil},
				{"yi", "yi", "/v1/chat/completions", nil},
				{"zhipuai", "zhipuai", "/api/paas/v4/chat/completions", nil},
				{"azure", "azure", "/v1/chat/completions", map[string]interface{}{"azureServiceUrl": "https://test-resource.openai.azure.com/openai/deployments/test-deployment/chat/completions?api-version=2024-02-15-preview"}},
				{"claude", "claude", "/v1/messages", nil},
			}
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					provider := map[string]interface{}{
						"type":      c.typ,
						"apiTokens": []string{"sk-body-buffering-" + c.typ},
						"protocol":  "original",
					}
					for k, v := range c.extra {
						provider[k] = v
					}
					data, err := json.Marshal(map[string]interface{}{"provider": provider})
					require.NoError(t, err)

					host, status := test.NewTestHost(data)
					defer host.Reset()
					require.Equal(t, types.OnPluginStartStatusOK, status)

					action := host.CallOnHttpRequestHeaders([][2]string{
						{":authority", "example.com"},
						{":path", c.path},
						{":method", "POST"},
						{"Content-Type", "application/json"},
					})
					require.Equal(t, types.ActionContinue, action)
				})
			}
		})

		// ---------- 响应方向用例 ----------
		// 完整流程：请求头 → 请求体 → 响应头（非 SSE）→ 响应体 → GetResponseBody()。
		// 需要变换的响应应被缓冲并改写；纯透传路径应跳过缓冲、body 原样通过。

		t.Run("claude chat buffers and transforms response body", func(t *testing.T) {
			host, status := test.NewTestHost(claudeStandardConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "api.anthropic.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"claude-sonnet-4-5","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"msg_01","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Hello"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":2}}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))

			// claude → OpenAI 格式转换生效，输出必须与原文不同。
			transformed := string(host.GetResponseBody())
			require.NotEqual(t, responseBody, transformed, "claude chat response should be buffered and transformed")
			require.Contains(t, transformed, "chat.completion", "transformed response should be OpenAI chat.completion format")
		})

		t.Run("claude anthropic messages skips response body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(claudeStandardConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "api.anthropic.com"},
				{":path", "/v1/messages"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"claude-sonnet-4-5","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"msg_01","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"Hello"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":2}}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))

			// 非 chat apiName 只会原样返回，缓冲是纯开销，必须跳过。
			require.Equal(t, responseBody, string(host.GetResponseBody()), "anthropic messages response should pass through unchanged")
		})

		t.Run("moonshot chat skips non-SSE response body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(basicMoonshotConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-123","object":"chat.completion","created":1677652288,"model":"moonshot-v1-8k","choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))

			// moonshot 只实现流式 handler，非 SSE 响应从未被改写：旧逻辑缓冲后原样回写，
			// 新逻辑直接透传，输出逐字节一致（Review Focus 2 回归）。
			require.Equal(t, responseBody, string(host.GetResponseBody()), "moonshot non-SSE response should pass through unchanged")
		})

		t.Run("vllm chat skips non-SSE response body buffering", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingVllmOpenAIConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"Qwen2.5-7B","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-vllm","object":"chat.completion","model":"Qwen2.5-7B","choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))

			// vllm TransformResponseBody 原样返回（providerNeedsResponseBody 恒 false）：
			// 非 SSE 响应跳过缓冲，输出逐字节一致。
			require.Equal(t, responseBody, string(host.GetResponseBody()), "vllm non-SSE response should pass through unchanged")
		})

		// ---------- promoteThinkingOnEmpty 完整流程用例 ----------
		// 验证 OpenAI 协议 ChatCompletion 下，即使 provider 没有 response handler，
		// openai 等透传型 provider 也会读取响应体并执行提升；original 协议和非
		// ChatCompletion 接口保持原样透传。

		t.Run("openai chat promoteThinkingOnEmpty promotes non-SSE response", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-promote","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"thinking answer"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))
			promoted := string(host.GetResponseBody())
			require.Contains(t, promoted, `"content":"thinking answer"`)
			require.NotContains(t, promoted, `"reasoning_content":"thinking answer"`)
		})

		t.Run("openai chat promoteThinkingOnEmpty keeps non-empty content", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-promote-keep","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"normal answer","reasoning_content":"thinking answer"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))
			require.Equal(t, responseBody, string(host.GetResponseBody()))
		})

		t.Run("openai chat promoteThinkingOnEmpty promotes SSE reasoning-only stream", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","stream":true,"messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "text/event-stream"},
			}))

			reasoningChunk := "data: {\"id\":\"chatcmpl-promote-stream\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"thinking answer\"},\"finish_reason\":null}]}\n\n"
			require.Equal(t, types.ActionContinue, host.CallOnHttpStreamingResponseBody([]byte(reasoningChunk), false))
			require.NotContains(t, string(host.GetResponseBody()), "thinking answer")

			require.Equal(t, types.ActionContinue, host.CallOnHttpStreamingResponseBody([]byte("data: [DONE]\n\n"), true))
			finalChunk := string(host.GetResponseBody())
			require.Contains(t, finalChunk, `"content":"thinking answer"`)
			require.Contains(t, finalChunk, "data: [DONE]")
		})

		t.Run("openai chat promoteThinkingOnEmpty does not flush after content delta", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","stream":true,"messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "text/event-stream"},
			}))

			reasoningChunk := "data: {\"id\":\"chatcmpl-promote-stream\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"thinking answer\"},\"finish_reason\":null}]}\n\n"
			require.Equal(t, types.ActionContinue, host.CallOnHttpStreamingResponseBody([]byte(reasoningChunk), false))
			require.NotContains(t, string(host.GetResponseBody()), "thinking answer")

			contentChunk := "data: {\"id\":\"chatcmpl-promote-stream\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"real answer\"},\"finish_reason\":null}]}\n\n"
			require.Equal(t, types.ActionContinue, host.CallOnHttpStreamingResponseBody([]byte(contentChunk), false))
			require.Contains(t, string(host.GetResponseBody()), `"content":"real answer"`)

			require.Equal(t, types.ActionContinue, host.CallOnHttpStreamingResponseBody([]byte("data: [DONE]\n\n"), true))
			require.NotContains(t, string(host.GetResponseBody()), "thinking answer")
		})

		t.Run("openai original protocol skips promoteThinkingOnEmpty", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteOriginalConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"gpt-3.5-turbo","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-promote-original","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"thinking answer"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))
			require.Equal(t, responseBody, string(host.GetResponseBody()))
		})

		t.Run("openai promoteThinkingOnEmpty skips non-chat API response", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingOpenAIPromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/models"},
				{":method", "GET"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody(nil)

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"object":"list","data":[{"id":"gpt-3.5-turbo","object":"model"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))
			require.Equal(t, responseBody, string(host.GetResponseBody()))
		})

		t.Run("minimax v2 promoteThinkingOnEmpty promotes non-SSE response", func(t *testing.T) {
			host, status := test.NewTestHost(bodyBufferingMinimaxV2PromoteConfig)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			require.Equal(t, types.HeaderStopIteration, host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "example.com"},
				{":path", "/v1/chat/completions"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
			}))
			host.CallOnHttpRequestBody([]byte(`{"model":"abab6.5s-chat","messages":[{"role":"user","content":"hi"}]}`))

			require.NoError(t, host.SetProperty([]string{"response", "code_details"}, []byte("via_upstream")))
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseHeaders([][2]string{
				{":status", "200"},
				{"Content-Type", "application/json"},
			}))

			responseBody := `{"id":"chatcmpl-minimax-v2","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":"thinking answer"},"finish_reason":"stop"}]}`
			require.Equal(t, types.ActionContinue, host.CallOnHttpResponseBody([]byte(responseBody)))
			promoted := string(host.GetResponseBody())
			require.Contains(t, promoted, `"content":"thinking answer"`)
			require.NotContains(t, promoted, `"reasoning_content":"thinking answer"`)
		})
	})
}
