# 常见问题 · 4.0

## 如何选发行包？

| 想做什么 | 需要的文件 |
| --- | --- |
| 使用 Docker Compose，或自己编译 | [源码包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-source.tar.gz)，包含 Compose 和 Dockerfile |
| 在 Ubuntu 或 Debian x86-64 上直接安装 | [Linux 安装包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-linux-amd64.tar.gz)，包含两个可执行文件和 `install.sh` |
| 核对项目提供的两个压缩包 | [SHA256SUMS](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/SHA256SUMS) |

GitHub 自动生成的 Source code 压缩包也包含源文件，压缩格式和目录名可能不同。请按校验文件中的完整文件名选择对应下载。

## 从 3.0 升级会覆盖存档吗？

4.0 沿用游戏目录、存档槽和 MOD 库。先停服，备份游戏、面板、SteamCMD 数据和环境文件，再按[迁移与回退指南](GO_RUST.md)操作。新旧面板不要同时管理同一个目录。升级不需要重新创建世界或用样例覆盖 `.env`。

## 为什么仪表盘没有显示 4.0？

仪表盘展示游戏版本。Docker 下运行 `docker compose exec -T panel panel --version`，原生默认运行 `/usr/local/lib/palworld-panel/panel --version`。将程序名换成 `panel-files` 可以核对文件处理程序的版本。

## 面板有登录吗？远程怎么打开？

面板没有账号登录。Docker 默认绑定宿主机 `127.0.0.1:8080`。在自己的电脑执行 `ssh -N -L 8080:127.0.0.1:8080 user@server`，替换用户名和主机名，再打开 [本机面板](http://127.0.0.1:8080)。原生部署请检查 `PANEL_BIND`。详见[安全说明](SECURITY.md)。

## 首次下载慢或更新进度不动怎么办？

首次启动需要下载 SteamCMD 和游戏。在 Docker 项目目录运行 `docker compose logs --tail=100 -f palworld`。先检查网络和剩余磁盘空间，再查看面板里的清单与更新任务。已有游戏但清单损坏时可用“校验并修复”。校验可能覆盖手动修改的游戏发行文件，请先备份。普通重启不会强制检查游戏新版本。

## 会自动停服更新吗？

Docker 由用户在“更新管理”中发起。原生 systemd 定时器每 30 分钟查询一次，默认 `AUTO_UPDATE_ENABLED=false`，只检查版本。手动更新独立于这个开关。面板程序需要通过[新镜像](DOCKER.md)或[原生安装包](SYSTEMD.md)升级。

## 有些配置为什么不能修改？

游戏端口、查询端口、RCON 开关与端口、管理员密码由部署管理。Docker 还会接管玩家列表，启用 REST 时会再接管两项。按名称或 INI 键搜索，查看[配置速查](CONFIGURATION.md)。多数修改需要重启游戏后生效。切换页签可保留编辑草稿，刷新浏览器前请先保存。

## 存档和 MOD 上传有什么要求？

- 存档使用包含 `Level.sav` 的单世界 ZIP。默认上传上限为 1 GiB，解压上限为 2 GiB，可通过 `SAVE_UPLOAD_MAX_BYTES` 和 `SAVE_UPLOAD_MAX_EXTRACTED_BYTES` 调整。
- MOD 支持独立 PAK 和 ZIP。默认上传和解压上限为 1 GiB，可调整 `MOD_UPLOAD_MAX_BYTES`。先导入再启用，核对待应用变更后统一部署。详见 [MOD 指南](MODS.md)。
- 提示找不到文件处理程序时，在同一目录检查 `panel-files` 的执行权限与版本。原生部署可用 `PANEL_FILES_BIN` 指定路径。使用反向代理时也要检查代理的上传限制和超时。

## RCON 能发放物资吗？

控制台可以执行 `Info`、`ShowPlayers`、`Save` 等服务端命令。可用指令由当前游戏服务端及已安装的 MOD 决定。面板没有独立的物资发放功能。

## Docker 为什么挂载 socket？

面板要读取容器状态和日志，并控制指定的游戏容器。请保护 `/var/run/docker.sock`，仅允许可信管理员访问面板。
