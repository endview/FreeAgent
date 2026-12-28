# FreeAgent v9.2.0-dev.6 · 原生安装与 Web 访问

Debian 12 AMD64 服务器首次安装，在终端运行：

```sh
curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.6/install.sh | sudo sh
```

- 连按两次回车，启用本机密码工作台，不开放公网。初始管理员为 admin，随机密码只显示一次。
- 已有 Nginx 或 NPM 反代请继续使用受限 Unix socket。独立 HTTPS 直连为可选预览功能，需要 Caddy 和可信证书；不修改防火墙。
- 新增本机和网络入口的独立权限及登录策略。修复只读发行目录导致的首次初始化失败，支持同版本重试、离线包和受保护的环境配置。
- 已有服务请先备份并核对当前任务，使用完整包内的服务器安装器升级。不要直接将 Owner 端口作为公网反代上游。

[服务器部署](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.6/docs/SERVER_DEPLOYMENT.md) · [公网访问](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.6/docs/PUBLIC_WEB.md)
