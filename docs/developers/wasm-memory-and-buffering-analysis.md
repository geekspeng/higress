# WASM 线性内存 RSS 行为与 ai-proxy 缓冲机制分析

> 分析基线：`main` 分支 ai-proxy 插件 + `github.com/higress-group/wasm-go@v1.2.1` wrapper + `envoy.wasm.runtime.v8` 运行时。
> 文中 `file:line` 引用为分析时点的行号，代码演进后以符号名为准。
> 日期：2026-12-16

> **注（缓冲最小化分支后补）**：本文记录的是优化前的基线分析。缓冲最小化分支已删除 `checkStream`，请求/响应 header 阶段的缓冲决策现由 `provider/body_policy.go` 中的 `RequestBodyRequired` / `ResponseBodyRequired` 负责（见设计规格）；§3/§7 中涉及 `checkStream` 等旧行号与符号的引用仅对应分析基线，请以当前代码为准。

## 1. 结论速览

1. **WASM 线性内存只能 grow 不能 shrink**。TinyGo 编译的插件（如 ai-proxy）线性内存一旦增长，V8 侧既无法被请求缩容、也无法感知空闲页归还 OS。任意一个 worker 的 VM 只要经历过一次"高并发 + 大响应"峰值，其 RSS 就停在那个高水位，直到插件 reload 或进程重启。
2. **这是高水位语义，不是泄漏**。后续流量在水位内复用页，RSS 阶梯式上升后走平是 WASM 内存模型的预期行为；只有持续突破历史峰值才是真泄漏。
3. **高水位的主力是响应侧非流式全量缓冲**。峰值近似：worker 数 × worker 内并发非流式请求数 × body 大小 × (1 + JSON 变换放大系数，经验估计 2~5 倍，未实测)。请求体缓冲通常只占 KB~MB 级——上限虽同为 100MiB，但典型对话历史远小于此；超长上下文场景例外（缺实测分布数据）。
4. **缓冲有两层，只有一层是病理**：Envoy 原生堆缓冲是弹性的；复制进 wasm 线性内存的那层才是黏性的。
5. 优化按性价比排序：① 引导客户端用 `stream: true`；② 调小 `defaultMaxBodyBytes`；③ 请求级缓冲决策（跳过不需要碰 body 的请求）；④ 修复 debug 日志的 chunk 拷贝。

---

## 2. WASM 线性内存的 grow-only 特性

### 2.1 三层机制

**WASM 规范层**：`memory.grow` 只能增不能减，JS API（`WebAssembly.Memory.prototype.grow`）不接受负值。允许缩容的 memory-control 提案尚未进入主流运行时默认构建。

**TinyGo 层**：运行时从不向宿主归还内存；且使用非压缩的保守 GC（mark-sweep；保守指无法精确判定哪些值是指针，标记时把疑似指针一律当指针，因此不敢搬移对象、无法压缩碎片）。释放后的空间可复用，但大对象释放留下的碎片会把高水位抬得比"理论峰值"更高——这也是"高并发 + 大响应"组合特别致命的原因。

**V8 层**：
- 为每个 wasm 实例预留约 10GB 虚拟地址空间（trap-based 越界检查需要 guard region：预留保护页，越界访问触发硬件异常，免去逐次边界检查），`memory.grow` 时才 commit 物理页。**判断问题看 RSS，不要看 VSZ**（VSZ 一开始就很大）。
- 线性内存内的对象由 guest 侧分配器（TinyGo runtime）管理，**V8 不知道哪些页已空闲**，不会做 madvise 类的去提交（decommit）/物理页退还操作；guest 也没有规范层面的渠道去请求缩容。两头都够不着，页就一直驻留。
- **与 OOMKill 的关系**：容器 OOMKill 按 cgroup 内存（RSS + 页缓存等）判定；V8 的 10GB 只是虚拟地址预留，未 commit 的部分不占 RSS、也不进 cgroup 统计，不会干扰 OOM 判定。
- **语言无关性**：grow-only 是规范层属性，Rust/C++/JS 插件的线性内存同样黏性；语言差异只影响线性内存内部的空间复用效率（有无 GC、是否压缩）。
- **runtime 确认**：看 Envoy wasm 扩展配置的 `runtime` 字段，Higress 默认即 `envoy.wasm.runtime.v8`。若未来默认 runtime 支持 memory-control 提案，缩容问题有望缓解。

### 2.2 高水位语义的准确表述

- RSS 是**阶梯式高水位**，不是持续增长：后续峰值不超历史最高点就不会再涨。
- 释放路径是销毁整个 VM 实例：进程重启，或 wasm 插件 reload（配置变更重建 VM）。这也是 liveness 探针 + 重启恢复方案能奏效的原理——内存确实收不回来，只能整体重建（该方案的落地实现见 `docs/operations/wasm-oom-monitoring/`，该目录位于未合并的 `feat/wasm-oom-monitoring` 分支）。
- **worker 放大**：Envoy 每个 worker thread 各持一份插件 VM 实例。单个 worker 摸到峰值就钉死它自己那份，N 个 worker = N × 峰值。

### 2.3 对运维判断的边界

| 现象 | 判定 |
|---|---|
| 流量回落后 RSS 不降，走平 | 预期行为（高水位），不是泄漏 |
| RSS 持续单调增长，突破历史峰值 | 真泄漏，需要排查 |
| RSS 阶梯上升，每个台阶对应流量峰值 | 预期行为 |

**落地建议**：指标优先用进程/容器 RSS（cgroup `memory.current` 含页缓存，波动更大）；泄漏判定建议分钟级采样为基线，以"连续多小时单调上升且突破历史峰值（如 7 天 P99）"为触发条件，而不是任何回落现象。单插件 VM 用量的观测与告警落地见 `docs/operations/wasm-oom-monitoring/`（位于未合并的 `feat/wasm-oom-monitoring` 分支）。

---

## 3. ai-proxy 的内存暴露面（响应侧）

机制（grow-only）换任何 TinyGo 插件都成立；把高水位推到 100~200MiB 量级的是 ai-proxy 的缓冲设计。

### 3.1 非 streaming 响应全量缓冲

- `main.go:31`：`defaultMaxBodyBytes = 100 * 1024 * 1024`（100MiB，请求/响应两端共用）。
- `main.go:811-819`（`checkStream`）：响应 Content-Type 不是 `text/event-stream` 就 `ctx.BufferResponseBody()`，整个响应体一次性进线性内存。其中 main.go:818 的 `SetResponseBodyBufferLimit` 是**响应侧**上限的设置点（wrapper 内部映射为 Envoy 的 `set_encoder_buffer_limit`，与请求侧的 `set_decoder_buffer_limit` 对应，见 §4.3）。
- `main.go:606`（`onHttpResponseBody`）：对全量 body 做 JSON 变换——gjson 解析 + sjson 重写 + 重新 marshal，**瞬时占用经验估计为 body 的 2~5 倍**（构成项"原始副本 + 解析树 + 输出串"为定性说明，未做基准实测）。

即：一个非 streaming 的长 completion（如 10MB 响应）瞬间占几十 MiB 线性内存。

### 3.2 其他缓冲路径

- `main.go:457-458`：开启 `logUpstreamErrorResponseBody` 时，上游失败响应体也会被 buffer（上限 `errorResponseBodyBufferLimit`）。
- `main.go:508`：`log.Debugf(..., string(chunk))` —— Go 实参急切求值，**debug 日志关闭时每个流式 chunk 仍分配一份完整拷贝**（流式路径下的附加放大，仍属响应方向）。

### 3.3 流式路径（对照组）

`onStreamingResponseBody`（`main.go:497`）逐 chunk 处理、即用即弃，单 chunk 仅 KB 级，瞬时占用极小。**streaming + 协议转换（Claude/Bedrock）的组合仍走流式**——格式转换在流式回调内逐 chunk 进行（`convertStreamingResponseToClaude`，main.go:518/565/599），仅 `promoteThinking` 等特性存在小量 chunk 级缓冲，不退化为全量缓冲。风险集中在：**非 streaming 请求与大 body**。

---

## 4. 请求体缓冲机制

### 4.1 与流式/非流式无关

`stream: true` 是请求体里的字段，只决定**响应**方向的处理方式。请求方向上客户端发的永远是完整 JSON 文档（LLM API 没有流式上传对话历史的用法），所以请求体缓冲与响应是否流式无关。

且 wrapper 提供的流式请求体回调 `ProcessStreamingRequestBody`（plugin_wrapper.go:312）ai-proxy **没有注册**——ai-proxy 只注册了缓冲版 `ProcessRequestBody`（main.go:113）。请求方向从架构上只有全量缓冲一种模式。

### 4.2 为什么必须缓冲

普通网关的路由/改写决策全靠 header（转发前就齐了），body 可纯透传。ai-proxy 的关键决策输入在 body 里面，见 `defaultTransformRequestBody`（provider.go:1443-1462）：

```go
stream := gjson.GetBytes(body, "stream").Bool()   // 读 stream → 决定响应侧 SSE/全量、改写 Accept header
model := gjson.GetBytes(body, "model").String()   // 读 model → 模型映射、路由、凭证选择
return sjson.SetBytes(body, "model", mappedModel) // 写 model → body 被修改
```

由此产生四重"绕不开"：

1. **JSON 字段顺序无保证**——`model` 可能是文档最后一个字段，想读到它就得拿全文档；跨 chunk 的 JSON token 也可能断在任意位置。
2. **有写操作**——Envoy wasm API 要求改 body 必须 pause + buffer（wasm filter 对 body 的访问模型是"暂停数据流 → 整段读取/替换"；逐 chunk 改写需要显式注册流式回调，而 ai-proxy 请求方向未注册，见 §4.1）。
3. **failover/retry 要重放**——body 转发出去就没了，换 token/换 provider 重试必须留副本。
4. **30+ provider 几乎全部实现 `RequestBodyHandler`**（含 openai/generic），接口检查几乎恒真。

### 4.3 缓冲的触发代码

**主触发（显式暂停）— main.go:316-321**：

```go
if hasRequestBody && hasRequestBodyHandler {
    _ = proxywasm.RemoveHttpRequestHeader(headerContentLength)  // 改 body 会变长度
    ctx.SetRequestBodyBufferLimit(defaultMaxBodyBytes)
    return types.HeaderStopIteration                            // Envoy 收到即暂停，开始积累 body
}
```

**兜底触发（wrapper 自动暂停）— plugin_wrapper.go:1132-1135**：即使插件没显式暂停，wrapper 检测到注册了 `ProcessRequestBody` 且未被 `DontReadRequestBody` 关闭，也会自动 `HeaderStopIteration`（判定函数 `shouldBufferRequestBody`，plugin_wrapper.go:1141-1144）。

**缓冲上限的实质 — plugin_wrapper.go:992-996**：`SetRequestBodyBufferLimit` 最终调 `proxywasm.SetProperty("set_decoder_buffer_limit", ...)`，设置 Envoy 解码缓冲区上限。

**请求过大时**：main.go:289-298 对**声明**超过 100MiB 的请求直接 413 拒绝——判定完全基于 `Content-Length` 头（含非法/溢出值，见 `requestContentLengthExceedsLimit`，main.go:329-359）。注意：**chunked 传输、无 `Content-Length` 的请求不会被预判 413**（找不到该头直接返回 false），只能靠 Envoy 解码缓冲区上限（`set_decoder_buffer_limit`）兜底，超限同样是中断而非优雅拒绝。

### 4.4 不缓冲的逃生口（现状已支持）

均通过 `ctx.DontReadRequestBody()` 把 wrapper 的 `needRequestBody` 置 false，从而短路两个触发点：

| 位置 | 条件 |
|---|---|
| main.go:225-228 | 路由没匹配到 provider |
| main.go:270-272 | Content-Type 不支持 |
| main.go:275-278 | path 不在 LLM API 列表 |
| main.go:322 | provider 未实现 RequestBodyHandler |
| plugin_wrapper.go:1108-1114 | 二进制 body / websocket（wrapper 自动关闭） |

---

## 5. 两层缓冲的本质区别

`HeaderStopIteration` 触发后，body 经过两个位置，性质完全不同：

```
客户端 chunk → Envoy 解码缓冲区 ──(原生堆, jemalloc, 弹性)──┐
                    │ 请求体到齐                              │
                    ▼                                       │
        plugin_wrapper.go:1176 (deliverBufferedRequestBody) │
        proxywasm.GetHttpRequestBody(0, bodySize)         ──┘ ← 拷贝点
                    ▼ 进入 wasm 线性内存
        onHttpRequestBody(ctx, config, body)  (main.go:363)
                    ├─ gjson 解析 / 重复字段检查        ← 线性内存再分配
                    ├─ provider.OnRequestBody → sjson   ← 转换输出，又一份
                    ▼
        ReplaceHttpRequestBody(finalBody)           ← 拷回 Envoy 缓冲区
```

| 层 | 位置 | 生命周期 | 性质 |
|---|---|---|---|
| Envoy 解码缓冲区 | 原生堆（jemalloc） | pause 期间积累，请求结束即释放 | **弹性**，无害 |
| `GetHttpRequestBody` 拷贝 + 转换输出 | wasm 线性内存 | 请求结束后 TinyGo GC 标记可复用，**但页不还给 OS** | **黏性**，RSS 高水位的主体 |

关键拷贝点 plugin_wrapper.go:1176：wasm host call 语义决定了这一步必然把 Envoy 原生缓冲区的字节拷贝进线性内存，之后的 gjson/sjson 操作与转换输出全在线性内存内分配。

时间维度注意：这份线性内存拷贝在**分配层面**是瞬态的（GC 回收后可被后续请求复用），在 **RSS 层面**是黏性的（高水位钉死）。

---

## 6. "不缓存"的可行空间与优化建议

### 6.1 无 handler 的透传已经不缓冲

`main.go:488-492`：provider 未实现任何 body 处理接口（`TransformResponseBodyHandler` / 流式处理 / Claude 转换）时，直接 `ctx.DontReadResponseBody()`，响应零缓冲；请求侧对应 main.go:322（provider 未实现 `RequestBodyHandler` 时 `DontReadRequestBody`）。

**注意适用范围**：openai/generic 等主流 provider **都实现了这些接口**（§4.2 第 4 点），所以对常见 provider 这个逃生口不生效——"OpenAI 兼容纯透传"部署下请求/响应实际上**仍被缓冲**，请求侧做的还是无效读写（见 §6.3）。要覆盖这类场景，靠的是 §6.3 的请求级缓冲决策改造，而非现状。

### 6.2 优化建议（按性价比排序）

| 优先级 | 做法 | 成本 | 效果 |
|---|---|---|---|
| ① | 客户端设 `stream: true` | 零改动 | 走已有 SSE 流式路径，峰值从 body×放大×并发 降到 chunk 级，量级差约 1000 倍（估算：MB 级 body×放大系数×并发 vs KB 级 chunk×常数因子，未实测） |
| ② | 调小 `defaultMaxBodyBytes`（100MiB → 10~20MiB） | 代码常量改动（main.go:31，无运行时配置项）+ 重新编译插件 | 请求侧超限走 413，把高水位上限钉死。**实施前先摸清非流式响应 P99 大小，避免误伤长 completion；响应侧超限时 Envoy 中断/重置响应流，客户端收到不完整响应（具体错误形态取决于 Envoy 版本与配置，未逐版本实测）** |
| ③ | 请求级缓冲决策（见 6.3） | 小改动 | 纯代理场景请求方向高水位归零，消除 Files 类误伤 |
| ④ | 修复 main.go:508 的 `string(chunk)` | 一行 | 流式路径每个 chunk 省一份拷贝 |
| ⑤ | 流式 JSON rewriter | 月级工程 | **不推荐现在做**。理论可行，但请求体比响应侧小两个数量级，收益撑不起跨 chunk 状态机的工程量和回归风险 |

### 6.3 请求级缓冲决策的现成缺口

`needToProcessRequestBody`（provider.go:1515）已按 apiName 区分要不要碰 body——Files/Batches 等管理类 API 返回 false（`OnRequestBody` 对它们是 no-op）。但缓冲决策在 main.go:316 只看 `hasRequestBodyHandler`（接口级），**没有用上这个函数**。

后果：向 Files API 上传大文件，ai-proxy 不会改它，却照样①被全量缓冲拷进线性内存，②被 100MiB 413 拒掉。同理，纯透传部署（无 `modelMapping`、无 body 级特性）时 `defaultTransformRequestBody` 的读写全是无效功。

改法：provider 暴露 `NeedsRequestBody(apiName, config) bool`，header 阶段为 false 时调 `ctx.DontReadRequestBody()`——plugin_wrapper.go:1176 的拷贝根本不会发生，body 以流式 chunk 形式穿过 Envoy，wasm 线性内存零接触。

**典型受益场景——vLLM**：vLLM 是 OpenAI 兼容后端，无需格式转换，其 provider 的响应转换已是纯 no-op（`TransformResponseBody` 原样返回，vllm.go:200-205），但接口实现仍触发双向全量缓冲；`TransformResponseHeaders` 还无条件删 `Content-Length`（vllm.go:197）为一个从不发生的修改付费。非 streaming 的 vLLM 响应=全量缓冲+原样返回，缓冲代价全额支付、变换收益为零。config-aware skip 落地后，vLLM + 无 `modelMapping` 的部署可双向零缓冲——跳过是零语义损失、纯赚。Claude/Bedrock 类真格式转换 provider 则跳不了。

### 6.4 省不掉的底线

- 真格式转换（Bedrock/Claude/Gemini 私有协议）——文档级重写，需要全文档；
- failover/retry 重放；
- 读取 `stream` 字段（除非扩展协议把它放 header）；
- 链路上其他插件的全量 body 需求（如 token 统计、审计）——Envoy 的 body 缓冲按 filter 逐级独立：任一 filter 声明需要全量 body，数据就在那个 filter 位置整段缓冲，ai-proxy 单方面跳过救不了全局。改造前先盘点整条插件链的 body 需求。

### 6.5 关键认知：省的不是内存总量，是"黏性"

即使插件完全不缓冲，数据照样过 Envoy 自己的连接/流控 buffer——总量没变。变化在于：缓冲在 wasm 线性内存里是黏性的（grow-only + V8 不归还），缓冲在 Envoy 原生堆里是弹性的（用完即还）。所以"不缓存"的真正意义是**把大 buffer 从黏性内存挪回弹性内存**，而非减少内存使用。

---

## 7. 附录：代码位置索引

**ai-proxy（plugins/wasm-go/extensions/ai-proxy/）**

| 位置 | 内容 |
|---|---|
| main.go:31 | `defaultMaxBodyBytes` = 100MiB |
| main.go:113 | `wrapper.ProcessRequestBody` 注册（缓冲版，无流式请求回调） |
| main.go:225-228 | 无 provider → `DontReadRequestBody` |
| main.go:270-278 | Content-Type / path 不支持 → 双向不读 body |
| main.go:289-298 | 请求 >100MiB → 413 |
| main.go:316-321 | 请求体缓冲主触发（HeaderStopIteration） |
| main.go:322 | 无 handler → `DontReadRequestBody` |
| main.go:363 | `onHttpRequestBody` 收到全量 body（已在线性内存） |
| main.go:457-458 | 错误响应体记录缓冲 |
| main.go:488-492 | 响应无需处理 → `DontReadResponseBody` |
| main.go:497 | `onStreamingResponseBody` 流式响应路径 |
| main.go:508 | debug 日志 `string(chunk)` 拷贝 |
| main.go:606 | `onHttpResponseBody` 全量变换 |
| main.go:811-819 | `checkStream`：非 SSE → 全量缓冲响应 |
| provider.go:1443-1462 | `defaultTransformRequestBody`（读 stream/model、写 model） |
| provider.go:1515 | `needToProcessRequestBody`（按 apiName，未被缓冲决策使用） |

**wrapper（github.com/higress-group/wasm-go@v1.2.1, pkg/wrapper/plugin_wrapper.go）**

| 位置 | 内容 |
|---|---|
| 312 | `ProcessStreamingRequestBody`（ai-proxy 未注册） |
| 757-768 | `NewHttpContext` 默认标志（注册了 body 回调 → needRequestBody=true） |
| 992-996 | `SetRequestBodyBufferLimit` → `set_decoder_buffer_limit` |
| 1108-1114 | 二进制 / websocket 自动关闭 body 读取 |
| 1132-1135 | 兜底 HeaderStopIteration |
| 1141-1144 | `shouldBufferRequestBody` 判定 |
| 1172-1190 | `deliverBufferedRequestBody`（1176 行为线性内存拷贝点） |

## 8. 范围说明：本文未覆盖的落地问题

以下运维/实测细节不在本文机制分析范围内，部分指向 `docs/operations/wasm-oom-monitoring/`（位于未合并的 `feat/wasm-oom-monitoring` 分支），其余留待后续实测补充：

- worker 数（Envoy concurrency）的配置、查看方式，与 Pod CPU 配额的关系（§1 第 3 点公式中的 N）；
- 插件 reload 的具体触发方式（任意配置变更即触发？）、线上是否断流、reload 后 RSS 回落水平；
- 响应侧超限中断在客户端/网关日志中的具体表现，及与上游错误的区分；
- 单插件 VM 线性内存用量的观测与归因方法（wasm-oom-monitoring 指标可覆盖）；
- buffer limit 调整的灰度发布与回滚方案；
- 放大系数（2~5 倍）、量级差（约 1000 倍）、请求体大小分布的实测基准。
