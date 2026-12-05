# 多 Core Web 首版实现

2026-12-06 后续变更：开启既有公网管理申请开关后，同一管理员可在 Web 提交并确认创建；启停仍须本机批准。最新入口、边界与测试见[操作手册](MULTI_CORE_GUIDE.zh-CN.md#公网-web-创建-core)。下文的公网审批限制记录首版行为。

后续变更：首次创建、启动邮箱也已经接入本机 Web，当前操作流程见[同机指南](MULTI_CORE_LOCAL.md#配对本机邮箱)。下文关于仅能使用 CLI 初始化的描述是首版历史状态。

后续验证：`browser-instances.cjs` 从空邮箱列表完成创建、启动、刷新和配对，9 项真实浏览器检查通过（Windows、隔离托管 PG）。`TestMailboxOneSenderTwoRecipients` 验证同一邮箱里 A 分别寄给 B/C，两者只收到各自的信；`TestMailboxDelegateToTwoCores` 使用三个隔离 Core 和合成模型，从同一会话发起两个独立请求，验证两份结果按目标、请求号归档，调用数 A=0、B=1、C=1。这不是一张委派广播，也不是跨机实测。

日期：2026-12-05。分支 `codex/multicore-local-mailbox`。此记录对应真实实现和隔离测试，不是静态原型；本轮不发布发行包、不合入 main、不更新 Hytron，也不发送 TG 消息。

## 实际入口

原有会话侧栏「设置」上方常驻「多 Core」。页面沿用现有主题、按钮、Radix 弹窗、手机导航和设置页布局，正式构建按需加载 `CorePage`，没有示例实例或身份切换开关。

主管理 Core 的本机页面先在「主机设置」登记新实例工作区根目录。创建操作分预览与确认，创建后保持停止；启动、停止、进入目标会话、打开目标 Provider 设置分别操作。命名实例继续只提供回环 Web；进入它使用自己的启动凭据与页面，不将 A 的会话或账号传给 B。当前 Web 所在 Core 和非命名实例不在此页面启停。

本机可选择已初始化的邮箱和目标实际模型来源，预览后配对。配对复用现有 `harness.PairMailbox`，凭据在实例 Key 中保存，不回显到页面。配对不会自动重启、开接单、公开资料、绑定 TG 或启用远端写入。双方须在无在途工作时重启 Owner；承载管理入口的默认 Core 通过宿主维护重启。邮箱服务首次初始化/启停仍由既有 `coord` CLI 办理，无邮箱时页面给出本机命令。

新实例的模型、工作区和权限独立；文件工具仍保护已登记实例的私有目录。同账号下的命令执行不提供安全隔离。

## 公网和 SSH

公网默认只显示当前 Core；必须在主管理 Core 本机明确启用申请，并逐项登记其他实例可见性。公网只能预览、提交创建/启停申请和查询自己的请求，不能批准、拒绝、配对、改主机设置或取得其他实例启动 URL。创建后的新实例不自动加入公网可见名单。Core 原有公网上限和模型设置规则不变。

公网上的申请与本机审批是同一张持久记录，保留原请求号、目标、预览摘要和修订。请求绑定账号与密码代次；账号变化后原申请不可批准。服务器检查当前入口，客户端不能用身份字段越权。公网写入经过原有登录、CSRF 和最近密码验证。

Linux 无桌面时可用：

```text
freeagent instance host status
freeagent instance host configure --workspace-root /srv/freeagent-workspaces --revision <当前修订> --public --visible-json '["review"]'
freeagent instance host inspect --id <请求号>
freeagent instance host approve --id <请求号> --hash <预览摘要> --revision <请求修订>
freeagent instance host reject --id <请求号> --hash <预览摘要> --revision <请求修订>
```

`status` 给出当前设置与最近请求，`inspect` 可查超出最近 100 条列表的原记录。不存在的实例不能登记为公网可见；只有默认 Core 时先将可见名单保持空数组。CLI 启停和 Web 使用同一个实例实现。普通 `instance stop` 现在也采用不取消任务的停止检查；需要取消工作时在原任务入口明确处理。

## 实现边界

- `internal/instancehost` 是独立的主机实例管理实现，复用 apppaths 注册表和既有 Harness 初始化、attach 身份验证与邮箱配对；CLI 与 ChatUI 均调用它，没有在网页拼 shell 命令。
- `GET/POST /api/instances` 是窄接口，逐项区分本机/公网动作；attach-only 观察凭据不能调用它。模型工具、控制操作和 TG 没有新增主机入口，控制种类不增加。
- 主机设置及请求保存在应用私有根的 `host-management.json`，原子替换、0600、跨进程文件锁；复用既有私有路径保护，不增加 Core 数据库表。设置字段已登记，反射测试会拒绝漏项。
- 新工作区限制在本机登记根下，根目录物理身份、目标 Core/代次、设置修订和预览摘要在确认时再检查。过期或变化必须重新预览。
- 请求预览有效期 15 分钟，最多 64 项有效待办；最多保存 4096 项记录，满后拒绝新建，不清理幂等事实。确认前先保存执行标记；重复确认只返回原事实。崩溃、超时或执行后未记录结果显示「结果待核实」，不自动重做。
- 停止检查活跃任务、等待确认、UNKNOWN、停止未结项、渠道待投递、邮箱待发送与入站队列；未清空则拒绝，不 force-kill。该检查在目标 Owner 的 handoff 内执行；现有普通 handoff 语义不改。
- 单 Core 普通会话不会读取主机管理日志或启动协作。实例读取只在明确打开/刷新管理页时发生；配对实例的邮箱状态读取也只发生在这次管理请求内。

## 测试

使用 Windows 临时应用根、合成账号/模型和隔离 PG，没有读取生产 Key。命令从仓库根运行，Go 路径为 `C:/Users/endin/.cache/codex-go/1.26.5/go/bin`。

```powershell
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/chatui ./internal/harness ./cmd/freeagent ./internal/instancehost -run 'TestHost|TestInstance|TestCopiedCore|TestSettingsContractCoverage|TestPublicAdministratorRoutesAndSessionRevocation|TestFixedToolContract' -count=1 -timeout=240s -json
python scripts/test-instance-web.py --engine output/freeagent-instance-web-final.exe --runtime output/postgresql-runtime/windows-verified/postgresql
```

具名覆盖：`TestHostHTTPPublicScopeAndSameRequestApproval`（公网范围、CSRF、同卡批准、attach-only 拒绝），`TestHostRequestPersistenceReplayAndAuthority`（持久记录、错摘要/同号异内容、结果查询），`TestHostScopeStaleRotationAndUncertainResult`（隐藏目标、默认实例、过期状态、密码代次、失败不重放、拒绝），`TestHostConcurrentApprovalExactlyOnce`，`TestHostConfigurationIsExplicitAndRevisioned`，`TestHostPairLocalExactIdentityAndNoReplay`，`TestHostExpiryAndInterruptedJournalNeverExecutes`，`TestHostStopRejectsUnsettledWork`。原实例复制/隔离、设置和工具契约用例同命令回归。

真实浏览器用例 `browser-instances.cjs` 不拦截 HTTP：实际创建、启动、配对、跳转到目标自己的设置页、停止、手机导航、持久管理请求和列表不含启动秘密，共 8 项。证据在忽略目录 `output/instance-web-acceptance/host-*/browser/`。开发中首个七项版本在 `host-rhgybp4s`，加入配对后的八项版本在 `host-emlzwgwe`；最终复跑另生成目录，不覆盖旧证据。

上述源码回归：19 个顶层 PASS、0 FAIL、0 SKIP，完整日志 `output/instance-web-regression.jsonl`；新增 `TestHostAuthorityGuardPrecedesJournalLock` 验证账号核验先于主机日志锁，防止本机审批与公网提交互相等待。最终八项浏览器复跑证据在 `host-eqosnn_d/browser`，无页面运行时错误。

前端：119 PASS、0 FAIL、0 SKIP；TypeScript、lint、生产构建及产物检查通过，入口 gzip 176415 字节，低于 250000 预算。截图已检查桌面、390px 手机及暗色主题。`go vet`、依赖边界检查和 Linux 交叉编译通过，交叉编译不计 Debian 实测。

本轮未运行整仓行为测试、真实公网反代/双浏览器压力、进程强杀所有持久写边界、全部磁盘失败窗口或 Debian 真机；这些仍为 NOT_RUN。现有多 Core 的完整跨机、TG、M5 故障验收状态不因本页实现而改变。
