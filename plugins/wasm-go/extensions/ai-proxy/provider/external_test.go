package provider

import (
	"net/http"

	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func parseProviderConfig(t *testing.T, raw string) *ProviderConfig {
	base := &ProviderConfig{}
	base.FromJson(gjson.Parse(raw))
	created, err := CreateProvider(*base)
	require.NoError(t, err)
	openai, ok := created.(*openaiProvider)
	require.True(t, ok)
	return &openai.config
}

func TestExternalModeConfig(t *testing.T) {
	config := parseProviderConfig(t, `{
		"id": "ext", "type": "openai", "protocol": "openai",
		"openaiCustomUrl": "http://upstream.internal:8000",
		"apiTokens": ["sk-upstream"], "externalMode": true,
		"upstreamAuthType": "X-API-Key",
		"capabilities": {
			"openai/v1/chatcompletions": "/custom/chat/completions",
			"anthropic/v1/messages": "/custom/messages",
			"openai/v1/unknown": "/custom/unknown"
		}
	}`)

	assert.True(t, config.IsExternalMode())
	assert.True(t, config.IsOriginal())
	assert.Equal(t, upstreamAuthTypeApiKey, config.upstreamAuthType)
	// 未配置的接口不补默认路径
	assert.Equal(t, map[string]string{
		"openai/v1/chatcompletions": "/custom/chat/completions",
		"anthropic/v1/messages":     "/custom/messages",
	}, config.capabilities)
	assert.True(t, config.IsSupportedAPI(ApiNameAnthropicMessages))
	assert.False(t, config.IsSupportedAPI(ApiNameResponses))
}

func TestExternalModeDefaults(t *testing.T) {
	config := parseProviderConfig(t, `{
		"id": "ext", "type": "openai", "externalMode": true, "apiTokens": ["sk-upstream"],
		"capabilities": {"openai/v1/chatcompletions": "/custom/chat/completions"}
	}`)
	assert.True(t, config.IsOriginal())
	assert.Equal(t, upstreamAuthTypeBearer, config.upstreamAuthType)

	config = parseProviderConfig(t, `{
		"id": "ext", "type": "openai", "externalMode": true, "upstreamAuthType": "typo",
		"capabilities": {"openai/v1/chatcompletions": "/custom/chat/completions"}
	}`)
	assert.Equal(t, upstreamAuthTypeNone, config.upstreamAuthType)
}

func TestExternalModeOffKeepsNativeBehavior(t *testing.T) {
	config := parseProviderConfig(t, `{
		"id": "native", "type": "openai", "protocol": "original",
		"openaiCustomUrl": "http://upstream.internal:8000",
		"capabilities": {"anthropic/v1/messages": "/custom/messages"}
	}`)
	assert.False(t, config.IsExternalMode())
	assert.Equal(t, protocolOriginal, config.protocol)
	_, hasMessages := config.capabilities[string(ApiNameAnthropicMessages)]
	assert.False(t, hasMessages)
	_, hasResponses := config.capabilities[string(ApiNameResponses)]
	assert.True(t, hasResponses)
}

func TestRemoveInboundCredentials(t *testing.T) {
	headers := map[string][]string{
		"Authorization":             {"Bearer platform-key"},
		"X-HI-ORIGINAL-AUTH":        {"Bearer platform-key"},
		"X-Company-Id":              {"keep"},
		"X-Company-Auth":            {"drop"},
		"x-mse-consumer":            {"user-1"},
		"x-higress-llm-model":       {"drop"},
		"X-Higress-LLM-Model-Final": {"drop"},
		"X-Envoy-Original-Path":     {"/svc/v1/chat/completions"},
		"Content-Type":              {"application/json"},
	}
	removeInboundCredentials(headers, "X-Company-Auth")
	assert.Equal(t, map[string][]string{
		"X-Company-Id":          {"keep"},
		"x-mse-consumer":        {"user-1"},
		"Content-Type":          {"application/json"},
		"X-Envoy-Original-Path": {"/svc/v1/chat/completions"},
	}, headers)
}

func TestSaveOriginalRequestPathHeader(t *testing.T) {
	headers := http.Header{":path": {"/custom/chat/completions"}}
	saveOriginalRequestPathHeader(headers, "/svc/v1/chat/completions")
	assert.Equal(t, "/svc/v1/chat/completions", headers.Get("X-Envoy-Original-Path"))

	headers = http.Header{":path": {"/v1/chat/completions"}}
	saveOriginalRequestPathHeader(headers, "/v1/chat/completions")
	saveOriginalRequestPathHeader(headers, "")
	_, has := headers["X-Envoy-Original-Path"]
	assert.False(t, has)
}
