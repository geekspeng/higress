# ai-proxy 缓冲最小化 / 外部模式 手动验证手册

> 分支 `feat/ai-proxy-buffering-minimization` 两个提交：`e092dae6`（缓冲最小化，本分支改动）+ `a7ec45a3`（外部模式，cherry-pick 自 `feat/ai-proxy` 的 `a52259ec`，非本分支原创，只验证正确性）。
> 命令逐块拷贝即可执行（bash）。流程：§2 搭环境 → §3 跑用例 → §4 填记录表；判定原理与来源核对见 [ai-proxy-body-buffering-decision.md](./ai-proxy-body-buffering-decision.md)。

## 1. 验证范围

| # | 改动 | 要证明的事 |
|---|---|---|
| 1 | 缓冲最小化 | 不需要读/改请求体或响应体的路径**不再缓冲**：功能不变（响应逐字节一致）、网关 wasm worker 内存不因该请求增长。需要缓冲的路径（customSettings、retryOnFailure、firstByteTimeout、stream_options 归一化、promoteThinkingOnEmpty（仅 OpenAI 协议的 ChatCompletion，含无 response handler 的 provider）、Claude 协议转换等）行为符合预期 |
| 2 | 外部模式（cherry-pick，非本分支原创） | 只验证正确性（不回归）：`externalMode: true` 的 provider 按 `protocol: original` 原协议转发；按 `capabilities` 改写路径与 Host；**删除入站认证头与网关内部头**后再注入上游凭证；已识别但未配置的接口返回 404 `api is not configured on this provider` |

> A–D、F 组验证改动 1；E 组验证改动 2，只对照响应/日志断言，不做内存对照。`e092dae6` 未改动外部模式逻辑（`external.go` 零 diff）。新增配置项 `maxRequestBodyBytes` / `maxResponseBodyBytes`（0 或缺省 = 默认 100MiB）。

## 2. 测试准备

> 新 wasm 由新的 plugin-server 镜像分发（替换与重启见升级文档，本手册不重复）。执行顺序：§2.2 确认新 wasm → §2.1 mock 上游（有真实 LLM 后端可跳过）→ §2.3 测试配置 → §2.4 自检。

### 2.1 部署 mock 上游（没有真实 LLM 后端时）

一条命令部署 `mock-llm`（ConfigMap 内嵌 `mock_llm.py` + Service + Pod）。mock 行为：每请求打印一行 JSON 日志（`method`/`path`/`host`/`body_bytes` + 关键请求头 + body 里的 `stream`/`stream_options`）；`"stream":true` 回 SSE，否则回 259 字节（>64）chat.completion JSON；支持 chunked 请求体。

```bash
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: mock-llm
  namespace: higress-system
data:
  mock_llm.py: |
    #!/usr/bin/env python3
    # mock_llm.py — 用法: python3 mock_llm.py [端口，默认 8000]
    import json
    import sys
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

    PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8000


    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def _read_body(self):
            if (self.headers.get("Transfer-Encoding") or "").lower() == "chunked":
                data = b""
                while True:
                    size = int(self.rfile.readline().strip(), 16)
                    if size == 0:
                        self.rfile.readline()
                        break
                    data += self.rfile.read(size)
                    self.rfile.readline()
                return data
            size = int(self.headers.get("Content-Length") or 0)
            return self.rfile.read(size) if size else b""

        def _handle(self):
            body = self._read_body()
            try:
                req = json.loads(body or b"{}")
            except Exception:
                req = {}
            record = {
                "method": self.command,
                "path": self.path,
                "host": self.headers.get("Host"),
                "body_bytes": len(body),
                "authorization": self.headers.get("Authorization"),
                "x_api_key": self.headers.get("X-Api-Key"),
                "x_authorization": self.headers.get("X-Authorization"),
                "proxy_authorization": self.headers.get("Proxy-Authorization"),
                "x_higress_llm_model": self.headers.get("x-higress-llm-model"),
                "x_envoy_original_path": self.headers.get("X-Envoy-Original-Path"),
                "transfer_encoding": self.headers.get("Transfer-Encoding"),
                "stream": req.get("stream"),
                "stream_options": req.get("stream_options"),
            }
            print(json.dumps(record, ensure_ascii=False), flush=True)

            if req.get("stream"):
                chunk = json.dumps({
                    "id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": req.get("model", "m"),
                    "choices": [{"index": 0, "delta": {"role": "assistant", "content": "ok"}, "finish_reason": None}],
                })
                payload = ("data: " + chunk + "\n\ndata: [DONE]\n\n").encode()
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
            else:
                payload = json.dumps({
                    "id": "chatcmpl-mock", "object": "chat.completion", "created": 1, "model": req.get("model", "m"),
                    "choices": [{"index": 0, "message": {"role": "assistant", "content": "ok"}, "finish_reason": "stop"}],
                    "usage": {"prompt_tokens": 10, "completion_tokens": 2, "total_tokens": 12},
                }).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)

        do_GET = do_POST = do_PUT = do_DELETE = _handle

        def log_message(self, *args):
            pass


    ThreadingHTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
---
apiVersion: v1
kind: Service
metadata:
  name: mock-llm
  namespace: higress-system
spec:
  selector:
    app: mock-llm
  ports:
  - port: 8000
    targetPort: 8000
---
apiVersion: v1
kind: Pod
metadata:
  name: mock-llm
  namespace: higress-system
  labels:
    app: mock-llm
spec:
  containers:
  - name: mock
    image: python:3.10
    command: ["python3", "/app/mock_llm.py", "8000"]
    volumeMounts:
    - name: code
      mountPath: /app
  volumes:
  - name: code
    configMap:
      name: mock-llm
EOF

kubectl -n higress-system wait --for=condition=Ready pod/mock-llm --timeout=120s
kubectl -n higress-system logs mock-llm -f    # mock 请求日志（每请求一行 JSON，Ctrl-C 退出跟随）
```

下文默认 mock 地址为 `mock-llm.higress-system.svc.cluster.local:8000`。

### 2.2 确认新 wasm 已生效

按升级文档替换 plugin-server 镜像并重启**后，还要重启网关**（网关本地 wasm 缓存 `/var/lib/istio/data/<url-hash>/` 按 URL 复用旧字节，不重启网关不重拉）：

```bash
kubectl rollout restart deployment -n higress-system higress-gateway
kubectl rollout status deployment -n higress-system higress-gateway --timeout=120s
sleep 10
# 应看到 GET /plugins/ai-proxy/1.0.0/plugin.wasm 200 <大小>（多行时看最新一条）
# e092dae6 构建 ≈ 9.7MB（9,711,914 字节，go1.24 wasip1 实测）；明显偏小或 404 = 镜像/路径不对；只有 200 9506642（旧版大小）= 网关没重拉
kubectl -n higress-system logs -l app=higress-plugin-server --tail=100 --prefix | grep 'plugins/ai-proxy/1.0.0/plugin.wasm' | tail -3
```

### 2.3 部署测试 WasmPlugin 与 Ingress

一条命令部署测试配置（7 个域名与 provider 一一对应；Ingress 里 `&rule`/`*rule` 是 YAML anchor 复用同一规则）：

```bash
kubectl apply -f - <<'EOF'
apiVersion: extensions.higress.io/v1alpha1
kind: WasmPlugin
metadata:
  name: ai-proxy-test
  namespace: higress-system
spec:
  defaultConfig:
    logLevel: debug
    providers:
    - id: vllm-limits          # 响应体上限 64B：vllm 无响应处理 → 跳过响应缓冲，应 200
      type: vllm
      protocol: openai
      vllmCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
      maxResponseBodyBytes: 64
    - id: openai-limits        # 请求体上限 64B：openai chat 需缓冲 → 413；/v1/models 不缓冲 → 200
      type: openai
      protocol: openai
      openaiCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
      maxRequestBodyBytes: 64
    - id: openai-resplimits    # 响应体上限 64B：openai 无响应处理 → 跳过响应缓冲，应 200
      type: openai
      protocol: openai
      openaiCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
      maxResponseBodyBytes: 64
    - id: vllm-promote         # promoteThinkingOnEmpty（OpenAI 协议 ChatCompletion）强制缓冲 + 响应上限 64B → 响应超限中断
      type: vllm
      protocol: openai
      vllmCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
      maxResponseBodyBytes: 64
      promoteThinkingOnEmpty: true
    - id: vllm-default         # 默认配置（无限制）
      type: vllm
      protocol: openai
      vllmCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
    - id: openai-default
      type: openai
      protocol: openai
      openaiCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000/v1
    - id: ext-openai           # 外部模式：原协议转发 + 路径改写 + 凭证清理/注入 + 未配置接口 404
      type: openai
      protocol: original
      externalMode: true
      openaiCustomUrl: http://mock-llm.higress-system.svc.cluster.local:8000
      apiTokens:
      - sk-upstream
      capabilities:
        openai/v1/chatcompletions: /v1/models
  defaultConfigDisable: false
  failStrategy: FAIL_OPEN
  matchRules:
  - config:
      activeProviderId: vllm-limits
    configDisable: false
    domain:
    - ai-mount-vllm.example.com
  - config:
      activeProviderId: openai-limits
    configDisable: false
    domain:
    - ai-mount-openai.example.com
  - config:
      activeProviderId: openai-resplimits
    configDisable: false
    domain:
    - ai-mount-openai-resp.example.com
  - config:
      activeProviderId: vllm-promote
    configDisable: false
    domain:
    - ai-mount-vllm-promote.example.com
  - config:
      activeProviderId: vllm-default
    configDisable: false
    domain:
    - ai-mount-vllm-default.example.com
  - config:
      activeProviderId: openai-default
    configDisable: false
    domain:
    - ai-mount-openai-default.example.com
  - config:
      activeProviderId: ext-openai
    configDisable: false
    domain:
    - ai-mount-ext.example.com
  phase: UNSPECIFIED_PHASE
  priority: 100
  url: http://higress-plugin-server.higress-system.svc/plugins/ai-proxy/1.0.0/plugin.wasm
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: ai-proxy-test
  namespace: higress-system
  annotations:
    higress.io/destination: mock-llm.higress-system.svc.cluster.local:8000
spec:
  ingressClassName: higress
  rules:
  - host: ai-mount-vllm.example.com
    http: &rule
      paths:
      - path: /
        pathType: Prefix
        backend:
          resource:
            apiGroup: networking.higress.io
            kind: McpBridge
            name: default
  # 其余 6 个 host（与 WasmPlugin matchRules 一一对应）复用同一 http 规则：
  - host: ai-mount-openai.example.com
    http: *rule
  - host: ai-mount-openai-resp.example.com
    http: *rule
  - host: ai-mount-vllm-promote.example.com
    http: *rule
  - host: ai-mount-vllm-default.example.com
    http: *rule
  - host: ai-mount-openai-default.example.com
    http: *rule
  - host: ai-mount-ext.example.com
    http: *rule
EOF
```

**测完清理**（避免影响其它流量）：

```bash
kubectl delete wasmplugin/ai-proxy-test ingress/ai-proxy-test -n higress-system
kubectl delete -n higress-system pod/mock-llm svc/mock-llm cm/mock-llm    # 部署了 mock 才需要
```

### 2.4 自检与观测

**每个新 shell 先执行**（定义 `GW`/`POD`/`mem`）：

```bash
# 网关入口：自动取节点 IP + higress-gateway 80 端口的 NodePort；形态不同时手动指定 GW=http://ip:port
NODE_IP=$(kubectl get node -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
GW="http://$NODE_IP:$(kubectl -n higress-system get svc higress-gateway -o jsonpath='{.spec.ports[?(@.port==80)].nodePort}')"
echo "GW=$GW"

# 当前网关 pod（按创建时间取最新；rollout restart 后需重取）
POD=$(kubectl get pod -n higress-system -l app=higress-gateway --sort-by=.metadata.creationTimestamp -o name | tail -1 | cut -d/ -f2)

# worker 内存（字节，空载基线 ≈12MiB/worker）
# 注意：多个 ai-proxy WasmPlugin 共用同一 wasm 时（如集群里还有 ai-proxy.internal），
# 指标可能挂在别的 ai-proxy 插件名下，故按 ai-proxy 放宽 grep 并保留完整指标名
mem() {
  kubectl exec -n higress-system "$POD" -c higress-gateway -- \
    curl -s -m 5 http://127.0.0.1:15000/stats \
    | grep -E 'plugin\.higress-system\.ai-proxy[^.]*\.worker_[0-9]+\.memory_size'
}
```

**装载自检（必做，否则 FAIL_OPEN 静默跳过插件，用例全变直通；旧版 wasm 也会“全过”）与端到端冒烟**：

```bash
# 新构建独有行为：外部模式未配置接口必须 404（旧版 wasm 会 200 直通）
curl -sS -m 10 -o /tmp/mt_b -w 'http=%{http_code} bytes=%{size_download}\n' -X POST "$GW/v1/models" \
  -H 'Host: ai-mount-ext.example.com' -H 'Content-Type: application/json' -d '{}'
# 必须 http=404 bytes=38（body 为 api is not configured on this provider）
# 为 200 时：网关跑的还是旧 wasm —— 按 §2.2 重启网关，确认拉取日志是 9711914 字节

# 冒烟：期望 http=200 bytes=259（网关 → 插件 → mock 全链路通）
curl -sS -m 10 -o /tmp/mt_b -w 'http=%{http_code} bytes=%{size_download}\n' -X POST "$GW/v1/chat/completions" \
  -H 'Host: ai-mount-openai-default.example.com' -H 'Content-Type: application/json' \
  -d '{"model":"m","messages":[{"role":"user","content":"hi"}]}'
```

网关日志 / 崩溃计数 / pod 重启：

```bash
kubectl logs -n higress-system "$POD" -c higress-gateway --tail=100     # debug 日志带 [ai-proxy] 前缀
kubectl exec -n higress-system "$POD" -c higress-gateway -- curl -s http://127.0.0.1:15000/stats | grep -E 'plugin\.higress-system\.ai-proxy-test\.(crash|rebuild|recover)'
kubectl get pod -n higress-system -l app=higress-gateway
```

内存判读约定：

- 判断某请求是否被缓冲 = **同一路由请求前后 worker 内存差值**：不涨 = 跳过缓冲，涨 ≥ body 大小 = 缓冲。
- `memory_size` 有刷新延迟：请求后等 5 秒再看；**刚重启网关后指标可能数十秒为空或停滞**（首个请求创建 wasm VM 后才出现，B3 脚本已带预热+轮询）；缓冲大 body 后若 ② 与基线一致，不要急判「跳过」——等 10~30 秒再 `mem` 复查一次。内存只涨不落属正常（wasm 线性内存 / Envoy 内存池不归还，非泄漏）。
- 内存对照每轮开始前 `kubectl rollout restart deployment -n higress-system higress-gateway` 复位基线（重启后重取 POD，见 §2.4 定义块）。

## 3. 测试用例

公共变量与 `run` 助手（每个新 shell 先执行 §2.4 定义块，再执行本块）：

```bash
BIG='{"model":"m","messages":[{"role":"user","content":"hello-this-is-a-request-body-over-64-bytes-long-for-limit-test"}]}'   # 117 字节
SMALL='{"model":"m","messages":[{"role":"user","content":"hi"}]}'   # 57 字节
STRQ='{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}'   # 71 字节

# run <Host> <path> <body>：输出 http 码与响应字节数，响应体存 /tmp/mt_b
run() {
  curl -sS -m 30 -D /tmp/mt_h -o /tmp/mt_b -w 'http=%{http_code} bytes=%{size_download}\n' \
    -X POST "$GW$2" -H "Host: $1" -H 'Content-Type: application/json' -d "$3"
}
```

> 每条用例都要对照 mock 日志（mock 每收到一个请求打一行 JSON）。「mock 无日志」= 请求未到达上游。

### A. 基础冒烟（转发功能不回退）

| ID | 操作 | 预期 |
|---|---|---|
| A1 | `run ai-mount-openai-default.example.com /v1/chat/completions "$SMALL"` | `http=200 bytes=259`；`/tmp/mt_b` 为完整 mock JSON；mock 日志 `path=/v1/chat/completions` `body_bytes=57` |
| A2 | `curl -sSN -m 30 -X POST "$GW/v1/chat/completions" -H 'Host: ai-mount-vllm-default.example.com' -H 'Content-Type: application/json' -d "$STRQ"` | 输出 `data: {...}` 与 `data: [DONE]`（SSE 正常） |
| A3 | `run ai-mount-vllm-default.example.com /v1/chat/completions "$SMALL"` | `http=200 bytes=259` |

### B. 请求体缓冲（跳过 / 上限）

| ID | 操作 | 预期 | 说明 |
|---|---|---|---|
| B1 | `run ai-mount-openai.example.com /v1/chat/completions "$BIG"` | `http=413 bytes=25`；`/tmp/mt_b` 内容 `request payload too large`；**mock 无日志**；网关日志出现 `via_wasm::higress-system.ai-proxy-test::request_payload_too_large` | openai 的 chat 接口必须缓冲请求体（stream_options 归一化 gate），缓冲后超过 64B 上限被预检拦截 |
| B2 | `run ai-mount-openai.example.com /v1/models "$BIG"` | `http=200 bytes=259`（**不是 413**）；mock 日志 `path=/v1/models` `body_bytes=117` | `/v1/models` 不需要读 body → 跳过缓冲 → 上限预检不生效 |
| B3 | 见下方脚本 | ① 8MiB 发 `/v1/models` 后 `mem` 与基线一致（未缓冲）；② 8MiB 发 chat 后某 worker 上涨 ≥8MiB（被缓冲） | 内存对照：skip vs buffer 的直接证据 |

B1 的网关日志确认：`kubectl logs -n higress-system "$POD" -c higress-gateway --tail=50 | grep request_payload_too_large`。

B3 脚本（完整执行：重启网关复位基线 → 8MiB 对照；两次都预期 `http=200 bytes=259`、mock 日志 `body_bytes=8388...`）：

```bash
kubectl rollout restart deployment -n higress-system higress-gateway
kubectl rollout status deployment -n higress-system higress-gateway --timeout=120s
sleep 10
POD=$(kubectl get pod -n higress-system -l app=higress-gateway --sort-by=.metadata.creationTimestamp -o name | tail -1 | cut -d/ -f2)

# 预热：小请求先创建 wasm VM；再轮询等待 memory_size 指标出现（刚重启后可能滞后数十秒）
curl -sS -m 30 -o /dev/null -X POST "$GW/v1/chat/completions" \
  -H 'Host: ai-mount-openai-default.example.com' -H 'Content-Type: application/json' \
  -d '{"model":"m","messages":[{"role":"user","content":"hi"}]}'
for i in $(seq 1 36); do [ -n "$(mem)" ] && break; sleep 5; done

python3 - <<'PY'
import json
open('/tmp/big8m.json','w').write(json.dumps({"model":"m","messages":[{"role":"user","content":"a"*(8*1024*1024)}]}))
PY

mem                                     # 基线：空载约 12MiB/worker（预热后可能只见部分 worker，属正常，比较同一 worker 前后差值）
curl -sS -m 120 -o /tmp/o1 -w 'skip http=%{http_code} bytes=%{size_download}\n' -X POST "$GW/v1/models" \
  -H 'Host: ai-mount-openai.example.com' -H 'Content-Type: application/json' --data-binary @/tmp/big8m.json
sleep 5; mem                            # ① 期望：与基线一致（跳过缓冲）
curl -sS -m 120 -o /tmp/o2 -w 'buffer http=%{http_code} bytes=%{size_download}\n' -X POST "$GW/v1/chat/completions" \
  -H 'Host: ai-mount-openai-default.example.com' -H 'Content-Type: application/json' --data-binary @/tmp/big8m.json
sleep 15; mem                           # ② 期望：某一 worker 上涨 ≥8MiB（被缓冲）；仍无变化则再等 10~30 秒复看
```

### C. 响应体缓冲（跳过 / 上限 / SSE）

| ID | 操作 | 预期 | 说明 |
|---|---|---|---|
| C1 | `run ai-mount-vllm.example.com /v1/chat/completions "$SMALL"` | `http=200 bytes=259`（完整 JSON） | vllm 判定无需处理响应体 → 跳过响应缓冲，`maxResponseBodyBytes=64` 不生效 |
| C2 | `run ai-mount-openai-resp.example.com /v1/chat/completions "$SMALL"` | `http=200 bytes=259` | openai 没有响应处理逻辑 → 同样跳过响应缓冲 |
| C3 | `run ai-mount-vllm-promote.example.com /v1/chat/completions "$SMALL"` | curl 报 `curl: (18) transfer closed with outstanding read data remaining`（可能已打印 `http=200` 但 bytes=0/不足 259）；网关日志出现 `response_payload_too_large`；mock 日志有收到该请求 | `promoteThinkingOnEmpty`（OpenAI 协议 ChatCompletion）强制缓冲非 SSE 响应，259B > 上限 64B → 响应被截断；本条证明缓冲已启用，提升结果需上游返回 reasoning-only 响应验证（见 §5 第 8 条） |
| C4 | `curl -sSN -m 30 -X POST "$GW/v1/chat/completions" -H 'Host: ai-mount-vllm.example.com' -H 'Content-Type: application/json' -d "$STRQ"` | 200 完整 SSE（`data: ...` + `data: [DONE]`），**不**被 64B 上限截断 | SSE 走逐 chunk 流式回调，不受响应缓冲上限影响 |

C3 的网关日志确认：`kubectl logs -n higress-system "$POD" -c higress-gateway --tail=50 | grep response_payload_too_large`。

### D. stream_options.include_usage 注入（OpenAI 协议 chat）

路由固定 `ai-mount-openai-default.example.com /v1/chat/completions`，每条发完看 mock 日志的 `body_bytes` 与 `stream_options`：

| ID | 请求 body | 预期（mock 日志） |
|---|---|---|
| D1 | `$STRQ`（stream:true，无 stream_options） | `body_bytes` = 发送字节数 71 **+ 40**；`stream_options={"include_usage":true}`（网关追加 `,"stream_options":{"include_usage":true}`） |
| D2 | `{"model":"m","stream":true,"stream_options":{"include_usage":false},"messages":[{"role":"user","content":"hi"}]}` | `body_bytes` 不变；`stream_options={"include_usage":false}`（显式 false 原样保留，不覆盖） |
| D3 | `{"model":"m","stream":true,"stream_options":{},"messages":[{"role":"user","content":"hi"}]}` | `body_bytes` 比发送多约 20 字节；`stream_options={"include_usage":true}`（就地改写已有对象） |
| D4 | `$SMALL`（stream:false，无 stream_options） | `body_bytes=57` 不变；`stream_options=null`（非流式不注入） |

发送字节数可用 `echo -n '<body>' | wc -c` 核对。

### E. 外部模式（external mode，provider `ext-openai`）

> 外部模式为 cherry-pick 自 `feat/ai-proxy` 的既有功能（`a52259ec`），本组用例只验证优化后的构建上行为正确、与上游设计一致。

| ID | 操作 | 预期 |
|---|---|---|
| E1 | `run ai-mount-ext.example.com /v1/chat/completions "$SMALL"` | `http=200 bytes=259`；mock 日志：`path=/v1/models`（按 `capabilities.openai/v1/chatcompletions: /v1/models` 改写）、`host=mock-llm.higress-system.svc.cluster.local:8000`、`x_envoy_original_path=/v1/chat/completions`、`authorization=Bearer sk-upstream` |
| E2 | `run ai-mount-ext.example.com /v1/models '{}'` | `http=404 bytes=38`，body 为 `api is not configured on this provider`；**mock 无日志**。再试 `run ai-mount-ext.example.com /v1/responses '{}'` 同样 404 |
| E3 | 见下方命令（携带入站凭证头） | mock 日志：`authorization=Bearer sk-upstream`（入站 `sk-client` 已被删除并替换）；`x_api_key`、`x_authorization`、`proxy_authorization`、`x_higress_llm_model` 全部为 `null` |
| E4 | `run ai-mount-ext.example.com /foo '{}'` | 不 404；mock 日志 `path=/foo`（无法识别的路径透传） |
| E5 | `curl -sS -m 30 -w 'http=%{http_code}\n' -X POST "$GW/v1/chat/completions" -H 'Host: ai-mount-ext.example.com' -H 'Content-Type: application/json' -d ''` | `http=200`；mock 日志 `path=/v1/models` `body_bytes=0`、`authorization=Bearer sk-upstream`（所有外部模式请求均在请求头阶段完成凭证清理/注入，不再依赖请求体阶段） |

E3 命令：

```bash
curl -sS -m 30 -o /tmp/mt_b -w 'http=%{http_code} bytes=%{size_download}\n' -X POST "$GW/v1/chat/completions" \
  -H 'Host: ai-mount-ext.example.com' -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer sk-client' -H 'X-Api-Key: client-key' \
  -H 'X-Authorization: x-auth' -H 'Proxy-Authorization: proxy-auth' \
  -H 'x-higress-llm-model: leaked' -d "$SMALL"
```

补充（可选）：给 `ext-openai` 增加 `upstreamAuthType: none` 并重发 E3 → mock 日志 `authorization=null`（只删除入站头，不注入上游凭证）。

### F. 大 body 内存（可选，需网关 ≥2GiB 余量，mock 后端适用）

| ID | 操作 | 预期 |
|---|---|---|
| F1 | 46MiB 非流式发 `ai-mount-openai-default.example.com /v1/chat/completions`（脚本见下） | `http=200 bytes=259`，耗时数秒；命中的 worker 约 12→60MiB（body 48MiB 一档）；crash/rebuild/recover 计数不变；pod RESTARTS 不变 |
| F2 | 同上但 body 加 `"stream":true` | 200 SSE；mock 日志 `body_bytes` = 发送字节数 **+40**；worker 涨幅同上；crash 计数不变 |

```bash
python3 - <<'PY'
import json
open('/tmp/body46n.json','w').write(json.dumps({"model":"m","messages":[{"role":"user","content":"a"*(46*1024*1024)}]}))
open('/tmp/body46s.json','w').write(json.dumps({"model":"m","stream":True,"messages":[{"role":"user","content":"a"*(46*1024*1024)}]}))
PY
curl -sS -m 300 -o /tmp/o46 -w 'http=%{http_code} bytes=%{size_download} time=%{time_total}\n' \
  -X POST "$GW/v1/chat/completions" -H 'Host: ai-mount-openai-default.example.com' \
  -H 'Content-Type: application/json' --data-binary @/tmp/body46n.json
curl -sSN -m 300 -o /tmp/o46s -w 'http=%{http_code} bytes=%{size_download} time=%{time_total}\n' \
  -X POST "$GW/v1/chat/completions" -H 'Host: ai-mount-openai-default.example.com' \
  -H 'Content-Type: application/json' --data-binary @/tmp/body46s.json
```

看的是命中的 worker **涨幅**（每命中一次 +48MiB 一档）：不重启网关时基线上可能残留上一轮内存（如刚跑完 B3，某 worker 已是 24MiB → 涨到 72MiB，仍属预期）。

若后端换成真实 LLM，46MiB 请求上游可能因上下文超限回 4xx/5xx——**上游报错不算失败**，本用例只看：网关不崩、不重启、worker 内存涨幅符合预期（约 1 份 body，而不是 2~3 份）。

## 4. 结果记录表

| 用例 | 预期要点 | 实际结果 | 通过 |
|---|---|---|---|
| A1 | 200 / 259B，mock 收到 | | |
| A2 | SSE 完整 | | |
| A3 | 200 / 259B | | |
| B1 | 413 / `request payload too large`，mock 无日志 | | |
| B2 | 200（不 413），mock 收到 117B | | |
| B3 | skip 内存不涨 / buffer 涨 ≥8MiB | | |
| C1 | 200 / 259B | | |
| C2 | 200 / 259B | | |
| C3 | curl (18) 中断 + `response_payload_too_large` | | |
| C4 | SSE 完整不截断 | | |
| D1 | +40B，include_usage:true | | |
| D2 | 不变，include_usage:false | | |
| D3 | +约 20B，include_usage:true | | |
| D4 | 不变，无 stream_options | | |
| E1 | 200；path 改写 /v1/models，Bearer sk-upstream | | |
| E2 | 404 / 38B，mock 无日志 | | |
| E3 | 入站头全删，`Bearer sk-upstream` | | |
| E4 | 透传 /foo | | |
| E5 | 空 body 200，凭证注入 | | |
| F1（可选） | 200，worker ≈60MiB，无崩溃 | | |
| F2（可选） | SSE，+40B，无崩溃 | | |

## 5. 误判规避与已知边界

1. **OpenAI 协议的 chat 接口始终缓冲请求体**：`/v1/chat/completions`（及 completions）命中 stream_options 归一化 gate——header 阶段读不到 `stream`，连 `stream: false` 也缓冲；验证「跳过请求体缓冲」请用 `/v1/models`（B2/B3）或 `protocol: original`。另：跳过缓冲的请求不再经过「重复顶层 `model` 字段 → 400」检查（既有逻辑，仅在缓冲请求上生效）。
2. **C3 的连接中断是预期**：`response_payload_too_large` 在非 SSE 响应上表现为连接被 Envoy 切断（curl 18），HTTP 状态行可能显示 200——以 curl 错误 + 网关日志 `response_code_details` 为准。
3. **内存只涨不落是设计**：wasm 线性内存与 Envoy 内存池不归还；多轮用例间用 `rollout restart` 复位；`memory_size` 指标有数秒延迟，请求后等 5 秒再读。
4. **FAIL_OPEN 陷阱**：`failStrategy: FAIL_OPEN` 下 wasm 加载失败会静默放行，所有用例都会「200 通过」。执行前必须先做 §2.4 的装载自检（stats 计数 > 0）。
5. **共享 wasm 的指标归属**：若集群里还有别的 ai-proxy WasmPlugin 共用同一 wasm（如 `ai-proxy.internal`），worker 指标会记在其中一个插件名下——§2.4 的 `mem` 已按 `ai-proxy` 放宽 grep，装载自检也改用 404 行为探针而不依赖指标名；另需确认测试域名没被其它 WasmPlugin 的 matchRules 抢走。
6. **外部模式 `capabilities` 没有默认值**：`externalMode: true` 的 provider 只认显式配置的接口映射（本手册只配了 `openai/v1/chatcompletions: /v1/models`）——没配的已识别接口一律 404（E2 即验证此行为），不是故障。
7. **外部模式会删除入站 `Content-Length`**：上游 mock 日志里 `transfer_encoding=chunked` 属正常（mock 兼容 chunked 请求体）。
8. **`promoteThinkingOnEmpty` 的作用域**：仅对 OpenAI 协议的 ChatCompletion 响应生效（流式 SSE 与非流式均支持），不要求 provider 实现 response handler（openai / generic 等透传型 provider 也会读取响应体并提升）；`protocol: original` 与其他 API 保持原样透传。C3 只验证“触发响应缓冲”；若要验证“提升结果”，上游 mock 需返回 `content` 为空且 `reasoning_content` 非空的 JSON（非流式），或只包含 `reasoning_content` 的 SSE chunk（流式，末尾应补出 `delta.content` 为缓存内容的 SSE chunk）。
9. **外部模式不再强制缓冲请求体**：`applyUpstreamAuth` 已前移到请求头阶段（`handleRequestHeaders` 的 external 分支无条件调用），不再依赖 `onHttpRequestBody` 的 `SanitizeExternalRequest`；openai / generic 等 original 协议 provider 的外部模式请求直接返回 `ActionContinue`，不再缓冲请求体。需要 body 签名/改写的 provider 仍按 provider 级判定保留缓冲。


相关文件：`provider/body_policy_test.go`（判定矩阵）、`provider/developer_role_test.go`（零拷贝改写回归）、`test/body_buffering.go`（B/C 组）、`test/external.go`（E 组）。
