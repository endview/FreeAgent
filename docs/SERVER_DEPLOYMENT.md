# Linux 服务器部署 · Debian 12

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

仅在自己电脑上使用时，选择便携版即可。需要开机自启或关闭 SSH 后继续运行时，再安装 systemd 服务。

1. 使用干净解压的 Linux 包，先以 root 运行下方 `--check` 命令。通过后再执行 `--start` 安装并启动，服务本身使用独立的普通账号。
2. 首次安装只问一次「是否开启 WebUI？[Y/n]」。回车或输入 Y，安装器会创建 `admin` 并在终端显示一次 32 字符随机密码。保存好密码，在自己的电脑上运行安装器给出的 SSH 转发命令，然后用浏览器打开 `http://127.0.0.1:8765/` 登录。选 N 则关闭网页，不创建账号，后台和 CLI 仍可用。
3. 需要从公网登录时，另按[公网 Web](PUBLIC_WEB.md)设置 HTTPS 和权限。已有服务升级先[备份并验证](POSTGRESQL.md#在线备份与恢复)，不要直接覆盖原数据。

## 安装与检查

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
If readiness is not confirmed within 15 seconds, the installer reports the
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
