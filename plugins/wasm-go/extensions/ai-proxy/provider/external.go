package provider

import (
	"net/http"
	"strings"

	"github.com/alibaba/higress/plugins/wasm-go/extensions/ai-proxy/util"
	"github.com/higress-group/wasm-go/pkg/log"
	"github.com/higress-group/wasm-go/pkg/wrapper"
)

const (
	upstreamAuthTypeBearer = "bearer"
	upstreamAuthTypeApiKey = "x-api-key"
	upstreamAuthTypeNone   = "none"

	headerXApiKey = "X-API-Key"
)

// 发往上游前必须删除的入站请求头
var inboundCredentialHeaders = []string{
	util.HeaderAuthorization,
	util.HeaderOriginalAuth,
	"Proxy-Authorization",
	headerXApiKey,
	"X-Authorization",
}

// 发往上游前必须删除的网关内部请求头
var inboundInternalHeaders = []string{
	"x-higress-llm-model",
	"x-higress-llm-model-final",
}

// IsExternalMode 是否开启外部模式
func (c *ProviderConfig) IsExternalMode() bool {
	return c.externalMode
}

// transformExternalRequestHeaders 外部模式：按配置改写路径和 Host。
func (c *ProviderConfig) transformExternalRequestHeaders(ctx wrapper.HttpContext, apiName ApiName, headers http.Header) {
	util.OverwriteRequestPathHeaderByCapability(headers, string(apiName), c.capabilities)
	if c.openaiCustomUrl != "" {
		customUrl := strings.TrimPrefix(strings.TrimPrefix(c.openaiCustomUrl, "http://"), "https://")
		util.OverwriteRequestHostHeader(headers, strings.SplitN(customUrl, "/", 2)[0])
	}
}

// saveOriginalRequestPathHeader 改写路径后保留调用方原始路径，供网关访问日志记录
func saveOriginalRequestPathHeader(headers http.Header, originPath string) {
	if originPath == "" || originPath == headers.Get(":path") {
		return
	}
	headers.Set(util.HeaderOriginalPath, originPath)
}

// applyUpstreamAuth 清理入站认证与网关内部请求头，再按配置注入上游凭证。
// 身份请求头由外部服务路由在转发前删除。
func (c *ProviderConfig) applyUpstreamAuth(ctx wrapper.HttpContext, headers http.Header) {
	removeInboundCredentials(headers, c.authHeaderKey)

	if c.upstreamAuthType == upstreamAuthTypeNone || len(c.apiTokens) == 0 {
		return
	}
	token := c.GetApiTokenInUse(ctx)
	if token == "" {
		log.Warnf("[externalMode] no upstream token available")
		return
	}
	if c.upstreamAuthType == upstreamAuthTypeApiKey {
		headers.Set(headerXApiKey, token)
		return
	}
	util.OverwriteRequestAuthorizationHeader(headers, "Bearer "+token)
}

// SanitizeExternalRequest 在请求体阶段清理发往上游的入站头并注入上游凭证。
// 放在请求体阶段执行，使请求头阶段的其他插件仍能读到用户身份。
func (c *ProviderConfig) SanitizeExternalRequest(ctx wrapper.HttpContext) {
	if !c.externalMode {
		return
	}
	headers := util.GetRequestHeaders()
	c.applyUpstreamAuth(ctx, headers)
	util.ReplaceRequestHeaders(headers)
}

// removeInboundCredentials 删除入站的认证和网关内部请求头
func removeInboundCredentials(headers http.Header, customAuthHeader string) {
	customAuthHeader = strings.ToLower(customAuthHeader)
	for name := range headers {
		if isInboundCredentialHeader(strings.ToLower(name), customAuthHeader) {
			delete(headers, name)
		}
	}
}

func isInboundCredentialHeader(lowerName string, customAuthHeader string) bool {
	if customAuthHeader != "" && lowerName == customAuthHeader {
		return true
	}
	for _, header := range inboundInternalHeaders {
		if lowerName == header {
			return true
		}
	}
	for _, header := range inboundCredentialHeaders {
		if lowerName == strings.ToLower(header) {
			return true
		}
	}
	return false
}
