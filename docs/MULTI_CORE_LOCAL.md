# 同机多 Core 与只读委派

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

第一次使用建议先读[多 Core 操作手册与实现说明](MULTI_CORE_GUIDE.zh-CN.md)，按 A、B、C 的完整示例操作。本页保留同机命令和 M0/M1 的细节。

M0/M1 的本机开发版功能，位于 `codex/multicore-local-mailbox`。跨机、自动派单、讨论室和远端写操作不在此入口内。正式发布前的验收状态见[实施记录](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/MULTI_CORE_IMPLEMENTATION_2026-12-04.md)。

## 创建两个实例

CLI 可独立使用。公网上创建实例需先由本机开放权限，管理员可核对并确认自己的创建申请，启停申请仍由本机批准。详见[公网 Web 创建 Core](MULTI_CORE_GUIDE.zh-CN.md#公网-web-创建-core)。

发行包需包含当前平台的托管 PostgreSQL 运行时。每个命名实例单独运行 PG，不使用 `FREEAGENT_PG_SERVICE_FILE` 指定的外部服务。工作区应放在 FreeAgent 私有根以外。

```text
freeagent instance create alpha --workspace <A工作区绝对路径>
freeagent instance create beta --workspace <B工作区绝对路径>
freeagent instance list
```

默认实例第一次打开或执行 `instance list` 时登记。新命名实例的数据、Key 和日志各自保存于应用私有根的 `instances/<name>/`；原默认实例不移动。不要复制数据目录创建新实例：相同 `core_id` 在另一个目录启动会被拒绝。索引损坏时也拒绝启动，不回落到其他 Key 文件。

分别配置模型；下例中的 Key 通过隐藏输入读取，不能作为命令参数填写。

```text
freeagent --instance alpha key add --name primary --url <Provider地址> --enable
freeagent --instance alpha config model --id primary --key primary --model <模型名称> --default
freeagent --instance beta key add --name primary --url <Provider地址> --enable
freeagent --instance beta config model --id primary --key primary --model <模型名称> --default
freeagent instance start alpha
freeagent instance start beta
freeagent instance url alpha
freeagent instance url beta
```

`url` 返回仅供本人使用的本机启动链接，含访问凭据，勿粘贴到群或公开日志。`list` 只显示普通 origin；后台日志不打印启动凭据。命名实例仅监听回环地址，桌面端仍使用默认实例。停止 B 不停止 A 或 A 的 PG：

```text
freeagent instance stop beta
```

文件工具保护所有已登记实例的数据目录和 Key，包含私有根外的默认目录；同一系统账号下的命令执行仍不隔离。互不信任的实例应使用不同系统账号或隔离环境。

## 配对本机邮箱

新建向导已经完成配对的实例不用重复操作。手动配置的本机 Web 入口为 **多 Core → 协作邮箱 → 创建邮箱 → 启动邮箱**。若主机管理尚未启用，先在本机「主机设置」登记工作区。显示「运行中」后，回到「Core 成员」，分别为 A、B、C 选择「协作接入」，加入同一个邮箱。公网 Web 不直接管理邮箱服务。配对不自动重启 Owner，也不授予接单权限；按下文启用需要执行委派的 Core。下列 CLI 命令是另一种入口，不是 Web 的前置步骤。

同一邮箱可容纳多个 Core。普通委派每单只有一个目标：A 要 B 和 C 同时审阅时，分别预览并提交两单，结果按各自委派号返回。讨论室的多成员点名是另一种交互，不会把一张委派变成多执行者任务。

```text
freeagent coord init review
freeagent coord start review
freeagent coord pair review --instance alpha --model-source official
freeagent coord pair review --instance beta --model-source local
```

模型来源填 `local`、`official` 或 `relay`，只用于人工预览，不是模型授权或供应商地址绑定。配对由本机 CLI 将令牌原子写入该实例的 Key 文件，再用邮箱专有的成员管理 PG 凭据登记哈希。业务 HTTP 只有 `send/fetch/ack`，没有管理 API。配对后重启对应 Owner，使其启动邮箱适配器：

```text
freeagent instance stop alpha
freeagent instance stop beta
freeagent instance start alpha
freeagent instance start beta
freeagent --instance alpha mailbox sync
freeagent --instance alpha mailbox status
```

无配对实例不会启动邮箱 worker。临时 CLI 打开数据只执行当前命令，不会顺便启动队列。邮箱停机不会阻塞普通本地对话。

## 开启 B 接单

在 B 工作区准备一份普通 UTF-8 报告，例如 `reports/test.txt`。为 B 新建专用本地空间，不能使用默认 `local` 空间：

```text
freeagent --instance beta spaces new --title "委派核对" --yes
freeagent --instance beta spaces list
freeagent --instance beta spaces permission --space <专用空间ID> --mode ask --yes
freeagent --instance beta mailbox configure --space <专用空间ID> --directory <B工作区内reports目录绝对路径> --sample reports/test.txt --enabled
```

也可在本机 Web 的“Core 委派 → 本 Core 的接单与受限任务”中设置。登记和开启前分别准备真实的读取、搜索调用；两者都必须免审批。None、关闭文件工具、目录越界、私有路径、链接或需要审批时拒绝开启，不提升空间权限。配置带修订号，过期提交不会覆盖新值。

B 只向模型暴露内置 `file_read`、`file_search`，路径相对登记目录。不能执行命令、使用网页、MCP、扩展或转派。全 Core 共用 16 项等待与 1 项执行；单 Run 最多 16 步、120 秒、累计 128 KiB 输出及每次 16 KiB 输出。受限 Run 没有审批、UNKNOWN 或等待继续状态；硬上限或中断直接终结，保留已有证据。

## 由 A 人工发起

在 A 本机 Web 新建普通本地会话，点击“委派核对”，选择 B、填写任务与材料，查看确切材料后确认。公网 Web 和绑定渠道的会话不能发起；普通会话的模型不能替管理员确认这次外发。

CLI 使用同一实现。先用 `sessions` 获取本地会话 ID，用 `instance list` 获取 B 的完整 `core_id`：

```text
freeagent --instance alpha sessions
freeagent --instance alpha mailbox preview --session <A会话ID> --target <B的core_id> --instructions "核对失败用例，列出原文证据"
freeagent --instance alpha mailbox send --request <预览request_key> --confirm <预览hash>
freeagent --instance alpha mailbox status --session <A会话ID>
```

需要附材料时，`preview --materials-stdin` 从标准输入读取；任务说明加材料最多 24 KiB。预览不发送，`send` 在落下本地外发记录后排入 outbox。重复确认不多发任务。

B 持久收件后立即 ACK，在本地排队；开始时发 `started`，最终结果最多 16 KiB，附真实读取的有界摘录。邮箱每封最多 7 天，ACK 删除正文；30 天回执只用于传输显示。B 永久保存小型绑定，清理会话不删除去重事实。

A 收件只保存副本，不创建 Run、不调用模型、不投递 TG。点“让 A 汇总”才启动一次无工具分析；CLI 对应 `mailbox summarize --request <委派号>`。`mailbox use --request <委派号> --instructions <下一条本地消息>` 等同人工粘贴参考资料，沿用普通工具及审批规则；两种方式最多引用 8 KiB。

## 停止、补寄与再次执行

```text
freeagent --instance alpha mailbox cancel --request <委派号>
freeagent --instance alpha mailbox mute --request <委派号>
freeagent --instance alpha mailbox resend --request <委派号>
freeagent --instance alpha mailbox redelegate --request <委派号>
freeagent --instance beta mailbox configure --enabled=false
```

`cancel` 是请求，不等于对方已停止；B 本机也可停止当前受限 Run。`mute` 只静默，仍后台收件。未确认取件或缺最终信时，“重新寄出”保留原委派号和材料，只补信。中断、达限或失败后，“重新委派”生成新号并打开预览，仍须人工确认，不会直接执行。

关闭接单后仍取信：新单回复“未开启接单”，排队项回复“已关闭接单”，当前已开始的一项正常完成或由人停止。恢复旧 B 备份时默认关接单；缺完整绑定历史的旧身份不能重新执行旧请求。

## 停用和回退

先关闭接单，等待任务结束或在本机停止，分别备份两端数据并单独保护 Key 文件。不要向公开产物复制 Key、PG 连接文件或邮箱正文。

```text
freeagent instance stop alpha
freeagent instance stop beta
freeagent coord unpair review --instance alpha
freeagent coord unpair review --instance beta
freeagent coord stop review
```

解绑要求 Owner 已停止；撤销成员、删除该配对的 Key 和激活文件，保留两端历史。旧程序不支持命名实例管理，也不认识新增的 mailbox Key 协议，不能带着配对凭据直接回退。Core 使用既有 `fa.meta`，未修改私库 schema；邮箱使用独立数据库，停用不会删除它。
