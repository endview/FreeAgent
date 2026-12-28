# FreeAgent v9.2.0-dev.5

开发预发行版。这次更新简化了 Debian 服务器首次安装和登录。

## 首次安装

在 Linux amd64 的干净解压目录，使用有管理权限的交互终端：

```sh
sudo python3 deploy/install-server.py --package "$PWD" --check
sudo python3 deploy/install-server.py --package "$PWD" --start
```

- 只询问一次是否开启 WebUI。回车默认开启，自动创建管理员 `admin`，终端仅显示一次随机初始密码。
- 使用安装器给出的 SSH 端口转发命令，再访问 `http://127.0.0.1:8765/`。默认不开放公网。密码登录沿用受限工作台，本机管理仍可用私有启动链接。
- 输入 N 关闭网页并保留后台服务和 CLI。无人值守可指定 `--no-webui` 或 `--webui --admin-password-file /root/freeagent.initial`，密码文件必须是新文件。

## 升级

升级默认沿用原入口，不重置已有管理员密码。忘记密码可在服务器上运行 `sudo freeagent admin reset-password`。从 v9.2.0-dev.4 升级无需迁移数据库；不要以卸载代替常规升级。

[服务器安装与升级](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.5/docs/SERVER_DEPLOYMENT.md) · [公网 HTTPS 配置](https://github.com/endview/FreeAgent/blob/v9.2.0-dev.5/docs/PUBLIC_WEB.md)
