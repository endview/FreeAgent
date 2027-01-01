# 多 Core 与讨论室

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs) · **v9.1.0-dev.10 开发预览版** · [选用方式](#先选对用法) · [讨论室](#讨论室) · [文件委派](#三-core-实操) · [公网创建](#公网-web-创建-core) · [排查](#故障排查)

本版新增公网接入授权和专业头像。使用旧包请看[对应版本手册](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/MULTI_CORE_GUIDE.zh-CN.md)。

如果只需要换一个模型，在当前对话中切换即可。想让两个成员独立工作、分别保留自己的凭据和任务记录，再创建第二个 Core。下文的 A 是你当前使用的默认 Core，B 和 C 是要添加的成员。

## 主对话协作

不需要邮箱。先在本机 Web 的「设置 → 管理成员」新建成员，开启「多 Agent 协作」。也可以在普通对话输入 `@`，从菜单底部打开管理。成员管理在本机；已授权的内置成员可以通过 Web 对话使用。

1. **点名**：输入 `@` 后点击成员，或用方向键和回车选择。只有从列表选中的标签才会派发。连续选择多位再写任务是同题；分别写任务是分工。首个标签前是共同背景。每轮最多 6 位，同时最多 4 位，Core 剩余任务槽更少时排队。删除标签后恢复普通对话。
2. **接力**：后一个成员可以选择「等某人」。上游没有成功结果时不会启动下游。也可点击回答下方的接力图标，引用该版本的原文。重新生成按钮只预填该成员任务，不会替换已发答案。汇总需手动点击。
3. **自动分工**：在已有对话写目标，空格后输入 `@`，选「自动分工」。负责人模式是可选的本次规划工具，不会让成员递归派单。规划调用一次模型；核对草稿和先后顺序后再发送。选用其他成员不会永久切换主助手模型。
4. **材料与权限**：核对各成员的附件勾选。内置成员接收有署名的近期文字，较早历史可能只保留摘录。成员文件工具使用工作区相对目录；目录留空不开放文件工具，文件写入默认关闭。命令和集成工具需完整工作区授权。写入需请求人逐项确认；版本变化时重新读文件、核对方案。结果未知时先核实，不要直接重试。
5. **外部助手**：本机管理成员中验证并授权 Codex CLI、Claude Code 或 Antigravity。订阅账号、原生联网及公网管理员点名分别选择。外部助手默认只收任务与共同背景；可在当前对话的分工行启用或撤销文字历史。助手身份变化后重新授权。不会自动把附件、本机工作区或讨论室凭据交给外部助手。
6. **本地房间**：讨论室中可新建本地房间。主对话输入 `@` 选「转为讨论室」，核对房间名、成员、发言和附件。只复制选中的内容，原会话不动。默认仅点名回复，可在「房间成员」指定默认内置成员。旧本地讨论可显式导入；跨 Core 房间继续使用原服务，不自动导入。

## 讨论室

第一次使用，在 A 的受信本机 Web 操作。协作邮箱是成员之间传消息的服务，不是电子邮箱。同一组 Core 共用一个，例如 `team`。

1. **添加成员。** 打开「讨论室」。没有成员时，选「新建 Core」；已有独立实例，选「接入已有 Core」并按[手动配对步骤](#手动配对)办理。已配对则直接「选择成员」。
2. **仅新建时：** 核对实例名称、工作区、模型来源和邮箱，点「预览创建设置」→「确认创建并接入」。可以选择复用当前默认 Provider 的独立副本。只参加讨论不需要开启文件接单，从讨论室创建时接单默认关闭。中断后在「多 Core」点「继续创建」。
3. **确认谁能读。** 在 A 的「设置 → 集群 → 讨论室成员」勾选 B，点「启用默认讨论室」。已有房间点「保存成员与可见性」。新成员能看到已有消息和资料。仅在需要公网访问时勾选「允许已登录的公网管理员读写此讨论室」。
4. **确认谁能回答。** 在 B 的本机页面打开「设置 → 集群 → 讨论室成员」，展开该成员的点名回复，勾选「接收讨论室点名」，选一个非默认的本地空间并保存。要核对资料再勾选「允许使用房间资料工具」。在 A 的成员详情也可以用「点名回复设置」打开目标入口。需要 C 回复时，对 C 单独设置。
5. **试问一句。** 回到 A 的讨论室，点 B 的名字或使用「点名」。输入“请用一句话介绍你的任务”，点「请 1 位回复」。先确认消息出现在房间，再看 B 是否回复。只点「发到房间」不点名，不会触发模型。

**发送前看三个地方：** 房间名单决定谁能看，点名列表决定邀请谁回答，「本次允许查阅」决定本条是否授权使用房间工具。点名不是私发。要核对私有工作区中的文件，请使用[委派核对](#三-core-实操)。

## 先选对用法

Core 是有独立身份、数据、凭据和执行能力的实例。**换模型、换人物、换空间，均不等于切换 Core。** 同一管理员可以在一台机器上运行多个 Core；每个 Core 也可以不配对，独立聊天。

| 你的意图 | 用什么 | 对方实际会做什么 |
| --- | --- | --- |
| 我自己切到 B 去聊天 | 多 Core → Core 成员 → 进入会话 | 打开 B 自己的 Web；A 的会话不会搬过去 |
| 我要 B 和 C 各自查证，再给我两份结果 | 在 A 的一条本地会话中分别委派 B、C | 两个请求号、两份材料预览、两张结果卡；没有“一单广播” |
| 只需一个合适的 Core 完成 | 自动调度，目标留空 | 选一个在线且接单的成员；一旦分配，不因失联改派 |
| 我要多位成员围绕相同材料讨论 | 站内讨论室，附一份资料，点名一个或多个成员 | 成员看到同一份材料；被点名的 Core 可按本轮授权搜索房间、读取所选资料。不会因此取得彼此工作区的访问权 |
| 我要 B 真正修改一个文件 | 单独的远端文件写入请求 | B 先生成精确预览，A 再批准；聊天、配对和讨论室点名都不能替代这次批准 |

运行中表示实例可响应，已配对表示已保存协作连接。入房、点名回复、房间资料工具、委派接单分别设置。新 Core 不继承会话、TG 授权或接单设置。选择复用 Provider 时，源端之后轮换已保存的 Key 不会同步更新目标副本。

## 三 Core 实操

示例命名：A 是现有 `default`；B 取名 `review`，C 取名 `verify`；协作邮箱叫 `team`。实例名用于本机管理；**委派收件人使用完整 `core_id`，不是实例名、模型名或 TG 用户名。**

### 创建成员

便携包首次使用可从 Windows 的 `FreeAgent.exe` 或 Linux 的 `./FreeAgent` 打开默认 Core。需要找回本机地址时，在该主机的私有终端执行 `freeagent owner url`（自定义数据目录加 `--data-dir "<默认实例实际目录>"`）。不要把输出发给其他人。

1. 先让 A 正常对话。命名实例和邮箱各自使用独立托管 PG，不要给它们设置共享的 `FREEAGENT_PG_SERVICE_FILE`。工作区必须在私有数据目录之外。
2. 在 A 的受信本机 Web 点「设置 → 集群 → 创建 Core」，为 B 填写 `review`，指定工作区、模型来源和邮箱 `team`。如要单独登记报告目录，先取消「检查通过后开启只读接单」。预览确认后检查向导完成状态，再创建 `verify`。不要为每个成员新建一个不同的邮箱。
3. 在「Core 成员」选中 B、C，核实两者状态和模型。没有复用 Provider 时，打开运行中成员的「实例管理 → 配置模型」。通过「进入会话」分别验证普通对话。点击列表行只切换详情。
4. 创建向导已经完成邮箱配对与激活时，直接跳到[设置接单](#设置接单)。如果选择了向导的接单选项，先检查已有目录和开关，不必重复创建专用空间。

### 手动配对

只有已有实例尚未配对时才需要这一步。先在默认 Core 的「主机设置」确认工作区根目录。三方共用同一邮箱服务，无需把它公开到互联网。已有可用邮箱时直接选择它，跳过创建和启动。

1. 在 A 的「设置 → 集群 → 协作邮箱」点「创建邮箱」，输入 `team`，预览并确认。此步初始化邮箱自己的数据库，**不会启动邮箱、配对成员或开启接单**。
2. 对 `team` 点「启动邮箱」，预览并确认。等页面显示「运行中」；刷新后应仍能看到同一邮箱。「状态未核实」不能当作成功，不要连续点启动。
3. 回到「设置 → 集群 → Core 成员」，依次选 `default`、`review`、`verify`，分别点「协作接入」，选择**同一个 `team`** 和该实例真实的模型来源（本机、官方、中转），预览并确认。来源是给人核对材料外发方向的标签，不是对 Provider 的授权或锁定。一个 Core 当前使用一份活动邮箱配置；建三个邮箱不是一对多。
4. 手动配对只保存凭据。按页面提示激活收发；如需重启，先等在途任务结束，在维护窗口按原方式重启对应实例。创建向导已激活的实例不用再次重启。分别检查 `mailbox status`，必要时执行 `mailbox sync` 再核对成员。

### 设置接单

用两个内容不同、可公开给 A 的 UTF-8 文件做首次验证。不要选私人文档、凭据目录或整个主目录。例如在 B 的工作区创建 `reports/test.txt`，内容为 `B: case-07 failed`；在 C 的工作区同名文件写 `C: case-07 passed`。它们是**两份文件**，不会由 A 自动复制。

1. 进入 B 自己的 Web，通过「设置」的空间管理新建专用**本地空间**，例如「报告核对」。手动新建的空间默认为 `None`，先将这个专用空间的权限设为 `Ask`，确认内置文件读取和搜索可用。不能直接使用系统默认的 `local` 空间，也不能选 TG 群空间。C 上单独建一个；即使名称相同，空间 ID 也不通用。
2. 在 B 已选中的普通本地会话展开「Core 委派 → 本 Core 的接单与受限任务」，选刚建的空间。登记目录填 **B 工作区里面的 `reports` 绝对路径**；UTF-8 报告样本填 **相对工作区**的 `reports/test.txt`，不是绝对路径，也不是仅写 `test.txt`。
3. 点「检查并开启接单」。C 重复同样的操作，使用 C 的空间和目录。A 只发单，无需开接单。**验收点：** B、C 各显示「已开启接单」。保存失败先查目录、文件工具和空间策略；不要为了通过预检提升到 Full。
4. 执行时路径**相对已登记目录**，所以模型要读的是 `test.txt`。受限会话只提供内置 `file_read`、`file_search`；不能执行命令、访问网页、调用 MCP/扩展或继续转派。若策略要求逐次审批，不会挂起等人点击。

### 发出委派并核对结果

1. 在 A 打开无渠道绑定的普通本地会话，点输入框旁的「委派核对」。检查勾选名单，保留 B 和 C。任务可写：“读取登记目录内的 test.txt，报告 case-07 状态，附文件名和原句。”
2. 点击「逐项预览确切材料」，分别检查发给 B、C 的内容，再点「一次确认并发出」。同一次确认仍会创建两个独立请求。只想发给一个成员时，请先取消其他勾选。
3. 核对两张卡片的目标和原文证据：B 应引用 `failed`，C 应引用 `passed`。这验证的是两份报告的内容，不证明测试本身的真实成败。**成功标准不是收到两段相似的文字，而是两个不同的请求号，各自对应正确的目标和证据。**
4. A 收件只归档，不启动新的 Run，不自动汇总，也不发进 TG。点单张卡的「汇总结果」或「仅汇总这份」，只会对这一份结果发起无工具分析。两次独立委派不会自动合批。

**用自然语言分工。** A 已启用协作、已同步配对名单、会话允许使用工具时，可在受信本机普通对话中说：“让 dd 核对逻辑，让 verify 检查测试，各自只读。先给我看要发的材料。”确保目标 Core 已分别开启只读接单。核对预览中的成员 ID、任务和材料后再批准。原对话的「并行核对」显示已收数量，点「汇总已收结果」可先看部分结论，收齐后再点「汇总全部结果」。汇总不使用工具，不会继续转派。公网或渠道对话不开放这项模型委派。

## 入口与权限

| 入口 | 可以做 | 明确不能做 |
| --- | --- | --- |
| 默认 Core 的受信本机 Web | 登记工作区、创建/启停命名实例、打开目标本机页；创建/启动邮箱、逐实例配对；核对审批公网原请求 | 不能自停当前管理入口；不能借主机审批批准其他人的工具调用 |
| 已登录的公网 Web | 初始只显示当前 Core；主机可授权创建申请、指定实例的可见性和讨论室接入。接入计划可启动指定成员并按模板配置模型 | 不能批准通用启停、修改主机授权、管理邮箱、选择任意凭据、目录或其他实例的本机入口 |
| 主机 CLI（含通过 SSH 在服务器本机运行） | 不依赖桌面即可操作实例、邮箱、审批和恢复；也能停邮箱、撤销成员或解绑 | SSH 终端不是 TG/模型入口；命令和链接中的凭据不得进入聊天、截图或公共日志 |
| 模型、TG 群或私聊 | 启用进阶协作后，合适的本地模型可提议经人确认的外发任务；TG 可通过显式桥接参与讨论室 | 没有主机管理工具；不能创建实例、配对邮箱或凭群消息确认远端写入 |

在无桌面的服务器上，浏览器里的 `127.0.0.1` 通常指**浏览器所在机器**。要用服务器的本机 Web，可用可信 SSH 本地端口转发到服务器上该 Owner 的回环端口，再使用该实例自己的本机启动凭据。不要把 attach 端口直接反代到公网。同一台服务器上，A 可经隧道访问不代表 B 的回环端口也已转发。

### 讨论室资料与工具

一个邮箱共用一个默认房间。建房方在本机管理名单和公网访问，也可单独授权公网管理员接入成员。开放讨论室与允许公网管理实例是两个独立开关。有关配对、添加和点名，请看[讨论室](#讨论室)。

1. 点右上角「成员」查看名单。可以用「点名」面板选择，也可以输入完整且唯一的 `@显示名`。重名或无法识别时，检查发送按钮上的人数，再从列表选择。
2. **发送和复用资料。** 在「资料」中选一个 UTF-8 文本文件、粘贴文本，或引用本房间已有资料。每条消息最多附一份，资料最多 64 KiB；发言送出后才共享，选文件本身不会上传。成员能从附件或右上角「共享资料」重读、引用同一份原文；新增成员也能读历史资料。不要上传不准备共享给整个房间的内容。
3. **让 Core 查证。** 例如，选中一份验收报告，点名 `@review`，打开本条消息的「本次允许查阅」，问「报告里 case-42 的结论是什么？引用原句。」该 Core 还需在本机开启「允许使用房间资料工具」。房间搜索（`room_search`）只搜本次点名前最多 50 条房间消息和本条选定的资料；资料读取（`room_material_read`）每次最多读该份资料的 2048 个字符。每个回复合计最多调用 4 次，实际用过的工具列在回复下方。不开工具仍可普通点名。模型不能借此浏览整座资料库，也不能调用私有工作区、命令、MCP、网络搜索或私有记忆。

### 成员显示名与头像

- **头像**：点击「设置 → 集群 → Core 成员」详情的头像，可选工作站、编程、数据分析、研究、审核、写作六种图标，或原有十款角色插画。旧版手工选择保留；以前按模型自动匹配的插画改为专业默认图标。切换模型不换头像。
- **房间覆盖**：建房方点成员头像可单独设置房间头像；点姓名仍是点名。清除房间头像后，优先显示明确选择的实例头像，没有则显示默认图标。「恢复默认」后需保存。
- **职责**：在成员详情中点「编辑职责」。可在成员搜索中按职责查找。职责只用于展示和查找，不会授予工具权限或自动启动任务。
- **改名**：在「Core 成员」中选择实例，点「成员改名」。房间成员也可由建房方从「讨论室成员 → 成员改名」办理。房间昵称优先于本机显示名。更新署名不会改写历史正文、实例名、Core ID 或工作区。

### 公网 Web 创建 Core

**创建并接入讨论室**

1. 在受信本机 Web 的默认 Core 上配置并启用默认模型；到「设置 → 集群 → 主机设置」登记工作区根目录并允许公网管理申请。创建并启动协作邮箱，先把默认 Core 配对到该邮箱并激活收发。已有房间需由默认 Core 建立、允许公网访问且未暂停。
2. 本机打开「设置 → 集群 → 接入授权」，选择运行中的协作邮箱，核对模型和全机命名实例上限。有凭据的模型需要单独允许复制独立配置。尚未建房时，只有明确勾选首次建房授权，才可由第一位成员的接入计划建立公网默认讨论室。旧成员需要由本机核对完整 Core ID 后勾选。保存后日常接入可直接从公网办理。
3. 公网管理员在「讨论室 → 添加成员」或「设置 → 集群 → 创建并接入」新建成员，或从菜单选择已有成员。核对当前模型、职责、入房受众和点名设置。新成员可读房间已有发言与共享资料。房间资料工具单独授权；不会自动打开文件接单、命令或远端写入。
4. 预览后确认。断线时从「继续接入」恢复，勿用同名新建来重试。授权变更或预览过期后重新核对。已完成步骤保留，不自动删实例。成员入房不代表已试答；点「发送测试点名」才会公开发言，可能产生模型用量。

当前模板固定为主机批准时的默认模型，已有模型的成员保留其选择。模型或凭据变化、管理密码重置、主机配置更新后，在本机重新核对授权。公网不能自行启用或放宽模板。

**仅创建，稍后配置**

1. 宿主一次性设置：主管理 Core 的受信本机入口登记工作区根目录，开启公网管理申请；可见名单可以为空。以后每次创建不用 SSH。
2. 公网管理员进入「设置 → 集群 → 申请创建 Core」（已有接入授权时为「仅创建」），输入实例名，预览并提交。提交只保存申请，不创建实例。
3. 在「设置 → 集群 → 管理请求」选择原申请的「确认创建」。也可从「设置 → 公网安全 → 管理账号 → Core 管理请求」进入同一列表。最近一次密码验证超过 10 分钟时，验证后回到原确认框，再点一次确认；不会自动执行。

新 Core 使用已登记根目录下的同名工作区，创建后保持停止，不复制凭据、不配对邮箱、不自动加入公网可见名单。启停申请仍须受信本机 Web 或宿主 CLI 核对。预览有效 15 分钟；摘要、修订、凭据代次或工作区身份变化后，旧请求不能执行。重复确认只返回原请求结果。

接入授权有效时，已绑定身份的创建回执可点「完成接入」。只有名称的历史回执不能证明当前同名 Core 的身份：在本机「接入授权」核验已有成员，再在公网成员列表选中它，无须重新创建。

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
| 主机 | 应用私有根的 `instances.json` 登记别名、`core_id` 与路径；`host-management.json` 保存本机授权、请求及结果。CLI 和 Web 共用管理逻辑。文件锁与原子替换串行化更新；确认时重验修订、身份和摘要 | [实例索引](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/apppaths/instances.go)、[管理请求](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/instancehost/manager.go)、[运行与切换](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/instancehost/runtime.go)、[Web 权限入口](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/chatui/instances.go) |
| 每个 Core | 一个 Owner 负责本实例的执行和持久记录。命名实例在私有根 `instances/<name>/` 下各有 `Harness-pg-v1/`、`keys.json`、`logs/owner.log`；授权工作区在私有根外。复制旧数据目录不是创建新 Core，重复 ID 拒绝启动 | [实例 CLI](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/cmd/freeagent/instance.go)、[Owner 启动](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/cmd/freeagent/owner.go)、[私有路径保护](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/private_paths.go) |
| 邮箱服务 | 独立 `coord_id`、成员令牌哈希和 PG，目录为 `instances/mailbox-<邮箱名>/`。只用 `send/fetch/ack` 传送任务、取消、状态和结果信。邮箱不颁发运行许可，不替 B 判断执行成败 | [邮箱初始化与就绪检查](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/instancehost/mailbox_service.go)、[服务入口](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/cmd/freeagent/coord.go)、[传输和保留期](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/mailbox/mailbox.go) |
| 发起方 A | 私库 `fa.meta` 中保存委派草稿、外发材料快照、稳定委派号、待发信和收到的结果。结果属于原会话的参考资料，不是新的工具授权 | [人工命令与汇总](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_command.go)、[状态结构](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_state.go) |
| 执行方 B/C | 先持久保存 `(发起 core_id, request_key)` 绑定，再确认收件。本机队列、受限会话、Run、Attempt 和实际工具结果由执行方记录。受限执行和最终结果待发信在本地收尾；清理会话不删除永久去重绑定 | [预检和受限执行](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_runner.go)、[收发和执行循环](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_worker.go)、[硬限制](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_budget.go) |
| 共享协作服务 | 独立 `collaboration` schema 保存共享文档版本和读者、任务分配、房间成员和发言。调度器先持久固定目标，再通过邮箱寄单；共享库里的“已分配”不等于执行方“已完成” | [共享协议与授权](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/coord/service.go)、[调度器](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/coord/scheduler.go)、[各 Core 的协作配置](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/coordination.go)、[远端写入](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/coordination_write.go)、[TG 桥接](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/coordination_bridge.go) |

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
| 已加入但点名没回 | 核对目标实例的运行状态、模型、点名回复开关和专用空间 | 消息已发到房间不代表成员已经开始执行。核实前不要重复点名 |
| A 看不到 B/C 或会话里没有委派按钮 | 三方是否同一邮箱；对应 Owner 是否已激活收发；A 是否在已选中的无渠道本地会话 | 同步后对照成员的完整 ID。不要看见同名模型就当作同一 Core |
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
| Web 首次初始化 | [浏览器用例](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/chatui/scripts/browser-instances.cjs)与[隔离运行器](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/scripts/test-instance-web.py)：Windows 独立 Owner/托管 PG，从空邮箱列表创建、启动、刷新后配对；含实例启停、目标页面、手机导航等共 9 项 | 不代表公网有本机权限，也不代表 Hytron 已部署这个页面 |
| A → B、C 两单 | [三 Core 执行用例](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/harness/mailbox_e2e_test.go) `TestMailboxDelegateToTwoCores`：独立 Core、合成模型，两份材料和请求分别绑定正确结果，调用数 A=0、B=1、C=1。[传输用例](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/mailbox/mailbox_test.go) `TestMailboxOneSenderTwoRecipients`：成员只取自己的任务 | 不是一张任务广播，不是跨三台机器或真实供应商计费测试 |
| 权限和重放 | [主机管理测试](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/instancehost/manager_test.go)、[公网入口测试](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/chatui/instances_test.go)：本机审批、重复确认、目标变化、邮箱身份变化及入口限制 | 不是完整磁盘故障、进程强杀或多机压力测试 |
| 公网自助创建 | [HTTPS 浏览器用例](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/internal/chatui/scripts/browser-public-core-creation.cjs)：隔离托管 PG，验证管理账号入口、提交后刷新、保留原请求、确认创建；桌面和三个窄屏宽度。复核过期响应由用例注入，其余使用真实 API | 不代表已部署到 Hytron；密码复核窗口由认证单测单独覆盖 |
| 发行包与线上边界 | [dev.2 测试和更新记录](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/VALIDATION_V9_1_0_DEV_2_2026-12-04.md)：当时的 Windows/Linux 包分别通过 11 项真实进程检查，并部署当时的开发版 | 早于本手册 Web 更新；真实跨机、真人 TG 双账号/话题、完整写入崩溃矩阵仍不能记为通过 |

进一步追踪：[同机 CLI 与只读委派](MULTI_CORE_LOCAL.md)、[邮箱 v1 协议](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/FREEAGENT_COORD_V1.md)、[进阶协作接口与 JSON 示例](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/MULTI_CORE_EXPERIMENTAL.md)、[Web 实现与验证记录](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/docs/MULTI_CORE_WEB_IMPLEMENTATION_2026-12-05.md)。历史规格或阶段性实施记录出现“只支持 CLI”等表述时，以本手册基线的实际入口为准。
