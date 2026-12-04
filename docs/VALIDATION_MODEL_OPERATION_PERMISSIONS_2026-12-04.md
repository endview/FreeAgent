# 模型操作与权限一致性：实施及隔离验证

日期：2026-12-04（Asia/Shanghai）。源码基线：`0c7c569`，工作分支 `codex/v9-channel-chatbot`。对应 [v9 计划 §8.1](FREEAGENT_V9_0_CHANNEL_CHATBOT_PLAN_2026-11-22.md#81-发布前隔离回归模型操作与实际权限一致)。只修改本机源码、测试、前端构建产物和文档；未发布、未部署、未连接 Hytron，未发送真实 TG 消息。

## 已实施

1. **群操作发现按 kind 判断。** `control_query.go` 不再用“能否切模型”同时决定是否报告会话能力修改。`channel_settings.go` 复用来源、准入与确认名单检查，再确认扩展同时存在于当前选择和 Run 快照；发现阶段不虚构一个单项修改目标，真正提出与批准仍校验完整参数。返回本会话当前选择，便于按当前值形成新预览。群内切模型继续被发现和执行两侧拒绝。
2. **TG 普通工具不可跨入口代批。** `TaskService.Confirm` 在取得执行租约前核对可信回调身份，执行前再复核当前授权；展示字段不是凭据。连接器核实原点击者后才建立本次决定的内部上下文。本机 Web 与 CLI attach 能查看预览、结束 Run，不能代批；设置提案继续走独立的 `ConfirmControl`，不取消其合法交接。QQ、飞书现有入口规则不变。
3. **展示真实的下一步。** 普通 TG 工具的预览带 `required_entry=telegram_requester`。生产 React `ApprovalView`、兼容 HTML helper 和 CLI 显示原确认入口，Web 不展示批准/拒绝按钮，保留结束任务入口。沿用现有卡片、按钮和样式，未重做页面。已重建 `internal/chatui/dist`，避免只修改源组件而发行内嵌旧页面。
4. **64 项控制行为契约。** 显式夹具清单与 `ControlOperationCatalog` 双向检查；每项验证模型提案不生效、缺少交互凭据不能自批、拒绝无目标变更、过期预览拒绝、合法批准产生预期结果、原决定不能重放。33 项声明可撤销的核对目标还原；31 项不可撤销的拒绝生成撤销提案，并测试旧记录误标 `exact_snapshot` 仍不能绕过目录。观察配置、会话/空间、文件、凭据元数据、本地 MCP 子进程或隔离 PG 数据，不只检查返回码。Key 探测额外核对本地 HTTP 替身仅收到一次请求。
5. **固定工具与子动作契约。** 25 个固定函数 × 本机/TG 私聊/TG 群 × None/Ask/Workspace/Full，共 300 个组合，核对实际注册、定义及 Prepare 后的效应、可见性和审批判定。None 的隐藏调用另交给真实 dispatcher 验证拒绝；Ask 中需审批的普通调用经过拒绝回调，确认没有写入派发记录。保留 `memory_write` 显式预授权正例。`context_manage` 的七种 action（含四种 resolve 选择）、`reply_expression` 的十种 action 分开检查：合法查询、需确认的变更/定时投递、伪造资源/投递引用的拒绝、准备时没有发信。action schema 与用例清单双向对照，新增枚举不能静默漏测。
6. **冲突与敏感信息边界。** 一笔真实的并发会话能力修改使旧提案过期；旧卡不能覆盖或重放，重新读取、重新预览并人工确认可以成功，原 Run 不新增模型调用。合成凭据在模型设置读取中不回显；同一合成文本放在获准工作区文档时可以被读取，明确区分凭据接口和用户授权资料。

矩阵另外发现并修复两处问题：不可撤销 kind 曾被默认标为可精确回退；恢复 JSON 时合并到现有对象，遗漏的 `false` 或旧映射项可能保留新值。现在撤销资格同时受目录约束，相关恢复路径先解码成零值对象再替换。投递开关和 Provider 映射的真实还原纳入矩阵。

## 验证结果与口径

| 验证 | 结果 | 证据/含义 |
| --- | --- | --- |
| 基线发现回归 | FAIL（预期） | 加入 `TestTelegramGroupSettingDiscoveryBeforeProposal`，基线返回空的群可用操作列表：`wrong group discovery: []`；修复后通过。原有 `TestSettingsContractCoverage` 及群设置流程通过，不把这些通过当成发现问题已覆盖。 |
| 64 项控制行为 | PASS，64/64 | `TestControlBehaviorContract`；每项至少一个合法目标，不等于全部字段和业务参数穷举。修订冲突矩阵模拟共享资源的竞争提交，另有真实能力选择冲突测试。 |
| 固定函数契约 | PASS，300/300 组合 | `TestFixedToolContractAcrossModesAndEntries`；属于注册、准备和授权判定测试，不能宣称 300 个动作全部实际派发。 |
| 子动作、凭据及冲突 | PASS | `TestContextToolActionContract`、`TestReplyExpressionActionContract`、`TestCredentialStoreVersusAuthorizedDocumentBoundary`、`TestConversationCapabilitiesStaleRequiresFreshPreview`。 |
| 原请求人及跨入口 | PASS | `TestTelegramGroupToolsShareCoreAndRequireOriginalApproval`、`TestLocalWebAndAttachedCLIRejectTelegramToolApproval`：其他成员、本机 Web、CLI attach 拒绝；原请求人可批；本机结束为 abandoned 且不写文件。 |
| 六包相关回归 | PASS | 158 个顶层测试；连同子用例共 700 个 PASS，0 FAIL、0 SKIP。包含设置登记、普通审批、渠道设置、敏感值处理、动态 MCP/扩展边界、原生搜索及 CLI/Web 共用路径的相关既有测试。不是全仓测试。 |
| 传输、TG 策略及公网认证补跑 | PASS；另有 1 SKIP | 三包共 35 个顶层 PASS，连同子用例共 49 个 PASS；真人 `TestLiveTelegramReadOnlyStickerCatalogAndPreview` 因没有专用测试凭据记 SKIP/NOT_RUN，没有访问真实 Bot。与上一行有重叠，不相加作为独立覆盖率。 |
| 前端 | PASS | `pnpm test`：119/119，无跳过；生产 React 卡片和 HTML helper 均覆盖。`pnpm run typecheck`、`pnpm run lint`、`pnpm run build` 通过。内嵌静态资源三个测试通过；入口 JS gzip 171,982 bytes，低于仓库 250,000 bytes 门槛。 |
| 工程检查 | PASS | `go vet ./internal/harness ./internal/chatui ./cmd/freeagent`；`python scripts/check-core-boundaries.py`；`git diff --check`。 |

静态复数仍为：41 个设置分组、64 个不同控制 kind、174 个不同字段。动态别名和 Provider 原生搜索不加入固定 25；本次没有新增可直接应用的设置操作。

## 环境与命令

Windows，Go 1.26.5。Go 在本机缓存的 bin 目录中，运行时将其加入该命令的 PATH。数据库使用仓库现有 `scripts/test-postgres.py`，运行时目录 `output/postgresql-runtime/windows-verified/postgresql`：每次建立临时 PG 服务、随机回环端口和合成凭据，结束后停止；各测试再使用自己的临时数据目录。Harness/ChatUI/CLI 测试入口把 Key 文件定位到临时路径。TG 使用受控连接器及平台回执夹具，Provider/MCP/扩展只用回环 HTTP、Echo 或测试子进程。

最终六包回归的实际测试命令（PowerShell；先准备 Go PATH）：

```powershell
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/harness ./internal/chatui ./cmd/freeagent ./internal/publicweb ./internal/channels ./internal/connectors/telegram -run '^(Test(Control|FixedTool|ContextToolAction|ReplyExpressionAction|CredentialStore|ConversationCapabilitiesStale|TelegramGroup|Private.*Setting|Channel|LocalWebAndAttachedCLI|Public|NonSecretProfile|KeysAPI|Key|MemoryTools|MCP|ExtensionTools|ExtensionSDKTools|ExtensionState|DeepSeekNative|AnthropicNative|Responses|AIContext|Patch|ExternalFileRead|CLI.*ConfigMutation|CLIControl|CLIConfirm|PasswordAndSource|StreamRedacts|ServiceTailRedacts|SettingsContract|FrontendSettings).*)$' -skip 'LiveProvider|RealBrowser|NativeWebCoreLive|AutomationExtensionsLive' -count=1 -timeout=8m -json
```

补跑命令：`go test ./internal/channels ./internal/connectors/telegram ./internal/publicweb -count=1 -timeout=120s -json`。其中上述真人贴纸用例未执行；以后要求完全离线重跑时显式加 `-skip 'Live|RealProvider'`，不依赖凭据缺失。内嵌资源测试也经同一临时 PG 包装运行：

```powershell
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/chatui -run '^(TestAssetsOnlyWoff2Fonts|TestReleaseAssetsExcludeDevelopmentContent|TestEmbeddedChatAssetsRespectSameOriginCSP)$' -count=1 -timeout=120s
```

本机忽略目录内保留 `output/permissions-final-2026-12-04.jsonl` 和 `output/permissions-transport-2026-12-04.jsonl`。前端命令在 `internal/chatui` 运行：`pnpm test`、`pnpm run typecheck`、`pnpm run lint`、`pnpm run build`。没有把本机日志或测试凭据加入仓库。

## 未覆盖与发布边界

Linux/Debian、真人私聊/群/话题、Hytron 已安装工具快照、第三方模块全部参数和日志、真实 Provider、真实浏览器交互及 race 检查均为 NOT_RUN。没有声称 174 个字段逐项完成端到端验证，也没有声称动态 MCP/扩展的声明必然符合其真实副作用。本次结果不能替代 v9 正式版的既定真人验收，不构成发布或部署记录。
