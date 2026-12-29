# 静态工具注册表

Aegis 在启动时将本地 YAML 中的 `tools` 编译为只读注册表。默认没有注册工具。配置变更需要重启，启动和 `-check-config` 使用相同的校验逻辑。任何一条定义不合法都会使整份配置加载失败。

## 配置工单工具

```yaml
tools:
  - name: ticket.read
    target: http://127.0.0.1:9091/tickets/read
    parameters:
      project:   {type: string, required: true}
      ticket_id: {type: string, required: true}
```

完整的[示例配置](../configs/tickets.yaml)还注册了 `ticket.delete`。可在仓库根目录运行以下命令，无需启动上游服务。

```sh
make check-config CONFIG=configs/tickets.yaml
go test -v -run '^TestTicketContract$' ./internal/registry
```

| 字段 | 约束 |
| --- | --- |
| `name` | 唯一的[协议工具名](tool-call-v1.md)，区分大小写，按完整名称匹配 |
| `target` | 固定的 HTTP 或 HTTPS 绝对 URL，禁止内嵌凭据、查询串、片段和花括号模板。执行器以 POST 发送 JSON |
| `parameters` | 以参数名为键的映射。省略或为空时只接受空对象。未声明的参数一律拒绝 |
| `type` | 必填，可选 `string`、`boolean`、`number` |
| `required` | 默认为 `false`。可选参数可以省略，传入时仍要通过类型校验 |

字符串不能是空串或纯空白，其他字符串保留原值。数字沿用协议解码器的 `json.Number`，不转换为浮点数。布尔值 `false` 有效。当前不接受 `null`、对象或数组，也不会把字符串转换为布尔值或数字。

## 调用边界

1. `registry.New` 校验定义并复制参数表。构造完成后只有并发读取，无运行时增删接口。`Lookup` 供可信内部代码按名称查询，不返回可修改的参数表。
2. 认证层验证主体并调用 `call.Bind`。注册表只检查调用结构，不能验证凭据。调用方接着使用 `Registry.Resolve` 查找目标并核对参数，失败时没有可用目标。
3. 成功后，`Resolved.Target()` 来自注册表，`Resolved.Call()` 返回已校验参数的独立副本。后续策略和执行器须从同一个 `Resolved` 读取，不得改用原始输入、拼接客户端地址或跟随重定向。
4. 注册成功不授予执行权限。跨项目查询和删除只要符合工单参数定义，都能通过注册表。后续策略须分别判定主体能否访问该项目、执行该操作。

注册表不连接上游，不检查目标可达性，也不存储凭据。[执行器](executor.md)按工具加载单独的上游凭据。使用 `make demo` 可验证完整 HTTP 链路。
