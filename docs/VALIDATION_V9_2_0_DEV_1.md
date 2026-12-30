# v9.2.0-dev.1 候选验证

程序提交：`97b28e768b089ea0962350f1df50a1a6e9079c63`，对照：v9.1.0-dev.10（`024a3905c6673e6d89afbbf2809cb291fb2c52a5`）。后续验收脚本和报告单独提交，不更换已验程序。

| 包 | SHA-256 |
| --- | --- |
| Windows x64 | `60f0274a81a57d17634fd59bf2d6deafc2cd39263f008f08f1072d0be755aa02` |
| Linux x64 | `81633f741a8dfaaf282b59d15128c8c715fba850383157aeaf4dbc280f7c7eae` |

## 验收范围

- 独立 PG：成员生命周期、权限失效、只读文件、取消单分支、两人点名、自然语言分工、旧协议拒绝、目标模型审批等定向测试及竞态回归。新增归档隔离测试另行运行。开发过程中全量运行曾因临时盘不足中断，分组更换临时盘后 harness 全包通过；不计为最终提交全仓 CI。
- Windows：原生桌面首次启动、重开、关闭、已有 Web 保持、CLI 和便携包校验均通过。Chrome 在真实 Owner 中打开成员面板、创建 dd 与 verify、发起评审、刷新、检查两条文件路径、手动汇总、进入成员会话、打开房间、同时点名并刷新。使用本机固定模型响应，实际调用内置文件工具。
- Debian：便携包测试、独立三 Core 真实通信、旧版升级及代码回退、凭据独立、部分重试、撤权和目标回读；不启动生产渠道。模型为夹具。未测真实供应商和真实 Telegram 消息。
- 性能：仅演练。Windows 与 Debian 检查正常、异常退出、超时、监控器退出。Debian 用户级 systemd 单元验证独立运行、停止、恢复、两次收集。B01 短时试跑不是正式性能数据。正式基线前需单独批准维护、核验备份、清场和恢复目标。

## 验收证据索引

| 场景 | 证据及边界 |
| --- | --- |
| F01、F02、F04 | `TestMemberLifetime`、`TestMemberArchiveDoesNotTransferAuthority`、`scripts/test-multicore-v4.py --previous-engine ...`。验证未授权不派发，升级保留旧记录，旧成员不能复用旧审批。代码回退用的是创建新成员之前的旧数据。 |
| F03、F07、F15 | `TestControlBehaviorContract`、`TestMemberPeerEntryAndAuthority`。本机 Full 和受限入口各自组合有无目标授权，另验公网拒绝。 |
| F05、F06 | `TestMemberReview` 实际读取两份不同证据并核对文件未变；`TestMemberArchiveDoesNotTransferAuthority` 检查合成私有输入和主动共享标记。 |
| F08、F12 | `TestMemberRoom` 和 `scripts/test-multicore-v4.py --members --member-browser chrome`。真实三 Core、文件工具及 Chrome，测试模型；刷新后再次检查路径与点名回复。 |
| F09、F10 | `TestLegacyMailboxNeverSilentlyRetargetsMember`、`TestMemberBranchCancel`、`TestMailboxRestartTerminatesReadOnlyAttempts`。旧邮箱协议只支持默认助手，明确的非默认目标拒绝。 |
| F11、F13、F14 | `TestMailboxUnpairedOwnerDoesNotStartWorker`、`TestMemberAutoRouting`、`TestMemberReview`。普通单轮一次调用，未开启时不自动分工。长时空闲增量不据此推断，另列为基线项。 |
| F16、F17、F19 | `TestMemberPeerControl`、`TestMailboxRegisteredSubdirectoryAndRevocation` 及三 Core 实测。目标撤权拒绝旧确认，重新授权后仅 B 生效。未开放 TG 转交管理操作，不将受限夹具结果视为生产渠道联调。 |
| F18 | 主 Core 偏好按不可变 ID 存在浏览器，限本机多 Core 页选择；不迁移凭据、历史和任务。 |

## 未放开的能力

本次验证对象是同管理员、同机、受信交互入口下的开发候选。多 Agent 自动分工仅覆盖明确的双人只读句式，跨 Core 的持久变更只支持目标事先授权的默认模型。未交付跨机器非默认成员转派、递归转派或生产渠道代批。性能脚本当前独立执行背景采样与演练；B02 至 B10 的规模档不得从 B01 或短跑推断。
