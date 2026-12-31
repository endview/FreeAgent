# 消息渠道 · Telegram、飞书、QQ 与微信 ClawBot

[使用指南](https://github.com/endview/FreeAgent/tree/main/docs)

在「设置 → 连接与数据 → 渠道」中添加凭据，选择对应账号并启用。模型的 Key 不能代替 Bot 的凭据。只需要本机聊天或使用站内讨论室时，可以跳过渠道配置。

**Telegram 首次接入**：先私聊 Bot 发送 `/start`，管理员在渠道页核对申请中的 Bot、会话和用户身份后批准。群聊要在目标群单独申请。允许聊天不代表允许读写文件；工具还受空间和人物授权限制。

收不到回复时，按顺序检查连接、准入、触发条件和[投递状态](REPLY_DELIVERY.md)。同一 Bot 不要启动两个轮询进程。

## 飞书 / Lark

1. 在[飞书开放平台](https://open.feishu.cn/app)或 [Lark 开放平台](https://open.larksuite.com/app)创建企业自建应用，开启机器人能力，在「凭证与基础信息」查看 App ID 和 App Secret。为机器人申请接收单聊消息、群聊中被点名的消息以及以应用身份发送消息的权限。
2. 在「设置 → 连接与数据 → 渠道 → 添加渠道账号」选择「飞书 / Lark」，选择对应站点，填入 **App ID** 和 **App Secret**。保持「保存后启用并连接平台」勾选并保存。连接 ID 自动建议；无需填写租户标识、回调地址或临时 Token。也可先在「渠道凭据」保存这两项，添加账号时再选用。
3. 保持 FreeAgent 运行，在开放平台「事件与回调」选择长连接接收事件，订阅「接收消息」`im.message.receive_v1`。按平台要求发布并授权应用，确保测试账号在应用可用范围。连接成功不代表平台已允许转发消息。
4. 在该连接下生成配对码，向机器人私聊发送 `/pair 配对码`。群聊需将机器人加入群后单独点名配对。App Secret 只在凭据表单输入，不要发送给机器人。

普通 App ID 连接首次从完成认证的应用长连接收到有效事件后记录租户，重启沿用。原有 `app:tenant` 连接继续校验指定租户，不要为同一应用重复创建连接。轮换时在「渠道凭据」选择「替换 App Secret」，保持原站点。

## QQ Bot

1. 在 [QQ 开放平台](https://q.qq.com/) 创建机器人，确认允许私聊或群点名并核对沙箱成员。保存 AppID 和 AppSecret。
2. 在「渠道凭据」选 QQ 官方机器人，保存 AppSecret。添加连接，填写独立连接 ID、AppID 并选择该凭据。
3. 默认留空回调地址，使用出站 WebSocket。已有回调用户继续使用数值回环地址及 HTTPS 反代的 `/qq/events`。二者选一。
4. 启用并保存。点击该连接「生成配对码」，在目标私聊或群聊中发送 `/pair CODE`（群中需点名机器人）。配对仅授权聊天。

## 微信 ClawBot

1. 在「添加渠道账号」选择微信 ClawBot，点「微信扫码登录」。使用自己的微信扫码并确认，若提示验证码则按手机提示输入。二维码在本机生成，不要转发。
2. 验证完成后核对填入的 Bot ID 与凭据。勾选「保存后启用并连接平台」，保存连接。微信登录和聊天配对是两步操作。
3. 生成一次性配对码，私聊发送 `/pair CODE`。本版仅接收私聊文字，使用微信 iLink 长轮询。不要让其他程序同时使用同一账号轮询。
4. 过期时重新扫码。被动回复令牌只在渠道进程内按原消息暂存，最长一小时；重启或失效后不会改发给其他人，需发新消息。

接入参考（2026-12-31）：[腾讯 QQ 插件](https://github.com/tencent-connect/openclaw-qqbot)、[QQ 官方 SDK 网关](https://github.com/tencent-connect/botpy/blob/master/botpy/gateway.py)、[微信 iLink 插件 2.4.10](https://www.npmjs.com/package/@tencent-weixin/openclaw-weixin/v/2.4.10)、[微信接入文档](https://docs.openclaw.ai/channels/weixin)。

Platform clients run in the optional `freeagent-channel`
process; Core owns admission, deduplication, permissions, context and execution.
Default installations open no platform connection. Lark/QQ/Weixin retain mock coverage;
new live acceptance is limited to the scenarios recorded in the release report.

## Setup

1. Start the GUI/web/chat Owner. The CLI attaches to the same Owner. Disabled
   connections do no network work; optional transport errors leave local UI usable.
2. Save a channel credential under Settings → Connections → Channels, then
   select it and explicitly enable the connection. Model Provider management
   has a separate namespace and never lists platform protocols. Channel keys
   cannot be model keys. Lark/QQ also require their existing official App ID;
   QQ uses an outbound WebSocket by default, or a numeric loopback webhook listener behind your own HTTPS reverse proxy.
3. Telegram: send `/start` privately or `/start@YourBot` in the target group.
   The Telegram section of the Channels page shows an application code and the numeric
   Bot/chat/person identities. Verify them, then click Approve. The code only
   identifies an application; it cannot redeem access or substitute identities.
4. Approval grants chat only. Grant space and person tool permissions separately
   if needed; the effective mode is the lower of both. Increases affect new Runs;
   reductions restrict old Runs immediately. Group admission defaults to specified
   people; explicitly allowing everyone permits all group members to consume
   model quota but grants no tools. Private/group admission does not cross scopes.
5. Applications last one hour, with 32 pending per Owner. Duplicates retain their
   original expiry and applicant notifications are paced at 60 seconds. Owner
   restart/Bot change invalidates applications. Rotating the same Bot's token
   preserves approvals; a different numeric Bot inherits none. Nicknames never
   authorize. Lark/QQ/Weixin use a ten-minute one-use `/pair CODE` flow.

CLI (Owner running; --confirm explicitly authorizes the displayed numeric scope):

```powershell
freeagent channel telegram status --data-dir <data>
freeagent channel telegram credential add --data-dir <data> --name <account> --base-url https://api.telegram.org --key-stdin
freeagent channel telegram configure --connection telegram --data-dir <data> --key <channel-credential-id> --app-id <numeric-bot-id> --enabled true
freeagent channel telegram access --data-dir <data>
freeagent channel telegram access --data-dir <data> --request-code ABCD2345 --confirm
freeagent channel telegram access --data-dir <data> --chat-id 123456 --kind private --members 123456 --confirm
freeagent channel telegram access --data-dir <data> --chat-id 123456 --access-enabled=false --confirm
freeagent channel lark configure --connection lark --data-dir <data> --key <saved-id> --app-id <app> --enabled true
freeagent channel lark pair-code --data-dir <data>
freeagent channel qq configure --connection qq --data-dir <data> --key <saved-id> --app-id <app> --listen 127.0.0.1:8098 --enabled true
```

AI proposals use `channels.set_policy` and `telegram.set_access` with existing
administrator confirmation. A model cannot approve its own change. Admission
policy is stored beside the existing external-space binding; no second pairing
store can bypass it. Stop access retains history. Deleting the external space
also revokes access and moves conversations to Local; reauthorization does not
republish that old history.

从 dev.16 起，桌面和 Linux 服务都按已启用账号管理独立渠道进程。修改连接或替换凭据只重连相关账号。新安装无需额外安装渠道服务；使用旧的独立服务时请先看[升级说明](SERVER_DEPLOYMENT.md)。关闭最后一个连接后不再运行渠道进程。

「服务进程」表示本机渠道与 Core 的通信；「已连接」还要求收到平台确认。QQ 回调模式显示「回调监听中」，不代表外部路由已验证。页面显示本次连接的最近收件、投递结果和已绑定会话。配对码十分钟内一次有效，重新生成或重启后旧码失效。配对后点击「打开会话」，多个聊天分别配对。Telegram 仍使用 /start 和管理员批准。

The generated bootstrap is private, generation-bound and not a database
connection. Progress files contain platform cursors; durable input adoption and
reply receipts remain in Core. Never run the same Bot in two polling processes.

For a new installation, check Bot, chat and person identities before accepting
requests. Upgrading an existing Core is not the same as creating a new one.

## Running inputs (v9)

Running-task steering uses plain Telegram messages; `/inputs` shows the caller's
inputs. In groups, another admitted member's explicit request uses the existing
20-entry FIFO queue with its own identity/permissions, rather than steering the
first member's Run. A full queue rejects new work and records a diagnostic.
Unadopted inputs do not enter model history. GUI/CLI and channels use the same
TaskService and adoption sequence. Private Telegram steering remains unchanged.
See [continuous execution and context](CONTEXT_AND_CONTINUOUS_EXECUTION.md).
TG multi-account/group changes in this version are simulated, not new live
platform acceptance.

## Commands and routing

`/help`, `/mode` (read only), `/status`, `/stop`, `/continue`, `/abandon`,
`/compact`; organization: `/multi on|off`, `/sessions`, `/new title`, `/switch ID`,
`/default ID`. None may chat and view public state. Organization requires operation permission. Admitted None users may manually
compact their current public conversation. Approval/continue/abandon retain the
original requester; stop permits that requester and currently operational
members. GUI/CLI can continue the same saved Run without changing its requester.

Untriggered group text is discarded before full inbound persistence by default.
Authenticated management can opt a group into 24-hour bounded text-only
background; it is a per-topic ephemeral reference, not transcript, summary or
Memory. Its body is omitted from persistent model Attempt requests. Turning
retention off clears temporary background. Older stored background is excluded
from context and can be explicitly cleared in group settings. Backups follow
their existing retention; already published replies remain ordinary records.
The separate opt-in “reply all” treats admitted member messages as normal
requests and does not enable background retention.

Forum topics use verified is_forum/is_topic_message facts; an ordinary reply
chain's thread ID does not create a topic. General sends omit thread ID.
Conversations, commands, approvals and deliveries retain the originating topic.
Bot/group authorization remains group-scoped. Group-readable resources may be
disclosed to every member; topic context separation is not a privacy boundary.
Migration retains the group space/history; only never-dispatched output with
verifiable references may change target. Old cards/references pause; dispatched
or UNKNOWN operations remain associated with their original target. Member
status updates stop forbidden sends and recheck ordinary-member speaking rights.
Display names, forwards, quotations and summaries are never identity or approval.

Moving a local conversation into an external space requires the existing local
publication confirmation. Visible local text is mirrored once into the public
scope in bounded batches; private tool bodies and synthetic command prompts
remain excluded. Original records are retained.

Callbacks verify the exact confirmation, original requester, target, bot/card
message, current grants, expiry and pending state. A per-Bot numeric confirmer
roster, managed only through authenticated settings, permits private confirmation
of a configured model or one already-selected extension option. It grants no
chat/tool permission. Other settings still use management. Confirmation performs
no extra model request and takes effect next Run. Reconnecting invalidates old buttons; GUI/CLI can handle the
existing pending operation. There are no chat confirmation codes.

## Platform matrix

| Platform | Local implementation | Limits | Real acceptance |
|---|---|---|---|
| Telegram | Bot polling, private/group text, mentions/replies/commands, buttons; bounded media adapters | Only received updates; Privacy Mode applies; edited-input execution unsupported; attachment rules in ATTACHMENTS.md | v7.11 private text PASS; v7.12 new admission, groups, second account, media and callbacks NOT_RUN |
| Lark/Feishu | App websocket, bounded multipart/acks, private/group text, cards | Internal app credentials; app+tenant identity scope; group visibility depends on event permissions | NOT_RUN |
| QQ official | Outbound WebSocket or Ed25519 webhook; C2C and GROUP_AT_MESSAGE_CREATE | Passive replies only; no group background messages or approval buttons | Simulated gateway, pairing and webhook passed; live NOT_RUN |
| Weixin ClawBot | iLink QR login, long polling and context-bound replies | Private text only | Simulated protocol and pairing passed; live NOT_RUN |

QQ enforces a conservative local ceiling of 120 seconds and five passive replies
per received message. This is not proof that an application has that platform
quota. Failed/expired delivery retains the completed Run. A later legal `/status`
reads its saved answer without rerunning model/tools. App permissions, visibility
and passive reply behavior still need real application testing.

Sends are paced; total transport text is bounded at 64 KiB and split. Telegram
groups use a conservative three-second gap; other targets one second. Long
server retry delays fail the send rather than hold work indefinitely. Runtime
responses are final bounded messages; the Telegram adapter also supports explicit
bounded edits. High-frequency model-token edits are not sent.

## Parallel execution and recovery

Two conversations can execute; a third is rejected, not queued. Stop targets
one conversation. Waiting/UNKNOWN reserve their conversation's unfinished Run
but no active model slot. Owner-wide model in-flight capacity is two, including
collaboration children; existing parent cumulative budgets remain in force.
Command quota remains one plus two compatible finite services across the Owner.

Global setting commits, backups and workspace changes require an execution idle
boundary. The proposing Run can commit its confirmed setting only when no other
conversation executes. Permission revocation is immediate. Incompatible sandbox
profiles remain busy; no host fallback is introduced. A short shared file-tool
publication lock prevents two tool instances committing the same old hash.
Commands/external programs have no general transactional file protection.

Messages, deduplication and trigger-to-Run association reuse existing records.
Offline/reconnect backlogs are discarded, not executed. A durable send claim is
saved before dispatch. Unknown sends are not retried after restart and never
replay model/tool work. Only confirmed text enters public delivery mirrors;
partial sends expose only confirmed parts. A dispatching claim after a crash
means UNKNOWN delivery, not success.
GUI/CLI execution evidence displays failed and unknown delivery separately from
the saved Run outcome. No-op compression and failures before Run creation still
produce an explicit channel response without inventing an execution record.

## Official references

Read on 2026-10-29; wire contracts do not establish real account acceptance.

- [Telegram Bot API](https://core.telegram.org/bots/api) and [FAQ](https://core.telegram.org/bots/faq).
- [Official Lark Go websocket implementation](https://github.com/larksuite/oapi-sdk-go/tree/v3_main/ws).
- [Official QQ SDK](https://github.com/tencent-connect/botgo), [webhook](https://github.com/tencent-connect/botgo/tree/master/interaction/webhook) and [signature](https://github.com/tencent-connect/botgo/tree/master/interaction/signature).

Further acceptance needs authorized group targets, two controlled members and
a current Provider for representative group chat/summary, callbacks and media.
The private-text pass does not certify those remaining platform cases.

## Runtime clarity, compaction and delivery in v7.12

Admission is checked before history/media/model work, callbacks, command launch
and outgoing results. A policy revision invalidates old callbacks and frozen
requests even after reauthorization. Revocation cancels active requests and
requests command termination; prior effects remain in the evidence. `/status`
does not publish undelivered administrator results. Full is the service OS
user's authority, not root. `/mode` distinguishes next-request limits from the
latest frozen Run, including its original requester and effective backend.

New installations enable automatic compaction with a 4096-byte cap. Existing
missing/zero settings stay off. Settings → Context compression controls the same
`task_summary_bytes` value as the confirmed `runtime.set_limits` operation:
0 disables automatic compaction; 1–16384 enables it. Compression occurs before
an over-limit model request, uses the Run's finite budget, retains originals,
and shares no private tool history with channels. `/compact` works for admitted
None users, without enabling tools or changing this automatic setting.

`file_export` immediately creates an authenticated download card. Telegram sends
the selected file when the Run ends or reaches a limit; no repeated export or
poll is required. The receipt determines sent/failed/UNKNOWN. Identical exports
reuse the snapshot; changed content selects the latest unsent version of that
source. Dispatched/UNKNOWN versions are frozen. Multiple versions require an
explicit choice. File replies need no hashes in the prose or file body.

An ordinary settled limit retains status `limited`, reason and consumption,
releases conversation occupancy and delivers existing files. Only an explicit
whole “继续”, `/continue` or Continue button creates one linked next Run. Saved
tools are not requeued. Pending/UNKNOWN calls and background commands prevent
settlement; collaboration children cannot escape the parent's budget. A manual
increase of the original Run's limit can still resume that Run without resetting
its consumption. An interrupted send never retries model or tool execution.

## Telegram expression (v8.3.1–v8.5)

Telegram text is rendered from Markdown into native text/entities, with
UTF-16/grapheme-safe fragments and frozen per-fragment receipts. Code stays
literal. A definite formatting rejection may fall back to plain text; a
timeout/UNKNOWN never authorizes a resend. `plain_text: true` disables native
formatting. Private running requests refresh short-lived typing; approvals,
stops and expired Core leases end refresh. `disable_typing: true` disables it.

`reply_stickers` explicitly enables model sticker expression.
`autonomous_reactions` explicitly permits a reaction on the current incoming
message; both default false. None can use this scoped communication tool
without gaining command, file or arbitrary network access. A different known
message target always needs model confirmation. Direct user selections in the
conversation panel use the same verified Core resources.

The sticker panel reads a named pack or `https://t.me/addstickers/NAME`,
pages 24 at a time, previews/selects stickers, edits the space's saved packs,
and sets/removes a reaction on a verified message. Saving pack names is a
confirmed `telegram.set_sticker_sets` change (at most 32 sets), shared only
within that space. Received/explicit lookup references expire in 24 hours;
saved-collection references also require the current authorization generation.
Removal/re-addition does not revive revoked references. Bot file IDs and
token-bearing URLs are not model-selected targets.

CLI `stickers list|sets|targets|preview|send|reaction --session CHAT_ID` exposes
the same operations. `--saved`, `--set`, `--offset`, `--resource` and
`--message-ref` select the exact scope. Persistent editing uses generic
`control plan --kind telegram.set_sticker_sets` followed by confirmation.

Static WebP is bounded and converted to PNG. TGS/WebM retain their original
sendable resource while vision sees only an available thumbnail. Without
vision the model gets accurate metadata, not an invented image/animation
description. Pack sharing sends its addstickers link, not every sticker.
There is no installed-pack discovery or background indexing.

Identified reactions replace the prior person's fact. Anonymous updates store
absolute counts without inventing a person. Neither starts Runs or changes
relationships; platform permissions determine which events are received.
Custom/paid reactions may be recorded as received counts but are unsupported
outgoing choices.

See [reply delivery](REPLY_DELIVERY.md) for ordering, cancellation, UNKNOWN and
optional one-time follow-ups, and [experience summary](EXPERIENCE_SUMMARY.md)
for the optional `/analyze` source/draft flow. These work independently of
AffectWeave; character expression policy remains that extension's job.

## Preparation and protocol revision 4

Core and `freeagent-channel` must be updated together. The authenticated connection registers its v4 action and format declaration before accepting input or claiming delivery. Unsupported actions, topics and buttons do not acquire permission through the declaration. Lark declares text, files and its existing buttons; QQ declares text only. Telegram formatting, topics, stickers and reactions are owned by the platform adapter and its host-side integration. The model/tool loop uses the shared TaskService.

Text preparation is pure local conversion. Its result is checked against the original source hash, target/connection and finite bounds before Core freezes the whole group. A lost preparation receipt may be recomputed for that same input. Sending uses only frozen parts; its uncertain result is UNKNOWN and is not automatically resent. Cancellation during preparation prevents a late result from reviving the reply. Generated output, preparation and confirmed delivery are separate states.

A confirmed Telegram rate rejection with `retry_after` delays new delivery to that Bot/chat, including other topics in the same group, without delaying unrelated chats. The outbox stores the deadline across restarts. If it extends past the original authorization, that delivery stops instead of sending early.

For Telegram ingress, only a definitive receipt advances an update submitted to the Owner. A malformed route that was rejected before execution gets a durable, redacted refusal record. Network errors or unconfirmed receipts keep the cursor in place and back off. The connection's reception diagnostics separate an online transport from the age and retry count of the current waiting update; a quiet Bot without a waiting update is not stalled.

The default Core dependency check is `python scripts/check-core-boundaries.py`. No configured channel means no platform connection or optional adapter process. `/analyze` is a Core source-analysis command: use an installed, enabled method explicitly authorized to this space; the transport owns no extra summary workflow.
