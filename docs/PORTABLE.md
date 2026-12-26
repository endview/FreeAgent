# Windows 便携版 · FreeAgent

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs) · [下载和校验](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10) · [Linux 版](https://github.com/endview/FreeAgent/blob/main/docs/LINUX_PORTABLE.md) · [命令行](#command-line)

1. **首次启动**：将整个 Windows x64 ZIP 解压到可写目录，双击 `FreeAgent.exe`。没有 WebView2 时会改用浏览器。无需安装 Go、Node.js 或 PostgreSQL。
2. **接入模型**：点「配置模型」，填写地址和 Key，选择模型后「保存并使用模型」。没有配置搜索服务时，只有支持原生搜索的模型才能使用自动搜索。
3. **验证工作区**：把测试文件放到包内 `workspace`，请助手只读并引用一行原文。数据默认保存在 `data\Harness-pg-v1`，不要把这个目录当作工作区。
4. **已有安装**：升级时保留原数据，先[核对备份](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/POSTGRESQL.md#在线备份与恢复)，再替换配套程序。不要用新实例的空目录覆盖旧数据。

This unsigned preview ships with the web UI and PostgreSQL. For an existing
**schema 1 or 2** store, stop the Owner and channels and run the following
for each Core (including stopped named instances), using distinct backups:
`bin\freeagent.exe store-upgrade --data-dir DATA --backup NEW_BACKUP --confirm`.
The backup target must not exist. The command verifies the backup before the change.
See `docs/CONVERSATION_MANAGEMENT.md` in the package for migration and rollback.

Telegram, Lark/Feishu and QQ are optional. See [Channel setup](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/CHANNELS.md).

## Start

Extract the entire ZIP to a writable directory, then double-click
`FreeAgent.exe`. No console window is opened. The package creates its own
`data\Harness-pg-v1` store and `workspace\` directory on first start.

The desktop app uses Microsoft WebView2 when it is installed. If WebView2 is
unavailable, it opens the same local Chat in the default browser and shows a
notice. Closing the browser or notice does not cancel work. Use
`bin\freeagent.exe owner status` to inspect the Owner and
`bin\freeagent.exe owner stop` to stop it explicitly. The launch address and
token are private to that local process.

The first start has no configured model. From Chat, choose Configure model,
enter the address and Key, and select a model from Test connection or enter its
ID. Save and use model enables the connection and returns to Chat. Saving or
enabling a Provider does not probe the network. Keys are stored in
`data\keys.json`, encrypted with Windows DPAPI for the current Windows user.
Another Windows user or another computer must enter the Key again.

On a new Core, the built-in local space reads from the workspace and asks before
writing. Auto search requires a supported native model or a configured
[search connection](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.10/docs/WEB_SEARCH.md). Existing data directories keep their settings.

Stop does not undo completed side effects. An interrupted request can remain
UNKNOWN and is never automatically replayed.

The conversation header's context button provides manual Compact, Refresh and
Clear. `/compact` works in both Chat surfaces; the one-shot CLI is
`bin\freeagent.exe context compact --session <id>`. Compact and Refresh call
the selected model and consume its quota. Clear removes only the saved summary.
All original messages remain inspectable. New installations enable automatic
compaction with a 4096-byte summary. Existing configurations with a zero or
omitted `task_summary_bytes` remain off. Use Settings or
`config context --summary-bytes 4096` to enable it; 0 disables automatic
compaction without deleting an existing summary. These settings do not change
the limits already frozen into a Run.

Before updating an existing current-format installation, back up and resolve
unfinished command Runs: pre-v7.12 command snapshots cannot resume under the
changed rule interpretation. Unmatched rules follow the current permission
mode; explicit deny/ask rules and executable allowlists still apply in Full.
Telegram spaces/history remain, but access requires administrator approval in
the new Telegram page. Old `/pair` codes grant no access. See `docs/CHANNELS.md`.

The composer accepts text/code and verified PNG/JPEG attachments. Explicit
uploads can be read in None; image understanding requires a vision-capable
model and an enabled local declaration. Download published file results from
their cards, or save an assistant reply as Markdown. Existing permission rules
still protect computer files and exports. See `docs\ATTACHMENTS.md` in the ZIP.
Windows uses AppContainer for sandboxed commands and explicit Full for host
execution. The optional public HTTPS entrance is available on Linux servers.

## Data And Workspace

The package uses the independent `data\Harness-pg-v1` directory. Old stores,
backups and configurations are not imported, upgraded or removed. The default
workspace is `workspace\` beside the desktop executable.

The CLI can change the workspace when no Run is unfinished:

```powershell
.\bin\freeagent.exe config workspace --path 'C:\Projects\MyProject'
```

Workspace paths are absolute. If a moved package cannot start because its
saved workspace no longer exists, use the command above. Keep the package
outside shared or hostile writable directories.

## Command Line

For installation/configuration problems, run `.\bin\freeagent.exe doctor --text`.
It shows independent local checks and next actions, including disabled Provider
switches. It makes no Provider request and does not change settings. JSON remains
available as `doctor` without `--text`; see `docs\RECOVERY.md`.

`bin\freeagent.exe` is the professional and scripting entry point. It supports
Key management, model configuration, `run`, `preview`, `confirm`, `doctor`,
backup/restore and the optional bounded tools and collaboration controls.
Examples:

```powershell
.\bin\freeagent.exe key add --name main --url 'https://your-provider.example/v1'
.\bin\freeagent.exe key test main
.\bin\freeagent.exe key models main
.\bin\freeagent.exe config model --id main --key main --model MODEL_NAME --default
.\bin\freeagent.exe key enable main
.\bin\freeagent.exe web --open-browser
```

With the desktop app running, `chat --resume <session>` attaches to its owner.
Use `sessions` to find the session ID, or `/sessions` and `/resume` inside
Chat. With no owner, `chat` publishes the same API in the terminal process so
the desktop app can attach. Closing an attached client leaves the owner running;
exiting the owning terminal drains and stops it. Drafts are not shared.

Windows command execution resolves native Scoop `.exe` + `.shim` pairs to a
concrete application version and grants that installation read-only access.
The final executable and complete arguments still pass command policy and
approval. Unknown metadata and script shims are rejected without host fallback.

Double-clicking `bin\freeagent.exe` only displays a message pointing to
`FreeAgent.exe`. Run it from a terminal for CLI commands. Detailed options are
in `docs\CONFIGURATION.md`.

## Verification

`manifest.json` identifies the candidate, target, source base commit, dirty
source status, source digest and payload hashes. The package is not signed.
`SHA256SUMS.txt` inside the ZIP covers every payload and the manifest; the
adjacent checksum file covers the archive. Checksums detect corruption and are
not a publisher signature.

The live Provider evidence is maintained in the repository, not distributed
in the package. One Provider and one model passing does not certify all
Providers, model quality or every external failure mode.
For per-release checks, see `BUILD_VERIFICATION.json` on the
[release page](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10).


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
