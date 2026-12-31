# FreeAgent v9.2.0-dev.17 · 飞书接入与设置页优化

- 飞书与 Lark：选择站点，填写 App ID 和 App Secret 即可接入企业自建应用。首次收到有效事件后记住租户，保留原有显式租户配置。未开启机器人能力时单独提示。
- 渠道：异常账号排在前面，支持按状态筛选和搜索，展开账号后查看会话、最近收发及诊断。
- 设置：模型与 Key、Skill、扩展、MCP、空间、Memory 和后台命令支持长列表搜索与筛选。联网搜索连接、跟进规则及附件可展开查看全部。
- 布局：统一数据库、诊断和空间管理的内容边界，优化窄屏布局。讨论室协作面板、成员弹窗和成员卡片沿用原版。

**升级提示**：从 dev.16 升级无需迁移数据库。飞书需在开放平台启用机器人、订阅接收消息事件并发布应用。已有连接不需要重复添加。

[渠道指南](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.17/docs/CHANNELS.md) · [部署与升级](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.17/docs/SERVER_DEPLOYMENT.md) · [版本差异](https://github.com/endview/FreeAgent/compare/v9.2.0-dev.16...v9.2.0-dev.17)

Windows 和 Linux x64 便携包未签名，下载后请核对 SHA256SUMS.txt。
