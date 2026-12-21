package test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/higress-group/proxy-wasm-go-sdk/proxywasm/types"
	"github.com/higress-group/wasm-go/pkg/test"
	"github.com/stretchr/testify/require"
)

const externalChatBody = `{"model":"m","messages":[{"role":"user","content":"hi"}]}`

func externalModeConfig(authType string, capabilities map[string]string) json.RawMessage {
	provider := map[string]interface{}{
		"id":              "ext-backend",
		"type":            "openai",
		"protocol":        "original",
		"openaiCustomUrl": "http://upstream.internal:8000",
		"apiTokens":       []string{"sk-upstream"},
		"externalMode":    true,
		"capabilities":    capabilities,
	}
	if authType != "" {
		provider["upstreamAuthType"] = authType
	}
	data, _ := json.Marshal(map[string]interface{}{"provider": provider})
	return data
}

var externalAllCapabilities = map[string]string{
	"openai/v1/chatcompletions": "/custom/chat/completions",
	"openai/v1/responses":       "/custom/responses",
	"anthropic/v1/messages":     "/custom/messages",
}

func externalInboundHeaders(path string) [][2]string {
	return [][2]string{
		{":authority", "client.local"},
		{":path", path},
		{":method", "POST"},
		{"Content-Type", "application/json"},
		{"Content-Length", "40"},
		{"Authorization", "Bearer platform-key"},
		{"X-API-Key", "platform-key"},
		{"X-Authorization", "platform-key"},
		{"Proxy-Authorization", "Basic platform-key"},
		{"X-Mse-Credential", "platform-key"},
		{"X-Mse-Consumer", "user-1"},
		{"X-Mse-Consumer-Group", "tenant-1"},
		{"X-HI-ORIGINAL-AUTH", "Bearer platform-key"},
		{"X-Higress-LLM-Model", "m"},
		{"X-Higress-LLM-Model-Final", "upstream-m"},
		{"X-Envoy-Original-Path", path},
	}
}

func requireNoInboundCredentialHeaders(t *testing.T, headers [][2]string, allowed ...string) {
	for _, name := range []string{
		"X-API-Key", "X-Authorization", "Proxy-Authorization", "X-HI-ORIGINAL-AUTH", "Content-Length",
		"X-Higress-LLM-Model", "X-Higress-LLM-Model-Final",
	} {
		if slices.Contains(allowed, name) {
			continue
		}
		require.False(t, test.HasHeader(headers, name), "header %s should not be sent to the upstream", name)
	}
}

func requireIdentityHeadersForRouteRemoval(t *testing.T, headers [][2]string) {
	for _, name := range []string{"X-Mse-Credential", "X-Mse-Consumer", "X-Mse-Consumer-Group"} {
		require.True(t, test.HasHeader(headers, name), "identity header %s must remain for route-level removal", name)
	}
}

func RunExternalModeTests(t *testing.T) {
	test.RunTest(t, func(t *testing.T) {
		t.Run("external mode bearer maps configured paths and replaces inbound credentials", func(t *testing.T) {
			cases := [][2]string{
				{"/v1/chat/completions", "/custom/chat/completions"},
				{"/svc/v1/responses", "/custom/responses"},
				{"/svc/v1/messages", "/custom/messages"},
			}
			for _, c := range cases {
				t.Run(c[0], func(t *testing.T) {
					host, status := test.NewTestHost(externalModeConfig("", externalAllCapabilities))
					defer host.Reset()
					require.Equal(t, types.OnPluginStartStatusOK, status)

					action := host.CallOnHttpRequestHeaders(externalInboundHeaders(c[0]))
					require.Equal(t, types.HeaderStopIteration, action)
					require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))

					headers := host.GetRequestHeaders()
					require.True(t, test.HasHeaderWithValue(headers, ":path", c[1]))
					require.True(t, test.HasHeaderWithValue(headers, ":authority", "upstream.internal:8000"))
					// 改写路径后保留调用方原始路径，供网关访问日志记录
					require.True(t, test.HasHeaderWithValue(headers, "X-Envoy-Original-Path", c[0]))
					require.True(t, test.HasHeaderWithValue(headers, "Authorization", "Bearer sk-upstream"))
					requireNoInboundCredentialHeaders(t, headers)
					requireIdentityHeadersForRouteRemoval(t, headers)
					require.Equal(t, externalChatBody, string(host.GetRequestBody()), "request body should not be transformed")
				})
			}
		})

		t.Run("external mode keeps identity headers for route-level removal", func(t *testing.T) {
			host, status := test.NewTestHost(externalModeConfig("", externalAllCapabilities))
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders(externalInboundHeaders("/v1/chat/completions"))
			require.Equal(t, types.HeaderStopIteration, action)
			headers := host.GetRequestHeaders()
			require.True(t, test.HasHeader(headers, "X-Mse-Consumer"))
			require.True(t, test.HasHeader(headers, "X-Mse-Credential"))
			require.True(t, test.HasHeaderWithValue(headers, "Authorization", "Bearer platform-key"))

			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))
			headers = host.GetRequestHeaders()
			requireIdentityHeadersForRouteRemoval(t, headers)
			require.True(t, test.HasHeaderWithValue(headers, "Authorization", "Bearer sk-upstream"))
		})

		t.Run("external mode ignores a client supplied original path header", func(t *testing.T) {
			host, status := test.NewTestHost(externalModeConfig("", externalAllCapabilities))
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			inbound := externalInboundHeaders("/tz-extds01/v1/chat/completions")
			for i, header := range inbound {
				if header[0] == "X-Envoy-Original-Path" {
					inbound[i][1] = "/spoofed"
				}
			}
			action := host.CallOnHttpRequestHeaders(inbound)
			require.Equal(t, types.HeaderStopIteration, action)
			headers := host.GetRequestHeaders()
			require.True(t, test.HasHeaderWithValue(headers, ":path", "/custom/chat/completions"))
			require.True(t, test.HasHeaderWithValue(headers, "X-Envoy-Original-Path", "/tz-extds01/v1/chat/completions"))

			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))
			headers = host.GetRequestHeaders()
			require.True(t, test.HasHeaderWithValue(headers, "X-Envoy-Original-Path", "/tz-extds01/v1/chat/completions"))
			requireNoInboundCredentialHeaders(t, headers)
		})

		t.Run("external mode sends no original path header when the path is unchanged", func(t *testing.T) {
			host, status := test.NewTestHost(externalModeConfig("", map[string]string{
				"openai/v1/chatcompletions": "/v1/chat/completions",
			}))
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders(externalInboundHeaders("/v1/chat/completions"))
			require.Equal(t, types.HeaderStopIteration, action)
			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))
			require.False(t, test.HasHeader(host.GetRequestHeaders(), "X-Envoy-Original-Path"))
		})

		t.Run("external mode x-api-key injects the credential without rewriting to bearer", func(t *testing.T) {
			host, status := test.NewTestHost(externalModeConfig("x-api-key", map[string]string{
				"openai/v1/chatcompletions": "/custom/chat/completions",
			}))
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders(externalInboundHeaders("/v1/chat/completions"))
			require.Equal(t, types.HeaderStopIteration, action)
			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))

			headers := host.GetRequestHeaders()
			require.True(t, test.HasHeaderWithValue(headers, "X-API-Key", "sk-upstream"))
			require.False(t, test.HasHeader(headers, "Authorization"))
			requireNoInboundCredentialHeaders(t, headers, "X-API-Key")
			requireIdentityHeadersForRouteRemoval(t, headers)
		})

		t.Run("external mode none sends no credential", func(t *testing.T) {
			host, status := test.NewTestHost(externalModeConfig("none", map[string]string{
				"openai/v1/chatcompletions": "/custom/chat/completions",
			}))
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders(externalInboundHeaders("/v1/chat/completions"))
			require.Equal(t, types.HeaderStopIteration, action)
			require.Equal(t, types.ActionContinue, host.CallOnHttpRequestBody([]byte(externalChatBody)))

			headers := host.GetRequestHeaders()
			require.False(t, test.HasHeader(headers, "Authorization"))
			requireNoInboundCredentialHeaders(t, headers)
			requireIdentityHeadersForRouteRemoval(t, headers)
		})

		t.Run("external mode rejects interfaces without a configured capability", func(t *testing.T) {
			chatOnly := map[string]string{"openai/v1/chatcompletions": "/custom/chat/completions"}
			for _, path := range []string{"/v1/responses", "/v1/messages", "/v1/embeddings", "/v1/models"} {
				t.Run(path, func(t *testing.T) {
					host, status := test.NewTestHost(externalModeConfig("", chatOnly))
					defer host.Reset()
					require.Equal(t, types.OnPluginStartStatusOK, status)

					action := host.CallOnHttpRequestHeaders(externalInboundHeaders(path))
					require.Equal(t, types.ActionPause, action)
					require.Equal(t, uint32(404), host.GetLocalResponse().StatusCode)
				})
			}

			t.Run("configured interface is forwarded", func(t *testing.T) {
				host, status := test.NewTestHost(externalModeConfig("", chatOnly))
				defer host.Reset()
				require.Equal(t, types.OnPluginStartStatusOK, status)

				action := host.CallOnHttpRequestHeaders(externalInboundHeaders("/v1/chat/completions"))
				require.Equal(t, types.HeaderStopIteration, action)
				require.Nil(t, host.GetLocalResponse())
			})
		})

		t.Run("external mode off keeps the native behavior for the messages path", func(t *testing.T) {
			data, _ := json.Marshal(map[string]interface{}{
				"provider": map[string]interface{}{
					"id":              "native-backend",
					"type":            "openai",
					"protocol":        "original",
					"openaiCustomUrl": "http://upstream.internal:8000",
					"apiTokens":       []string{"sk-upstream"},
					"capabilities":    map[string]string{"anthropic/v1/messages": "/custom/messages"},
				},
			})
			host, status := test.NewTestHost(data)
			defer host.Reset()
			require.Equal(t, types.OnPluginStartStatusOK, status)

			action := host.CallOnHttpRequestHeaders([][2]string{
				{":authority", "client.local"},
				{":path", "/v1/messages"},
				{":method", "POST"},
				{"Content-Type", "application/json"},
				{"X-Mse-Consumer", "user-1"},
			})
			require.Equal(t, types.HeaderStopIteration, action)
			headers := host.GetRequestHeaders()
			// 原生 original 协议不改写路径，也不清理入站请求头
			require.True(t, test.HasHeaderWithValue(headers, ":path", "/v1/messages"))
			require.True(t, test.HasHeader(headers, "X-Mse-Consumer"))
			require.True(t, test.HasHeaderWithValue(headers, ":authority", "upstream.internal:8000"))
		})
	})
}
