# HTTP 工具执行器

网关对外提供 `POST /v1/tools/call`。认证、协议解码、注册表校验和策略求值全部通过后，执行器向注册目标发送一次 POST。默认配置没有主体、工具或授权规则，无法执行工具。

## 本地演示

```sh
make demo
```

演示运行集成测试，使用临时回环端口启动真实网关与模拟 HTTP 工单服务。无需设置环境变量或启动其他进程。用例验证 HTTP 状态、实际的上游请求次数和[审计事件](audit.md)，结束后自动关闭监听器。

| 请求或上游行为 | HTTP 状态 | 上游次数 |
| --- | --- | --- |
| 客服读取 alpha 工单 | 200 | 1 |
| 跨项目读取或删除 | 403 | 0 |
| 未认证、工具未注册、参数无效 | 401、404、422 | 0 |
| 请求过大、媒体类型错误 | 413、415 | 0 |
| 策略与注册表快照不匹配 | 500 | 0 |
| 上游返回重定向、错误状态或超大响应 | 502 | 1 |
| 上游处理超时 | 504 | 1 |

## 上游契约

[工单配置](../configs/policy.yaml)中的 `ticket.read` 指向 `http://127.0.0.1:9091/tickets/read`。单独启动该配置时，需要自行运行匹配的上游服务。演示会将地址换成临时端口。

对已授权的工单读取，执行器只发送校验后的参数对象。

```json
{"project":"alpha","ticket_id":"T-42"}
```

- `Gateway.Authorize` 仅在授权成功时生成 `gateway.Authorized`。执行器检查其所属注册表，并从同一快照读取固定目标与参数。不会透传客户端原始正文、URL、查询串、Cookie 或请求头。
- 上游请求携带 `Content-Type: application/json`、`Accept: application/json` 和网关生成的 `X-Request-ID`。可按工具单独配置上游 Bearer 令牌。执行器复用连接，不使用环境代理，不跟随重定向，不主动重试。
- 上游应返回 2xx 和单个 UTF-8 JSON 值。网关保留数字精度，将该值放入 [v1 响应](tool-call-v1.md)的 `result`。204 映射为 `null`。其他空响应、无效 JSON、非 2xx、响应超限及连接失败映射为 502。上游错误正文和头部不会转发给客户端。
- 客户端断开时网关取消上游请求。超时返回 504。取消和超时都无法证明上游没有产生副作用，执行写操作时须由业务方处理幂等与结果核对。

## 配置

可以在本地配置中加入以下字段。将 `executor.token_env` 中的工具名对应到自己的注册表，并通过网关进程的环境变量提供令牌。未配置映射的工具不发送认证头。

```yaml
server:
  read_timeout: 5s
  max_request_bytes: 1048576
executor:
  timeout: 5s
  max_response_bytes: 1048576
  token_env:
    ticket.read: AEGIS_TICKET_READ_TOKEN
```

- `server.max_request_bytes` 约束整个客户端请求体，`executor.max_response_bytes` 约束上游响应体。两者默认均为 1 MiB，分块传输同样受限。最终响应另含网关封装。上游响应头上限为 64 KiB。
- `executor.timeout` 从构建上游请求起覆盖连接、发送及读取响应。调整时请为 `server.write_timeout` 留出读取客户端正文、调用上游和写回结果的时间。
- 上游令牌在启动时加载。工具未注册、环境变量名非法、凭据缺失、格式错误或与任一调用方令牌相同时，配置检查失败。令牌变更需重启生效。仅向可信上游发送真实凭据，生产接入应使用 HTTPS，并从网络和凭据两方面阻止 Agent 绕开网关。

## 性能验证

```sh
go test -run='^$' -bench=BenchmarkToolCall -benchmem ./internal/server
```

基准在同一进程中串行发起请求，包含客户端、两段回环 HTTP 通信、认证、解析、授权、执行器和模拟上游。它用于比较整条链路的变化，无法单独给出网关开销或并发吞吐量。基准包含审计编码和写锁，使用 `io.Discard` 接收事件。需要对照直连、放行与拒绝路径时，运行 [`make baseline`](v0.1.0-acceptance.md)，其中网关将审计事件写入临时文件。
