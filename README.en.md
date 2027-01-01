<a name="top"></a>

<h1 align="center"><img src="docs/showcase/mark.svg" width="36" alt=""> FreeAgent</h1>

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.zh-TW.md">繁體中文</a></p>

<p align="center"><strong>Read files, research a topic and write a report in one conversation. Get a second opinion with two independent reviewers.</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.2.0-dev.19"><img src="docs/showcase/preview.svg" alt="FreeAgent v9.2.0-dev.19"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center"><a href="#start">Start</a> · <a href="#members">Two reviewers</a> · <a href="#cores">Multiple Cores</a> · <a href="#download">Downloads</a></p>

<p align="center"><img src="docs/showcase/workbench.png" alt="Workbench example: compare two builds, inspect tool calls and retrieve the Markdown report."></p>
<p align="center"><em>Workbench example: compare two builds, inspect tool calls and retrieve the Markdown report.</em></p>

<a name="start"></a>

## Your first task

Start with the default assistant. The portable package includes a web interface and PostgreSQL. Connect your own model to get started.

1. <strong>Launch.</strong> Extract the full archive. On Windows, open `FreeAgent.exe`. On Linux, as a non-root user, run `./FreeAgent`.
2. <strong>Connect a model.</strong> In the conversation, open model setup, enter your endpoint and key, select a model, then save and use it.
3. <strong>Try a file task.</strong> Place two sample reports without sensitive information in `workspace/` and send:

```text
Compare report-A.md and report-B.md. Cite the changed lines. Preview the result and wait for my approval before writing review.md.
```

> The initial local space asks before writes. A remote provider may receive task content. Web search requires model support or a configured search service.

<a name="members"></a>

## One Core, two reviewers

Trusted local entry. Each Agent can have its own role, model and conversations while sharing one Core. No separate database or restart is needed.

Open the local member panel from the default assistant. Create a software engineer to review logic and a test engineer to look for gaps. Enable multi-Agent collaboration, select both and provide the same material.

<p align="center"><img src="docs/showcase/members.png" alt="Local members · Interface, cropped with example display names."></p>
<p align="center"><em>Local members · Interface, cropped with example display names.</em></p>

```text
Rule: Shipping is free for orders of 100 or more.
Implementation: Shipping is free when the total exceeds 100.
Tests: 99 pays shipping; 101 ships free.
```

Confirm the read-only review. Here is what to look for. Once complete, select the summary action.

| Member | What to look for |
| --- | --- |
| Software engineer | An order of exactly 100 should ship free, but the implementation charges for it. |
| Test engineer | Add a test at exactly 100 and assert that shipping is zero. |

<details>
<summary>Assign two readers in one sentence</summary>

With the two members named as shown in the screenshot, enable collaboration and try this supported Chinese prompt in the default local conversation:

```text
让代码工程师查逻辑，让测试工程师看测试
```

Auto-routing supports explicit two-person, read-only prompts. A blank member directory disables file tools. Set a permitted workspace subdirectory for file tasks.

</details>

<a name="arch"></a>

## How a Core works

An Agent is a working member. A Core is the environment it runs in. One Core is enough for two reviewers. Connect another Core when you need a separate environment to check its own files.

<p align="center"><img src="docs/showcase/architecture.en.svg" alt="Members use their own permissions. Review exported material before cross-Core delegation."></p>
<p align="center"><em>Members use their own permissions. Review exported material before cross-Core delegation.</em></p>

<details>
<summary>Who can manage another Core?</summary>

On the same machine, the destination must authorize the source first. A local conversation with Full access can then preview and confirm a default model change. The preferred Core is a browser preference, not a privilege.

</details>

<a name="cores"></a>

## Work with multiple Cores

Use a discussion room for a shared review. Give a performance report to the room, then invite an analyst to check the numbers and a reviewer to assess release risks.

<p align="center"><img src="docs/showcase/discussion.png" alt="Multi-Core discussion · One report, two perspectives"></p>
<p align="center"><em>Multi-Core discussion · One report, two perspectives</em></p>

<strong>A mention invites a reply, not a private audience.</strong> Everyone in the room can see the messages and shared material. For separate reviews, delegate from a trusted local chat, review the material per recipient and collect results in the original chat.

<details>
<summary>Local rooms and cross-Core delegation</summary>

A local discussion stays within one Core. Without a default responder, unaddressed posts are saved without requesting a reply. Room replies do not inherit personal file tools. Cross-Core delegation needs pairing and acceptance. Receiving results does not trigger another model call. Local member management and model delegation are unavailable from public web and chat channels.

</details>

<a name="download"></a>

## Downloads and upgrades

[Windows x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.19/FreeAgent-v9.2.0-dev.19-windows-amd64-portable.zip) · [Linux x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.19/FreeAgent-v9.2.0-dev.19-linux-amd64-portable.tar.gz) · [Source](https://github.com/endview/FreeAgent/tree/v9.2.0-dev.19) · [Releases](https://github.com/endview/FreeAgent/releases)

Verify unsigned packages against `SHA256SUMS.txt`.

<details>
<summary>Linux launch and upgrades</summary>

```sh
./FreeAgent
```

Run as a non-root user in the extracted folder. Let tasks finish and verify a backup before upgrading. Roll back with a compatible pre-upgrade copy.

</details>

<a name="docs"></a>

## Guides and references

| Topic | Guides |
| --- | --- |
| Models and files | [Configuration](docs/CONFIGURATION.md) · [Attachments](docs/ATTACHMENTS.md) · [Search](docs/WEB_SEARCH.md) |
| Teams | [Multi-Core guide](docs/MULTI_CORE_GUIDE.zh-CN.md) · [Channels](docs/CHANNELS.md) |
| Deployment | [Server](docs/SERVER_DEPLOYMENT.md) · [Public Web](docs/PUBLIC_WEB.md) · [Backup](docs/POSTGRESQL.md) |
| Extensions | [Automation](docs/AUTOMATION_EXTENSIONS.md) · [Development](docs/EXTENSION_DEVELOPMENT_GUIDE.md) |

---

[Contribute](CONTRIBUTING.md) · [Security](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [Notices](THIRD_PARTY_NOTICES.md) · [Back to top](#top)
