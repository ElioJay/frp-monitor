# frp-monitor

一个轻量的 frp 连接监控服务：定时采集 frps Admin API，**按 host 展示**在线/离线代理，记录上下线历史，并在掉线/恢复时**告警**（钉钉/企业微信/邮件）。单个 Go 二进制，内嵌 Web 看板，跨平台（Linux/Windows）。

## 功能

- 采集 frps 0.37.1 Admin API，按 **host（客户端机器）卡片**展示在线/离线、流量、连接数
- 上下线判定（纯函数）+ **去抖/冷却**告警，frps 异常合并为一条
- 历史事件与 **24h 在线率**
- **业务标签**（负责人/用途/备注）与 host 手工映射
- Web 登录（**bcrypt** + session cookie）
- **SQLite** 存储（纯 Go，无 CGO），交叉编译 Linux/Windows
- **系统服务**托管（install/start/stop，kardianos/service）

## 快速开始

1. 准备 frps（开启 dashboard，详见 [docs/DEPLOY.md](docs/DEPLOY.md)）
2. 复制配置：`cp config.example.yaml config.yaml`，按需填写
3. 生成登录密码哈希：`./frp-monitor passwd 你的密码`，填入 `config.yaml` 的 `web.users[].password_hash`
4. 运行：`./frp-monitor -config config.yaml`，浏览器访问 `http://<ip>:8080`

## 构建

- 本机：`go build ./cmd/frp-monitor`
- 交叉编译：`./build.ps1`（Windows）或 `./build.sh`（Linux/macOS）→ 产物在 `dist/`

## 子命令

- `passwd <明文>`：生成 bcrypt 密码哈希
- `install` / `uninstall` / `start` / `stop` / `restart`：系统服务管理（需管理员/root）

## 项目结构

```
cmd/frp-monitor       入口、服务封装、子命令
internal/
  model               共享数据类型
  config              配置加载（frps/web/alert）
  collector           采集 frps Admin API
  detector            上下线判定（纯函数）
  store               SQLite 存储与查询
  alerter             告警渠道 + 去抖引擎
  web                 REST API + 登录 + 内嵌前端
```

部署细节见 [docs/DEPLOY.md](docs/DEPLOY.md)。
