# FreeAgent v9.2.0-dev.9 · 权限、讨论室与 Core 审批

- **空间权限**：Core 默认模式现在是执行上限，空间可选择「继承 Core」。Web 任务取 Core、空间、当前入口三者中的最低权限。原发起人和本轮限制仍有效。
- **完全访问**：在聊天框选择完全访问，管理员核对受影响的空间和入口后可一次确认。提高 Core 上限可能同时提高其他空间的实际权限。已有任务不会自动提权。
- **讨论室**：首次进入可从 Web 接入 Codex CLI、Claude Code 和 Antigravity。首次加入自动准备协作连接；助手仍需安装、登录和授权，资料按次选择。已关闭 Web 访问的房间不会自动开放。
- **多 Core**：默认 Core 的管理员可从 Web 提交并批准自己的创建请求，以及可见命名实例的启停请求。创建后实例保持停止，不复制凭据。已明确关闭的主机管理策略不变。

升级前请备份，并核对 Core 上限。升级不重写旧空间选项；此前高于 Core 上限的空间，后续任务将按上限执行。敏感操作仍可能要求在网页重新验密。

新装 Debian 12 AMD64：

```sh
curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.9/install.sh | sudo sh
```

已有实例请使用发行包内安装器升级，参见[部署说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.9/docs/SERVER_DEPLOYMENT.md)和[公网 Web](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.9/docs/PUBLIC_WEB.md)。本版为预发行。隔离测试不包含真实第三方订阅登录、计费调用或 Telegram 投递。
