# Aegis

Aegis 是一个用 Go 开发的高性能 Agent 工具调用治理网关。

**Agent 可以自主决定调用什么工具，但不应该拥有不受约束的工具执行权限。**

Aegis 的目标是根据调用方身份、工具定义和策略决定是否执行请求，并由网关持有访问上游工具所需的凭据。

**当前已开放健康检查和受控工具调用。** 默认配置不注册工具，也不信任任何主体。当前版本用于本地开发和验证。

[下载 v0.1.0](https://github.com/haonox/Aegis/releases/tag/v0.1.0) · [更新日志](CHANGELOG.md) · [版本验收与性能基线](docs/v0.1.0-acceptance.md) · [Apache-2.0](LICENSE)

[工具调用协议 v1](docs/tool-call-v1.md) 定义请求、响应与错误码。[身份认证模块](docs/auth.md) 将 Bearer 令牌映射到主体。[静态工具注册表](docs/registry.md) 按工具名查找固定目标并校验参数。[策略引擎](docs/policy.md) 根据主体、工具和参数决定是否授权。[HTTP 执行器](docs/executor.md)只向固定目标发送通过授权的参数。[审计模块](docs/audit.md)在每次调用结束时向标准输出写一行 JSON，记录授权决定和执行结果。运行日志写入标准错误流。

## 从发布包启动

下载与系统和架构对应的压缩包，用同一版本的 `SHA256SUMS` 校验后解压。在解压目录中执行以下命令。Windows 用户将 `./aegis` 替换为 `.\aegis.exe`。

```sh
./aegis -version
./aegis -config configs/aegis.yaml -check-config
./aegis -config configs/aegis.yaml
```

默认监听 `127.0.0.1:8080`。访问 `GET /healthz` 检查服务。要开放工具调用，请参阅[工单配置](configs/policy.yaml)与[上游契约](docs/executor.md)。

## 从源码运行

准备 Go 1.26 或更高版本。在仓库根目录运行本地工单演示，查看每种请求的 HTTP 状态、上游调用次数和审计结果。演示结束后网关和模拟服务会自动关闭。

```sh
make demo
```

单独启动默认配置的网关可运行以下命令。

```sh
make run
```

在另一个终端检查服务。

```sh
curl -fsS http://127.0.0.1:8080/healthz
```

预期返回 HTTP 200 和以下 JSON。

```json
{"status":"ok"}
```

健康检查只反映 HTTP 服务能否响应。按 Ctrl+C 或发送 SIGTERM 后，服务停止接收新连接，默认等待进行中的请求最多 10 秒。

如果没有 Make，可以直接运行 `go run ./cmd/aegis -config configs/aegis.yaml`。

## 配置和命令行

`make run` 读取[示例配置](configs/aegis.yaml)。直接运行 `./bin/aegis` 时使用相同的内置默认值。传入 `-config` 后，文件中的字段会覆盖默认值。配置仅在启动时读取。

```sh
make build
./bin/aegis -version
./bin/aegis -config configs/aegis.yaml -check-config
./bin/aegis -help
```

`-check-config` 只校验配置，不占用端口。文件不存在、空文档、多个 YAML 文档、未知字段、重复字段和无效配置值都会导致校验失败。正常退出码为 `0`，配置或服务错误为 `1`，命令行用法错误为 `2`。

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `server.listen` | `127.0.0.1:8080` | 显式 IP 地址和端口，IPv6 示例为 `[::1]:8080` |
| `server.read_header_timeout` | `5s` | 读取请求头的时限 |
| `server.read_timeout` | `5s` | 读取整个请求的时限 |
| `server.max_request_bytes` | `1048576` | 客户端请求体字节上限 |
| `executor.timeout` | `5s` | 上游请求与响应读取时限 |
| `executor.max_response_bytes` | `1048576` | 上游响应体字节上限 |
| `executor.token_env` | `{}` | 工具名到上游令牌环境变量名的映射 |
| `server.write_timeout` | `15s` | 写入响应的时限 |
| `server.idle_timeout` | `60s` | 保持连接时等待下一个请求的时限 |
| `server.shutdown_timeout` | `10s` | 停机时等待请求完成的时限 |
| `log.level` | `info` | 最低日志级别，可选 `debug`、`info`、`warn`、`error` |
| `log.format` | `json` | 可选 `json`、`text`，服务日志写入标准错误流 |
| `tools` | `[]` | 工具列表，默认不注册工具。参见[工单示例](configs/tickets.yaml) |
| `auth.token_env` | `{}` | 主体 ID 到令牌环境变量名的映射。默认拒绝所有凭据。参见[认证示例](configs/auth.yaml) |
| `policy.rules` | `[]` | 授权规则，默认拒绝，显式拒绝优先。有规则时必须设置 `policy.version`。参见[工单授权示例](configs/policy.yaml) |

用 `make check-config CONFIG=configs/tickets.yaml` 校验示例工具定义。这个命令不会连接上游，也不会授予工具执行权限。

超时值必须为正，且带时间单位，例如 `500ms` 或 `5s`。如需切换端口或日志格式，可将下面的内容保存到已被 Git 忽略的 `configs/aegis.local.yaml`。

```yaml
server:
  listen: "127.0.0.1:9090"
log:
  format: text
```

```sh
make check-config CONFIG=configs/aegis.local.yaml
make run CONFIG=configs/aegis.local.yaml
```

## 参与开发

用 `make check` 运行基础检查，`make acceptance` 复现 CI 的版本验收。运行 `make baseline` 测量本机各阶段耗时、吞吐量和延迟分位数。详见[贡献指南](CONTRIBUTING.md)和[开发计划与验收标准](docs/development-plan.md)。

## 许可证

Aegis 采用 [Apache License 2.0](LICENSE)。二进制发行包中的第三方组件及其许可声明见 [NOTICE](NOTICE)。
