# Ubuntu / Debian 原生部署 · v4.0.0

预编译包面向 Linux x86-64，适用于具备 systemd、apt 和 Steam 网络连接的 Ubuntu 22.04、24.04 或 Debian 12 主机。Go 面板使用静态链接，Rust 文件处理程序需要 glibc 2.34 或更高版本。可用 `uname -m` 和 `getconf GNU_LIBC_VERSION` 查看当前系统。

安装器会安装运行依赖，创建或刷新服务、sudoers 和更新定时器。已有部署先按[迁移与回退指南](GO_RUST.md)停服备份。请在空目录下载，保留 `install.sh` 和 `bin/` 的相对位置。

## 下载、校验并安装

[Linux x86-64 安装包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz) · [SHA256SUMS](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/SHA256SUMS) · [4.0 发布说明](releases/v4.0.0.md)

以下命令依次下载文件、核对校验值、解压并打印两个程序的版本。校验成功后才会执行安装，这条命令在首次安装时将面板绑定到回环地址，暂不下载游戏。

```bash
base=https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0
pkg=palworld-server-panel-v4.0.0-linux-amd64
curl -fLO "$base/$pkg.tar.gz" &&
curl -fLO "$base/SHA256SUMS" &&
grep -F "  $pkg.tar.gz" SHA256SUMS | sha256sum --check - &&
tar -xzf "$pkg.tar.gz" &&
cd "$pkg" &&
./bin/panel --version &&
./bin/panel-files --version &&
sudo env PANEL_BIND=127.0.0.1 INSTALL_PALWORLD=false bash install.sh
```

确认两个版本号均为 `4.0.0`，检查服务状态。

```bash
sudo systemctl status palworld-panel.service
/usr/local/lib/palworld-panel/panel --version
/usr/local/lib/palworld-panel/panel-files --version
```

默认打开 [http://127.0.0.1:8080](http://127.0.0.1:8080)。远程主机可使用 SSH 隧道或带身份验证的反向代理。安装向导可以下载游戏，也可以在游戏停止时执行下面的命令。

```bash
sudo /usr/local/lib/palworld-panel/panel install --install-palworld
sudo systemctl start palworld.service
```

首次部署时如需同时下载游戏，可省略 `INSTALL_PALWORLD=false`。面板没有内置登录。原生部署未设置 `PANEL_BIND` 时会监听 `0.0.0.0:8080`。现有环境文件中的非空值优先，升级前请核对实际绑定地址、部署路径和密码。

## 从源码构建

在[4.0 源码包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-source.tar.gz)解压后的目录中构建。需要 Go 1.25+、Rust 1.89+、Cargo、Make 和系统链接器。测试需要支持竞态检测的 Go 工具链和 C 编译器。`make check` 使用 rustfmt 和 Clippy。

```bash
make check test build
sudo env PANEL_BIND=127.0.0.1 INSTALL_PALWORLD=false bash install.sh
```

安装脚本在源码目录中优先通过工具链构建。缺少工具链且 Docker BuildKit 可用时，会通过 `Dockerfile.panel` 的 `binaries` 阶段构建。只有成品文件的安装包不需要开发工具。也可以在另一台相同架构的构建机上导出成品。

```bash
mkdir -p dist
docker build --target binaries --output type=local,dest=dist/bin -f Dockerfile.panel .
cp install.sh LICENSE dist/
```

## 运行账户和数据

首次安装可通过 `sudo env PANEL_USER=palworld PANEL_PORT=8081 bash install.sh` 选择账户和端口。默认路径如下。

| 用途 | 默认位置 |
| --- | --- |
| 配置文件 | `/etc/palworld-panel.env`，归 root 所有，权限 600 |
| 面板、安装与更新命令 | `/usr/local/lib/palworld-panel/panel` |
| Rust 上传处理程序 | `/usr/local/lib/palworld-panel/panel-files` |
| 面板数据 | `/home/demo/palworld-panel` |
| 游戏数据 | `/home/demo/palworld` |
| SteamCMD | `/home/demo/steamcmd/steamcmd.sh` |
| systemd 单元和 sudoers | `/etc/systemd/system/palworld*`、`/etc/sudoers.d/palworld-panel` |

主要路径变量为 `PANEL_USER`、`PANEL_HOME`、`PANEL_DIR`、`PALWORLD_DIR`、`STEAMCMD_DIR` 和 `PANEL_ROOT_EXEC_DIR`。环境文件已经设置的非空值优先，包括 RCON 密码。修改已有部署请先编辑环境文件，避免在终端打印密码。程序目录、环境文件和服务配置由 root 管理。面板日常运行、归档处理、SteamCMD 与游戏配置写入使用运行账户。

## 管理与修复

```bash
sudo systemctl status palworld-panel.service palworld.service
sudo systemctl restart palworld-panel.service
sudo journalctl -u palworld-panel.service -n 80 --no-pager
sudo journalctl -u palworld.service -n 80 --no-pager
sudo /usr/local/lib/palworld-panel/panel install --repair
```

修复操作会重建服务定义和 sudoers，并重新应用部署管理的配置。它会保留存档、MOD 库和非空密码。若自行修改过系统服务定义，请先单独备份。要替换程序本体，请使用新版安装包中的 `install.sh`。

手动更新单元 `palworld-panel-update.service` 执行 `panel update --apply`。定时器 `palworld-panel-update.timer` 触发 `palworld-panel-auto-update.service`，执行 `panel update --auto`。更新时会先停服备份，完成后恢复原先的开停服状态。

安装或更新游戏时，程序先单独运行 SteamCMD 刷新应用信息，再用同一个 Linux 用户重新登录 Steam，执行 `app_update 2394010 validate`。两次调用共享一次尝试的超时时间。首次安装时请保留该用户对主目录及 Steam 缓存目录的读写权限。仅检查版本不会启动 SteamCMD。

## 游戏更新参数

定时任务与手动更新使用不同的 systemd 单元。面板和游戏分别更新。要升级面板，请使用新版本的安装包。

```bash
systemctl status palworld-panel-update.timer
journalctl -u palworld-panel-auto-update.service -n 100 --no-pager
systemctl status palworld-panel-update.service
```

定时器开机约 5 分钟后首次触发，此后每 30 分钟检查。即使自动应用关闭，仍会查询清单。手动执行“立即后台更新”可以独立运行。以下参数写入 `/etc/palworld-panel.env`，修改后重启面板，并在下一轮任务核对结果。

| 变量 | 默认值 | 行为 |
| --- | --- | --- |
| `AUTO_UPDATE_ENABLED` | `false` | 开启后，定时任务发现新版本时自动执行游戏更新 |
| `AUTO_UPDATE_WARN_MINUTES` | `10` | 检测到在线玩家时的倒计时分钟数。0 跳过倒计时 |
| `RCON_SAVE_REQUIRED` | `false` | 启用后，游戏保存失败时中止更新。关闭时可能只备份已落盘的存档 |
| `STEAMCMD_RETRIES` | `3` | 每轮最多尝试次数 |
| `STEAMCMD_RETRY_DELAY` | `30` | 再次尝试前等待的秒数 |
| `STEAMCMD_ATTEMPT_TIMEOUT` | `1800` | 单次尝试的总时限，单位为秒 |
| `STEAMCMD_TCP` | `true` | 启用 SteamCMD 的 TCP 模式 |
| `STEAM_MANIFEST_URL` | `https://api.steamcmd.net/v1/info/{app}` | 查询版本使用的接口，`{app}` 会替换为应用 ID |

排查更新失败时，先查看相应单元的日志，再检查默认文件 `/home/demo/palworld-panel/update.log`。安装问题请同时查看 `install.log`。公开反馈前请隐去敏感信息。
