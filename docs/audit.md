# 工具调用审计

每个进入 `POST /v1/tools/call` 处理器的请求在结束时生成一条事件。服务模式下，标准输出每行一条 JSON，运行日志写入标准错误流。`log.level` 和 `log.format` 只影响运行日志。健康检查、路由未匹配和进入处理器前被 HTTP 服务器拒绝的请求不生成工具审计。

## 本地查看

在仓库根目录启动网关，将事件追加到仅供本地使用的文件。以下权限掩码对新建文件生效。

```sh
umask 077
make build
./bin/aegis -config configs/aegis.yaml >> audit.jsonl
```

在另一个终端发起一次未认证调用。

```sh
curl -i -X POST http://127.0.0.1:8080/v1/tools/call
tail -n 1 audit.jsonl
```

默认配置下会收到 HTTP 401。响应和事件的 `request_id` 相同。事件示例如下。

```json
{"timestamp":"2026-12-29T08:30:00.123Z","request_id":"L7GH3FGZQGY6L3ZMAYXLAUUEWE","principal":"","tool":"","policy_version":"default-deny","decision":"not_evaluated","rule_id":"","reason":"","execution":"not_started","error_code":"unauthenticated","http_status":401,"duration_us":72}
```

## 如何读一条记录

| 字段 | 含义 |
| --- | --- |
| `timestamp`、`duration_us` | 进入处理器时的 UTC 时间，以及从此时到尝试写完响应或提前结束的微秒数。耗时不含等待审计写锁及输出的时间 |
| `request_id` | 网关在认证前生成的 ID。如有上游请求，使用同一值作为 `X-Request-ID` |
| `principal`、`tool` | 主体来自认证结果，工具名来自协议解码成功的输入。未确定时留空。未注册的合法工具名也会出现 |
| `policy_version` | 当前策略版本，默认值为 `default-deny`。是否实际求值以 `decision` 为准 |
| `decision` | `not_evaluated` 表示在策略求值前结束，`deny` 表示拒绝，`allow` 表示授权，`error` 表示求值异常 |
| `rule_id`、`reason` | 相关规则 ID 和[策略原因](policy.md)。默认拒绝没有规则 ID，未求值时两项均为空 |
| `execution` | 未进入执行器为 `not_started`。执行器的结果为 `succeeded`、`failed`、`timed_out` 或 `canceled` |
| `error_code` | [协议错误码](tool-call-v1.md)，成功为空。写响应前发现客户端取消时为 `client_canceled` |
| `http_status`、`response_write_failed` | 处理器尝试发送的状态码，未写响应时为 0。仅在写响应体返回错误或短写时附加 `response_write_failed: true`。写入成功也无法保证客户端已收到数据 |

例如，`decision=deny` 和 `execution=not_started` 表示策略拒绝了请求。`decision=allow` 和 `execution=timed_out` 表示已授权，但执行超时。超时或取消不能证明上游没有产生副作用，请勿据此自动重试。

## 输出与故障处理

- 事件按固定字段构造，不复制凭据、请求头、查询参数、工具参数、目标地址、响应正文或原始错误。主体和规则 ID 仍属于内部数据，需要限制读取权限。
- 每个进程同步写入，写锁防止并发事件混行。正常停机等待处理器完成。慢消费者会增加客户端等待时间，持续阻塞会影响请求和停机。
- 写入失败或短写时，网关尝试在标准错误流以 `ERROR` 级别记录 `audit write failed` 和脱敏后的 `audit_event`。网关保留原执行结果，不重试工具调用。短写可能留下不完整的行。
- 首版不提供持久化确认、轮转或防篡改。进程崩溃、强制停机或两个输出流同时不可用时，可能丢失事件。部署时需分别采集两个流、监控写入失败并设置留存期限。

## 验证与基准

`make demo` 使用本地工单服务核对响应、上游调用和审计事件。以下命令可单独检查并发写入、失败处理和调用开销。

```sh
go test -race ./internal/audit ./internal/server
go test -run='^$' -bench='Benchmark(Record|ToolCall)$' -count=3 -benchtime=700ms -benchmem ./internal/audit ./internal/server
```

在 Linux amd64、Ryzen 7 6800HS、Go 1.27.4 上，三轮串行基准的中位数如下。工单链路使用两段回环 HTTP 和两条策略规则。审计输出为 `io.Discard`，包含编码和加锁，不包含磁盘或采集器开销。

| 基准 | 时间/次 | 分配次数/次 |
| --- | ---: | ---: |
| 工单链路，接入前 `b7ae233` | 156.68 µs | 253 |
| 工单链路，接入审计后 | 161.21 µs | 256 |
| 单条审计事件 `BenchmarkRecord` | 1.12 µs | 3 |

回环测试受调度影响，接入前三轮的耗时范围为 156.49 至 230.53 µs。中位数差值不足以单独确定审计的实际延迟成本。试点还需使用真实采集器测量并发吞吐量和尾延迟。
