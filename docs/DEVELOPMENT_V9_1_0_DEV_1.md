# v9.1.0-dev.1 开发交付记录

2026-12-04；分支 `codex/multicore-local-mailbox`，基于 M0/M1 提交 `2ee5612`。用户调整顺序为连续开发 M1b → M2 → M3 → M4 → M5，统一打开发包，后补完整验收。

**状态：NOT_ACCEPTED。** 这是源码实现与开发包记录，不是正式验收结论。没有连接 Hytron、读取生产凭据、发送 TG 消息或发布 GitHub Release。使用步骤与接口示例见 [MULTI_CORE_EXPERIMENTAL.md](MULTI_CORE_EXPERIMENTAL.md)。

## 改动清单

1. 邮箱客户端增加正式 HTTPS，使用系统信任链，不允许跳过证书校验、代理或重定向。身份读取增加当前成员 Core ID，接入时拒绝把 A 的令牌保存成 B 的凭据。原 `send/fetch/ack` 信件语义保留。
2. 增加 `coord configure/upgrade/issue`、按完整 Core ID 撤销、`mailbox connect/disconnect`。服务端只监听数字回环，由外部反代终止 HTTPS；令牌导出为新私有文件，成员端用隐藏输入或 stdin 保存。旧邮箱显式升级，新建邮箱安装共享服务表。
3. 新增 `internal/coord`，在独立协调服务数据库中使用 `collaboration.records`：共享资料、调度任务、房间和远端写入请求有各自类型、拥有者、修订和顺序。邮箱仍只保存消息/回执；Core 的 Run、Attempt、预算、去重及本地副本仍留在自己的数据库。
4. 共享资料支持发布、列表、按版读取、成员授权、撤销和过期修订拒绝。读取历史版本同时服从当前授权/撤销与该版本的授权。已交付副本不承诺远程删除。
5. 调度器按接单心跳选择其他可用 Core，记录永久分配后才送信；支持指定 Core、依赖和取消。已分配不因回包丢失改派。A 侧镜像原始投递记录以接收 ACK、展示进度并沿用取消意图机制；结果由 A 归档后更新调度记录。
6. 模型增加两个**可选**工具：`shared_document_read`（只读授权资料）、`delegate_core_task`（原请求人确认材料后，先入本机队列再外发）。无配对/停用、渠道、受限 Run、无工具分析均不提供这些入口；Full 不绕过确认。控制设置的 64 种操作未增加，这两个函数按独立可选工具契约检查。
7. 讨论室支持成员、署名、持久发言、点名、暂停/恢复和有界回复链。当前每个 Core 使用其默认模型作为参与者，历史署名固定为发言 Core。Core 持久保存收件处理与待发回复，不因补收重复调用模型。回答使用有界房间内容，不带工具、Memory 或扩展上下文。暂停时取消当前模型等待。
8. 增加 TG 群/话题桥接预览和确认。仅房间所有者 Core 可绑定，确认文案明确双向公开；渠道仍先走原准入/触发规则。后续 Agent 发言使用原 channel outbox，分段并保留原限流、UNKNOWN 和投递去重机制。成员/房间修订或渠道授权变化时停止投递，需重新绑定。**未做真人群测试。**
9. 远端文件仅开放内置 `file_create/file_edit/file_delete`。B 默认关闭接收；开启后使用已登记目录。B 生成预览，A 的原请求 Core 确认精确 hash/revision，B 再检查路径、目录身份、权限、开关、文件版本和十分钟有效期。
10. 文件派发前持久记录；复用原生 Run/Attempt 与工具结果事实。错误通过既有 `normalizeToolOutcome` 保留确定性和未知事实。派发后没有持久结果则报告 unknown，不再执行同号操作。旧备份恢复保护同样阻止写入，不允许绕过丢失去重记录的限制。
11. Core 适配器只有在配对、明确启用共享协作后才运行。一次性 CLI 继续不启动后台执行器。新本机 `coordinate` CLI 与 Web `attach/coordination` 共用 `TaskService.CoordinationCommand`；公网 Web 不开放这项管理。
12. Web 新增共享资料、自动调度、讨论室、远端文件区域。设置保留草稿修订，提交请求保留稳定 ID；出错后重试不生成第二份同内容调度任务。登记 `CoordinationSettings` 的五个字段与专用保存入口，缺字段登记会让设置契约测试失败。
13. 发行版本改为 `v9.1.0-dev.1`。两平台便携包包含本机多实例文档与连续开发说明，manifest 标记 `acceptance_status=NOT_ACCEPTED`；只打包经过清单校验的 PG 运行时，不加入用户数据、Key、实例或日志。

## 本轮基本检查

以下检查用于防止交付明显不能构建或绕过审批的包；不替代完整验收。

- 隔离临时 PostgreSQL 与合成模型下，5 个顶层检查 PASS、0 FAIL、0 SKIP：`TestPublishedDocumentsAndRoomBoundaries`、`TestSchedulerPermanentAssignmentAndWriteApproval`、`TestCoordinationExactRemoteWriteAndRoomReply`、`TestMailboxHTTPSRequiresTrustedCertificate`、`TestSettingsContractCoverage`。覆盖授权/撤销、版本拒绝、固定分配、房间去重、确认前不写、确认后写一次、旧备份写入守卫与不信任证书拒绝。没有实际供应商调用。
- 前端 TypeScript、语义令牌 lint、生产构建与资产预算通过；初始 JS gzip 175991 字节，预算 250000 字节。Vite 的大 chunk 提示保留，本轮不做拆包优化。
- 对 `internal/coord/harness/mailbox/chatui` 和 CLI 的 go vet、依赖边界检查通过。
- 本机浏览器使用生产 UI 加模拟共享服务响应检查布局与按钮，没有连接真实跨机服务或 TG。它只证明界面能展示，不是 M1b–M5 端到端验收。

可复跑命令：

```text
python scripts/test-postgres.py --runtime output/postgresql-runtime/windows-verified/postgresql -- go test ./internal/coord ./internal/harness ./internal/mailbox ./internal/chatui -run 'TestPublished|TestScheduler|TestCoordination|TestMailboxHTTPS|TestSettingsContractCoverage' -count=1 -timeout=120s -json
python scripts/check-core-boundaries.py
```

本机原始输出保存在忽略目录 `output/coordination-build-checks.jsonl`；中间失败与修复前结果不计通过。

## 后补验收与限制

完整 M0/M1 原放行表继续保留；M1b–M5 的真实跨机、HTTPS/NPM、真人 TG/话题、多节点并发、断网/强杀、审批与撤权竞态、文件编辑/删除及未知结果恢复、升级/回退、长历史/大队列分页和单 Core 性能均为 **NOT_RUN**。本轮没有运行全套行为测试。

本轮只做同一管理员下的协作。没有跨管理员身份中心、全局费用预算、同账号进程安全沙箱、桌面多实例管理或公网多实例 Cookie 管理。未知写入没有提供“自动重试”按钮；需要在 B 核实，再由人建立并确认新请求。

服务端列表和调度扫描有开发版批次上限，长历史及大队列行为须在后补验收中核定。命令、MCP 和扩展写入未被远端文件开关开放。TG 桥接代码存在不等于已经在生产群验证。
