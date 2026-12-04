# v9.1.0-dev.1：多 Core 连续开发包

本包按“连续实现 M1b、M2、M3、M4、M5，再统一验收”交付。**NOT_ACCEPTED：尚未完成正式验收，不是正式版。** 编译与下述基本链路检查不能替代跨机、故障矩阵或生产群验收。未发布 GitHub，未部署 Hytron，也未发送 TG 消息。

## 这次包含什么

| 阶段 | 已加入的实现 | 本轮检查边界 |
| --- | --- | --- |
| M1b | HTTPS 成员连接、系统可信证书校验、禁止重定向/代理、本机令牌文件签发、按 Core 撤销、成员端隐藏输入与断开 | 构建及原邮箱基本检查；真实跨机/NPM/证书部署 NOT_RUN |
| M2 | 发布、列表、按版本读取、成员 ACL、修订冲突、撤销；模型只读已发布资料 | 隔离 PG 的授权、撤销和过期修订基本检查 |
| M3 | 持久任务、依赖、在线接单状态、自动选择执行 Core、先固定分配再经邮箱送达、结果归档；模型可提出任务，原请求人确认确切材料后外发 | 隔离 PG 的固定分配与一次送达检查；多节点压力/调度故障矩阵 NOT_RUN |
| M4 | 持久房间、成员、署名发言、点名回复、暂停/恢复、断点去重、有界历史、逐 Core 无工具分析；房间所有者可预览并绑定 TG 群/话题 | 双 Core 的房间回复及重复处理检查；真人 TG、群权限矩阵 NOT_RUN |
| M5 | `file_create/file_edit/file_delete` 请求；B 生成确切目标预览，A 的原请求身份确认后 B 再校验目录、权限、版本和过期；永久派发记录、原生 Run/Attempt、未知不重做 | 双 Core 的新建文件检查：确认前不存在、确认后生成、重复处理不重复执行；编辑/删除及崩溃边界 NOT_RUN |

以上是具体实现范围，不是阶段放行结论。M5 仅开放这三项内置文件操作；命令、浏览器、MCP 和扩展写操作没有自动获得远端授权。

邮箱仍保持 v1 的 `send/fetch/ack`，不成为任务权威。新 `/coordination` API 持有共享资料、调度分配和房间记录；A/B 的实际执行事实仍在各自 Core。各 Core 自行管理预算，不设全局费用预算。未启用协作的单 Core 不启动这些服务。

## 从 M0/M1 更新

使用独立实例和备份；既有邮箱要停下后显式升级，新建邮箱会自动安装共享服务表。

```text
freeagent coord stop review
freeagent coord upgrade review
freeagent coord start review
freeagent --instance alpha coordinate configure --revision 0 --enabled
freeagent --instance beta coordinate configure --revision 0 --enabled --rooms --target <B专用本地空间ID>
```

`coordinate settings` 返回当前修订。`--rooms` 开启点名回答，`--writes` 单独开启已确认文件操作，均默认关闭。文件操作沿用 B 在 `mailbox configure` 登记的工作区内目录，登记必须有效。开启共享服务不放宽空间权限，不替代原接单开关。

本机 Web 的 Core 委派区域新增“共享资料、自动调度与讨论室”，可设置开关、发布资料、提交调度任务、创建/进入讨论室和提出新建文件。CLI 与 Web 共用同一 Core 入口；公网 Web 无此管理入口。

## 跨机连接

在协调服务主机选择固定回环端口，用已有 HTTPS 反代只公开该端口的业务 API。PG 和 Owner attach 不公开。证书必须由客户端系统信任，不提供跳过验证的参数。这里给出配置方式，不表示已经部署 NPM。

```text
freeagent coord configure review --listen 127.0.0.1:18081
freeagent coord issue review --core-id <远端CoreID> --token-out <新建私有令牌文件>
freeagent coord start review
```

成员主机用 `instance list` 查自己的完整 ID；先在服务端为这个 ID 签发令牌，再在成员主机通过隐藏输入保存：

```text
freeagent --instance beta mailbox connect --url https://<协调服务域名> --coord-id <coord_id>
```

也支持 `--token-stdin`。令牌不作为命令参数、不写日志、不进入 PG；服务只存哈希。成功配对后重启成员 Owner。令牌只属于指定 Core，不能把 A 的令牌交给 B 使用。

撤销用 `coord revoke review --core-id <ID>`。成员停止 Owner 后可执行 `mailbox disconnect`，删除本机配对凭据并停用适配器，保留历史。断开本机不等同服务端撤销，服务端也应撤销旧令牌。

## 共享资料、调度和房间

CLI 的复杂操作支持 `--json-stdin`；以下为输入 JSON 的结构示例，ID 应在首次提交前固定，网络重试保持原 ID。

```json
{"id":"report-1","revision":0,"title":"测试报告","text":"可以向成员公开的材料","members":["B_CORE_ID"]}
```

交给 `coordinate document.publish --json-stdin`；`document.list` 列表、`document.read --id report-1 --revision 1` 按版读取，`document.revoke --id report-1 --revision 1` 撤销。撤销只阻止后续读取，不能删除已经交付给成员的副本。

```json
{"id":"review-1","conversation_id":"A_LOCAL_SESSION","instructions":"核对报告","materials":"确切材料","target":"B_CORE_ID","dependencies":[]}
```

交给 `coordinate job.create --json-stdin`。不填 target 时自动选择在线且已开启接单的其他 Core；指定 B 不会由 A 或 C 代接。依赖必须是本 Core 已提交的任务。分配后不因缺回执改派。`job.list` 查看状态，结果仍进入 A 的本地委派卡片，不自动唤起模型。

`coordinate job.cancel --id <任务ID> --revision <当前修订>` 请求取消；尚未分配的直接结束，已分配的按原委派请求停止，不把取消请求当作已停止。

本地模型新增两个可选工具：`shared_document_read` 和 `delegate_core_task`。后者必须展示材料并取得原请求人的工具确认，即使 Full 也不能直接外发。渠道、无工具分析和受限委派不提供这两个入口。原控制设置操作种类不因此增加。

```text
freeagent --instance alpha coordinate room.save --id review-room --revision 0 --title 核对讨论 --members <B_CORE_ID>
freeagent --instance alpha coordinate post.append --id question-1 --target review-room --text 请核对结论 --targets <B_CORE_ID>
freeagent --instance alpha coordinate post.list --id review-room
freeagent --instance alpha coordinate room.pause --id review-room --revision <当前修订> --enabled
```

房间发言对全部房间成员公开。只有点名触发模型；模型可用 `@完整CoreID` 点名下一位，默认不自动继续。历史署名绑定发言 Core，不随模型切换重写。单根讨论最多 16 条记录、8 层回复；单次回答使用有界历史且不带工具、Memory 或扩展上下文。暂停会取消正在等待的模型请求；已产生的记录保留。

## TG 群和话题绑定

先在正常渠道管理中授权群/话题。只有房间所有者 Core 的本机管理员可操作：

```text
freeagent --instance alpha coordinate bridge.preview --json-stdin
```

输入 `{"target":"review-room","conversation_id":"TG_SESSION"}`。仔细核对返回的目标、房间修订和公开范围；再用 `bridge.bind --json-stdin` 提交同样字段及预览 `hash`。`bridge.unbind` 解除。

绑定后，群里符合既有准入与触发规则的消息进入房间；没有具体点名时发给已登记成员。房间后续 Agent 发言通过已有渠道 outbox 投递到绑定群/话题。绑定不补发旧历史。房间成员/修订或渠道授权变化后停止投递，须重新确认绑定。投递保留原有 UNKNOWN、限流和 `retry_after` 行为，不宣称已做真实群验收。

## 远端文件操作

```json
{"id":"write-1","target":"B_CORE_ID","tool":"file_create","arguments":{"path":"result.txt","content":"确切内容"}}
```

交给 A 的 `coordinate write.request --json-stdin`。B 开启 `--writes` 且目录登记有效后生成预览；A 用 `write.list` 查看目标与差异，再提交：

```text
freeagent --instance alpha coordinate write.approve --id write-1 --revision <预览记录修订> --hash <B预览hash>
```

预览有效期 10 分钟。编辑用 `file_edit`，需 `expected_sha256/old_text/new_text`；删除用 `file_delete`，需 `expected_sha256`。路径必须相对 B 的登记目录，不能用绝对路径或 `..` 越界。目录身份、空间权限、开关或文件版本变更时拒绝执行。确认绑定原请求 Core 和确切操作；其他成员不能批准。讨论室发言和调度选择都不是文件审批。

派发标记持久化后才执行。结果不明时停在 unknown，不自动重试、不生成新操作号，也不因为再次读取请求而二次写入。需要在 B 核实真实结果，重新操作必须由人建立新请求并重新确认。

## 后补验收清单

真实 HTTPS/跨机；真实 TG 群与话题；授权撤销竞态；多个 Core 同时调度；进程强杀与提交回包丢失；共享数据的版本/保留策略；房间大历史分页与多方打断；文件编辑/删除、并发改动和 UNKNOWN 故障；升级/回退；默认单 Core 性能对照。以上均不能用本轮基本检查代替。

M0 的桌面多实例管理、公网多实例 Cookie 和共享 PG 生命周期不在本轮五项范围内。新共享服务表使用独立 `collaboration` schema，Core 私库仍复用 `fa.meta`。回退前停用适配器、解绑并单独保护凭据；不要让旧程序直接读取新配对状态。
