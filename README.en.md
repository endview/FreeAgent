<h1 align="center">FreeAgent</h1>

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.zh-TW.md">繁體中文</a></p>

<p align="center"><strong>A local AI workbench for file tasks, research and reports. Review changes before they reach your workspace.</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10"><img src="docs/showcase/preview.svg" alt="Preview v9.1.0-dev.10"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-windows-amd64-portable.zip">Windows x64</a> ·
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz">Linux x64</a> ·
  <a href="https://github.com/endview/FreeAgent/tree/v9.1.0-dev.10" title="Source for this preview">Source</a> ·
  <a href="docs/README.md" title="Guide in Chinese">Guide</a>
</p>

![FreeAgent compares two performance reports, with tool calls, timing and context usage alongside the conversation](docs/showcase/workbench.png)

*Sample workspace: compare two mobile builds, inspect the tools used and open the resulting Markdown report.*

## Run your first task

The portable packages include the web interface and PostgreSQL. You don't need Go, Node.js or a database server. **Bring a model connection.** Start with one Core; messaging channels and collaboration are optional.

1. **Launch.** On Windows, extract the whole ZIP and open `FreeAgent.exe`. On Linux, use the commands below as a non-root user. Open the printed local URL in your browser and keep it private: it contains an access key.
2. **Connect a model.** In Chat, choose **Configure model**. Enter your provider URL and key, test the connection and select a model, or enter a model ID. Save and use the model.
3. **Try a file task.** Place a non-sensitive `notes.md` in the package's `workspace/` folder and send:

> Read notes.md. Separate decisions from open questions, quoting the line that supports each item. Show me the draft and wait for approval before writing review.md.

On first launch, the built-in local space can read workspace files and asks before writing (`Ask`). Spaces you add start with tools disabled (`None`). If you connect a remote model, it may receive content needed for the task.

For an always-on Debian server, use the [native one-command installer](docs/SERVER_DEPLOYMENT.md). It enables WebUI by default, creates the administrator and starts the service on boot.

<details>
<summary>Linux commands and upgrade notes</summary>

```sh
tar -xzf FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz
cd FreeAgent-v9.1.0-dev.10-linux-amd64-portable
./FreeAgent
```

This is an unsigned prerelease. Verify your download against `SHA256SUMS.txt` on the [release page](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10). Before upgrading, back up your data. Extract into a new folder, point the new Core at your existing data directory and update the channel binary with it. The default branch may differ from the preview.

</details>

## Work with multiple Cores

Ask one Core to check the numbers and another to assess release risk. Pick both in a discussion room, attach the report and decide whether to allow lookup for this message. **Mentions invite replies. Everyone in the room can see shared messages and materials.** A post without mentions stays in the room without triggering a model call.

![Sample discussion: two Cores review performance and release risk](docs/showcase/discussion.png)

Need just one Core to check files in its own workspace? Delegate from an eligible local conversation, review what will be sent, then confirm. Results return to that conversation. [Multi-Core guide (Chinese)](docs/MULTI_CORE_GUIDE.zh-CN.md)

<details>
<summary>FreeAgent or OpenClaw?</summary>

For a task you want to inspect as it runs, try FreeAgent’s workbench. You can review a file change, follow tool calls, and ask two Cores to compare the same report. If you mainly want to reach an assistant from WhatsApp, Discord, or Slack, start with [OpenClaw’s channel guide](https://docs.openclaw.ai/channels). FreeAgent’s [channel guide](docs/CHANNELS.md) covers Telegram, Feishu and QQ.

</details>

## Guides

| Task | Documentation |
| --- | --- |
| Connect a model and enable web search | [Configuration](docs/CONFIGURATION.md) · [Web search](docs/WEB_SEARCH.md) |
| Work with files and long conversations | [Attachments](docs/ATTACHMENTS.md) · [Memory](docs/MEMORY.md) · [Context](docs/CONTEXT_MANAGEMENT.md) |
| Deploy or connect messaging channels | [Server setup](docs/SERVER_DEPLOYMENT.md) · [Public web](docs/PUBLIC_WEB.md) · [Telegram, Lark and QQ](docs/CHANNELS.md) |
| Add tools and extensions | [Browser and desktop automation](docs/AUTOMATION_EXTENSIONS.md) · [Extensions](docs/EXTENSION_DEVELOPMENT_GUIDE.md) · [Examples](examples/README.md) |
| Back up, troubleshoot or recover | [PostgreSQL](docs/POSTGRESQL.md) · [Diagnostics](docs/DIAGNOSIS_AND_UPDATES.md) · [Recovery](docs/RECOVERY.md) |

<details>
<summary>Resume a conversation in the CLI</summary>

Run these commands from the Windows portable folder. Replace the placeholder with a conversation ID from the first command.

```powershell
.\bin\freeagent.exe sessions --data-dir .\data\Harness-pg-v1
.\bin\freeagent.exe chat --data-dir .\data\Harness-pg-v1 --resume '<conversation-id>'
```

</details>

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md) · [Releases](https://github.com/endview/FreeAgent/releases) · [Previous in-depth guide](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/README.md)
