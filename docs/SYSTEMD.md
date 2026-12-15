# Ubuntu / Debian 原生部署

原生模式由 systemd 管理面板和游戏进程。目标环境为 Linux x86-64 的 Ubuntu 22.04、24.04 或 Debian 12。需要系统级 systemd、apt 和可用的 Steam 网络。这里的安装命令会修改本机服务，已有部署请先按[迁移指南](GO_RUST.md)停服备份。

## 使用二进制包

解压后保留 `install.sh` 和 `bin/` 的相对位置。在安装包目录运行以下命令，先装面板并限制监听地址，暂不下载游戏。

```bash
sudo env PANEL_BIND=127.0.0.1 INSTALL_PALWORLD=false bash install.sh
sudo systemctl status palworld-panel.service
```

通过 SSH 隧道或可信反向代理访问面板。可以在安装向导中安装游戏，也可以在游戏停止时执行以下命令。安装完成后按需启动。

```bash
sudo /usr/local/lib/palworld-panel/panel install --install-palworld
sudo systemctl start palworld.service
```

要在初次部署时同时下载游戏，省略 `INSTALL_PALWORLD=false` 即可。面板没有内置登录。未指定 `PANEL_BIND` 时，原生部署沿用 `0.0.0.0:8080` 的监听方式。

## 从源码构建

在可信的源码目录中构建。需要 Go 1.25+、Rust 1.89+、Cargo、Make 和系统链接器。测试需要支持竞态检测的 Go 工具链和 C 编译器。`make check` 使用 rustfmt 和 Clippy。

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

手动更新单元 `palworld-panel-update.service` 执行 `panel update --apply`。定时器 `palworld-panel-update.timer` 每 30 分钟触发 `palworld-panel-auto-update.service`，执行 `panel update --auto`。`AUTO_UPDATE_ENABLED=false` 时仅检测版本。可在环境文件设置 `AUTO_UPDATE_WARN_MINUTES`、`RCON_SAVE_REQUIRED` 和 `STEAMCMD_RETRIES`。更新时会先停服备份，完成后恢复原先的开停服状态。

安装或更新游戏时，程序先单独运行 SteamCMD 刷新应用信息，再用同一个 Linux 用户重新登录 Steam，执行 `app_update 2394010 validate`。两次调用共享一次尝试的超时时间。首次安装时请保留该用户对主目录及 Steam 缓存目录的读写权限。仅检查版本不会启动 SteamCMD。
