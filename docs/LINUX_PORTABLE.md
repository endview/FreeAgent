# Linux 便携版 · FreeAgent

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs) · [下载和校验](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10) · [Windows 版](https://github.com/endview/FreeAgent/blob/main/docs/PORTABLE.md) · [常驻服务](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/SERVER_DEPLOYMENT.md)

在可写目录使用普通用户执行下方启动命令。把终端输出的本机地址当作密码保管。在服务器上运行时，先用 SSH 隧道连接，不要直接公开本机端口。启动后从「配置模型」接入自己的服务。更新已有安装前先[验证备份](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/POSTGRESQL.md#在线备份与恢复)。

Linux amd64 includes the CLI, the loopback web interface and PostgreSQL.
It does not include the Windows desktop app. No Go, Node.js, Python or
external web server is required to run the portable package.

Existing schema 1 or 2 stores need an explicit offline upgrade before startup
for each Core (including stopped named instances), using distinct backups:
stop Owner/channel processes, then run `./bin/freeagent store-upgrade --data-dir DATA
--backup NEW_BACKUP --confirm` on one line. The command creates and verifies a
complete backup before migration. Rollback requires the old program and the
pre-upgrade backup. See `docs/CONVERSATION_MANAGEMENT.md` for cleanup, recovery,
channel routing and retained execution evidence.

## Start

Verify the outer SHA256SUMS.txt, extract the complete archive into a writable
directory, then start:

```sh
tar -xzf FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz
cd FreeAgent-v9.1.0-dev.10-linux-amd64-portable
./FreeAgent
```

The first start creates `data/Harness-pg-v1` and `workspace`. Open the printed
`http://127.0.0.1:PORT/#key=...` address in a browser on the same computer.
Keep that address private. Ctrl+C or SIGTERM stops the Owner and its owned
commands/services. Closing a browser tab does not stop execution.

The package starts without a model. From Chat, choose Configure model, enter its
connection, and select a model returned by Test connection or fill in a model
ID. Save and use model enables the connection and returns to Chat. Saving does
not probe the network.

In a new Core, the built-in local space can read workspace files and asks before
writing. Auto search requires a supported native model or a
[search connection](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/WEB_SEARCH.md). Existing installations keep their settings.
Keys live in `data/keys.json`. Linux saved
keys use a mode-0600 plaintext file; they are not Windows DPAPI-encrypted.
Environment-reference credentials are available through the existing key CLI.

For a headless server, leave the listener on loopback and forward its chosen
port through SSH. Use a private browser on your own computer. Do not expose the
Owner listener or launch token through a public reverse proxy.

```sh
# Run on your computer; substitute the printed remote port and SSH destination.
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:REMOTE_PORT USER@SERVER
```

Open `http://127.0.0.1:18765/#key=PRINTED_KEY` locally. Different local and remote
ports are supported. Use the numeric loopback address, not `localhost`.
The local capability is sent in a header, never a cookie. Closing the SSH tunnel
does not stop the remote Owner; stop FreeAgent explicitly on the server.

For a persistent non-root systemd service, Python 3 is needed only for the
explicit installer:

```sh
# As the server administrator, from a clean extracted package:
python3 deploy/install-server.py --package "$PWD" --start
/usr/local/bin/freeagent owner status
```

首次交互安装只询问一次是否开启 WebUI，回车默认开启。终端将显示管理员账号 `admin` 和一次性展示的随机密码。按安装器提示建立 SSH 转发后访问 `http://127.0.0.1:8765/`。选 N 仅启用后台服务和 CLI。详见 [服务器部署](SERVER_DEPLOYMENT.md)。

提供 `install.sh` 的发行版可以从任意目录运行 `sudo sh install.sh`，自动下载、校验、解压并启动同版本服务。支持同版本安装状态检查和已验证的中断续装，不自动升级。详见[服务器部署](SERVER_DEPLOYMENT.md)。

See `docs/SERVER_DEPLOYMENT.md` for startup, logs, backup and safe updates.
Optional public Web stays off until locally configured with an administrator
password, exact HTTPS Origin and restricted Unix socket. Caddy supplies TLS;
the certificate must cover the actual domain or IP. Follow `docs/PUBLIC_WEB.md`
instead of forwarding the private Owner routes or token. Remote maximum
permission ceiling for newly initialized Cores is Ask and intersects the space/requester's permission;
new spaces still default to None. The CLI remains a local recovery entrance.

## CLI and shared records

```sh
./bin/freeagent --version
./bin/freeagent chat
./bin/freeagent sessions
./bin/freeagent run --session SESSION_ID 'Continue the same conversation'
./bin/freeagent channel telegram status
```

CLI attaches to an existing Owner. Web and CLI use the same space, conversation,
permission, Run and approval records. Two foreground conversations share one
workspace and the same Owner quotas. No old-version migration is performed.

New installations enable automatic compaction with a 4096-byte summary. Existing
zero/omitted `task_summary_bytes` settings remain off. Use Settings or
`config context --summary-bytes 4096`; 0 disables automatic compaction and keeps
saved summaries. A Run retains its frozen limits.

Before updating current-format server data, back up and resolve unfinished
command Runs. Pre-v7.12 command snapshots cannot resume under the changed rule
interpretation: unmatched rules now follow the permission mode, while explicit
deny/ask and executable allowlists continue to constrain Full. Existing Telegram
spaces and history remain, but an administrator must approve access in the new
Telegram page; old `/pair` codes grant no access. See `docs/CHANNELS.md`.

The `FreeAgent` launcher also accepts `web` or `chat` plus normal arguments,
initializing the selected data directory when it has no configuration. Other
subcommands pass directly to `bin/freeagent`. The binary itself retains explicit
CLI initialization semantics; run `./FreeAgent` first or use `init --workspace`.
`abandon --run ID` and online `backup --out ABSOLUTE_PATH` reuse authenticated
interactive attach while the Owner is running. Backup reports busy during
active execution; it does not silently make a weaker copy. Observer credentials
cannot mutate or back up the instance.

The composer and CLI accept bounded text/code and validated PNG/JPEG inputs.
Explicit uploads work in None; images require declared model vision support.
Use `/attach`, `/attachments`, `/save-reply`, the `attachments` CLI commands or
GUI file cards to exchange results. `file_export` obeys the current file policy
and publishes an immutable snapshot. See `docs/ATTACHMENTS.md`.

## Linux execution limits

The binary is built with CGO disabled; it does not need a matching system glibc.
It still needs a supported Linux kernel and normal file/process/socket support.
Do not infer compatibility with untested architectures or distributions.

Debian 12 amd64 is the acceptance platform. Optional Bubblewrap isolation
requires a root-owned non-setuid `/usr/bin/bwrap`, working user/PID/mount/network
namespaces and kernel pidfds. Install `bubblewrap` explicitly as the
administrator, then inspect `./bin/freeagent doctor --text`. Missing capabilities refuse
sandbox dispatch without host fallback. Ask uses read-only authorization;
Workspace permits the selected writable roots. Protected application state is
hidden, `.git` is read-only, and sandbox processes use isolated HOME/tmp.

Linux sandbox Internet and host-visible sandbox service ports are NOT_SUPPORTED.
Explicit Full/host can execute commands with the current OS user's authority;
it has no sandbox guarantee. Ordinary host process-group cleanup cannot contain
a process deliberately escaping that group. Bubblewrap uses an owned PID
namespace and pidfds; the installed service also has its own systemd cgroup.
Stop cannot undo effects. Unproven cleanup remains UNKNOWN and is not replayed.

Command rules and executable allowlists still apply in Full. Normal Debian
program aliases such as `/bin/sh` resolve before launch; `readlink -f /bin/sh`
shows its regular target (normally `/usr/bin/dash`). Enable command tools and
grant the required space permission before submission. Workspace is sufficient
for supported sandbox work; Full explicitly selects host execution. Permission
does not enable a disabled tool. Ordinary project hardlinks can share writable
inodes outside the selected tree; use copied dependencies when isolation of
those files is required. See `docs/SERVER_DEPLOYMENT.md` for the full boundary.

Telegram/Lark/QQ are optional and disabled by default. See `docs/CHANNELS.md`.
Real platform and Provider acceptance are independent of offline portable
acceptance. No credentials or user data are shipped.


Provider profiles are disabled by default. Saving a Key, enabling a Provider or
starting FreeAgent makes no discovery request. Use the Provider page switch or
`freeagent key enable NAME --data-dir DATA`; `key disable` prevents the next
model request without replaying an in-flight call. `key add --enable` explicitly
opts in. Models stay saved when the Provider is off; select an enabled model.
Connection tests remain explicit and may be run while the Provider is off.

Back up online through the running Owner. It uses a PostgreSQL snapshot;
use `backup-verify` before relying on the result. Keep your workspace and
credentials separately. See `docs/POSTGRESQL.md` in the archive.


## Current native data and optional AffectWeave

Keep the existing Harness-pg-v1 directory during updates. Stop the old Owner and
verify a backup before replacing programs; do not initialize or import an old
SQLite store. Layout and drafts belong to the current client; secrets are held
in dedicated memory while editing.

The React workbench groups product controls under Settings. AffectWeave is a
separate optional download, imported under Settings → Capabilities → Extensions.
It requires explicit independent PG initialization and enablement; ordinary Core
startup does not run it. Character state and space sharing changes are previewed
and confirmed. See docs/EXTENSION_DEVELOPMENT_GUIDE.md and
[the AffectWeave repository](https://github.com/endview/affectweave).
