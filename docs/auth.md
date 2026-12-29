# 静态 Bearer 身份认证

Aegis 将调用方令牌映射到服务端配置的 `call.Principal`。认证只确定主体，后续策略负责决定它能否执行某项工具操作。工具调用路由启用认证，健康检查独立开放。

## 配置和校验

在本地 YAML 中按主体 ID 指定环境变量名。每个主体对应一个令牌。不要把令牌值、用户口令或上游工具凭据写进 YAML。

```yaml
auth:
  token_env:
    support: AEGIS_SUPPORT_TOKEN
```

在仓库根目录用临时随机值验证[示例配置](../configs/auth.yaml)。以下命令使用 OpenSSL 生成 32 个随机字节，不输出令牌。

```sh
AEGIS_SUPPORT_TOKEN="$(openssl rand -hex 32)" make check-config CONFIG=configs/auth.yaml
go test -v -run 'TestRejectBeforeReadingBody|TestVerifiedTicketCall' ./internal/protocol/v1 ./internal/server
```

- 不配置主体时允许服务启动，认证器拒绝所有令牌。
- 主体 ID 长度为 1 至 128 个 ASCII 字符，首字符为字母或数字，其余还允许点、下划线和连字符。
- 令牌区分大小写。字符集沿用 [RFC 6750 §2.1](https://www.rfc-editor.org/rfc/rfc6750.html#section-2.1)。Aegis 额外要求去掉尾部填充后至少 32 个字符，含填充总长不超过 4096 字节。长度校验无法判断随机性，应使用独立生成的高熵令牌。
- 环境变量缺失、值为空、令牌格式无效或多个主体使用相同令牌时，启动和 `-check-config` 均失败。令牌不做自动去空格或换行处理。

## 调用约定

客户端只使用 `Authorization: Bearer <token>`。按 [RFC 9110 §11.1](https://www.rfc-editor.org/rfc/rfc9110.html#section-11.1)，认证方案名称不区分大小写。适配器不从 Cookie、查询参数或请求体提取凭据。传输真实令牌时须使用 TLS，参见 [RFC 6750 §5.3](https://www.rfc-editor.org/rfc/rfc6750.html#section-5.3)。

1. 工具调用处理器先生成独立请求 ID 并开始[审计](audit.md)，再调用 `v1.Authenticate`。缺失、重复、格式有误或无法匹配的凭据统一返回 HTTP 401、`WWW-Authenticate: Bearer realm="aegis"` 和协议错误 `unauthenticated`。失败时不读取正文或查询工具。
2. 成功后，适配器从传给后续处理器的请求副本移除 `Authorization` 头。处理器必须使用网关生成的请求 ID 和适配器验证的主体调用 `call.Bind`，不能信任客户端声明的主体、角色或请求 ID。
3. [授权入口](policy.md)将主体绑定、工具解析和策略求值串联起来。上游请求须独立构造，不转发客户端凭据。

## 轮换和限制

认证器在启动时构建只读索引，只保留令牌的 SHA-256 摘要和主体。环境变量仍由进程环境持有，外层中间件仍能看到原始请求头，不要记录完整环境或请求头。启动配置日志记录工具数、主体数和策略版本。

当前令牌不会自动过期。轮换时更新环境变量，撤销时移除主体映射和引用该主体的策略规则，随后重启所有实例。运行中的索引不会随环境变化自动更新。
