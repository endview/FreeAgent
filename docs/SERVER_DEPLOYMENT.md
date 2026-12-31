# Linux 服务器部署 · Debian 12

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

仅在自己电脑上使用时，选择便携版即可。需要开机自启或关闭 SSH 后继续运行时，再安装 systemd 服务。

1. 对提供 `install.sh` 附件的版本，可直接使用下方一键安装。也可使用干净解压的 Linux 包，先以 root 运行下方 `--check` 命令，再执行 `--start` 安装并启动。服务本身使用独立的普通账号。
2. 交互新装先问「是否开启 WebUI？[Y/n]」，开启后再问是否额外允许 HTTPS 直连，默认 N。连按两次回车仅开启本机登录。回车或输入 Y，安装器会创建 `admin` 并在终端显示一次 32 字符随机密码。选 N 则关闭网页，不创建账号，后台和 CLI 仍可用。
3. 已有 NPM 或 Nginx 时不要开启额外直连，按[公网 Web](PUBLIC_WEB.md)使用受限 socket。已有服务升级先[备份并验证](POSTGRESQL.md#在线备份与恢复)，不要直接覆盖原数据。

## 渠道升级至 dev.16

全新安装由 Owner 管理每个已启用账号的独立进程，直接在 Web「设置 → 连接与数据 → 渠道」配置。默认不启用任何账号。dev.15 到 dev.16 仍为 schema 4，无需重复迁移。

已有部署请在无在途任务时备份并停止旧 Owner。若以前手工安装过独立渠道服务，先核实哪些属于此 Core，只停用对应 unit 和临时覆盖。保留原账号配置、数据目录、凭据及服务账号主目录中的 `channel-progress`。使用自定义同步目录时，须先将原游标移交给本实例，避免重复收件。新旧管理器不得重复运行。确需继续自行托管渠道，可在 Owner 进程环境设置 `FREEAGENT_CHANNEL_MANAGER=external`。

升级后检查每个账号的平台状态与会话链接。回退前停新 Owner，恢复旧程序、启动方式和必要的旧服务，再验证每个账号只有一个接收进程。

## 从 dev.14 升级到 dev.15 或更高版本

本版为微信增加会话来源，Core 存储格式由 schema 3 升到 4。新安装不需要迁移。已有服务器请先等待运行、审批和投递结束，停止渠道进程、独立协作邮箱和所有 Owner，确认托管 PostgreSQL 已退出。完整备份数据、凭据、配置和原版本程序并验证可恢复。不要用一键安装命令直接启动旧库。

在解压后的新版目录执行（下例为默认路径；自定义安装需沿用原参数，包括公网代理用户与组）：

```sh
sudo python3 deploy/install-server.py --package "$PWD" --check
sudo python3 deploy/install-server.py --package "$PWD"
sudo /usr/local/bin/freeagent store-upgrade --data-dir /var/lib/freeagent/data/Harness-pg-v1 --backup /var/lib/freeagent/before-schema-4 --confirm
```

每一步成功再执行下一步。备份路径须为服务账号可写、尚不存在的私有目录，不能在源数据目录内。每个命名 Core 都要单独执行升级，分别指定真实数据目录和不同的备份位置。独立邮箱不是 Core 数据库，不执行此命令。命令成功并核实 schema 为 4 后，运行 `sudo systemctl start freeagent`，再恢复原先启用的邮箱和渠道。若需回退，停服后同时恢复旧程序及对应的升级前备份，勿用旧程序直接打开新库。

## 一键安装

适用于使用 systemd 的 Debian 12 x86_64 服务器。从[官方发行页](https://github.com/endview/FreeAgent/releases)选择带有 `install.sh` 的版本，复制该附件的下载地址，替换下面的地址。只使用可信的官方脚本。已经登录 root 可省略 sudo。

```sh
curl -fsSL --proto '=https' --proto-redir '=https' '安装脚本下载地址' | sudo sh
```

也可以先下载并检查脚本，再用 `sudo sh install.sh --check` 预检、`sudo sh install.sh` 正式安装。无需切换到包目录。脚本按固定版本下载 Linux 包，核对内置的 SHA-256，解压到临时目录，执行安装并启动服务。校验包不能代替对安装脚本来源的检查。

若服务器缺少下载工具，先运行 `sudo apt-get install curl ca-certificates`。首次无参数启动脚本可在 Debian 12 上补装 Python 3.11；使用参数时请先备好 Python。安装阶段会按需补齐 tar、gzip 等基础包，不安装系统 PostgreSQL。需要自己管理系统软件包时使用 `--deps=check`。已有同版本 Linux 压缩包时，执行 `sudo sh install.sh --archive /路径/发行包.tar.gz`，仍核验内置摘要。

### 登录工作台

直接在服务器上访问 `http://127.0.0.1:8765/`。远程使用时，**在自己的电脑上**运行下方命令，替换 SSH 用户和主机，保持连接，再打开 **http://127.0.0.1:18765/**。服务端口改过时，以安装器打印的命令为准。

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:8765 USER@SERVER
```

用生成的账号登录，添加模型并测试连接。尚未配置模型不影响服务启动。关闭 SSH 隧道只会断开远程访问。无需给 8765 添加公网入站规则。

### 重试与配置

同一版本首次安装若在初始化数据库后、发布服务前中断，重新运行相同脚本会先核对程序、目录归属和数据库是否停止，再复用原数据。对于新脚本创建的同版本安装，重跑会检查现有服务，不重置密码、不重装或静默升级。上次卡在首次启动时可重试；安装成功后人为停止的服务不会自动拉起。不同版本或无法验证的目录需要人工检查。程序目录归 root 所有；服务账号的实例索引通过各版本的 `data` 链接指向 `/var/lib/freeagent/instance-state`，请勿把整个程序目录改为可写。

默认环境文件是 `/etc/freeagent/freeagent.env`（root 所有，0600），同目录有示例。安装器管理数据、工作区、缓存和程序路径。可按需配置无凭据的 `HTTPS_PROXY` 和 `HTTP_PROXY`，`NO_PROXY` 保留回环地址；不要写密码、模型 Key 或第三方数据库连接。修改后运行 `sudo systemctl restart freeagent`。管理命令及 systemd 启动器通过 Python 校验环境，随后执行编译好的 Go 程序，Python 不常驻。

## 网络与访问

本机密码与网络入口共用管理员身份，登录防护和权限上限分别计算。本机查看 `sudo freeagent web configure --local`，修改需先停服，使用 `--local --expected-revision 修订 --policy-json 完整策略`，确认后启动。网络 IP 白名单不会用在新的本机登录上；旧版已阻止回环时会保留 blocked 状态。

独立直连为预览功能。先提供 `/usr/bin/caddy`、OpenSSL、root 所有且安全存放的证书链和私钥。没有既有反代的服务可在维护窗口停服后执行 `sudo freeagent web configure --direct-https --public-origin https://agent.example.com:8443 --tls-cert /path/fullchain.pem --tls-key-file /path/key.pem`。安装时也可配合 `--webui` 使用相同参数。默认监听所有 IPv4 接口，可用 `--https-bind` 指定内网地址。换证后使用相同参数重新加载；证书续期及外部连通性由管理员核实。关闭托管直连用 `sudo freeagent web configure --disable-direct`。不改云安全组和防火墙，绝不把 Owner 端口转给公网。

## 手动安装与检查

Portable mode remains available. The optional systemd installer uses a dedicated
non-root user, an explicit data directory and a separate mode-0600 key file.
It does not expose the Owner listener on the public network.

Extract a clean Linux release (without its own data/workspace), then as root:

```sh
python3 deploy/install-server.py --package "$PWD" --check
python3 deploy/install-server.py --package "$PWD" --start
/usr/local/bin/freeagent doctor --text
/usr/local/bin/freeagent owner status
```

只在服务器回环地址监听，不会自动开放公网端口。密码登录使用受限工作台，首次安装默认权限上限为 Ask。页面刷新后需要重新登录。本机专用管理操作仍使用 `freeagent owner url` 的私有链接，不要分享该链接。遗忘密码用 `sudo freeagent admin reset-password`。

升级默认保留原来的 WebUI 设置及管理员密码，不重复询问或打印。旧版服务不会自动改变入口。要更改开关，停止服务后按相同安装参数重跑安装器，增加 `--webui` 或 `--no-webui`。关闭不删除已有账号。无人值守新装使用 `--no-webui`，或 `--webui --admin-password-file /root/freeagent.initial`；后者只写入新建的 0600 文件，不在终端或 JSON 中显示密码，妥善保存后请移除该文件。

`--check` requires root to inspect the same protected installation state, but
does not create users/directories, change configuration or start/stop services.
It verifies the complete clean package inventory and checksums, dependencies,
paths, account ownership, existing managed files and the loopback port. An active
owned service produces backup/stop guidance. Missing Bubblewrap is an optional
warning; it does not prevent an explicit Full/host installation. The actual
sandbox probe is performed by `doctor` after installation.

Repeat the same options without `--check` to install. With `--start`, successful
completion requires a responding Owner; `systemctl active` alone is insufficient.
If readiness is not confirmed within 30 seconds, the installer reports the
management and journal commands to investigate. It retains user data on failure.

The management command runs as the service user. It sets `FREEAGENT_DATA_DIR`
and `FREEAGENT_KEYS_FILE`; an explicit `--data-dir` still overrides the former.
Do not run the raw CLI as root against service-owned files: it refuses the
ownership mismatch. `web --service` itself refuses root. The default installation
uses `/opt/freeagent/releases/VERSION`, `/opt/freeagent/current`,
`/var/lib/freeagent/data/Harness-pg-v1`, `/var/lib/freeagent/workspace` and
`/var/lib/freeagent/keys.json`. Runtime files use `/run/freeagent`.

Use `systemctl status/start/stop/restart freeagent` and
`journalctl -u freeagent`. Service logs contain readiness/generation and errors,
never the private launch URL. `systemctl active` does not certify a Provider or
channel; check `freeagent owner status` for Owner readiness. `owner stop` requests
draining/cancellation through the existing handoff; it does not undo effects.

For remote use before the optional public entrance is enabled:

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:8765 USER@SERVER
```

Open `http://127.0.0.1:18765/` and sign in with the generated credentials. For
legacy installs, use the private `owner url` value with local port 18765. Numeric loopback Host
and exact Origin are required; local and server ports may differ. Keep the
fragment capability private. Closing SSH does not stop a system service.

The installer refuses unknown/custom units, managers, accounts and existing
release directories. `--user`, `--unit`, `--prefix`, `--manager` and `--port`
allow a separate validation installation; the program prefix must be under
`/opt`, with its manager under `/usr/local/bin`. The chosen port is stored through
`server.set_policy`. GUI Settings and CLI/AI control proposals use that same
operation. Changes require an explicit Owner restart; no automatic restart or
account privilege change is implied. A direct `web --port` is a launch override.

When updating a deployment prepared for a public proxy, repeat its
`--public-proxy-user` and `--public-group` options. Omitting them is refused with
an explanation instead of removing the proxy's runtime directory/group setup.

For updates: settle/stop active work, create and verify an online backup, stop
the unit and confirm its cgroup is empty, install/select a new clean program,
then start and inspect readiness. Retain the earlier program and its own data.
Uninstalling the unit does not remove the need to protect its data. Use
[PostgreSQL backup and restore](POSTGRESQL.md#在线备份与恢复) for the current
store. Never substitute a legacy SQLite directory or archive.

## Optional Linux command sandbox

Install Debian `bubblewrap` explicitly (`apt-get install bubblewrap`), then run
`freeagent doctor`. A root-owned, non-setuid `/usr/bin/bwrap`, working user/PID/
mount/network namespaces, namespace restriction support and kernel pidfds are
required. A missing dependency or denied namespace is NOT_SUPPORTED; a sandbox
request fails without host fallback. Provider/transport networking is separate.

Ask uses a read-only workspace; Workspace uses authorized writable roots. System
programs/libraries and the declared installation are read-only; private HOME,
host `/run`, agents/sockets and application state are not mounted. Environment
variables use a small whitelist. `.git` and `.freeagent` are read-only, including
when a missing metadata directory needs a guard before launch. Sandbox `git init`
and commits are unavailable; use an explicit Full host operation for those.
Linux sandbox Internet and host-visible service ports are NOT_SUPPORTED in this
release. Full is an explicit same-user host escape hatch, limited by the service
user and outer systemd restrictions; it is never described as root/admin access.

Private state includes the application's portable `data` directory or per-user
FreeAgent config/cache directories, plus explicit data/key overrides. Selecting
a parent root never authorizes browser session storage or management credentials.
Choose a narrower root when a grant overlaps absent application state or an
individually replaceable private file. An explicit Full host operation keeps its
documented same-user authority.

Protected application files must each have exactly one hardlink. Preflight
checks private-directory regular files, including administrator credentials,
attachments and blocked directory contents. It does not read their bodies or
follow directory symlinks. The check is cancellable and capped at 100,000
entries per private directory; unreadable or over-limit trees refuse sandbox
dispatch instead of falling back to host execution. Ordinary
project hardlinks remain supported: editing a pnpm/Git shared inode also changes
its host aliases. Use copied dependencies when that sharing is unwanted. Trusted
host activity can change mount sources concurrently; the sandbox does not claim
to resist an administrator modifying the filesystem outside isolation.

The provided unit keeps `NoNewPrivileges`, `PrivateTmp`, `ProtectSystem=strict`
and `ProtectHome`, and includes AF_NETLINK. It does not forbid namespaces/mounts
or JIT executable memory. Additional writable roots need explicit
`ReadWritePaths=` entries in the OS unit as well as the Harness grant. Actual
availability and failures are shown in Settings and `doctor`.
