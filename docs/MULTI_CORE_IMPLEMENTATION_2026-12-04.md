# M0/M1 同机实现与验收记录

日期：2026-12-04。开发分支：`codex/multicore-local-mailbox`；产品基线：`899ebc9`。本轮实现 M0、同机 M1a/M1c，不包含 M1b。未合入 main、未发布、未连接 Hytron、未读取生产凭据、未发送 TG 消息。

本记录列的是实际改动；下面的验收表区分自动化证据、部分覆盖及 `NOT_RUN`，不把模拟浏览器响应等同完整后端验收。使用流程见[同机指南](MULTI_CORE_LOCAL.md)，协议见[邮箱 v1](FREEAGENT_COORD_V1.md)。

## 详细改动

1. **实例索引和启动路由。** `internal/apppaths/instances*.go` 实现规范路径、身份/别名查重、跨进程锁和原子索引。默认实例自动登记；直接 `--data-dir` 也在 PG 启动与恢复前查重。命名实例必须位于私有根，独立 Key、日志、托管 PG，仅回环 Web。索引损坏或命名实例缺失登记时拒绝凭据回落。
2. **CLI 和 Owner。** 新增 `instance create/list/start/stop/url`、全局 `--instance`；环境默认目录与两种 data-dir 参数写法均选择同一实例 Key。attach 比较登记身份、PG 身份、发现 CoreID 和服务端响应；跨实例访问凭据被拒。后台启动不向日志写入带密钥的启动链接。桌面入口不切换为多实例管理。
3. **文件保护。** 文件工具每次构造读取登记的私有路径，保护其他实例的数据和 Key，包含私有根外默认目录；索引读取失败拒绝构造。新增平台目录物理身份检查，登记目录被替换后旧授权失效。命令执行仍不构成同账号安全隔离。
4. **独立邮箱。** `internal/mailbox` 只保存身份、成员哈希、信件和回执，独立 `coord_id`、独立托管 PG。`send/fetch/ack`，四类信与六类业务错误；64 KiB 信封、24 KiB 输入、16 KiB 结果。容量、快照分页、7 天正文、30 天回执、ACK 删正文及同号异内容冲突均在数据库实现。跨目的地并发使用同一消息号也返回协议冲突。
5. **本机配对。** `coord init/start/stop/pair/revoke/unpair`。CLI 用仅限成员登记/撤销的 PG 角色管理成员；令牌存实例 Key，服务仅存哈希。支持写 Key 后未完成登记时重复配对、撤销后轮换令牌。数字回环 HTTP 禁止代理和重定向；身份比较只防配错，不宣称防同账号恶意进程。
6. **两端持久记录。** 复用 `fa.meta` 的 `mailbox/` 命名空间，区分 A 外发、B 永久绑定、输入、结果、传输收件和 outbox；不增加 Core schema 或会话外键。B 按 `(A,request_key)` 去重；输入不同拒绝，同输入只回原事实。真正的会话 purge 后绑定和结果仍保留。恢复旧备份时默认关接单，缺完整去重依据不得用旧身份重新接单。
7. **受限执行入口。** 复用现有 TaskService/Service 模型循环，不增加模型委派工具。B 绑定专用本地空间，固定两个内置只读工具和工作区内一个目录。登记/启用预检与每次派发复核权限、工具开关、目录物理身份；需要审批即拒绝。配置采用修订号和锁内复核，过期配置不覆盖新值。
8. **收尾与预算。** 受限 Run 的完成、失败、停止、限额和恢复与最终 result outbox 同事务；内容异常确定性降级，引文不匹配标缺失，超限按段落截断，不追加模型缩写。只读 Attempt 使用 `finished` 加真实失败/结果遗失原因，模型丢回包保留用量未知，不进入可继续 UNKNOWN。16 步/120 秒/128 KiB 累计/16 KiB 单次输出；硬限制不通过压缩或续跑绕过。
9. **恢复和诊断。** 恢复在普通 UNKNOWN 批处理前终结受限非终态 Run；不重派模型/工具。数据库错误回滚时只重试尚未提交的首次收尾。已有终态却缺最终信只记录 `mailbox_missing_final_result`，不补造事实；本机 status/Web 可见。普通 Run 用内存绑定索引分流，不扫描邮箱记录。
10. **队列、关闭和取消。** 全 Core 16 等待＋1 执行，收件先落库立即 ACK；满额持久拒绝。启动与取消/关闭锁同一本地状态，开始必排一封 started。关闭拒新单并结清等待项，已运行项可完成/本机停止。取消等待收件证据，保留邮箱最后一格；投递不确定按原信封退避，明确冲突/撤销等不盲重试。
11. **适配器生命周期。** 只在持久 Owner 显式启动两个收发/执行循环；一次性 CLI 读取、配置、手动同步不启动执行器。未配对直接返回，不启动连接或协作查询。Owner 停止先取消并等待 worker，再释放服务与数据库。
12. **A 的人工入口。** 只允许本机 Web/CLI、无渠道的会话；预览及确认均校验当前会话。先落外发再寄；收件与静默收件只归档。原号重寄只补信，新号重新委派必须重确认。无工具汇总与普通消息选用参考资料分开，最多 8 KiB；新增 `selected_reference` 记录类型并纳入投影测试。
13. **本机 UI 与契约。** 会话新增发起预览、委派卡片、B 接单设置/受限任务列表；受限会话隐藏输入框。中断、达限显示统一失败主类及中性原因，不显示 UNKNOWN。设置冲突保留草稿。专用 attach 入口与 CLI 共用 MailboxCommand，公网无 mailbox API。设置契约登记新增字段/人工入口；原 64 control kinds、25 固定模型函数未增加。
14. **回归设施。** 增加真实三进程/三托管 PG CLI 脚本、隔离浏览器脚本和 Go 用例。既有备份恢复测试在独立测试主机索引下运行，另测同机复制身份拒绝，没有放宽产品查重。所有测试使用临时目录与合成模型，不读取用户 Key。

## 验收映射

| 计划项 | 实际证据 | 边界 |
| --- | --- | --- |
| M0 | `TestInstanceDualManagedOwners`、`TestInstanceRegistry*`、`TestInstanceScopeKeyCommandsAndCopiedIdentity`、`TestCopiedCoreCannotOpenBeforeRecovery`、`TestInstanceExternalDefaultPathsProtectedBothWays`；真实进程脚本 | Windows 本机；Debian `NOT_RUN`。命令不隔离。 |
| E1 补寄/重新委派 | `TestMailboxTwoCoresEndToEndAndExplicitSummary`、`TestMailboxFinalResultExactlyOnce`；浏览器按钮/预览检查 | 浏览器 mailbox 响应模拟；后端由真实 PG 测试另验。 |
| E2 容量/关闭 | `TestMailboxQueueDisabledAndGlobalCapacity`、`TestMailboxCapacityPaginationAndRetention` | 多来源容量、关闭、拒新单；网络层 ACK 丢包穷举 `NOT_RUN`。 |
| E3 取消/启动 | `TestMailboxLocalStopAndCancelBeforeStart`、容量保留位测试 | 覆盖取消先到、本机停止；高并发随机交错压测 `NOT_RUN`。 |
| E4 原子终态/恢复 | `TestMailboxFinalResultExactlyOnce`、`TestMailboxTerminalDatabaseFailureRetriesOnlyFinalization`、`TestMailboxRestartTerminatesReadOnlyAttempts`、`TestMailboxExitAuditWarnsWithoutRepair` | 有真实 PG 约束故障、重复恢复；本轮未把全部结项写点逐个强杀。 |
| E5 过期/清理 | `TestMailboxCapacityPaginationAndRetention`、`TestMailboxPermanentBindingSurvivesConversationPurge` | 实际时钟注入、迟到结果、实际会话 purge；只恢复邮箱进程级故障演练 `NOT_RUN`。 |
| E6 配对/撤销 | 双 Core E2E、`TestMailboxRejectsRemoteOriginsAndWrongIdentity`、`TestMailboxHTTPErrorContract` | 撤销/轮换/解绑实际执行；配对每条文件写边界强杀 `NOT_RUN`。 |
| E7 权限/取证 | `TestMailboxPreflightRejectsNoneExternalAndDisabled`、`TestMailboxRegisteredSubdirectoryAndRevocation`、`TestMailboxResultContentAlwaysBounded`、`TestMailboxRunNeverWaitsForHuman`、`TestMailboxHardTimeAndContextLimits` | 固定白名单、撤权、目录范围、硬限额；目录链接测试受本机权限约束，不据此宣称全平台通过。 |
| E8 本地 UI/渠道边界 | 双 Core E2E、公网拒绝断言、`selected_reference` 投影、core/mailbox 浏览器组、三进程脚本 | 收件不新增 A Run；未发送真实 TG；浏览器未连接真实配对的后端。 |
| C1/C2 | `TestMailboxFinalResultExactlyOnce`、未知模型失败子例 | 一份逻辑最终结果、内容降级/用量不确定；不改普通 UNKNOWN。 |
| C3 | `TestMailboxRunNeverWaitsForHuman/step_limit`、长结果子例、`TestMailboxHardTimeAndContextLimits` | 步数、输出、时间、启动前上下文限制；软压缩的专项收益基准 `NOT_RUN`。 |
| C4/C5/C6 | 本机停止、恢复 Attempt/部分证据、关闭/队满、权限变化测试 | 状态机与 PG 实测；全部窗口子进程 SIGKILL 矩阵 `NOT_RUN`。 |
| H1/H2 | `TestMailboxRunNeverWaitsForHuman`、恢复测试、`TestMailboxExitAuditWarnsWithoutRepair` | 不等人、不写受限 UNKNOWN；已有终态缺结果只告警。 |
| 单 Core | `TestMailboxUnpairedOwnerDoesNotStartWorker`，普通路径内存分流代码与既有回归 | 未配对无 worker、无协作记录/新增模型；SQL/网络追踪器的独立量化及 P50/P95 `NOT_RUN`。 |

## 命令与结果

所有 Go 行为测试均由下面的包装器启动临时 PostgreSQL；测试的 Key、应用私有根及数据目录也单独隔离。下列计数按顶层测试名，不把子例重复计入总数。

```powershell
$env:PATH='C:/Users/endin/.cache/codex-go/1.26.5/go/bin;'+$env:PATH
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/apppaths ./internal/fileops ./internal/harness ./internal/mailbox ./internal/handoff ./cmd/freeagent -run 'TestMailbox|TestInstance|TestCopiedCore' -count=1 -timeout=180s -json
```

结果：**30 PASS、0 FAIL、0 SKIP**，包含子例的执行条目为 45 PASS。完整输出：忽略目录 `output/multicore-feature-tests.jsonl`。控制/固定函数/设置的回归在 `output/multicore-final-tests.jsonl` 中另有 **17 个顶层 PASS**；该次整体运行有一个上下文夹具失败，已修正为有效的 4096 字节配置并在上述专项中通过，不能称原命令整体通过。

恢复/管理专项的最终修复验证：**17 PASS、0 FAIL、0 SKIP**（含子例 19 PASS），输出 `output/multicore-recovery-fix-tests.jsonl`。

较广的恢复/入口回归最终命令：

```text
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/harness ./internal/chatui ./internal/handoff -run 'Test.*(Backup|Restore|Restored)|TestPostgresLostOwnerCancelsAndFencesOldGeneration|TestTaskService|TestChannelGroup|TestFileScope|TestConversationRecord|TestContextProjection|TestSettings|TestAttach|TestPublic|TestInteractive' -count=1 -timeout=300s -json
```

最终 **59 PASS、4 SKIP、0 FAIL**（含子例 64 PASS、4 SKIP），输出 `output/multicore-regression-final-tests.jsonl`。跳过的是 `TestAffectWeaveActualHostContinuityConfirmationAndPairRestore`（未提供独立构建的扩展二进制）及三条 `TestPublic*RealBrowser`（未开启独立公网浏览器测试开关）。跳过不计通过；本次另外执行的本机 core/mailbox 浏览器组不能替代这三项公网验收。各命令存在重叠，不相加当作不重复测试总数。

前端在 `internal/chatui` 执行与 package scripts 相同的本机 Node 命令：

```text
node --test test/*.test.mjs
node node_modules/typescript/bin/tsc --noEmit
node scripts/lint-frontend.mjs
node node_modules/vite/bin/vite.js build
node scripts/check-frontend-build.mjs
```

结果：**119 PASS、0 FAIL、0 SKIP**；类型检查、lint 和生产构建通过。入口 JS gzip 174264 字节，低于 250000 字节预算。Vite 仍提示一个压缩后大于 500 kB 的 chunk，本轮未做无关拆包优化。测试日志：`output/multicore-frontend-test.log`。本机 npm 不在默认 PATH，缓存 npm 包装器也不可用，以上直接运行相同的已安装依赖，没有下载安装新依赖。

```text
go vet ./internal/apppaths ./internal/fileops ./internal/mailbox ./internal/harness ./internal/handoff ./internal/chatui ./cmd/freeagent
go test ./... -run '^$' -timeout=120s
python scripts/check-core-boundaries.py
go build -o output/freeagent-multicore-final.exe ./cmd/freeagent
```

以上通过；`go test ./... -run '^$'` 只是所有包编译，不是全套行为测试。`GOOS=linux GOARCH=amd64 CGO_ENABLED=0` 的 CLI 交叉构建通过，产物 `output/freeagent-multicore-linux-amd64`，不等于 Debian 实测。

```text
python scripts/test-multicore.py --engine output/freeagent-multicore-final.exe --runtime output/postgresql-runtime/windows-verified/postgresql
python scripts/test-frontend.py --engine output/freeagent-multicore-final.exe --runtime output/postgresql-runtime/windows-verified/postgresql --output output/playwright/multicore-final --channel msedge --only core,mailbox
```

真实进程脚本 7 项检查通过，产物 `output/multicore-acceptance/local-ytnpj6bz/results.json`：双 Owner、独立托管 PG、跨实例凭据拒绝、CLI 委派闭环、收件不新增 A Run、停 B 不影响 A、日志无启动 capability。浏览器两组通过，无运行时错误；桌面确认预览和 390px 卡片已人工检查，产物 `output/playwright/multicore-final/core-ovodu715/browser/`。core 组用真实本机后端，mailbox 组用生产 UI 加模拟响应；后者不证明浏览器与真实邮箱端到端互通。

此前全量 harness 扫描超时，以及中间的测试/工具启动失败，均不计通过。未运行全部 `go test ./...` 行为测试。测试发现一条旧恢复夹具在同机打开同 ID 副本，已改为独立主机索引；没有修改产品查重规则。

## 未覆盖的范围

跨机 HTTPS/配对、Hytron 部署、Debian 真机、真人 TG、多人讨论室、共享资料库、自动调度与远端写入均为 `NOT_RUN`/本批未实现。未在此轮扩展旧协作引擎、模型设置权限或安装/发布流程。没有进行依赖/模型性能优化。
