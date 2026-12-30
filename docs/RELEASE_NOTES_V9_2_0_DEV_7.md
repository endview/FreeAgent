# FreeAgent v9.2.0-dev.7 · Linux 一键安装和 HTTPS 网关修订

首次安装 Debian 12 AMD64 服务器：

```sh
curl -fsSL --proto '=https' --proto-redir '=https' https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.7/install.sh | sudo sh
```

默认回车两次，仅开启本机 WebUI，初始管理员为 admin，随机密码只显示一次。已有反代继续使用受限 Unix socket，无需开放 8443。

- 修复独立 Caddy 服务缺少 HOME 引起的启动失败，使用独立的私有运行目录。
- 升级时避免重复提交未改变的反代配置。保留本机端口、管理员、工作区和 Core 数据。
- 独立直连需要 Caddy、OpenSSL 和可信证书。证书更换后需要重新加载；不自动签发证书或修改防火墙。

已有服务请先备份，再用完整包内的服务器安装器升级。[部署说明](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.7/docs/SERVER_DEPLOYMENT.md) · [公网访问](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.7/docs/PUBLIC_WEB.md)
