# 贡献指南

## 代码组织

- `cmd/aegis` 解析命令行参数，初始化日志和监听器，处理进程信号。
- `internal/config` 负责配置默认值、解析与校验。修改配置时同步更新示例和 README。
- `internal/auth` 按静态令牌验证主体。[认证适配器](docs/auth.md)负责提取 HTTP 凭据，认证核心不依赖 HTTP。请勿将凭据加入错误、日志或审计字段。
- `internal/call` 定义调用主体、工具输入、策略决定和执行结果。领域类型不依赖 HTTP。
- `internal/protocol/v1` 实现[工具调用协议](docs/tool-call-v1.md)的 JSON 编解码和错误映射。改变契约时同步更新示例和测试。
- `internal/registry` 负责[静态工具注册](docs/registry.md)、精确查找和参数校验。修改参数类型时须检查快照隔离，新增可变类型时必须处理深拷贝。
- `internal/policy` 编译并评估[工具授权策略](docs/policy.md)。修改匹配语义时须验证默认拒绝、规则冲突与求值失败。
- `internal/gateway` 串联主体绑定、工具解析和授权，只有授权成功才返回执行目标。
- `internal/executor` 只执行授权成功的快照。变更上游请求行为时，使用[本地演示](docs/executor.md)验证请求次数、凭据隔离和超时取消。
- `internal/audit` 记录[工具调用事件](docs/audit.md)。变更字段时同步更新文档及脱敏测试，验证失败路径和并发写入。禁止记录原始请求、响应或错误。
- `internal/server` 管理 HTTP 路由、超时和停机流程。后续新增的权限决策应独立于具体协议，并能在不启动 HTTP 服务的情况下测试。

优先使用标准库。新增依赖时说明用途，运行 `go mod tidy` 并一并提交依赖文件的变更。请勿提交凭据和真实工具调用数据。

## 本地验证

需要 Go 1.26+ 和 Make。Linux 下运行竞态检测还需要启用 CGO 并安装 C 编译器。

| 命令 | 用途 |
| --- | --- |
| `make build` | 将可执行文件写到 `bin/aegis` |
| `make demo` | 启动临时网关和模拟工具，验证 HTTP 链路后自动退出 |
| `make fmt` | 格式化 Go 源码 |
| `make test` | 执行单元测试和本地 HTTP 测试 |
| `make race` | 运行竞态检测 |
| `make bench` | 运行全部 Go 基准并报告内存分配 |
| `make baseline` | 运行[版本基线](docs/v0.1.0-acceptance.md)的阶段基准及三条 HTTP 路径的并发对照 |
| `make acceptance` | 执行基础检查、工单演示、版本与配置验证、并发调用和审计核对 |
| `make check` | 检查格式、静态分析、测试、竞态、构建、配置、模块和版本输出 |

提交前运行 `make check`。GitHub Actions 在 push 和 pull request 时使用 Go 1.26 和 1.27 执行 `make acceptance`。CI 中带竞态检测的短跑只检查正确性，性能对比请单独运行 `make baseline`。

## 变更和评审

每个变更聚焦一个可复现的行为。提交信息采用 Conventional Commits，例如 `feat(config): validate shutdown timeout`。在 PR 中说明改动原因、外部行为变化和验证步骤。

- 修复缺陷时补一个能复现问题的测试。配置和授权逻辑优先使用表驱动测试。
- 涉及权限、协议或信任边界时，先更新[验收用例](docs/development-plan.md)。拒绝路径必须验证上游没有收到请求。
- 调整调用链性能时，附上相同环境和负载下的前后结果。`BenchmarkHealth` 测进程内健康检查，包含测试响应记录器的开销。`BenchmarkDecodeRequest` 测示例工单请求的解码。两者均不能用于推算网关吞吐量。
