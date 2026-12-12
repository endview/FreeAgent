# FreeAgent 多 Core 协作实施计划

**当前工作包（2026-12-05，本机分支）：** 创建向导、热激活和多目标一次确认已实现。Windows、Debian 的 P0 验证未通过停机顺序，交付范围按[计划](MULTI_CORE_DEFAULT_FLOW_V4_PLAN_2026-12-05.md)降级为停用，不移出、不清除，不改变资源共享对象。见[实施与验收记录](MULTI_CORE_DEFAULT_FLOW_V4_IMPLEMENTATION_2026-12-05.md)；不改变历史阶段和发布门槛。

2026-12-04：基于 `5a32617` 重新冻结[同机邮箱 v1](FREEAGENT_COORD_V1.md)。这是 M1 实施基线，不复活 `f8fb108` 的启动许可方案。原产品源码核对基线为 `v9.0.0-dev.9`（`aa0a4a9`）；M0/M1a/M1c 已在独立分支 `codex/multicore-local-mailbox` 实现，基于 `899ebc9`，尚未合入 main 或部署。逐项改动和实际验收边界见[实施记录](MULTI_CORE_IMPLEMENTATION_2026-12-04.md)，使用见[同机指南](MULTI_CORE_LOCAL.md)。下文保留协议和放行要求，不能把历史前提测试当成本轮功能交付证据。

**交付顺序：** M0 同机多 Core；M1a 先交付可独立验收的单笔只读委派；M1c 在 M1a 上补齐并发接单，再开放完整同机 v1。M1b 是另行验收的跨机部署，不是两段同机开发的先决条件。

**2026-12-04 执行顺序调整：** 用户要求连续开发路线中的第 3–7 项（M1b、M2、M3、M4、M5），统一打开发包，之后补完整验收。相应实现纳入 `v9.1.0-dev.1`，具体范围和用法见[连续开发说明](MULTI_CORE_EXPERIMENTAL.md)。原放行用例继续保留为待办，不把构建/基本链路检查写成已验收或正式发布，不直接部署生产。

## 1. 架构与源码核对

普通 Web、CLI、桌面和渠道仍直达本实例的 [TaskService](../internal/harness/taskservice.go)；[单 Core 多角色协作](COLLABORATION.md)不变。跨 Core 以稳定 `core_id` 区分成员，不以主机、端口或模型名区分。M1 只有一个指定执行方，不需要别人批准它启动。

```mermaid
flowchart LR
    A["Core A：外发记录、收件副本"] -->|"task · cancel"| M["协作邮箱：只存待取信件和送达回执"]
    M -->|"B 入本地队列或持久拒绝后 ACK"| B["Core B：永久绑定、执行记录、唯一最终结果"]
    B -->|"status · result"| M
    M -->|"A 本地归档后 ACK"| A
```

| 已查源码 | 对方案的约束 |
| --- | --- |
| [会话管理与彻底清理](../internal/harness/conversation_management.go)、[PG 回归用例](../internal/harness/conversation_purge_binding_test.go) | `purgeConversationTx` 保留会话骨架但删除普通 Run 和消息。新增测试在同一隔离库建独立无外键表；手动清除和 7 天自动过期都删除了普通 Run，原绑定、指纹、结果哈希仍在，重复键未插入。验证的是现有清理边界，不是尚未实现的 M1 入队/重寄逻辑。 |
| TG 的 Run 与 outbox 同事务吗？ | **不是。** [saveGuardedModel / FinishRun](../internal/harness/store.go)保存 Run；[Deliver](../internal/harness/channel_runtime.go)随后拿 RunResult，[queueReplyGroup](../internal/harness/channel_group_queue.go)另开事务，一组渠道信与其入队回执彼此原子，但不与 Run 收尾原子。[TG 事务回归](../internal/harness/channel_group_queue_test.go)验证入队失败回滚时已提交的 Run 仍然 completed；[渠道投递器](../internal/harness/channel_outbox.go)可能保留 UNKNOWN，不能把它原样用作可重试邮箱发送器。 |
| [Owner 启动](../cmd/freeagent/owner.go)、[handoff 发现](../internal/handoff/discovery.go)、[attach 鉴权](../internal/chatui/attach.go) | 当前是数字回环 HTTP（不使用 TLS）；受保护的发现文件和独立密钥配合请求头鉴权。本机邮箱沿用这个模式，使用**自己的**发现文件和成员令牌，不开放管理员 attach API。 |
| [TG 回复工具](../internal/harness/channel_expression.go)、[定时投递](../internal/harness/delivery_schedule.go)、[扩展投递](../internal/harness/extension_delivery.go) | 未发现允许纯本地会话填任意 TG `chat_id` 直接发送的内置模型工具。`reply_expression` 要有当前渠道，`delivery.schedule` 绑定原 TG Run 且要确认；扩展渠道 API 也绑定调用来源。这不等于命令、联网或第三方 MCP 永远不能外发。专用汇总复用[仅分析路径](../internal/harness/source_analysis.go)的无工具机制，不为普通会话建新权限体系。 |
| [建 Run 防重](../internal/harness/store.go)、[TaskService](../internal/harness/taskservice.go) | 同会话同键同输入可查回原 Run；并行提交可能先报 `ErrActiveRun`，不一致报 `ErrRequestKey`。未指定空间可回落到本地默认值，故 B 必须走指定专用空间的受限入口。 |
| [应用私有根](../internal/apppaths/apppaths.go)、[文件工具](../internal/harness/private_paths.go)、[托管 PG](../internal/postgres/runtime.go) | 私有根及其后代已受保护；`--data-dir` 不会独立 Key 或全部日志。未设置外部服务文件时，托管 PG 已按数据目录分开，二进制可共用。 |
| 普通 `limited` 是否结项？ | [单活跃 Run 条件](../internal/harness/limit_continuation.go#L12)仍计入未结清的 `limited`。[ContinueWithOptions](../internal/harness/taskservice.go#L1202)可回到原 Run，`LimitSettled` 则走[显式后继](../internal/harness/limit_continuation.go#L135)。这两条都是普通会话行为；B 的受限 Run 不得使用。 |
| 空间能给这两个工具单独永远免批吗？ | [空间设置](../internal/harness/space_permissions.go#L67)和[选择结构](../internal/harness/permissions.go#L32)表达模式和文件范围，没有“按工具名＋目录无条件免批”的开关。内置两项均为 [EffectRead](../internal/harness/filetools.go#L85)，但[旧外部目录读取](../internal/harness/file_scope.go#L101)可以标记需要审批，最终由 [needsApproval](../internal/harness/permissions.go#L340) 等规则决定。`Ask` 不等于所有读取都要确认；登记目录也不能覆盖原拒绝。 |
| [会话渠道推导](../internal/harness/channel_messages.go)、[话题路由](../internal/harness/channel_routes.go) | 本机打开的会话也可能属于 TG。发起时检查真实入口、所属空间、渠道目标及路由，不以没有逐会话记录判定无渠道。 |

## 2. M0：一台机器运行多个 Core

M0 只交付五项。**不**做桌面多实例选择、WebView2 目录拆分、公网多实例登录或共享 PG 服务管理；桌面仍只打开默认实例。已有默认实例的公网 Web 和渠道保持原配置。

| 交付项 | 实现与验收 |
| --- | --- |
| CLI 命名实例 | 拟提供 `freeagent instance create <name>`、`list`、`start <name>`、`stop <name>`。新实例在受保护的私有根内生成新 `core_id`，工作区在根外。默认实例（含自定义数据目录）在升级/首次启动自动登记。索引只记别名、完整 ID、规范数据目录及 Key 路径，不存密钥内容。所有 Owner 启动路径，包括直接 `--data-dir`，均在开放监听、启用工具或执行恢复前，在同一索引锁下登记并查重；同 ID 异目录、同目录异 ID、索引损坏均拒绝，不覆盖原登记。 |
| 独立 Key 文件 | 命名实例为 Owner 和使用它的本机客户端显式解析各自的 `FREEAGENT_KEYS_FILE`。不复制默认实例的 Provider、Bot 或 attach 凭据，不因文件缺失而回落到另一实例。用两份合成凭据验证实际请求各用其 Key。 |
| 独立日志 | 命名实例的应用、启动及 PG 日志都有可核对的实例路径，不修改默认日志位置。让 A、B 各写一条不同测试标记，检查没有串写。 |
| 独立托管 PG | 新命名实例不继承外部 PG 服务文件；发现冲突配置时明确提示，不改默认实例。用同一份发行包启动两个真实 Owner，两套托管 PG、库、数据目录和监听端点可区分。停 B 后 B 的托管 PG 按原规则退出，A 的任务和 PG 不受影响。 |
| 本机回环 Web | 命名实例只监听回环地址。沿用每次启动的独立密钥；`list` 显示别名、ID、实际端点和状态。用同一浏览器的两个标签页分别打开 A、B，交替刷新并操作各自会话；把 A 密钥送往 B 必须被拒绝。端口重用后旧密钥无效，不自动切换 Owner。不引入登录 Cookie，不改既有公网登录。 |

**目录约束代替热更新。** 新命名实例的数据、Key、日志以及 M1 邮箱服务目录都只建在已有的应用私有根内，解析规范路径后检查，不接受新建到根外。索引只管 Core 的别名、规范路径和重复身份，以及升级时登记已经在根外的默认数据目录/Key；先登记该默认实例，再开放第二实例。文件工具在装配时加载这份既有例外清单，不能确认时拒绝文件访问。没有 `coord` 索引条目、根外预留协议或要求在途 Run 热更新的步骤。

**M0 放行只证明三件事：** 入口连对 Owner、内置文件工具不越界、凭据不混用。用根外的自定义 A 和私有根内的 B 双向测试数据目录、外置 Key、路径别名和父目录搜索；再并发用命名入口和旧 `--data-dir` 启动同 ID 的不同目录，副本不得对外服务。同账号任一实例开启命令时，列表提示：**同一系统账号下的实例之间，命令执行不隔离**。互不信任的 Core 应用不同系统账号及相应文件权限，或隔离环境。

M0 在独立分支开发；在 [v9.0 正式版](FREEAGENT_V9_0_CHANNEL_CHATBOT_PLAN_2026-11-22.md)发布前不合入 `main`，以 v9.1 为首个建议交付线。第一张工单是在同一发行包上保留原默认 A，新建命名 B；让两者各发起一轮本地对话，再单独停止 B。无需协作服务、真实模型或 TG。

## 3. M1：点名委派由 A、B 两端负责

**实际用例。** 在 A 的本机 Web 或 CLI 选“交给 B 核对”，把验收条件交给 B。B 在自己专用空间已登记的报告目录里查找失败用例，回传结论和原文位置。两者归同一管理员；不允许从公网 Web、TG 私聊、群或话题会话发起。仅在发起时由宿主核对入口与无渠道身份，不能靠按钮是否可见来授权。

| 位置 | 保存什么 | 不推断什么 |
| --- | --- | --- |
| A 私有库 | 确认前展示目标、确切材料、版本及 B 最近声明的模型来源；确认后先存来源会话、稳定 `request_key`、材料和待发 `task`。收件后存最终副本、进度及投递回执。 | 模型来源仅展示，不纳入意图哈希或新一层授权；A 不以邮箱回执判断 B 是否执行。 |
| 邮箱 | 按信封收发，只保存成员认证、待取正文、消息号、顺序、去重指纹及有期限的送达回执。 | 不创建共享任务、维护进度或裁决取消，不读 A/B 私库。 |
| B 私有库 | `(发起 core_id, request_key)` 唯一；永久保存小型绑定（输入指纹、终态、逻辑结果标识和哈希），输入、引文、结果正文和 outbox 分开存。会话/Run 只作可空导航，不对它们设强外键。 | 回收站、会话/空间删除、30 天邮箱回执清理均不得删绑定；查不到绑定原文不等于可以重做。 |

1. **收件和模型工作分开。** 只要已配对、凭据仍有效且适配器在线，B 就继续 `fetch`、落库和 `ack`，不论是否开启接单。收件事务先查永久绑定：重寄只返回原事实；首次收到且开启接单才检查容量（[冻结规格 §3](FREEAGENT_COORD_V1.md#3-收件取消与重新寄出)：**每个接单 Core 总计 16 个等待名额＋1 个执行位**，所有投递来源和工作空间共用，不按（空间，目标）拆池）。有空位先持久保存绑定及输入、入本地队列，提交后 ACK；满额写“未执行：B 排队已满”及待发结果，提交后 ACK，不建 Run。开关默认关闭，拒绝规则见下表。受限 Run 仍须显式绑定专用空间，实际工具与模型可见工具都限[内置 `file_read`、`file_search`](../internal/harness/filetools.go)及授权的单一目录。
2. **取消与启动只由 B 排序。** A 可先记取消意图，有 B 收件证据后再寄；邮箱总计 64 个位置，至少为取消保留最后 1 个普通任务不能占的位置。B 的取消事务与启动事务锁同一条绑定：前者先提交，任务不执行；后者先提交，则走原 Run 的停止路径。启动事务用原键创建/绑定 Run，同时写执行状态及必发的 `status: started`，然后才派模型。没有翻页屏障，不新增持久执行位，也不保证网络断开时取消能即时送到。
3. **为受限 Run 指定 `mailbox` 投递目标。** 按 §4.1–4.2 将可证明的执行终局和一封逻辑最终信一起提交。只有内容不完整时也要寄出可核对的事实；不能让引文或排版错误卡住执行位。终态与待发信已持久保存、执行器退出后即可处理下一项，不等网络或 A 汇总。
4. **A 收件不分配工作。** 收件只归档，不建 Run、不调模型、不排渠道 outbox。卡片、进度、回执不是助手消息；结果按[记录类型](../internal/harness/context_projection_test.go)登记为不可信参考资料。点“让 A 汇总”走无工具的分析；在下一条本地消息明确选用则相当于手贴文本，走普通 Run 的工具权限与审批，两者都服从 8 KiB 及剩余窗口。手动移入渠道空间沿用移动预览提示，并不禁止管理员移动。

**启用接单的预检（M1a）。** 只能由管理员为 B 的专用本地空间登记**会话工作区内**的一个规范目录（根或子目录）。M1 不接受旧外部根；选错时提示改选工作区内的报告目录，不推荐升为 Workspace/Full。两道关：登记/变更时预检，启用提交时按当前策略再验；任一不通过则不提交新配置或开启接单，不覆盖仍有效的旧登记。启用后映射、目录身份或策略变化，旧检查不能继续授权，须重新核验。

预检和运行用同一条宿主链：解析工作区内根与实际句柄，禁止软链接、重解析点、私有路径及被阻止的子树；核对空间模式、根范围和工具白名单，再分别按真实调用形态判定 `file_read`、`file_search` 的 Effect、有效策略和 [needsApproval](../internal/harness/permissions.go#L340)。例如以管理员选中的普通 UTF-8 报告作读取样本，以其目录作搜索样本；没有可验证的样本时提示添加/选择样本。只准备调用，不执行搜索、不将文件内容发给模型。两个工具都须为内置只读且免批；失败要点名工具、路径类别、拒绝/需审批原因及可行的改法。不设置 `preauthorized`，不擅改空间权限；每次实际分发仍核对真实目标、撤权和审批要求。

| 已核实的准备结果（两种工具相同） | Ask | Workspace | M1 登记决定 |
| --- | --- | --- | --- |
| 工作区内相对路径，实际目标在已登记根内，路径/空间/工具均获准 | 免批 | 免批 | 两项预检均通过才可启用；不是给整个目录永久免检 |
| 旧式外部授权根的绝对路径 | 需审批 | 此准备方式下免批 | M1 均不登记外部目录；不得改写成相对路径绕过策略 |
| 工具关闭、权限 None、路径被阻止，或其他有效规则要求逐次批准 | 拒绝或需审批 | 拒绝或需审批 | 不启用，不能等到第一笔任务才反馈 |

- 有效规则允许免批的内置读取才执行。如规则要求人工审批，**在暂停、发确认事件或登记审批之前**返回与原 `tool_call_id` 配对的“未执行：该读取需要审批”，将这项证据标为缺失；权限拒绝、越界或撤权同样不弹卡。可在既有预算内处理其他获准材料；没有可用证据也要结束并说明缺什么。查询不到权限时不得执行。
- 已派发的可信读取发生错误或超时，只记读取失败/证据缺失，不进入副作用 UNKNOWN 或通用核验。现有[读取错误分类](../internal/harness/service.go#L1459)不能覆盖全部故障：[模型响应未知](../internal/harness/service.go#L1157)、[输出记账失败](../internal/harness/service.go#L1470)和重启批量恢复另有写点。应以持久绑定及宿主效应契约分流，在写 Run 状态之前处理；不可先发布 `unknown`/`waiting_confirmation` 再让界面隐藏它。原 Attempt 的确切终态、原因和证据按 §4.2.1；模型请求可能已计费，不伪造未执行或用量。
- 达到硬预算（含步数、时间、上下文、输出）即终结为“已达上限”；已启动的 Run 随执行器/Owner 中断而未封存时按 §4.2 结为“已中断”。两者都只附**已持久保存、可授权回传的部分证据**和缺失说明；不再派模型补摘要、重读文件或续跑。终态与唯一 `result` 原子写入，执行器已退出后即可接下一项，不等 A 的 ACK。
- **预防性压缩允许，硬上限以后禁止。** 到软阈值而尚有预算时可按 B 的现有配置压缩，压缩调用计入同一预算；预防性压缩失败但请求仍放得下时继续。硬预算已耗尽或必需请求已越过硬限制后，不再发起压缩、模型重试、读取或后继 Run，直接用已保存的部分证据结项。普通会话的硬预算恢复规则不改。

**关闭接单，不关闭收件。** 开关变更、收件及本地启动按同一锁顺序检查开关和绑定，以 B 本地事务提交先后为准，不能靠 A 发信的时间判断。

| 关闭时遇到的对象 | B 的本地动作及 A 能看到的事实 |
| --- | --- |
| 尚无绑定的新任务 | 即便还没有配置资料目录，也先识别已配对的发件方，在收件事务写永久拒绝和一封 `result`：“未执行：B 未开启接单”，提交后 ACK。零排队、零 Run、零模型调用。 |
| 已排队、尚未开始 | 关闭事务中同时关开关，锁定该开关作用域的等待项（至多 16 项），逐项写永久终态和 `result`：“未执行：B 已关闭接单”。不在事务内发网络请求。与启动竞争时，关闭先提交的任务不得再开跑。 |
| 已经开始或已经终结 | 启动先提交的那一项照常完成，用户仍可在 B 本机明确停止。已终结项保留原事实与 `result_id`。重复关闭、重启、重新开启或重寄都不复活原拒绝、也不生成第二个结果。 |

以上是已有 `result` 的两个业务原因，不是新信件或协议错误。解绑、撤销凭据或真正离线不属于“关闭接单”，此时不能承诺立即反馈。

**取消规则保持冻结版。** A 等有 B 的收件证据再寄 `cancel`，B 不为未见过的委派号建永久占位。为取消保留的邮箱位置解决的是容量问题，收件证据解决的是“该取消对应哪项已登记工作”；前者不保证即时送达。若在 B 不识别委派号时就豁免容量并永久建行，每个新编号都能占一行，不能用真实任务数证明其有上限。此次不改 v1 的容量和去重语义。

**A 的卡片按“缺回执，还是要再做一次”选按钮。** 下面两种操作不同时出现，也不命名为含糊的“重试”。CLI 使用相同的状态与确认规则。B 端保持只读任务详情和明确停止入口，没有输入框、“继续”或审批按钮。

| A 可靠知道的状态 | 卡片动作 | 对执行的影响 |
| --- | --- | --- |
| 仅“对方未确认取件”或“结果未收妥”（可保留已开始事实，但尚无最终信） | **重新寄出** | 新信封 `message_id`，保持原 B、`request_key` 和完全相同的材料指纹。B 只回原绑定状态/原结果，一旦已经执行就不会再执行。 |
| 已收最终信：**已中断、已达上限、执行失败** | **重新委派**；可先查看已取得的证据 | 打开预填原材料及原 B 的发起预览，重新检查当前权限和可用材料。只有人确认后才固定新的 `request_key` 和新信封、发起新工作。返回/取消不发送；同一次确认双击只发一笔。新卡片可本地引用旧单，但旧单及其结果保持不变。 |
| 排队/运行且没有缺件事实；已完成收件 | 前者查看进度、按需请求停止；后者查看证据/让 A 汇总 | 不出现这两个恢复按钮。若要重做明确的“未执行”拒绝，也必须经新委派预览，不能用旧号改变拒绝事实。 |

以 A 已归档的最终信优先：旧 `status` 或迟到的传输回执不能让卡片退回“重新寄出”。终局未到但仅网络超时不能提供“重新委派”冒充一次无害补寄；材料已清理则要求重新选择，不能静默改用最新版。状态变化不抢焦点，原因与下一步均用文字表达。下图只展示正常收件态。

**工作台状态映射（Web 与 CLI 同义）。** 主状态用于筛选和无障碍名称，严重程度单独决定色调；不要无条件把 failed 路由到红色 destructive 样式，旁列“原因、投递事实、可执行动作”。以下“进行中”对应现有 running/生成中类；[活动投影](../internal/chatui/frontend/lib/presentation/activity.mjs#L28)和[轮次投影](../internal/chatui/frontend/lib/presentation/state.mjs#L1)现有用词并非完全一致，M1 卡片按本表呈现，不改其他页面或数据库枚举。图标须配文字，不靠颜色区分。

| 统一主状态 | M1 原因／附注及样式 | 展示规则 |
| --- | --- | --- |
| 进行中 | 待取件、已收件、排队、已开始；中性或进行中色 | “对方未确认取件”“结果未收妥”只作投递说明，保留最后可信状态，不等同执行失败或结果未知 |
| 等待确认 | **受限 Run 不产生** | A 新单的人工外发预览是确认操作，不给原 Run 标等待 |
| 结果未知 | **受限 Run 不产生** | 邮箱未 ACK、无结果信、读取中断均不映射 UNKNOWN；普通有副作用的执行仍走原规则 |
| 失败 | 中断：中性中断图标；达限：琥珀色限额图标；未执行（关闭/满队列/权限不足）：中性提示；确定执行错误：错误图标及错误色 | 都保留“失败”主类并显示具体原因，如“失败 · 已达上限（可查看部分证据）”；不把中断/达限画成普通红色报错 |
| 已停止 | 用户或发起方明确停止；启动前取消附“未执行” | 用停止图标；不把异常断电误报为用户停止 |
| 已完成 | 已执行完成；结果截断、部分证据缺失作为附注 | 内容生成失败不改写已知执行事实；投递警告独立展示 |

![M1 三处草图：A 发出预览、A 收件、B 的本地执行与待发记录](diagrams/multi-core-m1-wireframes.svg)

## 4. 邮箱如何落地

只实现[邮箱 v1](FREEAGENT_COORD_V1.md)的三个动作 `send / fetch / ack`、四种信 `task / cancel / status / result` 和六类错误。信件正文自首次入箱起最多 7 天，ACK 后删除；30 天回执服务于传输与界面，不承担执行安全。

**管理路径。** 本机 CLI 初始化、核对私有根中的邮箱实例，用只管理成员登记/撤销的本地数据库凭据**直接连邮箱 PG**。先向成员 Key 文件安全写令牌，再在邮箱库登记哈希；中断后可重复完成。不开 HTTP 管理 API，不共享 Core 数据库或 Owner 凭据。首次 `fetch` 比对 `coord_id` 只是防配错：请求已含令牌，恶意进程可报相同 ID。M1 限同机信任域，M1b 才做正式 TLS。

**事务性 outbox 的实现改动。** 在受限 Run 的已冻结配置/绑定中声明 `DeliveryTarget=mailbox`。Store 复用同一收尾事务内的目标入队写法（示意 `enqueueDeliveryTx`）；受限入口额外负责免批判定、终态映射；M1c 只在本机检查退出异常，普通模型/工具通路不增加协作回调。完成、失败、停止、限额、中断均提交一个逻辑结果；尚未创建 Run 的拒绝/取消仍在收件事务写同格式待发信。正在合法执行中的同一 Run 可以有临时进度，但没有可留给人继续的状态。

网络 I/O 全在本地事务提交之后。邮箱 worker 只对不确定的传输和临时故障持续退避重试；明确过期不空转。下面的生成和收尾规则只适用于已绑定的 `mailbox` 目标，普通 Run 不查邮箱，不改变 TG 的调用顺序或 UNKNOWN 保护。

**重寄只补送，重新委派才重做。** 人工重寄复用原委派号，即便 B 曾中断，也只能返回原来的“已中断”。重新委派是独立的人为授权；预填、确认和编号见 §3 卡片表。不新增邮箱动作。如果 B 自身绑定库被回滚或丢失，仍须停接单并恢复去重依据；单独还原邮箱不触发此限制。

### 4.1 内容出错也能收尾

对**已经有权且有证据结项**的绑定，结果生成器必须在有限步内返回可编码的 `result`，不存在“内容错误，重试同一段模型输出”的分支：

1. 能核对的引文保留；版本、位置或原文不匹配，就标“引文缺失”，依赖它的结论标为未核实，其余有效引文照发。已成功读取但没有匹配记录是内容缺失；**数据库读取本身失败不是缺失**。
2. 装不下时只取完整段落及配套证据；连一段都放不下，只发“结果已截断”。最终以实际序列化字节复核，不拆坏 UTF-8 或引文。
3. 其他内容故障（畸形结构、编码失败、截断器异常等）直接使用独立的最小模板“结果无法生成”。模板只取已验证的绑定标识、原执行终态和固定文字，不再进入故障渲染器，不夹带原文、异常详情或路径。它表示**结果内容失败**，不把已完成的 Run 改成执行失败。模板用允许的最长标识验证仍在协议上限内。

沿用同一 `result_id`、确定性正文和哈希。首次收尾锁定绑定，在同一事务封存结果并写入按绑定唯一的初始 outbox 意图（手动重寄的信封另计）；重复收尾直接返回已持久的结果，不重新生成。**只有本地持久化事务不能安全提交时，才回滚或按原键核对提交结果**；Owner 已失权不得继续写。内容故障从不上抛为事务失败；数据库错误也不能伪装成模板结果。提交结果不明先按绑定查证，不能换号再造一封。重试只做本地收尾，不因生成/投递失败再调模型、工具或网络。若崩溃前的模型回答没有持久证据，记为未取得，不假称找回，也不再次请求。

### 4.2 受限 Run 的终态与恢复

**源码清单（基线 `7addc40`）。** 只计生产 Go/SQL 内直接 `UPDATE fa.runs … SET status=…` 的语句：**26 条语句，22 个函数**。按写入点用途分成四组，以下清单覆盖全部语句，每个行号只计一次；不是要挂 26 个回调。

| 类别 | 条数 | 写点及处理 |
| --- | ---: | --- |
| 普通执行可能结项 | 4 | 通用状态 [store.go:637](../internal/harness/store.go#L637)；放弃 [store.go:986](../internal/harness/store.go#L986)；模型失败 [store.go:1010](../internal/harness/store.go#L1010)；完成 [store.go:1175](../internal/harness/store.go#L1175)。结合实际是否终局在原事务投递，见下表。 |
| 专用执行/协调可能结项 | 12 | 输出、workflow、控制提案：[store.go:679](../internal/harness/store.go#L679)、[store.go:804](../internal/harness/store.go#L804)、[store.go:1519](../internal/harness/store.go#L1519)；渠道撤权 [channel_revoked_waits.go:130](../internal/harness/channel_revoked_waits.go#L130)；本地协作 [collaboration.go:962](../internal/harness/collaboration.go#L962)、[collaboration_budget.go:303](../internal/harness/collaboration_budget.go#L303)、[collaboration_revision.go:235](../internal/harness/collaboration_revision.go#L235)；扩展核验 [extension_state.go:425](../internal/harness/extension_state.go#L425)、定时扩展恢复 [store.go:1569](../internal/harness/store.go#L1569)；旧拒绝/交接协调 [unknown_reconcile.go:144](../internal/harness/unknown_reconcile.go#L144)、[unknown_reconcile.go:207](../internal/harness/unknown_reconcile.go#L207)、[unknown_reconcile.go:211](../internal/harness/unknown_reconcile.go#L211)。都不是两项受限文件工具的普通完成入口。 |
| 转回运行 | 4 | 输入引导 [input_queue.go:687](../internal/harness/input_queue.go#L687)、模型重试 [model_recovery.go:184](../internal/harness/model_recovery.go#L184)、工具核验 [tool_verification.go:194](../internal/harness/tool_verification.go#L194)、未决交接 [unresolved.go:231](../internal/harness/unresolved.go#L231)。普通会话仍可用，已封存的委派不得通过这些入口复活。 |
| 暂停、限额或不确定 | 6 | workflow 未知 [store.go:837](../internal/harness/store.go#L837)；工具/模型限额 [store.go:917](../internal/harness/store.go#L917)、[store.go:1189](../internal/harness/store.go#L1189)；通用 UNKNOWN [store.go:1464](../internal/harness/store.go#L1464)；恢复时 Run 置 unknown、stopped [store.go:1567](../internal/harness/store.go#L1567)、[store.go:1568](../internal/harness/store.go#L1568)。受限路径在提交这些等待状态前分流，限额或中断直接终结。 |

因此 **4＋12＋4＋6＝26**。按 SQL 右值另一种复核：12 条字面终态、4 条参数化状态、10 条其他字面状态。不要混用两种分组。[store.go:1566](../internal/harness/store.go#L1566) 的 `dispatched → unknown` 更新的是 **fa.attempts**，不是 Run 写点，另在 §4.2.1 处理。建 Run 的 INSERT 和只改原因的 `settleLimited` 均未计数。

**不占活跃位的表示。** 不加通用 Run 枚举：受限 Run 的“已中断”和“已达上限”均可落为现有终态 `failed`，分别用本地 `stop_reason=mailbox_interrupted`、`mailbox_limit_reached` 区分；视图和 `result` 显示实际原因，不笼统写“执行失败”。明确用户停止沿用终局 `abandoned`。不能只改卡片：数据行须退出[单活跃约束](../internal/harness/postgres_schema.sql#L48)；显式 Continue、文本“继续”、限额后继、引导/审批回调等入口均不得恢复带此受限绑定的 Run 或为原委派建后继。上述原因放在现有 `result` 中，不改邮箱动作、信件类型或错误码。

| B 的结项方式 | 现状写入点与实施要求 |
| --- | --- |
| 正常完成 | [saveGuardedModel：completed](../internal/harness/store.go#L1175) 同事务可能改为 [limited](../internal/harness/store.go#L1189)。工具组、引导和预算检查后才选一次最终信；预算已触顶则按下一行“已达上限”，不报成功。 |
| 已达上限 | 步数、时间、上下文和输出的硬限制，包括 [process 退出](../internal/harness/service.go#L680)、[工具结果记账](../internal/harness/store.go#L917)及模型结果记账的限额。识别到本次请求确实达限即在 B 收尾事务终结并附已有证据/缺失；不借压缩、重读、[普通 settleLimited](../internal/harness/limit_continuation.go#L124) 或后继 Run 消化已达的上限，不新增模型调用。达到软阈值允许预防性压缩；硬上限后新增摘要/压缩调用数必须为零。 |
| 明确失败 | [failModel](../internal/harness/store.go#L1010) 写 failed 后普通模型可 [reserveModelRetry](../internal/harness/model_recovery.go#L184)；检查[重试决策](../internal/harness/service.go#L1085)、[确定失败写点](../internal/harness/service.go#L1128)和[FinishRun](../internal/harness/store.go#L637)。同一活执行器在预算内正常处理已知的临时错误时只记 Attempt，不提前提交一个可删除的 Run 终态；不为已丢失的回答重放请求。执行器已退出则必须结项。受限调用超时或响应遗失而不能再正常完成时，报告执行失败或中断、保留回包/用量未知事实；禁止以 UNKNOWN 等人或原样重跑丢失的模型请求。 |
| 本机明确停止 | [CancelConversation](../internal/harness/taskservice.go#L784)只发取消信号；[process 收尾](../internal/harness/service.go#L680)、[明确放弃](../internal/harness/store.go#L986)才可能写终局。绑定已有明确停止意图且执行器已退出，封存“已停止”；无此意图的进程丢失是“已中断”。不忽略持久化错误，任何受限终态都不可“继续”。 |
| 进程中断／Owner 重启 | [Store 打开时恢复](../internal/harness/postgres_store.go#L278)；普通恢复会[先将 dispatched Attempt 标未知](../internal/harness/store.go#L1566)，再[批量写 unknown 或 stopped](../internal/harness/store.go#L1567)，还有[专用工具交接恢复](../internal/harness/store.go#L1582)的[两处](../internal/harness/unknown_reconcile.go#L207)[失败写点](../internal/harness/unknown_reconcile.go#L211)。对**已启动的 mailbox 绑定**在普通 Attempt 和 Run 批量更新前按 §4.2.1 分流；即使再重启，也不得把已封存的 Run 改回 unknown。新 Owner 取得写权、排除旧执行器后，已封存者只核对原结果；已有真实终态但缺结果按 §4.3 告警，不事后造信；其余**没有确定终态的受限 Run 一律封存“已中断”**并列出已保存证据。包括模型已派发未回包、读取中断及遗留的可继续状态。零模型/工具重派，先结项再开放下一执行位。未启动的排队绑定没有 Run，不误报被中断。 |
| 派发前判定未执行 | **无须有 Run 行，也无现成 Run SQL 可挂接。** 在 B 的收件、排队取消或关闭开关事务中，通过同一个绑定收尾入口写“未执行＋原因”和 outbox，再 ACK 需要确认的来信。恢复和重复请求均返回原事实。 |

### 4.2.1 Attempt 的数据库终态与读取事实

[Attempt CHECK](../internal/harness/postgres_schema.sql#L63) 只允许 `pending/dispatched/finished/unknown`；`abandoned` 是 Run 值，不是 Attempt 值。**不做 schema 迁移**：复用 `finished` 表示“本地记录已封存”，另在响应内表达成功、已知错误或结果丢失。切勿把 `finished` 单独映射为成功；无论故障诊断还是 UI 均读响应里的事实。

| B 能持久证明什么 | 受限 Attempt 的写法（实施要求） |
| --- | --- |
| 未派发即拒绝/被中断 | `pending → finished`；工具响应 `IsError=true, Outcome.Status=not_run, Dispatched=false, CompletionKnown=true`，留原 call ID。 |
| 两项文件读取收到了确定错误（含已确认的取消/超时） | `dispatched → finished`，`IsError=true, Outcome.Status=failed, Dispatched=true, CompletionKnown=true`，保留真实原因。这是现有[工具回执](../internal/harness/tool_outcome.go#L11)和[已结束记录](../internal/harness/store.go#L897)可表达的事实。 |
| 有派发标记但进程中断，读取没有持久结果 | `dispatched → finished`，`IsError=true, Outcome.Status=failed, Dispatched=true, CompletionKnown=false`；在现有 ToolResult.Content 内记固定机器可识别原因 `mailbox_read_result_lost`。failed 指取证未成功，派发标记不证明读取完成；不编造耗时、引文或“未执行”。若已有有效回执先复用，迟到证据不能改变已封存的最终信。 |
| 模型已经派发但回包丢失 | 同样封存为 `finished`，以 [ModelResponse.Failure](../internal/harness/model.go#L86) 记录 `Code=mailbox_model_result_lost, Certain=false, Retryable=false`，标明未取得响应/用量；不填成功正文或把未知用量当零。 |

旧 Owner 已失权后由新 Owner 锁原执行记录；对绑定到 mailbox 的未完成 Attempt 先作上述条件更新，并从通用 Attempt/Run UNKNOWN 恢复 SQL **排除这些绑定**。在同一事务结清 Run、永久绑定和首封结果。保留已有 request/response 证据；核对不了事务是否提交则按原键查证，不能把存储错误当读取失败。普通 Attempt、TG 或 M5 写操作不应用此特例。

### 4.3 M1c 的退出检查：只告警，不补信

必须区分两种情况。**尚无终态的旧 Run**：M1a 的启动恢复仍须走 §4.2 的正常收尾，第一次原子写入“已中断”及其结果信。**已有持久终态却从未写入结果 outbox**：这是实现违反原子性，不是再次结项的理由。M1c 仅在受限执行器退出时按绑定查有无初始意图、已封存或送达/正常清理凭据。若确实漏写，去重记录 `mailbox_missing_final_result`（标识、终态和路径，无正文），在 B 本机诊断可见；不生成模板信、不修改原绑定/哈希、不重发模型或读取，不建启动补信扫描。普通 Run 不做此查询。已有待发信继续原有投递；正常已 ACK/过期/清正文不误报警。无 Owner 写权或存储不可用不得伪造完成。

**接受的代价：** 对这种实现缺陷，A 可能一直缺最终信；同号“重新寄出”只取已有事实，不能补出不存在的正文。已确定终态不占 B 执行位；管理员可据诊断故障处理或手动从新委派预览另立新单。新单可能重复读取、额外消耗 token；不允许运行时自动换号或重做。保留永久绑定、硬中断终结、正常收尾事务和六类测试。M5 开放写入前另审，不把这项只读取舍延伸到有副作用的工具。

## 5. M1 的八个放行场景

### 两段独立验收

| 阶段 | 本段实现 | 单独怎样算完成 |
| --- | --- | --- |
| M1a：单笔闭环 | 两个真实 Owner、邮箱、目录预检、发起/收件、受限执行、原子最终信、B 本机停止、进程中断终结、重寄和重新委派。受控入口仅放一笔在途；不对外宣称并发排队、远端取消或完整 v1 可用。 | 在真实 PG 与固定模型上跑完 §5.1 六组（无 Run 的拒绝可用派发前策略失效作夹具）、H1 及下表所有 a 项。人工验一遍预览、引文、两种按钮；崩溃/重寄不重复执行，不等待 M1c。 |
| M1c：并发接单与诊断 | M1a 之上实现跨来源队列、关闭接单排空等待项、取消与启动竞态、退出只告警。 | 两个空间/来源并发打向同一 B 验证总上限；六组和 H1 复跑，扩充未执行夹具，再过 H2 和全部 c 项。八个场景都有判定证据，方可声称完整同机 v1 通过。 |

下表 E1–E8 各自要跑，不能以“六组都绿”推断 UI、认证或传输也通过。C1–C6 依次对应 §5.1 的六组；H1 为无人工等待及 Attempt 断言，H2 为退出只告警。“无”表示不能由该层覆盖，须用同一行的独立 E2E 判据。

| 场景及阶段 | 六组 / 硬断言 | 独立 E2E 判据 |
| --- | --- | --- |
| E1 补寄和重新委派 · a | C1/C2/C3/C5；H 无 | 未确认取件/未收妥只补信；收到中断、达限、失败最终信后新单须人工确认；相同输入不多建 Run，旧回执不使卡片倒退。 |
| E2 忙、容量、关闭、ACK 丢失 · c | C6（满额/已关闭/关闭排队）；H1 | 两个不同来源/空间共同填满 B 的 16 个等待名额＋1 个执行位；下一项未执行。关闭、重开和重寄不复活旧项。 |
| E3 取消与启动 · a 本机停止；c 远端竞争 | C4/C6；H1 | a：明确停止后只有一份停止结果；c：测两种事务顺序，取消先则零派发、启动先则停止原 Run。63 封普通信不能挤占最后一个取消位置。 |
| E4 终态、限额、中断、提交故障 · a；退出诊断 · c | C1–C6；H1、H2(c) | a：各结项事务边界注入失败/回包丢失，最终一份原子结果，执行位释放不等 ACK。c：模拟已有终态却漏写最终信，断言只告警不补写。 |
| E5 过期、回执清理、只还原邮箱 · a | C1/C2；H 无 | 时钟跨消息 7 天与回执 30 天；同号重寄返回原事实，A 不新增卡。第 8 天初次寄出的结果可取；丢失绑定的 B 还原副本不得接单。 |
| E6 本机登记与撤销 · a | C 无；H 无 | CLI 直连指定邮箱 PG；Key 已写而服务端未登记时不能使用，重跑可补登记。错邮箱、无效成员均不寄材料；此项不能用结项测试代替。 |
| E7 权限、取证与压缩边界 · a | C1/C2/C3/C5/C6；H1 | 两工具预检通过才启用，运行时撤权/需批即拒绝。软阈值允许预防性压缩；硬上限后无摘要或续办。验证三档内容降级及只读派发中断的真实证据。 |
| E8 本地 UI 和渠道边界 · a | C1–C6；H1 | 按 §3 的六主态、原因、色调及按钮验证；缺 ACK 不等于 UNKNOWN。收件/静默收件新增模型、TG 调用均为 0。两类人工汇总遵守各自权限；移入渠道提示，迟到信不自动进群。 |

**冻结时的基线回归（`4205359`）：** [回复组入队测试](../internal/harness/channel_group_queue_test.go)验证入队失败时原 Run 仍为 completed；[渠道回执](../internal/harness/channel_bridge_test.go)、[无外键绑定的手动/自动清理](../internal/harness/conversation_purge_binding_test.go)和[两项清理/恢复回归](../internal/harness/conversation_management_test.go)亦通过。探针表只在测试库创建，不是 M1 已交付的证据。

### 5.1 一条表驱动验收：每种结项恰好一封结果信

M1a 实现使用 `TestMailboxFinalResultExactlyOnce`，并以停止、限额、恢复、拒绝等独立测试覆盖下列六组；实际测试名和未覆盖窗口见[实施记录](MULTI_CORE_IMPLEMENTATION_2026-12-04.md)。使用独立真实 PG、受限入口和固定模型，暂停发送 worker 以核对持久事实。放行要求：终态绑定 1 条、首次结项的 `result` outbox 行数**恰为 1**，原因和已验证证据符合实际。重复收尾、重启恢复、邮箱失联再补送后仍是同一 `result_id` 和哈希；恢复模型/工具派发增量均为 0。初始结果以外的人工重寄是投递副本，不是第二份逻辑结果。下表是完整验收要求，不表示全部故障窗口已做实测。

| 用例 ID／子例 | 输入与应有结果 |
| --- | --- |
| C1 `completed` | B 实际读一份夹具报告并完成，先验证正常结果及引文一封；再分别注入错误引文、无法容纳的长段和格式化器异常。各故障夹具均一封信，分别可见缺失/截断/无法生成；原 Run 的完成事实不变，B 能接下一单。 |
| C2 `failed` | 同一活执行器预算内允许的确定性重试不是结项；已无可用执行路径则一封执行失败信。模型回包丢失保留已发/未取得及用量未知，不生成副作用未决项或要求人继续。 |
| C3 `limit_reached` | 分别打到模型/上下文字节、步数、时间和输出预算上限，设置一个子例已有成功引文、另一个无证据。都得到一封“已达上限”，已得引文保留，缺失项不造证据。软阈值允许有收益的预防性压缩；硬上限后摘要/模型/工具新增调用均为 0；API/CLI 续办、显式“继续”、后继请求均不能再执行旧单，下一单能运行。 |
| C4 `local_stop` | 运行中发 B 本机停止，先确认停止请求本身未封信；执行器退出并确认不再续办后只有已停止信一封，重复点击或再次恢复不增加。 |
| C5 `restart_interrupted` | 在 started 提交后、工具/模型派发无回包及已有部分证据时分别杀 Owner。新 Owner 首次结项为“已中断”；已提交的真实终态保持原样。一笔受限 Run 一封初始结果，恢复不新增调用。对每个 Attempt 逐项按 §4.2.1 验证：无回包的工具为 `finished＋mailbox_read_result_lost`、`IsError=true, Dispatched=true, CompletionKnown=false`；未派发为 `finished/not_run`；模型缺回包为 `finished＋mailbox_model_result_lost`，计费/用量未知。没有 pending/dispatched/unknown 遗留；连续重启不改哈希。 |
| C6 `not_started` | M1a 以登记后、启动前目录授权失效或策略变更作拒绝夹具；M1c 再加队满、未开启、关闭排队、启动前取消。每个夹具验证 Run 0、started 0、模型调用 0、对应原因最终信 1。 |

**两条硬断言（本轮已有对应测试；覆盖边界见实施记录，不混入历史前提测试成绩）。**

- H1／M1a：`TestMailboxRunNeverWaitsForHuman`。采集从建 Run 到两次恢复的每次 Run/Attempt 状态写入；对照 §4.2.1 逐项断言最终枚举、响应类型、原因、派发和完成可信度。需批、撤权、错误、超时和中断分开注入。受限 Run 的 waiting_confirmation/unknown、确认卡、未决副作用项及受限 Attempt 的 unknown 写入均为 0；拒批不派发、工具调用配对完整、终态不可续办。普通会话对照仍可等待确认或核实 UNKNOWN。数据库不可写不伪造事实。
- H2／M1c：`TestMailboxExitAuditWarnsWithoutRepair`。仅在测试库注入“Run 有终态但没有最终信也无送达证据”的坏记录。检查两次，只得一个可定位告警，初始 outbox 行数仍为 0；模型/工具新增调用为 0，绑定、真实终态与结果哈希不得改写。正常事务收尾、已有待发、已 ACK 或按策略清理的信不误报。普通 Run 的协作查询为 0。不要将这个诊断测试与初次终结中断 Run 的正常写入混为一谈。

**上一轮已跑的通用前提检查（Windows／独立 PostgreSQL；不调用真实模型或 TG）：** [真实进程中断的四个窗口](../internal/harness/crash_test.go#L96)、[交接中断与迟到证据](../internal/harness/continuation_repair_test.go#L88)、[取消与适配器快照](../internal/harness/taskservice_test.go#L88)、[模型恢复只产出一份完整回答](../internal/harness/model_recovery_test.go#L23)、[限额结清后显式续办](../internal/harness/limit_continuation_test.go#L37)，五项既有顶层回归通过。它们是交互式普通 Run 的行为基线，不是 B 继续等待的理由，也未验证 M1 的结果信。

**实施前基线复跑（Windows，隔离 PostgreSQL，模拟模型）。** 当时按顶层测试名：选中 **9 项，PASS 8、SKIP 1、FAIL 0**；子例不重复计数。`file_scope_test.go` 选中 4 项：双工具审批矩阵（4 个工具/路径子例，顶层只算 1 项）、派发后取消读取、宽授权保护私有子树，共 3 项 PASS；符号链接用例因当前 Windows 账号无创建权限 SKIP，不计通过。其他文件选中 5 项（进程中断恢复、普通限额后继、未决阻止普通续办、None 不继承 Full、重开保留普通审批/UNKNOWN），5 项 PASS。详见[审批矩阵](../internal/harness/file_scope_test.go#L223)及[只读失败回归](../internal/harness/file_scope_test.go#L284)。这些是历史前提证据；本轮 M0/M1 的成绩、H1/H2 与双 Owner 实测另见实施记录。

**实施顺序：** M0 不变 → M1a → M1c；跨机 M1b 单列。以 §5 各阶段、子例、独立 E2E 判据和实测证据判定完成。[冻结邮箱 v1](FREEAGENT_COORD_V1.md) 的 3 个动作、4 类信、6 类错误不变。

## 6. M1b 至 M5

| 阶段 | 新增职责 | 放行条件 |
| --- | --- | --- |
| M1b 跨机 | 保持邮箱消息语义。计划用 Hytron 已有的 NPM 反代和正式 HTTPS 证书，只暴露邮箱，不暴露 PG 或 Owner attach。管理员在服务端生成限成员令牌，在目标 Core 通过隐藏输入保存。公网 Web 能否发起委派届时单独决定。 | 独立环境验证主机名、可信证书、撤销、断网补收与连错服务拒绝。不以同机通过代替跨机验收，不因本计划改生产 NPM。 |
| M2 共享资料 | 资料服务才开始持有已发布内容、版本及访问规则的权威记录；邮箱仍然只递信。 | 按版本回读、撤销后禁止新读取；不承诺抹去此前获准取得的副本。 |
| M3 自动调度 | 调度器在自己的库先记“这项派给谁”，再用同一邮箱寄 `task`。只有自动模式确实要改派才考虑增加撤回；点名 B 永不改派。不在 M1 预埋抢单或许可。 | 未 ACK 不等于没取过。只有能原子证明未向 B 交付，或已从 B 核实未启动且不会再启动，才可撤回并改派；不确定就不启动第二份。依赖失败不妨碍独立项。 |
| M4 讨论室 | 房间服务持有成员、发言、线程和受众的权威记录，独立于邮箱；显式登记 Agent 及托管 Core。到此设计群聊可见性和渠道桥接。 | 两个 Core 的成员可点名、打断、补读，历史署名不随切模型变化；同一消息不会因重连而重复唤起或投递。 |
| M5 受控写入 | 逐项开放 B 能验证目标与原请求人批准的工具，群发言和调度决定都不是审批。 | 用测试文件验证一次批准只绑定原操作；结果未知不能自动二次写入。 |

## 7. 对单 Core 的影响、发布与回退

- **默认或未配对：** 普通 Web、CLI、桌面、TG 和原有本地协作直接走本实例；不安装协作服务、不新增监听、不扫描节点。用全新实例与旧数据升级副本，对照同一输入、模拟模型和工具列表；新增协作连接、协作查询、协作引起的模型调用三项必须都是 **0**。
- **已配对：** 适配器可以同步回执。服务停机不阻塞本地启动、聊天或审批；承接远端任务会消耗本机资源。同机、同数据、固定模拟模型，分别记录未配对/已配对/服务离线时的启动与普通请求准备耗时 P50/P95（不计供应商网络）。M0/M1 的这些耗时只记录、不单独阻断发布；未启用时三项为 0、离线不阻塞是硬门槛。邮箱库存储单独迁移；若需变更私库结构，单列迁移与回退验证。
- **工程边界：** 复用冻结的投递目标与原子 outbox；“拒绝等待审批、终态不可续办、M1a 启动首次结项、M1c 退出只告警”限于持久标为受限委派的本地 Run，网络收发与排队仍在适配器。普通 Run 不查邮箱，原 TG/channelwire 与普通 UNKNOWN 保护不变。沿用[依赖方向检查](../scripts/check-core-boundaries.py)和[设置契约](../internal/chatui/frontend/settings-contract.json)。Windows、Debian 分记实测结果，未做的跨机或真人 TG 验证记 `NOT_RUN`。
- **停用与发布：** 先停接新委派，未结项按 A/B 的本地记录处理；邮箱停机不删除两端历史。分别备份两端私库，成员凭据单独保护；邮箱不备份临时正文到公开资料。涉及生产发布或部署另获授权，不更改常驻 Bot 的准入或能力选择。
