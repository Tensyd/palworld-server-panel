# Palworld Server Panel

[简体中文](README.md) · [English](README_EN.md)

[![Release](https://img.shields.io/badge/release-v4.0.0-blue.svg)](https://github.com/Tensyd/palworld-server-panel/releases/tag/v4.0.0)
[![CI](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml/badge.svg)](https://github.com/Tensyd/palworld-server-panel/actions/workflows/ci.yml)
[![Docker Compose](https://img.shields.io/badge/deploy-Docker%20Compose-2496ED.svg)](docs/DOCKER.md)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](go.mod)
[![Rust](https://img.shields.io/badge/Rust-1.89%2B-B7410E.svg)](native/Cargo.toml)
[![License MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

在浏览器里管理《幻兽帕鲁》Linux 专用服务器。从首次下载游戏到备份世界、调整倍率、部署 MOD 和更新服务端，都可以在同一个面板中完成。

**4.0.0** 使用 Go 运行面板和维护任务，使用 Rust 校验存档与 MOD。网页直接打包进程序，运行时无需 Python、Gunicorn 或 Node.js。

[4.0 发布说明](docs/releases/v4.0.0.md) · [从 3.0 升级](docs/GO_RUST.md) · [配置键速查](docs/CONFIGURATION.md) · [下载 Linux x86-64 安装包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz)

> [!IMPORTANT]
> 面板没有内置登录。请通过本机、SSH 隧道、受信任的私网或带身份验证的反向代理访问。首次部署前设置独立的 `RCON_PASSWORD`。升级现有服务器前请先停服备份，保留原环境文件和数据目录。

![深色仪表盘，展示运行状态、人数、资源趋势和当前世界](docs/screenshots/dashboard.png)

[手机布局](docs/screenshots/mobile.png) · [安装向导](docs/screenshots/installer.png) · [更新管理](docs/screenshots/updates.png)

## 选择安装方式

| 使用场景 | 下载与文档 |
| --- | --- |
| 首次部署，使用 Docker Compose | [4.0 源码包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-source.tar.gz) · [Docker 部署](docs/DOCKER.md) |
| Ubuntu / Debian x86-64，由 systemd 管理 | [预编译安装包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz) · [SHA-256 校验文件](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/SHA256SUMS) · [安装步骤](docs/SYSTEMD.md) |
| 已经运行 3.0 | [迁移与回退](docs/GO_RUST.md) · [常见问题](docs/FAQ.md) |

### Docker Compose 快速开始

首次部署时检出固定版本。已有实例请保留原来的 `.env`。

```bash
git clone --depth 1 --branch v4.0.0 https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

编辑 `.env`，替换 `RCON_PASSWORD` 示例值。模板默认将 RCON 端口发布到宿主机。只有面板使用 RCON 时，可删除 `docker-compose.yml` 中 `palworld.ports` 下的 `RCON_PORT` 映射，保留容器内的 RCON 配置。

```bash
docker compose config --quiet
docker compose up -d --build
docker compose logs -f palworld
```

首次启动会通过 SteamCMD 下载服务端。按 `Ctrl+C` 退出日志跟踪，容器会继续运行。在宿主机打开 [http://127.0.0.1:8080](http://127.0.0.1:8080)。游戏默认端口为 `8211/udp`，查询端口为 `27015/udp`。

```bash
docker compose ps
docker compose exec -T panel panel --version
docker compose exec -T panel panel-files --version
docker compose logs --tail=80 panel
```

### 原生安装

在 [GitHub Release](https://github.com/Tensyd/palworld-server-panel/releases/tag/v4.0.0) 下载 Linux 安装包与 `SHA256SUMS`，按[校验与安装说明](docs/SYSTEMD.md)解压。进入含有 `bin/` 和 `install.sh` 的目录，先安装面板，再从安装向导下载游戏。

```bash
sudo env PANEL_BIND=127.0.0.1 INSTALL_PALWORLD=false bash install.sh
sudo systemctl status palworld-panel.service
```

原生安装会创建或刷新系统服务和定时器。省略 `INSTALL_PALWORLD=false` 会同时安装或校验游戏。运行中的游戏应先正常停服。

## 日常管理

| 页面 | 可以完成的操作 |
| --- | --- |
| 仪表盘、在线玩家 | 启停服务器，查看游戏版本、人数、世界 ID、主机负载和 CPU、内存、磁盘趋势 |
| 服务器配置 | 按中文名、分组或 INI 键搜索，勾选跨平台范围，核对差异后保存或重启 |
| 存档管理 | 备份当前世界、导入 ZIP、新建和切换存档槽。切换后恢复原来的开停服状态 |
| MOD 管理 | 导入 PAK 和 ZIP，暂存启用、替换与停用操作，确认后统一部署。支持废纸篓恢复和符合条件的 Workshop 服务端 PAK 提取 |
| 实时日志、RCON、操作记录 | 跟踪日志，执行命令，查阅启停、配置、存档和维护记录 |
| 更新管理、安装向导 | 比较 Steam 清单，后台更新或修复安装，查看进度和失败原因 |

| [服务器配置](docs/CONFIGURATION.md) | [存档管理](docs/FAQ.md) |
| --- | --- |
| ![配置搜索与修改](docs/screenshots/config.png) | ![世界备份和存档槽](docs/screenshots/saves.png) |

桌面使用分组侧栏，手机使用底部导航。右上角可选浅色、深色、跟随系统或降低透明度。动效遵循系统的减少动态效果设置。

### 游戏更新与面板升级

- **游戏服务端** 在“更新管理”中检查和应用更新。Docker 由用户触发。systemd 定时器每 30 分钟检查一次，默认只检查，设置 `AUTO_UPDATE_ENABLED=true` 后才会自动应用。更新前面板会停服并备份现有世界，结束后恢复原运行状态。
- **面板** 通过新版源码重建两个容器，或使用新版原生安装包。升级 3.0 时请保留游戏、SteamCMD、面板数据和部署参数。详见[迁移指南](docs/GO_RUST.md)。
- **版本识别** 仪表盘显示游戏版本。运行 `panel --version` 和 `panel-files --version` 可以核对两个面板程序的版本。

### RCON 快捷指令

`Info`、`ShowPlayers` 和 `Save` 可直接执行。`Broadcast`、`KickPlayer`、`BanPlayer`、`UnBanPlayer` 和 `Shutdown` 会先要求填写参数并确认。玩家 ID 支持 17 位 SteamID 或带平台前缀的 ID。广播和关服公告使用可打印的 ASCII 字符。

`Shutdown` 默认为 60 秒，填 0 会立即关服。Docker 的自动重启策略可能再次启动游戏，要保持停服请用面板的 **停止**。

## 数据与开发

Docker 默认将游戏与世界保存在 `data/palworld/`，SteamCMD 保存在 `data/steamcmd/`，配置备份、存档槽、MOD 库与审计记录保存在 `data/panel/`。迁移时一起备份 `.env`、自定义 Compose 文件和这三个目录。

源码构建需要 Go 1.25+、Rust 1.89+、Cargo、Make 和系统链接器。完整检查还要安装 rustfmt、Clippy 和 C 编译器。在 Linux 仓库根目录运行以下命令。

```bash
make check test build
./bin/panel --version
./bin/panel-files --version
```

[开发与迁移](docs/GO_RUST.md) · [MOD 管理](docs/MODS.md) · [安全说明](docs/SECURITY.md) · [路线图](ROADMAP.md) · [MIT 许可证](LICENSE)

## 版本记录

[v4.0.0](docs/releases/v4.0.0.md) · [v3.0.0](docs/releases/v3.0.0.md) · [v2.0.1](docs/releases/v2.0.1.md) · [v2.0.0](docs/releases/v2.0.0.md) · [v0.1.0-beta](docs/releases/v0.1.0-beta.md)
