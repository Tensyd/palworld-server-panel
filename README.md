# Palworld Server Panel

[简体中文](README.md) | [English](README_EN.md)

[![CI](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml/badge.svg)](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ED.svg)](docs/DOCKER.md)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](go.mod)
[![Rust](https://img.shields.io/badge/Rust-1.89%2B-B7410E.svg)](native/Cargo.toml)
[![Release](https://img.shields.io/badge/release-v3.0.0-blue.svg)](docs/releases/v3.0.0.md)

一个面向 Palworld Dedicated Server 的现代 Web 管理面板。主打 **自动化、省心运维、液态玻璃界面**。支持 Docker Compose 一键部署、服务器安装向导、存档管理、配置编辑、RCON、日志、机器状态、手动更新、操作审计和 PAK MOD 管理，适合个人服务器、朋友服和内网运维。

> 当前项目默认不带登录系统，请放在内网、Tailscale、ZeroTier 或可信反代后使用。

本分支是基于 v3.0.0 的 Go 与 Rust 重构版，沿用原有页面、数据目录和接口。升级已有服务器前，请先阅读[迁移与回退说明](docs/GO_RUST.md)。

## 为什么选它

- **部署省心**：推荐 Docker Compose 一键启动，也保留 Ubuntu/Debian 原生 systemd 安装器。
- **安装省心**：内置安装向导，可检查环境、安装/修复 Palworld、SteamCMD、systemd 服务和权限。
- **更新省心**：支持手动检测版本、后台触发更新、损坏 manifest 自动修复和中断续传，更新日志和状态直接在面板里看。
- **存档省心**：支持备份、上传 zip 导入、创建新世界、切换存档、删除存档。
- **MOD 管理**支持上传独立 PAK 或多 PAK ZIP，登记启用、禁用或替换文件，确认后后台部署。废纸篓支持恢复。
- **服务器配置**支持按中文名称或英文键搜索，勾选跨平台连接范围，查看部署接管的项目。保存前可核对差异，面板只提交改过的字段。
- **液态玻璃界面**提供分组侧栏和手机底部导航。点击资源卡可切换 CPU、内存和磁盘趋势，也能查看系统负载。右上角可切换浅色、深色、跟随系统或降低透明度。动画遵循系统的减少动态效果设置。
- **功能够完整**：状态、在线玩家、日志、配置、RCON、存档、更新、审计、机器监控都在一个页面里。
- **运维可追踪**：操作记录会写入审计日志，方便回看谁做了什么。
- **原生构建**使用 Go 提供管理接口、更新任务和静态页面，Rust 按需校验存档和 MOD。网页使用原生 CSS 和 JavaScript。

## 界面预览

![Dashboard](docs/screenshots/dashboard.png)

[查看手机布局](docs/screenshots/mobile.png)

| 可视化配置 | 存档管理 |
| --- | --- |
| ![Config](docs/screenshots/config.png) | ![Save slots](docs/screenshots/saves.png) |

| 手动更新 | 安装向导 |
| --- | --- |
| ![Update manager](docs/screenshots/updates.png) | ![Installer](docs/screenshots/installer.png) |

## 省心自动化

- **首次部署自动化**：Docker 模式首次启动会自动安装 SteamCMD 和 Palworld Dedicated Server。
- **环境检查自动化**：安装向导会检查 apt、systemd、Rust 文件处理程序、curl、tar、SteamCMD、Palworld、环境变量和服务状态。
- **配置操作自动化**：保存配置前显示字段差异，保存并重启会展示“保存配置 -> 重启服务 -> 等待恢复 -> 刷新状态”。
- **存档操作自动化**：切换前会停服并备份。切换成功后恢复原来的开停服状态，中断后可按事务记录恢复。
- **MOD 部署自动化**在应用 PAK 变更时备份当前世界，按原状态恢复游戏服务。部署失败时尝试恢复上次部署的文件。
- **更新流程自动化**：手动检测 manifest，确认后后台执行更新流程；SteamCMD 使用 TCP 模式，遇到损坏 manifest 会保留备份并重新获取，容器异常重启后可自动续传。
- **运维审计自动化**：启动、停止、重启、配置保存、RCON、存档操作都会进入操作记录。

## 核心功能

| 分类 | 功能 |
| --- | --- |
| 服务器控制 | 启动、停止、重启、运行状态、在线玩家 |
| 配置管理 | 可视化修改 `PalWorldSettings.ini`、差异确认、保存并重启 |
| 存档管理 | 备份、上传 zip 导入、创建新档、切换、删除 |
| MOD 管理 | 导入 PAK 或 ZIP，启用、禁用和替换文件，后台部署与恢复，废纸篓，Workshop 服务端 PAK 提取与归档 |
| 日志与 RCON | 实时日志、手动发送命令、8 条 RCON 快捷指令 |
| 机器状态 | CPU、内存、磁盘、负载、运行时间、迷你趋势图 |
| 更新管理 | 手动检测更新、手动触发后台更新 |
| 安装向导 | 环境检查、Palworld 安装、SteamCMD 检查、权限/服务修复 |
| 操作审计 | 记录启动/停止/重启、配置保存、RCON、存档操作 |
| 部署方式 | Docker Compose 推荐部署，systemd 原生部署保留 |

## 推荐部署：Docker Compose

适合大多数开源用户。

```bash
git clone https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

首次启动前，在 `.env` 中设置独立的 RCON 密码。

```env
RCON_PASSWORD=change-this-password
```

启动：

```bash
docker compose up -d --build
```

面板默认只监听宿主机 `127.0.0.1:8080`，请通过同机 Nginx/Caddy 反向代理、SSH 隧道或 Tailscale Funnel/Serve 访问。例如同机 Nginx：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

首次启动时，`palworld` 容器会自动安装 SteamCMD 和 Palworld Dedicated Server，耗时取决于网络和磁盘速度。

更多说明见 [Docker 部署文档](docs/DOCKER.md)。

## 原生 Ubuntu/Debian 部署

原生安装包可直接解压后运行下方最后一条命令。源码安装需要 Docker BuildKit，或 Go 1.25+、Rust 1.89+、Cargo、Make 和系统链接器。

```bash
git clone https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
sudo bash install.sh
```

详情见 [systemd 部署文档](docs/SYSTEMD.md)。在 Linux 源码目录运行 `make check test build` 可以检查代码、执行测试并生成 `bin/panel` 和 `bin/panel-files`。

## RCON 快捷指令

在 **RCON 控制台** 可以手动输入命令，也可以使用以下快捷指令。

- **一键执行**包括 `Info`（服务器信息）、`ShowPlayers`（在线玩家）和 `Save`（保存世界）。
- **填写后确认**包括 `Broadcast`（广播）、`KickPlayer`（踢出）、`BanPlayer`（封禁）、`UnBanPlayer`（解封）和 `Shutdown`（定时关服）。踢出、封禁和解封接受 `ShowPlayers` 返回的 17 位 SteamID，面板会自动加上 `steam_`。带平台前缀的玩家 ID 可直接填写。
- 广播和关服公告支持可打印的 ASCII 字符，例如 `Maintenance_in_5_minutes`。定时关服默认 60 秒，填 0 会立即关服。Docker 启用了自动重启策略时，游戏进程退出后容器会重新启动。要让服务器保持停止，请用面板的 **停止**。

## 自动更新

原生 systemd 部署有两个更新入口，别混用：

```bash
# 定时检测（每 30 分钟），是否真正执行更新由 AUTO_UPDATE_ENABLED 决定
systemctl status palworld-panel-update.timer
journalctl -u palworld-panel-auto-update.service -n 100

# 面板上点“立即后台更新”走这个单元，不受 AUTO_UPDATE_ENABLED 限制
systemctl status palworld-panel-update.service
```

开启自动应用（默认关闭）：

```bash
sudo sed -i 's/^AUTO_UPDATE_ENABLED=.*/AUTO_UPDATE_ENABLED=true/' /etc/palworld-panel.env
sudo systemctl restart palworld-panel.service
```

关闭时定时器仍会每 30 分钟检测一次版本，面板照常显示“发现新版本”，只是不会自动停服更新。

完整流程：检测 → 广播倒计时 → RCON 保存 → 停服 → 备份存档 → SteamCMD → 修复权限 → 启动 → 复核 manifest。SteamCMD 固定 `-tcp`，默认重试 3 次、单次上限 30 分钟，遇到 `Access Denied` 或 `StateFlags=6` 会自动把旧 `appmanifest` 改名重建，避免“永远更新失败”的死循环。

可调参数（写进 `/etc/palworld-panel.env`）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `AUTO_UPDATE_ENABLED` | `false` | 定时任务是否自动应用更新 |
| `AUTO_UPDATE_WARN_MINUTES` | `10` | 有人在线的广播倒计时分钟数 |
| `STEAMCMD_RETRIES` | `3` | SteamCMD 重试次数 |
| `STEAMCMD_ATTEMPT_TIMEOUT` | `1800` | 单次 SteamCMD 超时（秒） |
| `STEAMCMD_TCP` | `true` | 强制 SteamCMD 走 TCP |
| `RCON_SAVE_REQUIRED` | `false` | RCON 保存失败是否中断更新 |
| `STEAM_MANIFEST_URL` | `https://api.steamcmd.net/v1/info/{app}` | 版本检测接口，可换镜像 |

排查顺序：先看 `journalctl -u palworld-panel-auto-update.service -n 200`，再翻 `/home/demo/palworld-panel/update.log` 里的 `steamcmd:` 行，那里有每次尝试的原始输出。

## 数据目录

Docker 模式默认使用：

```text
data/palworld  # Palworld 服务端、配置、存档
data/steamcmd  # SteamCMD
data/panel     # 面板日志、审计、存档槽、状态文件
```

MOD 相关数据也会保存在持久化目录里：

```text
data/palworld/Pal/Content/Paks/~mods  # 已部署 PAK/SIG
data/panel/mod-library                # MOD 库、部署任务和废纸篓记录
```

原生模式默认使用：

```text
/home/demo/palworld
/home/demo/steamcmd
/home/demo/palworld-panel
/etc/palworld-panel.env
```

## 常用命令

Docker：

```bash
docker compose ps
docker compose logs -f palworld
docker compose logs -f panel
docker compose restart palworld
docker compose down
```

原生 systemd：

```bash
systemctl status palworld-panel.service
systemctl status palworld.service
journalctl -u palworld-panel.service -f
journalctl -u palworld.service -f
```

## 安全说明

- 面板不自带登录，请只放在可信网络内。
- Docker 模式会挂载 `/var/run/docker.sock`，面板只控制 `.env` 中指定的 Palworld 容器。
- 原生模式使用受限 sudoers，只允许固定的 systemd、journalctl 和必要 chown 操作。
- 不要把 `.env`、`/etc/palworld-panel.env`、存档目录和审计日志提交到公开仓库。

更多见 [安全说明](docs/SECURITY.md)。

## 适合谁使用

- 想给朋友服、家庭服、内网服搭一个好看面板。
- 希望少写命令，通过网页完成启动、停止、重启、配置、存档和更新。
- 希望用 Docker Compose 快速部署，也希望保留原生 systemd 部署选择。
- 已经有 Tailscale、ZeroTier、内网或可信反代作为访问边界。

如果你要把面板直接暴露到公网，请先自行加登录、访问控制或反向代理鉴权。

## 文档入口

- [Docker 部署](docs/DOCKER.md)
- [Ubuntu/Debian 原生部署](docs/SYSTEMD.md)
- [MOD 管理](docs/MODS.md)
- [常见问题](docs/FAQ.md)
- [安全说明](docs/SECURITY.md)
- [Roadmap](ROADMAP.md)
- [v3.0.0 发布说明](docs/releases/v3.0.0.md)
- [v2.0.1 发布说明](docs/releases/v2.0.1.md)
- [v2.0.0 发布说明](docs/releases/v2.0.0.md)
- [v0.1.0-beta 发布说明](docs/releases/v0.1.0-beta.md)

## 版本状态

- systemd 模式已在真实服务器验证。
- Docker Compose 是推荐部署方式，当前版本为 v3.0.0，建议首次部署或升级后先观察 `palworld` 容器日志，确认服务端下载和启动完成。
- Linux 服务端可部署兼容的 PAK。具备独立服务端 PAK 规则的 Workshop 包可提取部署，其余按兼容性归档。使用前请核对 MOD 的适配版本与客户端要求。[MOD 管理指南](docs/MODS.md)
- 面板默认不包含登录系统，适合自用、内网、Tailscale、ZeroTier 或可信反代环境。
- 欢迎通过 Issue 反馈 Docker 部署、systemd 安装、存档管理、配置编辑或 UI 体验问题。

## License

MIT
