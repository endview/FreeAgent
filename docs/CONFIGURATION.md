# 模型与权限 · Configuration

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

第一次接入模型，可以直接在对话页点「配置模型」。下表是后续修改的入口，不需要先编辑 JSON。

| 要做什么 | 工作台入口 | 检查结果 |
| --- | --- | --- |
| 添加或更换模型 | 设置 → 工作台设置 → 模型与 Key | 核对服务地址，填写 Key，选模型或输入 ID，点「保存并使用模型」。发一条普通消息验证 |
| 控制文件读写 | 设置 → 工作台设置 → 权限与执行、文件范围 | 核对对话所属空间与工作区。[文件工具](#file-tools)仍受路径限制 |
| 搜索网页 | 设置 → 连接与数据 → 联网搜索 | 选择支持原生搜索的模型或配置[搜索连接](WEB_SEARCH.md) |
| 接入本机 MCP | 设置 → 能力管理 → MCP | 只启动可信程序，先核对命令、参数和权限。[配置字段](#mcp) |

不要把密钥发到聊天框。连接测试通过不保证模型能对话、使用图片或调用工具。找不到已配模型时，先核对当前 Core、服务是否启用、会话是否覆盖了默认选择。

## Configuration file

`init` prepares `config.json` and the current PostgreSQL Store in a new empty
data directory, with no models. PostgreSQL is bundled with portable packages;
see [storage and connection details](POSTGRESQL.md). `owner.lock` protects the sole
writer. It never probes old installations. Configuration version and store
format are current-only; unsupported formats are rejected without migration.
Key profiles are stored outside the data directory in `keys.json`; see
[Key Profiles](#key-profiles).

The initial config is the complete editable example. Important fields:

| Field | Default | Meaning |
| --- | --- | --- |
| `models` | empty | Named local model profiles |
| `default_model` | empty | Profile used when a Chat or Run has no explicit selection; the first added model |
| `default_selection` | absent | Explicit profile or opt-in `auto`; absent uses `default_model` |
| `auto.enabled` | false | Bounded Auto routing; manual model choices always take priority |
| `auto.models` | absent | Authorized configured profiles; absent uses the configured pool |
| `auto.assessment_model` | absent | Optional authorized profile for one structured assessment |
| `auto.max_candidates` | 8 | Finite candidate pool, 1-32 while enabled |
| `auto.max_assessments` | 1 | At most one recorded assessment; 0 disables it |
| `auto.max_upgrades` | 1 | At most two safe-boundary upgrades; 0 disables them |
| `models.<id>.provider` | required | `openai-compatible`, or `echo` for offline tests |
| `models.<id>.key` | absent | Key profile id; the address and key live in `keys.json` |
| `models.<id>.model` | absent | Explicit provider model name |
| `models.<id>.capabilities` | absent | Local protocol, streaming, tool, web-search, context, output and strength declaration |
| `workspace` | selected | Absolute existing directory; linked ancestors rejected; change with `config workspace` |
| `history_page_size` | 40 | Bounded history-read page size; not a model-request message limit |
| `max_context_bytes` | 131072 | Preserved manual serialized-request bound; active in manual/legacy mode |
| `context_byte_limit_mode` | `auto` for new installs | `auto`: clamp(declared window × 8, 256 KiB, 8 MiB), unknown window 128 KiB; `manual`: saved byte value. Missing field means legacy manual, including unknown-window output reservation |
| `max_output_tokens` | 4096 | Model output request limit |
| `max_tool_result_bytes` | 65536 | Persisted tool output bound |
| `system_prompt` | supplied | User instructions |
| `instructions` | absent | Explicit filenames under `instructions/` |
| `mcpServers` | absent | Optional trusted local programs |
| `commands.enabled` | false | Explicit approved local command execution |
| `commands.allowed_executables` | absent | Optional exact absolute-path policy |
| `http.enabled` | false | Explicit approved HTTP GET |
| `http.allowed_origins` | absent | Exact origins; required when HTTP is enabled |
| `auto_compact_percent` | 80 | Trigger at 50–95% of available input budget; output reserve is already deducted |
| `models.<id>.capabilities.context_window_tokens` | 0 / unknown | Declared total model token window, with separate output/safety reserve |
| `models.<id>.capabilities.context_window_source` | manual when declared | `manual` or `preset`, never inferred from a model list name |
| `automatic_compaction` | absent | Explicit automatic-compaction switch; absent preserves legacy behavior (`task_summary_bytes > 0`). Manual operations remain available when off |
| `summary_target_mode` | `auto` for new installs | `auto` uses a bounded token soft target and separate storage protection; `manual` applies `task_summary_bytes` as a hard byte limit. Missing mode retains the old manual policy |
| `task_summary_bytes` | 4096 | Manual UTF-8 summary hard limit, 1–16384; old missing/0 keeps automatic scheduling off. Existing values are never inferred to be auto from their number |
| `collaboration.mode` | `off` | `off`, `ask` or `auto`; optional foreground collaboration |
| `collaboration.limits` | finite | Parent cumulative children/calls/output/concurrency/active seconds |
| `collaboration.child_limits` | finite | Per-expert steps, active seconds and output bounds |
| `collaboration.models/tools/paths` | absent | Authorized configured models and explicit expert tool/file scope |
| `collaboration.max_replans` | 1 | Finite automatic revision cap; 0 disables replanning |
| `collaboration.synthesis` | false | Optional guarded, tool-less final synthesis; preserves deterministic expert results and evidence |
| `collaboration.shared_memory` | task-scoped read/append/modify | Explicit role grants, limited to shared entry kinds |
| `memory.knowledge_enabled` | false | Explicit local text/Markdown import and selected search |
| `memory.max_entries` | 16 | Selected private entries and memory-tool listing bound, 1-64 |
| `memory.max_context_bytes` | 16384 | Selected memory input and search-result bound, 1024-65536 bytes |
| `memory.max_document_bytes` | 65536 | Explicit save/import body bound, 1024-65536 bytes |

Local request bytes, declared model token windows, estimated input tokens and
Provider-reported usage are separate quantities. See [context management](CONTEXT_MANAGEMENT.md). Original history is never deleted by
trimming. Instructions are at most 16 simple filenames, each bounded UTF-8 text
of at most 32 KiB. They cannot enable tools or grant permissions.

HTTPS is required for remote addresses; plain HTTP is limited to loopback.
The adapter handles the tested function-call Chat Completions shape, not every
API described as compatible. SSE calls execute only after a completed stream.
Provider usage is stored when supplied; missing usage is not invented.

## Key Profiles

```text
freeagent key add --name main --url https://your-provider.example/v1
freeagent key add --preset deepseek --key-env DEEPSEEK_API_KEY
freeagent key list [--json]
freeagent key edit main --key-prompt
freeagent key test main
freeagent key models main
freeagent key remove main --data-dir <data> [--force | --disable-models [--new-default <id>]]
```

A key profile has an id, name, base address, optional note and one key source:
`saved` (entered with hidden input or `--key-stdin`), `env` (a process variable
named with `--key-env`, resolved before each dispatch) or `none` (loopback
addresses only). Keys are never accepted as command arguments. On Windows a
saved key is encrypted with DPAPI for the current user; another account or
machine must enter it again with `key edit <id|name> --key-prompt`.

The address may be a service root, a `/v1` address or a complete
`/chat/completions` or `/responses` URL; it is normalized to the base used for
`<base>/chat/completions`, `<base>/responses` and `<base>/models`. Queries,
fragments and user information are rejected.

The default CLI uses `os.UserConfigDir()/FreeAgent/keys.json`; portable
packages use `data/keys.json`. Named Cores have separate files. Copying a
saved Provider in the local wizard does not synchronize later key rotations.
`FREEAGENT_KEYS_FILE` can select another file. Writers serialize through
`keys.json.lock`. `key list` and `doctor` show the source, environment
variable name and a short hint, never the key. `doctor` reports the
keys file, whether saved keys are encrypted and each profile's last check; an
unreadable keys file makes it report `ok: false` and exit nonzero.

`key test` sends one `GET <base>/models` and records the result category (`ok`,
`auth`, `not_found`, `rate_limited`, `server`, network failures and so on) as
the profile's last check. `key models` sends the same request and lists the
reported model names. A passing check does not prove chat or tool
compatibility.

`key remove` checks the models of the data directory it is given and refuses
while any of them use the key. `--disable-models` removes those models in the
same step; `--force` keeps them, and they cannot dispatch until they are
reconfigured with another key. Other data directories are not checked.

## Model Selection

After initialization, use these commands on the same data directory:

```text
freeagent config show --data-dir <data-directory>
freeagent config model --data-dir <data-directory> --id strong --default --key main --model <name>
freeagent config model --data-dir <data-directory> --id offline --provider echo
freeagent config model --data-dir <data-directory> --id offline --default
freeagent config model --data-dir <data-directory> --id strong --remove [--new-default <id>]
freeagent config workspace --data-dir <data-directory> --path <directory>
freeagent run --data-dir <data-directory> --model strong <task>
freeagent continue --data-dir <data-directory> --run <id> --model offline
```

`config show` returns a JSON summary of the model pool, default, paths, limits, selected
instruction names and enabled MCP server names. It omits instruction content,
the system prompt, MCP arguments and environment values. It is read-only and
can run while chat owns the data directory.

`config model` replaces one named model profile, preserving conversations,
workspace, limits, instructions and MCP settings. Use `--default` when the
profile should become the default for new or otherwise unselected work; the
first model added becomes the default automatically. `--key` names a key
profile by id or name and implies `openai-compatible`; it stores only the key
profile id. `--model` is required with it. `--provider echo` is for offline
tests and cannot be combined with `--key` or `--model`. `--id <name> --default`
without other flags only switches the default.

`--remove` accepts only `--id` and `--new-default`. It deletes the profile and
its references in Auto and collaboration settings. Removing the default while
other models remain requires `--new-default`. Tasks exit with code 2 when no
model is configured.

`config workspace --path` changes the workspace. Like other safety settings, it
is refused while any Run is running, waiting for confirmation, stopped,
unknown or limited; finish or abandon those Runs first.
A Chat can select a profile with `/model`; `run --model` selects only that Run.

The Windows desktop uses the folder button beside the current workspace to
request this change. It closes and restarts the local engine and reloads the
page. The chat list is filtered by the selected workspace: chats from the
previous workspace disappear during the switch and reappear when that
workspace is selected again. If the engine cannot reuse its previous port,
the local web origin changes; unsent drafts stored by the browser may then be
unavailable because browser storage is origin-scoped.

Stopping a Run only stops further execution. It does not undo file changes,
commands, requests, or other effects that already happened. The saved record
remains the authority and can be `stopped` or `unknown`; inspect its activity
and evidence before deciding what to do next.

Neither command makes network requests, starts MCP servers or reads credential
values. Keys are resolved immediately before each dispatch. The output reports
`network_tested: false` and
`credentials_resolved: false`; success does not prove provider compatibility.

While the desktop app or `web` owns the data directory, profile edits attach to
that owner and use the same typed control operations as the GUI; `config show`
shows the owner's redacted view. Without an owner they open the directory
directly. Interactive `chat` still needs the directory to itself.
Unfinished runs do not block adding profiles or changing the default. Their
saved bindings are not rewritten; changing a bound profile stops the next
dispatch until an explicit safe-boundary switch adopts the new revision.
A Chat selection affects subsequent tasks. `continue --model` is allowed only at a
complete model/tool boundary and never makes UNKNOWN replayable. Pending
confirmation, stopped, unknown and limited runs retain their saved model and
must be resolved according to [Recovery](RECOVERY.md). Capabilities are local
declarations, not provider certifications: `--protocol chat|responses`,
`--tools supported|none`, `--web-search supported|none`,
`--context-bytes`, `--output-tokens` and `--strength light|standard|strong`.
Zero context/output bounds inherit the finite Harness limits. A tool-less
model receives no tools and rejects incompatible tool history rather than
silently dropping half a tool group.

## DeepSeek Responses And Search

DeepSeek server-side search is not the same as FreeAgent's optional local HTTP
tool. It does not require enabling `http` or `command_run`. Configure an API
key, select the Responses protocol, and explicitly declare web search for a
model that supports it:

```powershell
freeagent config model --data-dir <data> --id deepseek-pro --default `
  --key deepseek --model deepseek-v4-pro --protocol responses `
  --web-search supported
```

The DeepSeek Responses endpoint is derived as `<base>/responses`; with the
official base URL this is `https://api.deepseek.com/responses`. The built-in
`web_search` tool is sent only when `--web-search supported` is configured.
DeepSeek documents `deepseek-v4-pro` as the model that performs server-side
search; `deepseek-flash` may accept the request but ignores that tool. Search
events and `web_search_call` output items are shown as provider metadata and
are saved for stateless continuation. Search results do not grant FreeAgent
local file, command or HTTP permissions.

## Optional Auto

```text
freeagent config auto --data-dir <data> --enabled --allow-model strong --allow-model light
freeagent run --data-dir <data> --model auto <task>
freeagent config auto --data-dir <data> --enabled --default --assessment-model strong --allow-model strong --allow-model light
freeagent config auto --data-dir <data> --enabled=false
```

`/model auto` selects Auto for later Chat tasks. Explicit manual Chat choices
and Run overrides skip it. `config model --default` replaces an Auto default
only when the user explicitly requests that change. Auto does not discover
providers, resolve credentials during configuration or alter tool authority.

Lightweight rules consider explicit reasoning/risk/tool needs. Uncertain
intent keeps the stronger suitable authorized profile. Input length or domain
count alone is not a complexity rule. Filtering uses the actual serialized
request, tool definitions, output reservation and complete saved message
groups, not just the prompt. Capability declarations are local information.

An explicitly configured assessment makes at most one tool-less structured
model call for uncertain intent. The call consumes a Run step and any parent
cumulative model/output allowance; its response stays in Attempts rather
than Chat history. Invalid JSON, unconfigured models and proposed policy
changes do not override the conservative choice. UNKNOWN is never retried.
Safe capability/context upgrades are finite, never revisit a binding or
reset consumption. `Routing` records chosen profiles, revisions and short
reasons, not private model reasoning.

Disabling Auto or restricting its pool/bounds stops later assessments and
upgrades for that Run, durably retaining its saved model as manual selection.
It does not redirect an already dispatched call or grant permission to replay.
An explicit `continue --model` also disables Auto for that Run. Local fixture
acceptance does not certify real model choice quality, latency or savings.

## File Tools

新安装并选好工作区后，内置本地空间使用 `Ask`：可读取工作区内允许的文件，写入前需要确认。后来手动新建的空间默认是 `None`，文件工具不可用。在「设置 → 工作台设置 → 权限与执行」核对目标空间，再到「文件范围」核对路径。升级不会替你重设已有授权。

All paths are relative to the selected workspace. Tools exclude `.git` and the
Harness data directory and do not follow links. Reads and edits reject
hardlinked, binary, NUL-containing and non-UTF-8 files.

| Tool | Arguments and limits |
| --- | --- |
| `file_list` | `path`; optional `offset` (default 0) and `max_entries` (default 100, range 1-200). Directories of more than 10,000 entries are rejected. |
| `file_read` | `path`; optional byte `offset` (default 0) and `max_bytes` (default 4096, range 1-32768). Whole file must be at most 256 KiB. |
| `file_search` | `path` and literal `query` (1-4096 bytes); at most 100 matching lines, with bounded traversal. |
| `file_edit` | `path`, `expected_sha256`, `old_text` and `new_text`; exactly one replacement in an existing file, with confirmation and conflict checking. |
| `file_create` | `path`, `content`; absent target in an existing directory; exact confirmation, never overwrites. |
| `file_batch_edit` | `changes`, 1-32 exact edits/creations. Each entry selects `operation`, `path` and edit/create arguments. All targets are revalidated; per-file progress is saved. Partial success is neither rolled back nor replayed. |

Listing returns sorted visible `entries`, `offset`, `next_offset` and
`truncated`. Pass `next_offset` to fetch the next page. Restart at offset zero
if the directory changes; pagination is not a directory snapshot.

Reading returns `content`, the actual byte `offset`, `next_offset`,
`truncated` and the full-file `sha256`. An offset inside a UTF-8 character
rounds back to that character's start. Pages contain whole characters and
return at least one character when data remains, so a tiny `max_bytes` may be
exceeded by up to three bytes. Reassemble using returned offsets; reread from
zero if the hash changes between pages.

Omit optional arguments to use defaults; explicit `null` and zero page sizes
are errors. An empty `new_text` deletes the matched text, but `null` does not.

## Optional Commands

```text
freeagent config commands --data-dir <data> --enabled --allow <absolute-executable> --timeout 120 --output-bytes 32768 [--inherit-environment]
freeagent config commands --data-dir <data> --enabled=false
```

On Windows, `command_run` runs in an AppContainer sandbox and the execution
profile decides its access. Ask runs commands read-only and asks for each one.
Workspace lets them write the workspace, and selected roots when the file scope
includes them, with network off and without asking. Full access runs them on
the host as the current user; the receipt records `host_escape_hatch`. Builds
without the sandbox report sandboxed commands as unsupported. Command rules,
edited in Settings or through the `commands.set_policy` control operation, allow,
ask or deny a program with given arguments: `deny` always blocks and `ask` always
asks. Git metadata is entirely read-only in the sandbox. `git_write` is disabled;
use an explicit Full/host operation or the host Git client for commits.

Repeat `--allow` for up to 32 executables. The command selection replaces the
complete command policy; omitting `--allow` selects no path restriction.
An allowlist never grants approval. The tool accepts exact executable/argument
vectors, a relative working directory and optional `check: true`. It launches
no implicit shell or dependency installer. A listed executable could itself
be a shell, install packages, launch children or access outside the workspace;
only explicitly approve arguments you intend to run.

Timeout is 1-600 seconds, output 1024-1048576 bytes, and the task's remaining
time may be shorter. The default environment is PATH, HOME, USERPROFILE,
SystemRoot, WINDIR, TEMP and TMP when present. `--inherit-environment` explicitly
inherits all parent variables and may expose credentials.

Process-tree cleanup is best effort, not undo. Runtime evidence records start,
exit, timeout, interruption, truncation and bounded observed file changes.
An exit-zero check counts as passed only when the finished receipt is not
truncated. Observation is not sole attribution or proof of unchanged effects.
Paths are policies, not signatures; do not replace executable contents during a
task. Executable spelling in the call must exactly match the configured path.

## Optional HTTP GET

```text
freeagent config http --data-dir <data> --enabled --origin https://docs.example --origin http://127.0.0.1:8080 --timeout 20 --output-bytes 32768
freeagent config http --data-dir <data> --enabled=false
```

Origins are canonical lowercase `scheme://host[:port]`, without path, query,
fragment, credentials or trailing slash. Repeat `--origin` for up to 16
origins. Explicit ports distinguish origins, including default ports.
This command replaces the complete HTTP selection and does not probe any URL.
`tools list` also lists selected commands/HTTP offline, without starting MCP.

`http_get` accepts only `{"url":"<complete-url>"}`. Outside Full access, every exact
URL requires confirmation, including queries. Remote targets require HTTPS and public
addresses; explicitly selected localhost/loopback origins may use HTTP.
DNS answers are checked together and the first approved address is pinned for
the request. There is no address fallback, redirect, proxy, retry, cookie jar,
arbitrary header or inherited credential. Special-purpose address ranges are
conservatively rejected, even when some are otherwise routable.

The timeout is 1-60 seconds and response-body limit is 1024-65536 bytes.
Response headers are bounded. Only UTF-8 text, JSON and XML are retained;
encoded, unsupported or invalid bodies are omitted, incomplete/oversized
bodies marked truncated. Tool-result/context limits may impose a tighter bound.
The tool returns source URL, received status and bounded body, not rendered
browser content. HTTP errors and redirects are definite responses, not
successful fetches. A missing response is UNKNOWN, never automatically retried.
GET can have effects; origin selection is not a sandbox or correctness proof.
URLs and bodies are stored in history: do not put secrets in URL queries.

## Task Context

`run --template <workspace-file>` explicitly selects an ordinary bounded
UTF-8 template. Chat's `/file <path>` selects source-visible references for
the next task, not background retrieval.

`config context --summary-bytes <0-16384>` sets the automatic summary bound.
Zero disables automatic creation/extension, while existing valid summaries and
manual operations remain usable. Summaries select context for one conversation;
they are untrusted source data, not execution evidence or cross-session memory.

```text
freeagent context inspect --session <id> --json
freeagent context compact --session <id> --summary-bytes 4096
freeagent context refresh --session <id>
freeagent context clear --session <id>
```

These commands attach to the current owner. GUI offers the same operations;
`/compact` is local in GUI and interactive CLI. Compact extends the covered
prefix, Refresh rebuilds it and Clear removes only the summary. A tool-less
auxiliary model request produces each bounded chunk; actual dispatches consume
existing Run steps, output and active-time limits. With automatic changes off,
manual Compact defaults to 4096 bytes; Refresh defaults to the saved bound.
`--summary-bytes` never changes global settings. Original messages and complete
tool groups remain intact; a digest verifies the source prefix after restart.
An oversized newest group stops with a context limit rather than silently
discarding history. In-flight work, unrelated approvals and UNKNOWN block
mutations. Stopped/limited Runs retain consumed budgets and require explicit
continuation. AI-proposed changes require approval even in Full access.
See [Local Composition](https://github.com/endview/FreeAgent/blob/main/docs/COMPOSITION.md).

## Explicit Memory And Knowledge

```text
freeagent config memory --data-dir <data> --knowledge
freeagent config memory --data-dir <data> --max-entries 8 --context-bytes 8192 --document-bytes 32768
freeagent config memory --data-dir <data> --knowledge=false
```

Unmentioned memory fields are preserved. Configuration is offline; changing
memory settings requires no unfinished Run. Chat `/settings memory` offers the
same finite bounds and enable switch. No scanning or background model work is
started. The current store format is `freeagent-postgres-v1`, configuration version
`10`, backup format `freeagent-postgres-backup-v1`, with default data directory
`os.UserConfigDir()/FreeAgent/Harness-pg-v1`; older formats are rejected. See
[PostgreSQL maintenance](POSTGRESQL.md) for bundled startup and online backup.

Private entries are explicitly selected per Chat, or supplied as a task override
by a local caller. Selection fixes input authority in the Run; each model request
freezes and revalidates the actual used revisions before dispatch. Selected
knowledge collections grant a bounded `knowledge_search` tool, not automatic
document injection. Disabling knowledge prevents new retrieval grants.

Memory tools exist only under a saved scope grant. Agents may write task-only
private notes and authorized task-shared entries; retained private entries and
knowledge are user-managed, not implicitly learned. Clearing a Chat selection
affects future tasks, not saved Run grants or ordinary Chat history.
See [Memory](https://github.com/endview/FreeAgent/blob/main/docs/MEMORY.md) for the complete flow and deletion boundary.

## MCP

Add an explicit server to the existing config; do not replace the other fields:

```json
{
  "mcpServers": {
    "local-tool": {
      "enabled": true,
      "command": "C:/Tools/trusted-mcp-server.exe",
      "args": [],
      "cwd": "C:/Work/project",
      "env": {"MODE": "local"},
      "envFrom": {"SERVICE_TOKEN": "FREEAGENT_SERVICE_TOKEN"}
    }
  }
}
```

`command` and `cwd` are absolute. If `cwd` is absent, the workspace is used.
Arguments are separate, never assembled into a shell command. No package
installation or PATH lookup occurs. On startup, enabled servers are started for
handshake/discovery. Disabled servers are not probed and their secrets are not
resolved. Only the configured mapping values plus available `SystemRoot`,
`WINDIR`, `TEMP` and `TMP` are inherited, not the whole parent environment.
Use `env` only for non-sensitive constants.

`tools list` is offline. `tools test <server>` intentionally starts that program
for handshake and discovery but makes no tool calls. It is not supply-chain
certification. The locked SDK and local fixture negotiate tested tool-only
MCP stdio; server-initiated requests/notifications are rejected.

Names are mapped to stable `mcp_<hash>` aliases. Tool descriptions show original
names. Outside Full access, every MCP call requires confirmation regardless of
annotations.
Unsupported schemas are rejected individually; external references, unknown
keywords and `format` are rejected, not weakened. Text and structured results
are supported; unsupported content is reported as an error with possible effects.

## Configuration Changes

Runs freeze a non-secret execution-policy/tool/instruction snapshot plus
model binding history. Editing execution policy or selected instructions stops
the next dispatch. Changing another profile or the default does not rewrite
existing bindings. `continue --model` explicitly adopts a model/revision only
at a safe boundary. Ordinary tasks have no total-step or cumulative-time cutoff;
per-call timeouts and explicit optional collaboration budgets retain their own
limits. Model changes never replay UNKNOWN or grant tool approval.
Do not change executable contents during a task: snapshots are not executable
signatures or a local program sandbox.

## Optional Collaboration

```text
freeagent config collaboration --data-dir <data> --mode off|ask|auto
freeagent config collaboration --data-dir <data> --allow-model strong --allow-tool file_read --allow-path docs
freeagent config collaboration --data-dir <data> --max-children 6 --concurrency 2 --model-calls 40 --tool-calls 40 --output-bytes 524288 --active-seconds 600 --max-replans 1
freeagent run --data-dir <data> --collaboration ask --interactive <goal>
```

Flag edits preserve unmentioned collaboration settings. These are future user
defaults, not a revocation of active work. Configuration is offline and starts
no workers. Chat `/collaboration off|ask|auto` selects the Chat preference;
`/collaboration once` reviews collaboration for only the next task.
Task overrides take priority over Chat preferences, then user defaults.
`/settings` opens the model/collaboration/advanced sections. Advanced selections
can be saved to this Chat or explicitly to future defaults.

Turning the Chat off cancels unfinished controlled work in that Chat, including
planning and single-agent fallback. Saved results, consumed allowances and
UNKNOWN attempts remain. Cancellation does not promise undo. Model suggestions
cannot add tools, widen file scope, introduce endpoints or increase allowances.
Suggestions are reviewed once at the collaboration entry, not for every
expert; consequential tool calls still need exact operation confirmation.
Replanning is finite, authority-preserving and uses guarded ordinary model
Attempts. Parent active seconds measure actual union execution, not all-idle
approval waits. Limit increases are explicit and preserve prior consumption.
Optional synthesis consumes the same parent model/output/time limits, has no
tools and preserves the deterministic expert answer and runtime evidence.
Saved results are reused; UNKNOWN synthesis is not replayed.
See [Collaboration](https://github.com/endview/FreeAgent/blob/main/docs/COLLABORATION.md).

## Finite Service Policy

`commands.services` stays inside the existing command policy. Defaults:

```json
{"enabled":true,"default_seconds":1800,"max_total_seconds":28800,"allow_local_listen":false}
```

The command tool itself remains opt-in. Local listening requires an explicit
setting and supported backend. Change this policy in Settings or through the
existing AI `commands.set_policy` proposal, which requires user confirmation.
The same typed operation is available through `freeagent control`.
Authorization-related changes while commands run return busy with their IDs;
stop them explicitly first. Defaults affect future starts, not existing service
deadlines. See [owner-bound commands and services](COMMAND_SESSIONS.md).


Provider profiles are disabled by default. Saving a Key, enabling a Provider or
starting FreeAgent makes no discovery request. Use the Provider page switch or
`freeagent key enable NAME --data-dir DATA`; `key disable` prevents the next
model request without replaying an in-flight call. `key add --enable` explicitly
opts in. Models stay saved when the Provider is off; select an enabled model.
Connection tests remain explicit and may be run while the Provider is off.

`abandon --run ID` and `backup --out ABSOLUTE_PATH` also work while the GUI/Web
Owner is running, using its interactive attach capability. A backup takes the
existing exclusive snapshot boundary and reports busy during active execution.
Observer credentials cannot perform these mutations.

## Model reasoning (v8.4+)

Settings → Provider → a model's **Capabilities** separates its declared
reasoning contract from its main-answer default and auxiliary-analysis default.
`capabilities.reasoning.control` is `none` (no fields), `deepseek`, `openai`, or `anthropic`;
`efforts` is a comma-separated declaration for that concrete endpoint/model.
Main and auxiliary selections each contain `mode` and/or `effort`.

Provider default omits the parameter. Disabled explicitly requests off;
low effort is not off. DeepSeek Chat uses `thinking.type` and optionally
`reasoning_effort`; Responses uses `reasoning.effort` (none means off).
OpenAI Chat/Responses use their own effort fields. Unsupported values are
rejected before dispatch; none is allowed only when declared and not explicitly
excluded by official model evidence. Native Anthropic uses `thinking.type=adaptive`
and `output_config.effort`, or an explicitly supported `disabled` toggle; summaries
send neither sampling parameters nor forced tool choices. Provider default still
omits these fields. Claude Sonnet 4.6 defaults to thinking off even though its
effort default is high; Opus 5.5 cannot turn thinking off.

New connection presets use GPT 6.1 Sol (Responses), Sonnet 4.6/Opus 5.5 (Messages),
Gemini 3.8 Flash, grok 4.7 (Responses), GLM 5.3, Kimi K3.1 Pro, MiniMax M3.1 Flash,
Muse Spark 1.3 and DeepSeek Flash. MiniMax's new preset uses `https://api.minimax.cn/v1`.
Existing saved profiles are not renamed or switched. Suggested auxiliary settings
apply only when explicitly adding a model: off where supported, otherwise the lowest
verified effort. They do not raise output allowances. Dated official evidence is
returned as `reasoning_info`, distinct from the configured declaration.

The comma-separated effort declaration accepts up to eight identifiers, each up to
32 lowercase ASCII letters/digits/underscores/hyphens. Explicitly declared values
outside official evidence remain selectable, labelled **未经官方核对**. This is not
arbitrary request JSON. Known exclusions, including GPT Sol none/minimal, Opus 5.5 off
and Muse none, cannot be bypassed by declaring them. Previously saved syntactically
valid settings remain readable for correction; new edits and dispatch enforce exclusions.

GUI's per-turn picker and CLI `run --reasoning enabled --reasoning-effort high`
or interactive `/reasoning effort high` freeze a choice in that Run. Use
`/reasoning inherit` to restore inheritance for the next request. Persistent
declarations/defaults use `config model --reasoning-control`,
`--reasoning-efforts`, `--reasoning-mode`, `--reasoning-effort`,
`--aux-reasoning-mode`, `--aux-reasoning-effort`, or the typed
`model.set_profile` control operation. AI proposals still require confirmation.

An existing model's auxiliary choice can be changed without resending its Key,
main-answer setting or other capabilities. After `control_read_state`, propose
`model.set_profile` with only these arguments:

```json
{"id":"deepseek-flash","auxiliary_reasoning":{"mode":"disabled"}}
```

Use the configured model ID returned by the control state. This narrow form
does not accept other profile fields and requires the usual confirmation.
The existing CLI `control plan --kind model.set_profile --arguments <JSON>`
uses the same operation. Auxiliary settings affect both context summaries and
enabled extension analysis; "provider default" omits parameters, rather than
disabling thinking. A summary's UTF-8 byte cap does not enlarge the effective
model output allowance.

To replace only an existing model's reasoning declaration, use `{id, reasoning}`
with the typed `control`, `efforts`, `default`, and `auxiliary` fields. Do not mix
this form with full-profile or auxiliary-only fields. It preserves Key, model,
output allowance and other capabilities, and uses the same confirmation flow.
CLI reasoning-only edits need only the existing model ID, for example:

```powershell
freeagent config model --id my-deepseek --aux-reasoning-mode disabled
freeagent config model --id my-claude --reasoning-effort low
```

Private Chat continuation and Responses items are retained for protocol
continuation, scoped to their producing endpoint/profile/model. Even an
explicit empty Chat continuation retains its presence. Native Anthropic ordered
thinking/signature/redacted blocks and Gemini thought signatures follow that same
scope. Unbound legacy Responses items are not asserted to belong to a new endpoint;
the visible message/tool record remains available. They are excluded from
visible replies, extension history, compaction and experience-summary inputs.
Reported reasoning tokens are part of output usage, not added to totals a
second time. The UI reports the **requested** choice; a provider that does not
echo its actual effort cannot independently prove that setting. When a Responses
response actually supplies an effort, the bounded `reported_reasoning_effort` stays
separate from `requested_reasoning` in existing Attempt JSON. A gateway echo is not
independent evidence of native execution or token accounting.

## Web 的模型与思考选择

输入区的“模型：…”可切换当前任务模型；旁边的“思考：…”只提供该模型已声明的开关或等级。本轮选择不修改全局默认，切换模型后恢复继承。DeepSeek 开关和强度、GPT 类允许的等级由各模型配置决定，不能因兼容协议一律发送相同字段。

如果看到“思考：未声明”，点击进入设置 → 模型与 Key → 对应模型 → 能力 → 思考控制，明确选择实际支持的协议、等级和主回答/辅助默认值，预览后批准。未声明时不会发送思考参数。官方已知模型的能力可在创建/添加时提供建议；已有配置不会被网页静默改写。

完整一条/自然分段属于可选 AffectWeave，与 Provider 思考设置独立。未安装或未选中扩展时不存在这组表达策略；安装用法见 REPLY_DELIVERY.md。
