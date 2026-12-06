# FreeAgent 多 Core：操作手册与实现说明

适用版本：`v9.1.0-dev.5`。适合管理同一组 Core 的管理员，以及维护主机管理、邮箱和执行流程的开发者。通过 `freeagent --version` 核对所用程序；旧于此版本的发行包没有以下默认讨论室和成员显示名入口。

### v4 本机分支：默认操作

1. 在 A 的「多 Core」点「创建 Core」。核对实例名、工作区、模型来源和邮箱。新 Core 的凭据独立；当前管理员可选择把已启用的默认 Provider 配置复制到目标。自定义工作区默认不接单，显式开启时需提供相对工作区的 UTF-8 样本。执行工具的路径则相对所登记的报告目录。
2. 预览并确认后，向导创建、启动目标，准备邮箱与专用空间，热激活并按选择完成双工具预检。A 不需重启；执行中断时用「继续创建」核对并继续原向导。重复一次创建 C。
3. 在 A 无渠道绑定的本地会话打开「交给 Core 核对」。可接收目标默认勾选，可逐目标改材料；逐项核对后一次确认。两条记录各自执行、返回证据；收件不会自行调用 A 的模型。
4. 选中运行中的独立 Core，预览并确认「停用实例」。目标关闭接单，未决项需先处理；确认其邮箱凭据被撤销后停止 Owner。目录、共享资源的授权名单与历史结果不变。再次接入需显式配对并激活。本期未提供移出、恢复或永久清除。

以下手工流程适用于旧版按钮和需要逐步配置的场景。v4 的分支与测试口径见[实施记录](MULTI_CORE_DEFAULT_FLOW_V4_IMPLEMENTATION_2026-12-05.md)。

- **第一次使用：** 从[三 Core 实操](#三-core-实操)开始。目标是 A 发出两张委派，B、C 各查一份自己有权读取的报告，结果分别回到 A。
- **日常管理：** 见[入口与权限](#入口与权限)、[CLI 对照](#cli-对照)、[故障排查](#故障排查)和[停用与恢复](#停用与恢复)。
- **开发对照：** 见[实现与数据归属](#实现与数据归属)及[验证范围](#验证范围)。

## 先选对用法

Core 是有独立身份、数据、凭据和执行能力的实例。**换模型、换人物、换空间，均不等于切换 Core。** 同一管理员可以在一台机器上运行多个 Core；每个 Core 也可以不配对，独立聊天。

| 你的意图 | 用什么 | 对方实际会做什么 |
| --- | --- | --- |
| 我自己切到 B 去聊天 | 实例列表 → 进入会话 | 打开 B 自己的 Web；A 的会话不会搬过去 |
| 我要 B 和 C 各自查证，再给我两份结果 | 在 A 的一条本地会话中分别委派 B、C | 两个请求号、两份材料预览、两张结果卡；没有“一单广播” |
| 只需一个合适的 Core 完成 | 自动调度，目标留空 | 选一个在线且接单的成员；一旦分配，不因失联改派 |
| 我要多位成员围绕相同材料讨论 | 站内讨论室，附一份资料，点名一个或多个成员 | 成员看到同一份材料；被点名的 Core 可按本轮授权搜索房间、读取所选资料。不会因此取得彼此工作区的访问权 |
| 我要 B 真正修改一个文件 | 单独的远端文件写入请求 | B 先生成精确预览，A 再批准；聊天、配对和讨论室点名都不能替代这次批准 |

**三个状态不要混淆：**“运行中”指 Owner 进程已能响应；“已配对”指保存了邮箱连接和凭据；“接受委派已开启”才表示该 Core 允许在专用空间执行只读任务。新实例不继承默认 Core 的 Provider Key、会话、TG 授权或接单设置。

## 三 Core 实操

示例命名：A 是现有 `default`；B 取名 `review`，C 取名 `verify`；协作邮箱叫 `team`。实例名用于本机管理；**委派收件人使用完整 `core_id`，不是实例名、模型名或 TG 用户名。**

### 1. 打开默认 Core，创建 B 和 C

便携包首次使用可从 Windows 的 `FreeAgent.exe` 或 Linux 的 `./FreeAgent` 打开默认 Core；若 Owner 已运行，使用已有入口，不启动第二个默认 Owner。需要找回本机启动地址时，在该主机的私有终端执行 `freeagent owner url`（使用自定义数据目录时加 `--data-dir "<默认实例实际目录>"`），不要把输出发给其他人。

1. 使用含上述功能的程序及同平台的托管 PostgreSQL 运行时，以可写应用私有目录和工作区的系统账号启动默认 Core。命名实例和邮箱各自使用独立托管 PG；不要给它们设置共享的 `FREEAGENT_PG_SERVICE_FILE`。先确认 A 本身可以聊天。
2. 从**受信本机 Web** 左侧栏「设置」上方进入「多 Core」。手机先打开导航。在「主机设置」登记工作区根目录，例如 Windows 的 `D:\FreeAgentWork`，或 Linux 的 `/srv/freeagent-workspaces`。目录必须在 FreeAgent 私有数据目录之外。只做本机实验时不要开启公网申请。
3. 点「创建 Core」，输入 `review` →「预览操作」→ 检查名称和工作区 →「确认执行」。用相同方式创建 `verify`。**验收点：**列表出现两个不同的独立实例，初始均为「已停止」；A 仍运行。
4. 分别选中 B、C，预览并确认「启动」；各自进入「配置模型」，通过目标自己的 Provider 安全输入填写凭据，启用 Provider、选好默认模型。在两个实例各开一条普通会话确认能回复，再返回 A。**点选列表行只查看详情，不切换会话。**「进入会话」才打开目标 Core；本机启动链接含临时访问凭据，不要转发。

### 2. 创建共用邮箱，让三方加入

三方共用同一邮箱服务；它不需要公开到互联网。

1. 在 A 的「多 Core → 协作邮箱」点「创建邮箱」，输入 `team`，预览并确认。此步初始化邮箱自己的数据库，**不会启动邮箱、配对成员或开启接单**。
2. 对 `team` 点「启动邮箱」，预览并确认。等页面显示「运行中」；刷新后应仍能看到同一邮箱。「状态未核实」不能当作成功，不要连续点启动。
3. 回到实例列表，依次选 `default`、`review`、`verify`，分别点「协作接入」，选择**同一个 `team`** 和该实例真实的模型来源（本机、官方、中转），预览并确认。来源是给人核对材料外发方向的标签，不是对 Provider 的授权或锁定。一个 Core 当前使用一份活动邮箱配置；建三个邮箱不是一对多。
4. 确认没有在途工作后，分别重启已配对的 Owner，使其启动后台收发和执行。B/C 可以在管理页安全停止再启动；**承载当前 Web 的默认 A 不在该页自停**，按其原启动方式在宿主维护重启。服务器上不要为了试用而重启常驻 Bot。重新进入 A、B、C 的本地会话。需要时执行 `mailbox sync` 再查看 `mailbox status` 的 `members`，核对三方完整 ID。首次同机设置不需要 CLI 初始化邮箱。

### 3. 只为 B、C 开接单

用两个内容不同、可公开给 A 的 UTF-8 文件做首次验证。不要选私人文档、凭据目录或整个主目录。例如在 B 的工作区创建 `reports/test.txt`，内容为 `B: case-07 failed`；在 C 的工作区同名文件写 `C: case-07 passed`。它们是**两份文件**，不会由 A 自动复制。

1. 进入 B 自己的 Web，通过「设置」的空间管理新建专用**本地空间**，例如「报告核对」。不能直接使用系统默认的 `local` 空间，也不能选 TG 群空间。C 上单独建一个；即使名称相同，空间 ID 也不通用。
2. 在 B 已选中的普通本地会话展开「Core 委派 → 本 Core 的接单与受限任务」，选刚建的空间。登记目录填 **B 工作区里面的 `reports` 绝对路径**；UTF-8 报告样本填 **相对工作区**的 `reports/test.txt`，不是绝对路径，也不是仅写 `test.txt`。
3. 点「检查并开启接单」。C 重复同样的操作，使用 C 的空间和目录。A 只发单，无需开接单。**验收点：**B、C 各显示「已开启接单」。保存失败先查目录、文件工具和空间策略；不要为了通过预检提升到 Full。
4. 执行时路径**相对已登记目录**，所以模型要读的是 `test.txt`。受限会话只提供内置 `file_read`、`file_search`；不能执行命令、访问网页、调用 MCP/扩展或继续转派。若策略要求逐次审批，不会挂起等人点击。

### 4. 从 A 发两张单，核对结果

1. 在 A 打开一条**不绑定渠道的本地会话**，点「交给另一 Core 核对」，选 B。任务可写：“读取登记目录内的 test.txt，报告 case-07 状态，附文件名和原句。”预览将交给 B 的任务及材料，核对目标和来源后确认。
2. **仍在 A 的同一会话**再点一次，选择 C，重新预览并确认。不要复用 B 的委派号。B、C 可以分别工作；每个接单 Core 同时只执行自己的一项任务。
3. 核对两张卡片的目标和原文证据：B 应引用 `failed`，C 应引用 `passed`。这验证的是两份报告的内容，不证明测试本身的真实成败。**成功标准不是收到两段相似的文字，而是两个不同的请求号，各自对应正确的目标和证据。**
4. A 收件只归档，不启动新的 Run，不自动汇总，也不发进 TG。点某张卡的「让 A 汇总」才对**那一份结果**发起无工具分析。要对比两份结果，可在 A 的下一条本地消息中明确附上两份摘录；这是普通对话，仍按原工具和审批规则执行。

## 入口与权限

| 入口 | 可以做 | 明确不能做 |
| --- | --- | --- |
| 默认 Core 的受信本机 Web | 登记工作区、创建/启停命名实例、打开目标本机页；创建/启动邮箱、逐实例配对；核对审批公网原请求 | 不能自停当前管理入口；不能借主机审批批准其他人的工具调用 |
| 已登录的公网 Web | 初始只显示当前 Core；本机开启管理申请后，可见指定实例、提交启停申请，并确认自己账号和凭据代次下已提交的创建申请 | 不能批准启停、配置主机、运行完整创建向导、复用其他 Core 凭据、管理邮箱、取得其他实例的本机启动链接或代为登录 B |
| 主机 CLI（含通过 SSH 在服务器本机运行） | 不依赖桌面即可操作实例、邮箱、审批和恢复；也能停邮箱、撤销成员或解绑 | SSH 终端不是 TG/模型入口；命令和链接中的凭据不得进入聊天、截图或公共日志 |
| 模型、TG 群或私聊 | 启用进阶协作后，合适的本地模型可提议经人确认的外发任务；TG 可通过显式桥接参与讨论室 | 没有主机管理工具；不能创建实例、配对邮箱或凭群消息确认远端写入 |

在无桌面的服务器上，浏览器里的 `127.0.0.1` 通常指**浏览器所在机器**。要用服务器的本机 Web，可用可信 SSH 本地端口转发到服务器上该 Owner 的回环端口，再使用该实例自己的本机启动凭据。不要把 attach 端口直接反代到公网。同一台服务器上，A 可经隧道访问不代表 B 的回环端口也已转发。

### 站内讨论室与协作组

请先更新参与协作的 Core 与邮箱程序。更新程序本身不会创建房间、加入成员或开放公网访问。

1. **先配对。** 默认 Core 的受信本机 Web 在「多 Core → 协作邮箱」准备邮箱，在「实例列表 → 协作接入」将 A、B 等实例配到同一邮箱。本机创建向导已经完成配对的，不必再配一次。
2. **设置协作组。** 从 A 的本机 Web 打开「多 Core → 协作组」，从已配对的 Core 中选择默认房间成员，勾选「允许已登录的公网管理员读写此讨论室」，点「启用默认讨论室」。一个邮箱共用一个默认房间；先启用的 Core 是房间所有者。之后只有它的本机入口可以更改成员与公网可见性。新增成员能读到这个房间已有的消息。
3. **指定谁能回答。** 在每个需要回应点名的 Core 的本机「多 Core → 协作组 → 本 Core 的点名回复」中，勾选「接收讨论室点名」，选择专用本地空间并保存。需要查资料的 Core 还要勾选「允许使用房间资料工具」；这不会开启委派接单或私有文件工具。
4. **进入群聊。** 本机或已登录且获准的公网管理员点侧栏「讨论室」（手机先打开导航）。输入 `@实例名`、完整的 `@core_id`，或点输入框下方「点名」选择成员；不点名只记发言，不触发模型。页面右上角「协作组」可以回看成员。未开放或无成员权限时不能读历史；只有房间所有者的管理员可以暂停或恢复。这里不依赖 TG，也不自动桥接到外部渠道。
5. **发送和复用资料。** 在「资料」中选一个 UTF-8 文本文件、粘贴文本，或引用本房间已有资料。每条消息最多附一份，正文最多 64 KiB；确认「发送」才共享，选文件本身不会上传。成员能从附件或右上角「共享资料」重读、引用同一份原文；新增成员也能读历史资料。不要上传不准备共享给整个房间的内容。
6. **让 Core 查证。** 例如，选中一份验收报告，点名 `@review`，打开本条消息的「工具」，问「报告里 case-42 的结论是什么？引用原句。」该 Core 还需按第 3 步在本机允许工具。房间搜索（`room_search`）只搜本次点名前最多 50 条房间消息和本条选定的资料；资料读取（`room_material_read`）每次最多读该份资料的 2048 个字符。每个回复合计最多调用 4 次，实际用过的工具列在回复下方。不开工具仍可普通点名。模型不能借此浏览整座资料库，也不能调用私有工作区、命令、MCP、网络搜索或私有记忆。

### 成员显示名

**给 Core 成员改名：** 在「多 Core → 实例列表」选中实例，点「成员改名」。不必先建群；独立实例的名字由主管理 Core 保存，公网仅可修改已开放主机管理且可见的实例。默认房间成员也可从「多 Core → 协作组 → 成员改名」办理；共享显示名由建房 Core 的管理员维护，对房间成员生效，优先于本机显示名。保存后可用新的 `@显示名` 点名，历史发言的署名随之更新，历史正文不会改写。留空恢复默认显示。启动和配对仍使用原实例名或完整 Core ID，改名不会移动数据或重启进程。

### 公网 Web 创建 Core

1. 宿主一次性设置：主管理 Core 的受信本机入口登记工作区根目录，开启公网管理申请；可见名单可以为空。以后每次创建不用 SSH。
2. 公网管理员进入「多 Core → 申请创建 Core」，输入实例名，预览并提交。提交只保存申请，不创建实例。
3. 在「多 Core → 管理请求」选择原申请的「确认创建」。也可从「设置 → 公网安全 → 管理账号 → Core 管理请求」进入同一列表。最近一次密码验证超过 10 分钟时，验证后回到原确认框，再点一次确认；不会自动执行。

新 Core 使用已登记根目录下的同名工作区，创建后保持停止，不复制凭据、不配对邮箱、不自动加入公网可见名单。启停申请仍须受信本机 Web 或宿主 CLI 核对。预览有效 15 分钟；摘要、修订、凭据代次或工作区身份变化后，旧请求不能执行。重复确认只返回原请求结果。

## CLI 对照

下面用 `freeagent` 表示当前构建的 CLI；Windows 便携包可用 `bin\freeagent.exe`。尖括号是占位符，执行前替换，带空格的路径加引号。**已有同名实例/邮箱时只检查状态，不要重新创建。**

```text
freeagent --version
freeagent instance list
freeagent instance create review --workspace "<B工作区绝对路径>"
freeagent instance create verify --workspace "<C工作区绝对路径>"
freeagent instance start review
freeagent instance start verify
freeagent instance url review
```

模型可在各实例 Web 配置。CLI 等价示例：`freeagent --instance review key add --name primary --url <Provider地址> --enable` 使用隐藏输入；然后 `freeagent --instance review config model --id primary --key primary --model <模型名称> --default`。C 上单独配置。不要把真实 Key 当作参数。

```text
freeagent coord init team
freeagent coord start team
freeagent coord pair team --instance default --model-source official
freeagent coord pair team --instance review --model-source local
freeagent coord pair team --instance verify --model-source relay
```

上面的来源只是例子，按实际替换。按前文重启三个 Owner 后，在 B 执行以下步骤，在 C 上把 `review`、空间 ID 和目录换成 C 自己的值再做一次：

```text
freeagent --instance review spaces new --title "报告核对" --yes
freeagent --instance review spaces list
freeagent --instance review spaces permission --space <B专用空间ID> --mode ask --yes
freeagent --instance review mailbox configure --space <B专用空间ID> --directory "<B工作区内reports绝对路径>" --sample reports/test.txt --enabled
freeagent --instance review mailbox status
```

在 A 上已有一条本地会话时，以下命令走一次完整的人工委派。第二单换 C 的完整 ID，使用**第二次预览自己的** `task.request_key` 和 `hash`：

```text
freeagent --instance default mailbox sync
freeagent --instance default sessions
freeagent --instance default mailbox preview --session <A会话ID> --target <B完整core_id> --instructions "读取 test.txt，返回 case-07 的原句"
freeagent --instance default mailbox send --request <task.request_key> --confirm <hash>
freeagent --instance default mailbox status --session <A会话ID>
freeagent --instance default mailbox summarize --request <已收件的委派号>
```

输入较多时，`preview --materials-stdin` 从标准输入接收人工选定的材料。只查看状态不需启动模型。单独执行一次 `sync` 可以刷新传输状态，不能代替长期运行的 Owner 执行队列。

无桌面环境审批主机申请用 `freeagent instance host status`、`instance host inspect --id <请求号>`，再用 `instance host approve --id <请求号> --hash <摘要> --revision <请求修订>` 或把 `approve` 改为 `reject`。这里的请求号属于**主机管理**，不是上面用于 `mailbox send` 的委派号。

例如，Linux 服务器上已建好 `review`、`verify`，且管理员确实希望这两个名字和状态对已登录公网管理员可见时，先查修订，再在本机执行：

```sh
freeagent instance host status
freeagent instance host configure --workspace-root /srv/freeagent-workspaces --revision <当前修订> --public --visible-json '["review","verify"]'
```

执行前把 `<当前修订>` 替换为数值，并核对整个可见名单；尚未登记的实例不能列入。这里配置的是**已有公网管理页的实例申请权限**，不会开监听、配置 HTTPS，或让两个命名实例获得公网会话入口。

## 进阶协作

以下为开发分支实现，不是完成基础委派的前置步骤。各 Core 的扩展协作设置独立。在本地会话的「Core 委派 → 共享资料、自动调度与讨论室」中办理常用操作。CLI 用 `coordinate` 管理共享对象；`coord` 管邮箱服务，不是同一个命令。

**先读后改。** 用 `freeagent --instance review coordinate settings` 读当前修订和开关。配置是整组保存，不是只修改一个开关：例如 `coordinate configure --revision <B当前修订> --enabled --rooms --target <B专用空间ID>` 开启协作与点名回复；如果 B 原来启用了写入，本次省略 `--writes` 会把它关闭。不要照抄一个实例的修订到另一个实例，不要为了普通委派而开写入。旧邮箱如缺少共享对象表，在维护窗口先停邮箱、确认退出，执行 `coord upgrade team`，再启动；本版本新建邮箱已安装这些表。

| 能力 | 如何操作 | 关键边界 |
| --- | --- | --- |
| 共享资料 | A 发布资料时选 B/C 为读者；可用 `coordinate document.publish --json-stdin` 指定稳定 ID、当前修订、标题、正文、成员 ID。B 用 `coordinate document.read --id <资料ID> --revision <版本>` 读取。更新产生新版本；用 `document.revoke` 撤销 | 只共享发布的内容，不开放 A 的文件系统。撤销阻止后续读取，不能收回成员已经保存的副本 |
| 自动调度 | 在 A 的本地会话提交任务，或 `coordinate job.create --json-stdin`，字段为 `id`、`conversation_id`、`instructions`、`materials`，可选 `target`、`dependencies`。用 `job.list` 查询，`job.cancel --id <任务ID> --revision <当前修订>` 请求停止 | 不指定目标只选一人；指定 B 不转给 C。先等依赖完成，再选择已报告在线接单的成员。各 Core 管自己的预算，没有全局费用池 |
| 模型提议委派 | 在支持工具且已启用协作的合适本地会话，模型可用 `delegate_core_task` 提议任务、用 `shared_document_read` 读已发布资料 | 发送前显示确切材料，须原请求人确认，即使 Full 也不自动外发；这与基础邮箱的人工委派入口不同 |
| 单独建立的普通讨论室 | A 建房时填成员完整 ID，B/C 各配置专用空间并开启讨论室回复。A 用下方示例点名；`post.list` 看记录，`room.pause` 暂停 | 同房间成员能读发言。普通讨论室的点名回复仍不带工具或私有记忆；可选的房间资料工具仅用于上文的站内默认讨论室。不点名不会自行引发下一轮 |
| TG 群/话题桥接 | 先按正常渠道流程授权目标群/话题。在房间所有者 Core 的本机用 `coordinate bridge.preview --json-stdin` 提交 `target`（房间 ID）与 `conversation_id`（真实 TG 会话 ID）；核对返回的群/话题、受众、`binding.hash` 后用 `bridge.bind --json-stdin` 加入该 `hash`。解除用 `bridge.unbind` 并指定原会话 | 建议用专用房间，只放可向该群公开的数据。不补发旧历史；房间修订或群授权变化须重验。特别注意：已触发并进入桥接的 TG 消息若未点名，会以房间成员为目标，不等同于房间内普通未点名发言 |
| 远端文件写入 | B 另行登记有效目录并开启协作写入。A 发 `write.request`；B 产生预览后，A 看 `write.list` 中的路径、差异和修订，再用 `write.approve --id <写请求ID> --revision <预览修订> --hash <预览摘要>` 批准 | 仅内置 `file_create/file_edit/file_delete`。预览有效 10 分钟；编辑/删除绑定原文件 SHA-256。权限、目录身份、内容或摘要不符就拒绝。命令、浏览器和扩展写入没有因此开放 |

讨论室 CLI 示例（在 A 上执行；两个 ID 用逗号分隔）：

```text
freeagent --instance default coordinate room.save --id qa-room --revision 0 --title "报告会审" --members "<B完整core_id>,<C完整core_id>"
freeagent --instance default coordinate post.append --id question-01 --target qa-room --text "请各自说明已发布的核对结论" --targets "<B完整core_id>,<C完整core_id>"
freeagent --instance default coordinate post.list --id qa-room
```

如需文件核对，先做只读委派，再由人决定哪些结果可以发到房间。**房间点名不会授权 B 去读文件。** 远端写入也不是“让群里某个管理员点同意”：预览对应哪次请求，就由原发起端按那次预览确认。

### 跨机连接

先在同机验证三 Core 流程。同机用数字回环 HTTP、私有发现文件和逐 Core 成员凭据。跨机走系统信任的 HTTPS，不能用 B 机器上的 `localhost` 指代 A，也不要转发 Core 的数据库或 Owner 管理接口。

1. 在协作服务主机用 `coord configure team --listen 127.0.0.1:18081` 设稳定的回环监听端口，在自己的受控 HTTPS 反代上只公开所需的邮箱/协作业务接口；重启邮箱并核对证书。域名、证书、网络准入需由管理员先准备。
2. 远端 Core 用 `instance list` 查身份。服务端执行 `coord issue team --core-id <远端完整ID> --token-out <新的私有文件>`，每个成员分别签发；通过安全通道交给这个成员。
3. 成员端执行 `freeagent --instance review mailbox connect --url https://<协作域名> --coord-id <预期邮箱ID>`，按提示隐藏输入令牌。按前文重启、同步、核对成员，再单独启用接单。成员来源标签不能代替 TLS 或令牌校验。
4. 撤权在服务端用 `coord revoke team --core-id <完整ID>`；成员端停止 Owner 后用 `mailbox disconnect` 移除本地连接和凭据。只断开本机不等于令牌已在服务端撤销。**真实双机 HTTPS、断网恢复及证书轮换未作完整验收。**

## 实现与数据归属

```mermaid
flowchart LR
  H["本机 Web / CLI"] --> M["主机管理器：实例索引、预览、审批"]
  P["已认证公网 Web"] -->|"仅许可的清单与申请"| M
  M -->|"生命周期"| A["Core A：Owner、TaskService、私有 PG"]
  M -->|"生命周期"| B["Core B：Owner、TaskService、私有 PG"]
  M -->|"生命周期"| C["Core C：Owner、TaskService、私有 PG"]
  A <-->|"两张独立委派 / 两份结果"| E["协作邮箱：信件和回执"]
  E <--> B
  E <--> C
  S["共享资料、调度、房间"] -->|"已选定目标的任务"| E
  A <-->|"显式发布或请求"| S
```

图中邮箱与共享功能是逻辑区分：同一协作服务可同时提供邮件接口与 `/coordination`，并使用邮箱服务自己的 PG；**不是所有 Core 共用一个会话数据库**。B、C 同样可以在权限范围内使用共享服务。单 Core 不配对时，普通聊天保持原本的 TaskService 路径，不因导航里有「多 Core」就启动邮箱 worker 或调用额外模型。

| 谁持有事实 | 保存什么、何时生效 | 从哪里读实现 |
| --- | --- | --- |
| 主机 | 应用私有根的 `instances.json` 登记别名、`core_id` 与路径；`host-management.json` 保存本机授权、请求及结果。CLI 和 Web 共用管理逻辑。文件锁与原子替换串行化更新；确认时重验修订、身份和摘要 | [实例索引](../internal/apppaths/instances.go)、[管理请求](../internal/instancehost/manager.go)、[运行与切换](../internal/instancehost/runtime.go)、[Web 权限入口](../internal/chatui/instances.go) |
| 每个 Core | 一个 Owner 负责本实例的执行和持久记录。命名实例在私有根 `instances/<name>/` 下各有 `Harness-pg-v1/`、`keys.json`、`logs/owner.log`；授权工作区在私有根外。复制旧数据目录不是创建新 Core，重复 ID 拒绝启动 | [实例 CLI](../cmd/freeagent/instance.go)、[Owner 启动](../cmd/freeagent/owner.go)、[私有路径保护](../internal/harness/private_paths.go) |
| 邮箱服务 | 独立 `coord_id`、成员令牌哈希和 PG，目录为 `instances/mailbox-<邮箱名>/`。只用 `send/fetch/ack` 传送任务、取消、状态和结果信。邮箱不颁发运行许可，不替 B 判断执行成败 | [邮箱初始化与就绪检查](../internal/instancehost/mailbox_service.go)、[服务入口](../cmd/freeagent/coord.go)、[传输和保留期](../internal/mailbox/mailbox.go) |
| 发起方 A | 私库 `fa.meta` 中保存委派草稿、外发材料快照、稳定委派号、待发信和收到的结果。结果属于原会话的参考资料，不是新的工具授权 | [人工命令与汇总](../internal/harness/mailbox_command.go)、[状态结构](../internal/harness/mailbox_state.go) |
| 执行方 B/C | 先持久保存 `(发起 core_id, request_key)` 绑定，再确认收件。本机队列、受限会话、Run、Attempt 和实际工具结果由执行方记录。受限执行和最终结果待发信在本地收尾；清理会话不删除永久去重绑定 | [预检和受限执行](../internal/harness/mailbox_runner.go)、[收发和执行循环](../internal/harness/mailbox_worker.go)、[硬限制](../internal/harness/mailbox_budget.go) |
| 共享协作服务 | 独立 `collaboration` schema 保存共享文档版本和读者、任务分配、房间成员和发言。调度器先持久固定目标，再通过邮箱寄单；共享库里的“已分配”不等于执行方“已完成” | [共享协议与授权](../internal/coord/service.go)、[调度器](../internal/coord/scheduler.go)、[各 Core 的协作配置](../internal/harness/coordination.go)、[远端写入](../internal/harness/coordination_write.go)、[TG 桥接](../internal/harness/coordination_bridge.go) |

### 一张委派怎样走完

1. **预览和外发。** A 核对本地会话、收件成员、材料及版本。人确认原摘要后，A 先持久化外发记录和待寄信，再由 worker 送出；不在等待 B 时占用 A 原会话的活跃 Run。
2. **收件和排队。** 邮箱按发件人和消息号去重；同号不同内容拒绝。B 抓取后先做本地事务：新单保存绑定并排队，重复单查原绑定，未开启接单或队满则准备“未执行”结果。事务提交后才 ACK。**ACK 只证明 B 已持久收件。**
3. **执行与取证。** B 开始时发 `started`，按专用空间策略在登记目录执行。引用须能对应本次真实读取的片段；缺失就标缺失，超限确定性截断，不再调用模型压缩结果。受限 Run 不停在等人审批或“继续”的状态；中断、达硬上限都收尾，不自动续跑。
4. **回报与使用。** B 把最终结果送回 A。A 落库后 ACK，按原委派合并回信。A 收件时不唤起模型；只有人选择汇总或选用参考资料才开始下一轮。邮箱暂时不可用时，先查两端持久记录，不能从“暂未送达”推断“未执行”。

**三个编号解决三个不同问题：** `core_id` 表示“谁”；`request_key` 表示“一次逻辑委派”；`message_id` 表示“一封信”。网络丢回包，自动补投仍是同一封信。人工「重新寄出」使用同一目标、委派号和材料，但可以产生新信封；「重新委派」则产生新委派号，需要人再次确认，可能产生新的模型用量。

**与操作有关的上限：** 每个 B 全局 1 项执行、16 项等待，不按 A 或空间另算。每个收件邮箱最多 64 封未确认信，普通信最多占 63 位，留一位给取消信。单封信 64 KiB，指令加材料 24 KiB，最终结果 16 KiB。只读受限 Run 最多 16 步、120 秒，单次工具输出 16 KiB、累计 128 KiB；A 下一轮最多引用 8 KiB，且不超过该 Core 上下文上限的四分之一。ACK 后邮箱删除正文；未确认正文按每封信各计 7 天，传输回执保留 30 天。第 8 天寄出的结果是一封新信，不沿用原任务的起算日。B 的本地去重事实不靠这 30 天保留期。

**安全边界：** 业务端持逐 Core 令牌，不持有其他实例的 Key，也不通过共享服务查询他人完整会话。文件工具会保护应用私有路径；但同一系统账号下的命令执行不是安全沙箱。互不信任的管理员、扩展或可运行命令的实例，应使用不同系统账号或更强隔离，不把“独立数据库”等同于“操作系统级隔离”。


## 故障排查

先确认你在哪台机器、哪个 Core、哪个空间，再判断卡在哪一步。推荐顺序：`instance list` 看实例与运行状态 → 本机「协作邮箱」看服务状态 → 两端 `mailbox status` 看成员、接单设置、发件与绑定 → 核对目标 Core 的受限任务和结果。不能只凭 A 卡片上的文字判断 B 是否执行过。

| 现象 | 查什么 | 安全处理 |
| --- | --- | --- |
| 找不到「多 Core」或「协作邮箱」 | 程序提交是否包含本手册基线；是否在默认 Core 的受信本机页，而非公网/命名实例页 | 核对版本和入口。公网管理员登录不等同本机；更新程序也不等于已经建好第二个实例 |
| 邮箱创建成功，但不能选择配对 | 邮箱是否仅「已停止」；主机工作区是否已登记；初始化是否有未核实的旧请求 | 在本机核实原请求和邮箱状态后启动。不要删除不认识的目录，也不要用新身份覆盖旧邮箱 |
| A 看不到 B/C 或会话里没有委派按钮 | 三方是否同一邮箱；对应 Owner 配对后是否已重启；A 是否在已选中的无渠道本地会话 | 同步后对照成员的完整 ID。不要看见同名模型就当作同一 Core |
| 配对正常，但反馈「未开启接单」或「需要审批」 | 到 B/C 而不是 A 查专用空间、内置文件工具、目录和样本；确认样本能在该目录内免批读取与搜索 | 修正最小范围后重新预检。已经终结为未执行的旧单不会因开关变化而变成新单 |
| 已送达，迟迟没有结果 | ACK 后可能还在 B 本地排队。看 B 的绑定、运行状态、模型配置、是否已达上限，以及最终信是否卡在 outbox | 不再需要提醒用「不再等待」，它不取消 B；确实要停用「请求取消」，再看 B 的最终状态。不要把失联当作未执行 |
| 显示「对方未确认取件」或「结果未收妥」 | 核对 B 的身份和原委派号；区分传输不确定和执行失败 | 用「重新寄出」补同一项。B 已中断、达限、失败或队满且你希望**再执行**时，用「重新委派」新建预览，不是重复补寄 |
| 主机请求过期、冲突或结果待核实 | 通过「管理请求」或 `instance host inspect` 查原号；核对实例状态、目录及原批准目标 | 预览或授权已变要重新预览；操作可能已经执行时先在本机核实，不自动起第二个进程。主机预览有效 15 分钟，不是远端写预览的 10 分钟 |
| 写入显示 UNKNOWN 或缺少最终信 | 在**执行方**看原 Run/Attempt、文件现状和持久记录；检查恢复保护或缺失最终结果的告警 | 不重发写命令、不换另一 Core 再写；先确认影响，确需新操作时另发明确请求并重新审批。只读委派中断与有副作用的写入未知不是同一状态 |
| 无法停止实例 | 是否当前管理入口、非命名实例、活跃 Run/命令、待审批、未决执行或待投递 | 清空或按原流程处理在途工作，再正常停止。不要强杀 Owner/PG，也不要借用另一个实例的 Key |
| 只有 TG 群没有多 Core 回复 | 普通私有委派本就不向群回信；桥接另查群或话题准入、触发规则、目标会话、房间绑定、点名及权限修订 | 在本机诊断和预览目标，授权变化后重新确认。不把连接器“在线”当成用户已在群里收到消息 |

## 停用与恢复

1. **只想临时不接新活：**在 B/C 各自的接单面板关闭，或执行 `freeagent --instance review mailbox configure --enabled=false`（C 改为 `verify`）。已运行的一项可照常完成或在本机停止；等待项以“已关闭接单”结清，新单获得“未开启接单”结果。普通本机聊天不受这个开关支配。
2. **计划停机：**先停止发起新单。用过进阶协作的实例核对调度任务、远端写请求和讨论室；有 TG 桥接时先解绑或确认停用安排。等结果与投递落定；分别备份 A/B/C 的业务数据，另行保护各实例的 Key、主机索引和协作服务数据。不要把运行中的 PG 数据目录当成可直接复制恢复的备份。
3. **完全解除同机配对：**先停对应 Owner，再用 `freeagent coord unpair team --instance review`；其他成员按需逐个解绑。邮箱服务此时保留可用，最后再 `freeagent coord stop team`。解绑会撤销成员凭据，保留本地历史。不要通过删除会话或手工删 PG 表来清除绑定。**停用邮箱不会删除邮箱数据库。**
4. **恢复或切回旧版：**只恢复邮箱不能代替恢复执行 Core 的永久绑定。B 自身恢复到旧副本、不能证明去重记录完整时，不应继续以旧身份接旧单或远端写入；先保持接单/写入关闭。回退前备份最新数据，先关闭接单并解绑，确认旧程序能读格式；不要用旧数据库覆盖此后发生的用户操作。不同机器上的副本也不能同时冒充同一成员。
5. **重启后复核：**检查 A/B/C 各自的 ID、模型和历史；邮箱身份、成员和接单开关应符合预期。确认没有意外开启公网可见、群桥接或远端写入。最后用一份可公开的合成测试文件做只读委派，看到正确来源与结果后再恢复日常使用。

## 验证范围

以下是已有证据的口径，**不是本次编写文档时重新运行的一轮测试**。

| 范围 | 已有证据 | 不代表什么 |
| --- | --- | --- |
| Web 首次初始化 | [浏览器用例](../internal/chatui/scripts/browser-instances.cjs)与[隔离运行器](../scripts/test-instance-web.py)：Windows 独立 Owner/托管 PG，从空邮箱列表创建、启动、刷新后配对；含实例启停、目标页面、手机导航等共 9 项 | 不代表公网有本机权限，也不代表 Hytron 已部署这个页面 |
| A → B、C 两单 | [三 Core 执行用例](../internal/harness/mailbox_e2e_test.go) `TestMailboxDelegateToTwoCores`：独立 Core、合成模型，两份材料和请求分别绑定正确结果，调用数 A=0、B=1、C=1。[传输用例](../internal/mailbox/mailbox_test.go) `TestMailboxOneSenderTwoRecipients`：成员只取自己的任务 | 不是一张任务广播，不是跨三台机器或真实供应商计费测试 |
| 权限和重放 | [主机管理测试](../internal/instancehost/manager_test.go)、[公网入口测试](../internal/chatui/instances_test.go)：本机审批、重复确认、目标变化、邮箱身份变化及入口限制 | 不是完整磁盘故障、进程强杀或多机压力测试 |
| 公网自助创建 | [HTTPS 浏览器用例](../internal/chatui/scripts/browser-public-core-creation.cjs)：隔离托管 PG，验证管理账号入口、提交后刷新、保留原请求、确认创建；桌面和三个窄屏宽度。复核过期响应由用例注入，其余使用真实 API | 不代表已部署到 Hytron；密码复核窗口由认证单测单独覆盖 |
| 发行包与线上边界 | [dev.2 测试和更新记录](VALIDATION_V9_1_0_DEV_2_2026-12-04.md)：当时的 Windows/Linux 包分别通过 11 项真实进程检查，并部署当时的开发版 | 早于本手册 Web 更新；真实跨机、真人 TG 双账号/话题、完整写入崩溃矩阵仍不能记为通过 |

进一步追踪：[同机 CLI 与只读委派](MULTI_CORE_LOCAL.md)、[邮箱 v1 协议](FREEAGENT_COORD_V1.md)、[进阶协作接口与 JSON 示例](MULTI_CORE_EXPERIMENTAL.md)、[Web 实现与验证记录](MULTI_CORE_WEB_IMPLEMENTATION_2026-12-05.md)。历史规格或阶段性实施记录出现“只支持 CLI”等表述时，以本手册基线的实际入口为准。
