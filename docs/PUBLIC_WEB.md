# 在 Linux 上开放公网 Web

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

只在本机使用时不需要开启公网。需要从另一台设备访问时，可先用 [SSH 隧道](https://github.com/endview/FreeAgent/blob/main/docs/SERVER_DEPLOYMENT.md)；长期开放再配置 HTTPS、管理账号和访问上限。

公网入口默认关闭。下文以 **Caddy HTTPS → 受限 Unix socket → 当前 Owner** 为例。公网和本机共享同一 Core 的对话、任务与数据。不要将本机端口或带启动凭据的地址转发到公网。

## 安装和开启

1. 使用干净 Linux 便携包，按 `SERVER_DEPLOYMENT.md` 安装非 root 服务。
   代理必须使用另一个非 root 账号。安装器的可选参数只准备代理组和运行目录，
   不会开启公网或探测 Provider：

   ```sh
   sudo python3 deploy/install-server.py --package /path/to/clean-package \
     --public-proxy-user caddy --public-group freeagent-public --start
   ```

   已运行的代理需要在维护窗口重新启动，才能取得新增组。更新时保留相同参数；
   安装器拒绝覆盖未知 unit、管理命令或未经核对的安装目录。

2. 新安装开启 WebUI 时已生成 `admin` 和随机密码，直接复用即可。可用 `sudo freeagent admin status` 确认。仅当旧实例未初始化管理员时，才执行下列命令。默认隐藏输入并要求重复；秘密不放在参数里：

   ```sh
   sudo /usr/local/bin/freeagent admin init --username admin
   sudo /usr/local/bin/freeagent admin status
   ```

   自动测试可显式使用 `--password-stdin`，从当前进程的输入管道读取一行。
   密码为 12–1024 字节，使用随机盐的 Argon2id（64 MiB，3 次，2 路）。
   `public-admin.json` 为服务用户的 0600 文件，不属于 Provider Key，
   不进入模型请求、日志、普通配置或备份。用户名和账号 ID 保存在受保护的
   .public-account/account.json，旧密码文件格式不变。已有公网用户升级后使用
   用户名 admin 和原密码，重新登录一次。已接入的渠道不要求先创建管理账号。

3. 用 CLI 开启公网入口，不需要手改配置文件。初次未指定权限上限时使用 Ask；
   既有代理组、socket 和安全策略保留：

   ```sh
   sudo /usr/local/bin/freeagent public enable --origin https://bot.example.com
   sudo /usr/local/bin/freeagent public status
   ```

   如需指定非默认 socket/组，使用 --socket 和 --socket-group。CLI 会显示实际变化
   并提示确认。完整策略也可以用 public configure --policy-json 保存。AI 提案必须由用户通过已有控制卡片/CLI
   确认。密码只在直接安全表单或隐藏输入中消费，模型只能说明如何设置。
   从 `public status` 的 `config` 取得完整初始值；不要把整个状态包装对象作为 policy。
   Origin 只包含 `https://主机[:端口]`，不含路径、尾斜杠、查询或凭据。

4. 审阅 `deploy/freeagent.Caddyfile`，把 Origin 和 socket 与配置保持一致。
   `FREEAGENT_PUBLIC_ORIGIN` 和 `FREEAGENT_PUBLIC_SOCKET` 为代理的环境变量。
   使用部署的 Caddy 版本运行 `caddy validate`。证书签发/续期由代理负责；
   公网 IP 的证书必须覆盖该 IP，不能假设任意 IP 都能自动签发。
   使用私有 CA 的测试只能证明该 CA 下的 TLS 链路，不能代替公网可信证书验收。

5. 启用配置后显式重启 Owner，再启动/重载经过验证的专用代理。
   只开放代理端口。缺少密码、组、目录权限或证书时拒绝工作，不回退匿名 HTTP。
   代理账号只应访问公共 socket，不应能读发现文件、数据库、Key 或密码哈希。

安装器默认 socket 位于 `/run/<unit>-public/web.sock`；运行目录由 systemd
创建，Owner 校验归属和非链接路径后改为专用代理组 0750，socket 为 0660。
手工 unit 可额外设置 `RuntimeDirectory=freeagent freeagent-public`、
`SupplementaryGroups=freeagent-public`，并把 `/run/freeagent-public`
加入 `ReadWritePaths`。保留 `/var/lib/freeagent` 和私有运行目录的 0700。

## 登录、权限与接续

登录后可在设置中更新用户名、修改密码、查看并撤销活动会话。在 Web 保存
Provider Key、Telegram Bot Token 等安全设置前，当前会话需在 10 分钟内验密。
超时后清空秘密输入，保留其余草稿；重新验证不会自动提交。Telegram 的「核对 Bot」
仅调用官方 getMe，不保存 Token 或启动轮询。

管理员可在对话底部直接修改整个空间的权限，新对话无需先发消息。选择「继承 Core」
后，该空间随 Core 上限变化；其余空间保留显式选择。更改权限需近期验密和网页确认，
无需登录服务器。模型或渠道提出的提权、
扩大宿主目录或命令授权、引入或启用新的宿主代码仍须在本机批准。
公网待决提案可用 control inspect --operation ID 查看，使用 control confirm --operation ID
或 control reject --operation ID 决定。MCP 测试需要本机执行；公网单项导入只准备提案。
改密或撤销会话不会恢复已经发送或执行的操作。

一个管理员，最多默认 8 个内存会话；新登录淘汰最久未交互会话。默认 30 分钟
无交互或 12 小时绝对到期。SSE 心跳不续期。Cookie 为 Secure、HttpOnly、
SameSite=Strict 的 `__Host-FreeAgent`，只保存随机会话值，浏览器不获得
本地 launch key 或 attach secret。变更请求同时要求严格 HTTPS Origin 和独立 CSRF。

新实例首次通过 `public enable` 开启且未指定上限时，默认为 Ask（修改前确认）。升级不改写已保存的权限。公网新任务取 Core 上限、空间权限、公网上限中的最低值，原发起人权限和本轮限制只能进一步收紧。工具开关、禁止路径与命令规则仍独立生效。
降低上限立即约束后续派发和继续；已保存的 Run 不会因之后提高上限而扩权。
在聊天框选择「完全访问」时，核对弹窗列出的空间、Core、当前入口变更后，可一次确认。
如果空间已选完全访问但实际权限较低，点击「启用完全访问」即可核对剩余上限。
提高 Core 上限也可能提高其他继承或显式高权限空间的实际权限；提高公网上限影响所有空间
的公网请求，不会提高本机密码入口的上限。只改一层时，使用设置中的「权限与执行」、
空间设置或「网络与访问」。Telegram 等已有 Run 保留原发起人。
审批绑定会话、Owner、Run、工具调用和摘要，不能复制旧会话卡片给另一个会话使用。

退出、到期、更换密码、关闭公网或重启撤销会话并关闭 SSE/文件传输；已经开始的
任务不因浏览器退出而撤销，不会自动重放。原会话的暂存上传只供该会话提交；
已经提交的附件遵守既有对话/空间授权。相同对话可从公网 → 本机 CLI → 公网接续。

Full/host 是同一 OS 用户下的明确宿主执行入口，命令可访问服务用户有权访问的
管理文件。需要隔离时选择沙箱；沙箱不可用会拒绝沙箱命令，不自动改为 host。

Cookie 不按端口隔离。推荐专用主机名，或确认该主机没有其他不可信的 HTTPS
服务。应用对域名发送 HSTS；浏览器对 IP 地址忽略 HSTS。

## 公网安全设置与恢复

用户可分别切换失败锁定、自动黑名单、全局保护、IP 白/黑名单、登录 Cookie
检测、会话绑定。默认开启失败锁定（15 分钟 5 次，锁定 30 分钟）和登录 Cookie
检测，其余默认关闭。Cookie 检测只是一用一次的登录检测，不隐式开启会话绑定。

黑名单优先；IPv4 按地址、IPv6 按 /64 计失败。失败锁定不影响已有有效会话，
名单变化可撤销不再符合策略的会话。自动黑名单、全局失败阈值及时间均有上限。
会挡住当前远程来源的配置被拒绝，应先加入其白名单。

密码校验最多同时 2 个；来源状态最多 512 个、登录检测最多 128 个、
会话最多 8 个，安全事件保留最近 256 条。过载拒绝新请求，不扩大内存状态。
计数、锁定和会话不跨重启恢复；无凭据的事件环复用现有 PostgreSQL meta，
保存错误在运行状态中显示。上传有独立大小、并发和
60 秒读取限制；下载逐块校验会话，并限制阻塞写入时间。

客户端地址只接受受信任 Unix listener 上的 `X-FreeAgent-Client-IP`，Caddy
模板用连接来源覆盖它，并覆盖协议头、删除本地凭据头。互联网提供的同名头
不可信。使用 CDN/其他前置代理时先在 Caddy 配置正确的可信代理，否则来源
可能都变成代理地址。不要随意信任任意 `X-Forwarded-For`。

无法登录时，从受信本机终端或 SSH **按症状选择一项**：

| 目的 | 本机管理命令 |
| --- | --- |
| 清除登录锁定 | `sudo /usr/local/bin/freeagent public clear-locks` |
| 忘记密码，重新设置 | `sudo /usr/local/bin/freeagent admin reset-password` |
| 不再提供公网访问 | `sudo /usr/local/bin/freeagent public disable` |

重设密码不会删除对话。关闭入口会先显示配置变化并要求确认；按命令提示完成重启。
备份故意不包含管理员口令、会话和代理私钥；恢复到新实例后显式重设。

## 验收状态的含义

单元/协议模拟、真实 Debian Unix socket、真实 TLS 代理/浏览器和公网可信证书
分别记录。没有当前凭据的视觉 Provider、没有官方应用的渠道文件收发为
NOT_RUN；QQ 未开放的任意文件上传为 NOT_SUPPORTED。UNKNOWN 只用于已经
派发但结果不确定的执行，不能用来代替“尚未测试”。实际结果见实施记录。
