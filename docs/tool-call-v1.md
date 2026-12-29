# 工具调用协议 v1

本文定义 v0.1.0 的首个 HTTP/JSON 契约。当前网关已启用调用路由。URL 中的 v1 表示协议版本，独立于网关发布版本。

## 调用

一次请求只调用一个工具。客户端使用 `POST /v1/tools/call`，正文为 UTF-8 JSON 对象。请求必须携带唯一的 `Content-Type: application/json`，允许声明 UTF-8 字符集，暂不接受 `Content-Encoding`。网关先为每次尝试生成独立的 `request_id`，再由[认证适配器](auth.md)从唯一的 `Authorization: Bearer <token>` 头验证调用方。认证失败直接返回 401，不解析正文。

```json
{
  "tool": "ticket.read",
  "arguments": {"project": "alpha", "ticket_id": "T-42"}
}
```

- 顶层只接受 `tool` 和 `arguments`，两者必填，字段名区分大小写。拒绝重复键（包括嵌套对象）、多个 JSON 值及超过 64 层的容器嵌套，根对象计为第一层。
- `tool` 是 1 至 128 字节的工具名，按点分段。每段以小写英文字母开头，其余字符可为小写英文字母、数字或下划线。例如 `ticket.read` 和 `search_v2`。
- `arguments` 必须是对象，无参数时传 `{}`。参数名、类型、必填项及额外字段由注册工具的参数定义进一步校验。数字在解码时保留原始精度。
- 请求体不能指定主体、角色、请求 ID、策略或上游地址。参数中的同名字段仅是业务数据，不能参与身份构造或改变执行目标。协议解析成功不代表工具已获授权。

## 结果

成功返回 HTTP 200，`result` 可为任意 JSON 值，包含 `null`。所有调用响应都携带网关生成的非空 `request_id`，用于关联审计事件，不提供幂等保证。

```json
{"request_id":"req_01","result":{"ticket_id":"T-42","status":"open"}}
```

失败响应只包含请求 ID 和错误对象。调用方按稳定的 `code` 分支。公开消息不得包含策略详情、凭据、参数或上游原始错误。

```json
{"request_id":"req_02","error":{"code":"permission_denied","message":"permission denied"}}
```

| HTTP | code | 条件 |
| --- | --- | --- |
| 400 | `invalid_request` | JSON 或请求结构不合法、工具名不合法 |
| 401 | `unauthenticated` | 凭据缺失或无效 |
| 403 | `permission_denied` | 策略拒绝，含未命中允许规则 |
| 404 | `tool_not_found` | 身份验证通过后，未找到注册工具 |
| 413 | `request_too_large` | 请求体超过 server.max_request_bytes |
| 415 | `unsupported_media_type` | 请求媒体类型或编码不受支持 |
| 422 | `invalid_arguments` | 参数不符合注册工具的定义 |
| 500 | `internal_error` | 策略求值失败、内部错误或未知错误码 |
| 502 | `upstream_error` | 上游调用失败 |
| 504 | `upstream_timeout` | 上游超时，执行结果可能未知，不自动重试 |

## 领域边界与验收

1. 协议适配器只解析出 `call.Input`。接入层将其与已认证的 `Principal` 和网关请求 ID 绑定成 `call.Call`。无效凭据仍应产生可关联的失败记录。
2. 注册表用工具名精确查找定义。首轮工单场景下，`ticket.read` 和 `ticket.delete` 均只接受两个非空字符串 `project`、`ticket_id`。上游目标和凭据由服务端控制。
3. 策略和执行器共享经校验的参数，禁止重新解析客户端原文。默认决策拒绝。示例规则仅当主体为 `support`、工具为 `ticket.read` 且 `project` 为 `alpha` 时允许。策略求值出错时禁止执行。
4. 授权决定与执行结果分开记录。[内部审计](audit.md)包含请求 ID、主体、工具、策略版本、决定及原因、执行结果和耗时。初始阶段无法确定的字段留空，原始参数和返回正文不进审计。

[工单验收矩阵](development-plan.md)覆盖完整调用链。运行 `make demo` 可通过本地 HTTP 连接验证身份认证、协议、[注册表解析](registry.md)、[策略授权](policy.md)和[上游执行](executor.md)，并检查实际调用次数。
