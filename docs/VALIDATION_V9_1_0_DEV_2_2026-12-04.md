# v9.1.0-dev.2 测试与 Hytron 更新记录

日期：2026-12-04（Asia/Shanghai）。发行源码为 `88d6bfa4080ee83c40fb7784b1e819a34d9f7096`，分支 `codex/multicore-local-mailbox`。最终 Windows/Linux 包均从干净提交构建，清单 `source_dirty=false`。

本轮完成首批源码验收、相关回归、Windows/Debian 发行包进程检查和 Hytron 开发版更新。**整体正式验收仍为 `NOT_ACCEPTED`**：后续故障矩阵、真实跨机和真人 TG 等尚未完成，不能把本报告当成正式版放行。未发布 GitHub，未向 TG 发送测试消息。

## 测试结果

| 范围 | 结果 | 证据／限制 |
| --- | --- | --- |
| A01–A08 首批源码用例 | 8 PASS、0 FAIL、0 SKIP；8 个要求具名子例均 PASS | 最终提交：`output/coordination-acceptance/batch1-kjxcsqq4/results.json` |
| 邮箱、实例、权限、设置、固定工具相关回归 | 34 个顶层 PASS、无失败 | `output/coordination-acceptance/regression-20261204.jsonl`；执行于最后的 chat-only 修复之前，不称为最终提交全量回归 |
| chat-only 修复后专项 | `TestCoordinationExactRemoteWriteAndRoomReply`、`TestCoordinationChatOnlyDoesNotRequireTools` 通过 | 临时 PG，`go test ./internal/harness -run '^TestCoordination'` |
| 静态检查 | `go vet ./internal/coord ./internal/harness ./cmd/freeagent` 通过 | 未运行所有包的全量行为测试 |
| Windows 最终 ZIP | 清单及逐文件散列一致，11 项真实进程检查全通过 | 全新解压：`output/coordination-acceptance/package-win-e2x3rdfi/evidence/local-drh3eb9k/results.json` |
| Debian 12.15 最终 tar.gz | 清单、CLI 版本及逐文件散列一致，11 项真实进程检查全通过 | 独立 `freeagent-v91-validation` unit，非 root 服务用户；远端 `/var/tmp/freeagent-v91-qa-20261204/validation.json` |
| 旧程序兼容 | 隔离 A/B 停止接单并解绑后，旧生产程序均能通过 doctor | `/var/tmp/freeagent-v91-qa-20261204/rollback-validation.json`；仅合成数据，不是生产数据恢复演练 |
| Hytron 更新 | 成功；Owner/TG 连接器 active、doctor OK、公网 HTTPS 正常 | 23:40（北京时间）复核，`deployment.json`、`final-verification.json` |

不同命令存在重叠，不相加为独立测试总数。首轮原始失败保存在 `output/coordination-acceptance/batch1-vih7m7rt/results.json`；修复后的中间运行在 `batch1-svhqs0m0`，最终结论以前表的干净提交证据为准。

11 项进程检查分别是：双 Owner、独立托管 PG、跨实例访问凭据拒绝、CLI 委派闭环、静默收件不新增 A Run、停止 B 后 A 继续对话、共享文档、调度任务、讨论室单次回复、明确审批后的远端新建文件，以及日志没有启动访问凭据。采用真实 Owner/PG/回环 HTTP 和合成模型；不能代替真实 HTTPS 跨机、浏览器操作或 TG 群内验收。

## 测试发现并修复的问题

1. **调度饥饿。** 前 128 项因目标不在线而不能执行时，第 129 项即使目标在线也一直无法被扫描。`internal/coord/scheduler.go` 改用持久扫描游标，尾部回绕，单项错误不挡其他独立任务。内部游标键不能由业务请求号创建。`TestDev1SchedulerReadyJobBehindUnavailableTargets` 验证第 129 项恰好派给 B，未给 C 派单。
2. **CLI 显式 JSON 被默认参数覆盖。** `cmd/freeagent/coordinate.go` 在提供 JSON arguments 时保留原值；仅无显式 JSON 时组装布尔参数。Windows/Linux 真实进程检查通过该入口启用任务和逐项写入审批。
3. **开启协作后普通对话失败。** 对只声明聊天能力、不能调用工具的模型，原实现仍暴露可选协作工具，模型校验因此拒绝普通对话。`internal/harness/coordination_tools.go` 根据当前操作许可和模型能力隐藏可选工具。新用例 `TestCoordinationChatOnlyDoesNotRequireTools` 及两平台“停止 B 后 A 继续对话”检查通过。

## 可重复命令

在仓库根运行。Go 使用 `C:/Users/endin/.cache/codex-go/1.26.5/go/bin/go.exe`；所有源码行为测试经包装器使用临时 PG、临时 Key 和数据目录。

```powershell
$env:PATH='C:/Users/endin/.cache/codex-go/1.26.5/go/bin;'+$env:PATH
python scripts/test-coordination-dev1.py --run --go C:/Users/endin/.cache/codex-go/1.26.5/go/bin/go.exe --runtime output/postgresql-runtime/windows-verified/postgresql
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/coord ./internal/mailbox ./internal/harness ./internal/chatui ./internal/handoff ./cmd/freeagent -run 'TestMailbox|TestInstance|TestCopiedCore|TestCoordination|TestDev1|TestPublished|TestScheduler|TestSettingsContractCoverage|TestFixedToolContract' -count=1 -timeout=300s -json
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/harness -run '^TestCoordination' -count=1 -timeout=180s
go vet ./internal/coord ./internal/harness ./cmd/freeagent
```

发行包检查使用全新解压的 `bin/freeagent[.exe]` 与同包的 `runtime/postgresql`，调用：

```text
python scripts/test-multicore.py --engine <解压目录>/bin/freeagent[.exe] --runtime <解压目录>/runtime/postgresql --output <独立证据目录>
```

Linux 实测在 Hytron 的独立 stage 内执行，unit 为 `freeagent-v91-validation`。旧版兼容检查使用 `freeagent-v91-rollback-validation`，明确传入隔离数据路径和 Key 路径。两项 unit 和升级 unit 最终均为 inactive，退出码 0。未修改其他 VPS 应用。

## 发行物

| 包 | SHA-256 |
| --- | --- |
| `FreeAgent-v9.1.0-dev.2-windows-amd64-portable.zip` | `d1b932f976842c43d5c8b98c7f3167d056c5ba8d5ebecd6ad97ea126d281736f` |
| `FreeAgent-v9.1.0-dev.2-linux-amd64-portable.tar.gz` | `8aaefda0a63f6cc187e75a1a4516c50f13d57a2d9044e36577b202e809a0c22f` |

存于忽略目录 `output/releases/v9.1.0-dev.2/{windows,linux}/`；旧 dev.1 包未替换。后续文档提交不改变这些包对应的源码提交。

## Hytron 更新和数据保护

升级前确认无活跃任务、等待确认、UNKNOWN、停止待处理 Run 或待投递消息；备份并通过 `backup-verify`。连接器停止后再次核对空闲，再执行不取消任务的 attach handoff，停止 Owner 并保存离线数据副本，然后切换程序软链接。

- 旧版本：`v9.0.0-dev.9`，提交 `a3c4e98a453d5ccb4c3c93405f90f80de4a42fef`。
- 新版本：`v9.1.0-dev.2`，提交 `88d6bfa4080ee83c40fb7784b1e819a34d9f7096`。
- 升级后逐项散列核对 10 个会话、137 个 Run、918 条消息、664 条 Attempt、26 条授权记录，均与切换前一致。设置文件、Key、管理账号文件散列均不变，管理账号状态 ready。
- `freeagent`、`freeagent-channel` 均 active；连接器协议 v4 注册且已取得 TG 隐私模式诊断。该检查不证明 TG 私聊/群内真实收发通过。
- `https://bot.endview.cc` 返回 200、CSP 存在；未认证公网会话接口返回未登录状态。未使用或回显管理员密码。
- 原业务数据和 Key 不移动。新 release 的 `data` 链接到 freeagent 所有的独立持久实例索引目录；避免索引写入只读发行目录或随版本切换丢失。
- 生产没有 `mailbox.json` 或 `coordination.json`，协作功能保持关闭；未自动配对、接单、启用远端写入或绑定 TG 讨论室。
- 保留旧程序、产品备份和私有离线备份。部署失败时预设切回旧程序，不自动用旧数据库覆盖现有用户数据；本次没有触发回滚。

服务器精确备份位置与维护命令记入私有运维文档及忽略目录部署摘要。公开仓库不收录凭据、原始数据库、原始模型请求或私有日志。

## 尚未完成的正式验收

依据 [测试计划](TEST_PLAN_V9_1_0_DEV_1.md) 分别记录：

| 用例 | 本轮覆盖／尚缺 |
| --- | --- |
| B01 | 普通对话和未配对默认行为有回归；新增 HTTP/SQL 分类计数和 10 条对照全套 `NOT_RUN` |
| B02 | Windows/Linux 双实例、停止 B 后 A 继续、凭据隔离通过；复制身份拒绝由源码回归验证 |
| B03 | CLI 委派、静默收件通过；真实 Web 发起到汇总完整链 `NOT_RUN` |
| B04 | 相关邮箱/队列源码回归通过；所有网络丢 ACK、取消进程竞态组合 `NOT_RUN` |
| B05–B07 | 相关源码/进程基本检查通过；完整模型委派审批矩阵、多调度器竞争、私人上下文审计 `NOT_RUN` |
| B08 | TG 讨论室桥接测试连接器矩阵 `NOT_RUN` |
| B09–B11 | 编辑/删除/过期版本重寄和旧程序兼容有证据；全部许可时效、写入 SIGKILL 窗口及旧备份拒写进程矩阵 `NOT_RUN` |
| C01 | 实际双机 HTTPS 身份、撤销、断网恢复 `NOT_RUN`；TLS 单测不能代替 |
| C02 | Debian 非 root 最终包与解绑后旧程序兼容通过；完整旧历史合成副本升级/恢复演练未做 |
| C03 | 真人 TG 两账号、普通群、Forum Topics `NOT_RUN`；本次测试消息数 0 |
| C04–C06 | 501 条分页／限流完整矩阵、7/30 天进程保留期、性能 P50/P95 对照 `NOT_RUN` |

本轮没有做 UI 重设计、无关依赖升级、性能优化或全量安全审计。旧 M0/M1 实现记录和 dev.1 交付文档是各自时点的历史证据；当前执行结果以本报告为准。
