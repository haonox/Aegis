# 工具授权策略

Aegis 默认拒绝工具调用。只有经过认证、通过注册表校验、命中至少一条允许规则且没有命中拒绝规则的请求，才能获得执行目标。策略求值出错时也不允许执行。

## 工单示例

[完整示例](../configs/policy.yaml)同时配置客服身份、两个工具和下列规则。客服只能读取项目 `alpha` 的工单。即使将来新增允许删除工单的规则，现有的显式拒绝仍然优先。

```yaml
policy:
  version: tickets-v1
  rules:
    - id: support-read-alpha
      effect: allow
      principal: support
      tool: ticket.read
      equals:
        project: alpha
    - id: support-no-delete
      effect: deny
      principal: support
      tool: ticket.delete
      all_arguments: true
```

在仓库根目录校验配置并运行授权测试。测试使用模拟执行入口，不访问示例 URL。要通过真实 HTTP 连接验证网关和模拟上游，可运行 [执行器演示](executor.md)。

```sh
AEGIS_SUPPORT_TOKEN="$(openssl rand -hex 32)" make check-config CONFIG=configs/policy.yaml
go test -v -run TestTicketAuthorization ./internal/gateway
```

| 请求 | 内部决定 | 模拟执行入口调用次数 |
| --- | --- | --- |
| 客服读取 alpha | `explicit_allow`，命中 `support-read-alpha` | 1 |
| 客服读取 beta | `default_deny`，无匹配规则 | 0 |
| 客服删除 alpha | `explicit_deny`，命中 `support-no-delete` | 0 |
| 未认证、未知工具、参数不合法 | 未进入策略引擎 | 0 |

## 编写规则

- 有规则时必须声明 `version`。版本和规则 ID 限 1 至 128 个 ASCII 字符，首字符为字母或数字，其余还允许点、下划线和连字符。规则 ID 在一份策略内唯一。版本由配置维护者指定，修改规则时应同步更新版本。未配置策略时使用 `default-deny`。
- `principal` 和 `tool` 分别精确匹配已配置的主体 ID 和注册工具名，区分大小写，不支持通配符。`effect` 只接受 `allow` 或 `deny`。
- 规则必须给出非空的 `equals` 或显式指定 `all_arguments: true`，二选一。后者匹配通过工具参数校验的所有调用。遗漏限制条件不会自动放宽权限。
- `equals` 中所有条件同时成立才命中。缺少可选参数时，引用它的规则不匹配。未列出的参数仍受注册表约束。若要限制可选参数，优先使用要求该参数存在的允许规则。
- 条件值的类型必须与工具定义一致。字符串按原值比较，布尔值和字符串不互转。数字按十进制精确比较，`1`、`1.0` 和 `1e0` 相等。为限制计算开销，参与比较的数字限 256 字节，指数在 -1024 至 1024 之间。配置中的越界数值阻止启动，请求中被比较的越界数值导致求值失败。

启动与 `-check-config` 都会校验规则和引用。整份配置在启动时生效，更新需要重启。空规则集不授予任何权限。

## 决策和执行边界

`Gateway.Authorize` 接收认证适配器生成的请求 ID、已验证主体以及协议输入，依次调用 `call.Bind`、`Registry.Resolve` 和 `Policy.Evaluate`。策略引擎只读取同一注册表生成的参数快照。授权成功时网关将 `registry.Resolved` 封装为 `gateway.Authorized`。执行器只接受该类型，不重新解析请求或重新选择目标。

- 引擎按主体和工具查找候选规则。遇到匹配的拒绝规则立即拒绝，否则记录第一条命中的允许规则。没有命中时默认拒绝。
- 对内返回 `call.Decision`，包括授权结果、原因、策略版本和适用的规则 ID。对外的拒绝响应使用 HTTP 403 和 `permission_denied`。快照不匹配或求值失败使用 HTTP 500 和 `internal_error`。两种失败都不返回可执行目标。
- 候选规则按顺序逐条检查。大量规则集中在同一个主体和工具时，求值耗时随候选数量增长。下列微基准分别覆盖单规则、1000 个不同主体和同一主体同一工具的 1000 条规则，使用字符串等值条件，不含认证、网络或上游执行。

```sh
go test -run='^$' -bench=BenchmarkEvaluate -benchmem ./internal/policy
```
