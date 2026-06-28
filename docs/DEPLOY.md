# frp-monitor 部署指南

## 1. 配置 frps（开启 Admin API）

在 frps.ini 的 `[common]` 增加（dashboard 只绑本机，监控服务同机访问）：

```ini
[common]
# 保留原有 bind_port=7000 等
dashboard_addr = 127.0.0.1
dashboard_port = 7500
dashboard_user = admin
dashboard_pwd  = <强密码>
token = <强 token>   # 强烈建议，给 frpc 也配同样 token
```

改完重启 frps（现有 frpc 会自动重连，建议空闲时段）。

## 2. 准备 frp-monitor 配置

```bash
cp config.example.yaml config.yaml
```

填写：
- `frps.api_addr / api_user / api_password` 与上面 dashboard 一致
- `web.listen` 监听地址（默认 `0.0.0.0:8080`）
- 生成登录密码哈希：`./frp-monitor passwd 你的密码`，填入 `web.users[].password_hash`
- `alert.channels` 按需开启钉钉/企微/邮件，并设置 `offline_threshold` 与 `cooldown`

## 3. 运行

```bash
./frp-monitor -config /path/to/config.yaml
```

浏览器访问 `http://<服务器IP>:8080`，用配置的账号登录。

## 4. 安装为系统服务

```bash
sudo ./frp-monitor -config /abs/path/config.yaml install
sudo ./frp-monitor -config /abs/path/config.yaml start
```

- Linux 注册为 systemd 服务，Windows 注册为 Windows 服务。
- 停止 / 卸载：`stop` / `uninstall`。
- 建议 `config.yaml` 用**绝对路径**（服务工作目录为配置文件所在目录，相对路径的数据库会落在那里）。

## 5. 交叉编译

- Windows：`./build.ps1`
- Linux/macOS：`./build.sh`
- 产物：`dist/frp-monitor`（linux/amd64）、`dist/frp-monitor.exe`（windows/amd64）

## 6. 安全建议

- frps dashboard 只绑 `127.0.0.1`，不对外暴露。
- Web 端口建议仅内网 / VPN 可达；登录口令用强密码（bcrypt 存储）。
- 真实 `config.yaml` 含密钥，不要入库（已在 `.gitignore` 排除）。
