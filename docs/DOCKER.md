# Docker Compose 部署 · v4.0.0

推荐在 Linux x86-64 主机上使用 Docker Compose。它会启动两个容器。

- `palworld` 安装并运行 Palworld Dedicated Server。
- `panel` 运行 Go 面板，按需调用 Rust 文件处理程序，并通过 Docker socket 控制指定的游戏容器。

从 v3.0.0 升级请参考[Go 与 Rust 迁移指南](GO_RUST.md)。构建阶段会下载 Go 和 Rust 工具链镜像，宿主机无需安装编译器。

## 前置要求

- Linux 服务器
- Docker Engine，默认使用 Unix socket 和 API 1.44，可通过 `DOCKER_API_VERSION` 指定兼容版本
- Docker Compose v2
- 至少 8 GB 内存，建议 16 GB+
- 足够磁盘空间，建议预留 20 GB+

## 全新部署

以下命令只用于首次安装。已有服务器请保留原来的 `.env`，按下方“升级面板”一节操作。也可直接解压 [4.0 源码包](https://github.com/Tensyd/palworld-server-panel/releases/download/v4.0.0/palworld-server-panel-v4.0.0-source.tar.gz)，进入解压后的目录，从复制环境文件开始。

```bash
git clone --depth 1 --branch v4.0.0 https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

将 `.env` 的 `RCON_PASSWORD` 改成独立的随机密码。这个值用作游戏管理员密码。面板没有内置登录系统。

默认 Compose 会在宿主机发布 RCON。若只有面板需要连接 RCON，在启动前从 `palworld` 的 `ports` 列表中删除含 `RCON_PORT` 的那一行。保留环境变量，面板仍可通过内部网络的 `palworld:25575` 连接。若仅需宿主机上的外部工具访问，可把同一行改成下面的回环映射。

```yaml
- "127.0.0.1:${RCON_PORT:-25575}:${RCON_PORT:-25575}/tcp"
```

首次启动时，容器会通过 SteamCMD 匿名下载游戏服务端。`SERVER_NAME`、`SERVER_DESCRIPTION` 和 `SERVER_MAX_PLAYERS` 用于初始化 `PalWorldSettings.ini`。之后请在面板的“服务器配置”里修改已有设置并重启游戏。重建容器时会保留已有值，端口和管理员密码仍由部署环境管理。

```bash
docker compose config --quiet
docker compose up -d --build
```

使用下方命令跟踪启动日志。按 `Ctrl+C` 即可退出日志跟踪。

```bash
docker compose logs -f palworld
```

面板默认仅绑定宿主机 [127.0.0.1:8080](http://127.0.0.1:8080)。远程访问可在自己的电脑上建立 SSH 隧道，将 `user@server` 替换成实际用户名和服务器地址。保持连接后在本机浏览器打开同一地址。

```bash
ssh -N -L 8080:127.0.0.1:8080 user@server
```

如使用反向代理，请同时配置身份验证和访问控制。详见[安全说明](SECURITY.md)。

## 升级面板

从 3.0 升级前先按[迁移与回退说明](GO_RUST.md)保存世界，停止游戏与旧面板，备份整个 `data/`、`.env` 和自定义 Compose 文件。以下命令适用于原先通过 Git 安装的干净工作区，沿用相同项目名和目录。先检查 `git status`，保留本地修改。使用源码压缩包时，将已核验的新源码放入原项目，保留原有挂载和环境配置，从 Compose 校验开始。

```bash
git status --short
git fetch origin tag v4.0.0
git switch --detach v4.0.0
docker compose config --quiet
docker compose build
docker compose up -d --no-build
docker compose ps
docker compose exec -T panel panel --version
docker compose exec -T panel panel-files --version
```

`up` 会启动游戏，包括维护前已停服的实例。要延后开服，可先完成构建，等计划开服时再执行 `up`。两个程序都应报告 `4.0.0`。检查原世界 ID、旧存档槽、配置与 MOD 状态后再让玩家加入。仅执行 `docker compose restart` 不会更新镜像。

## 端口

| 用途 | 端口 |
| --- | --- |
| 面板 | `127.0.0.1:8080/tcp` |
| Palworld 游戏 | `8211/udp` |
| Query | `27015/udp` |
| RCON | `25575/tcp` |

游戏、Query 和 RCON 的自定义端口会同步写入容器端口映射和游戏配置。面板的容器端口固定为 `8080`，宿主机端口由 `PANEL_PORT` 决定。

按需为玩家开放游戏和查询端口。请限制 RCON 的访问范围，并保留面板的回环绑定。详见 [Docker 端口发布说明](https://docs.docker.com/engine/network/port-publishing/)。

## 内部 REST 玩家列表

示例环境文件默认关闭 REST。启用后，面板会尝试从游戏 REST 接口读取玩家列表。示例 Compose 使用内部地址 `palworld:8212`，没有对应的宿主机端口映射。

按需在 `.env` 中启用以下选项。

```env
PALWORLD_REST_ENABLED=true
PALWORLD_REST_PORT=8212
PALWORLD_REST_PATH=/v1/api/players
PALWORLD_REST_USERNAME=admin
# 留空时复用 RCON_PASSWORD
PALWORLD_REST_PASSWORD=
```

修改 `.env` 之后，使用以下命令让面板和游戏同时读取修改后的环境变量。

```bash
docker compose up -d
```

不要在 `ports:` 中添加 `8212:8212`。REST 使用 HTTP Basic Auth。启用后，启动过程会写入 REST 开关和端口。若要完全关闭游戏 REST，调整环境变量后也要核对游戏配置。详见[配置速查](CONFIGURATION.md)。

## 数据持久化

默认使用以下三个宿主机目录。

```text
data/palworld
data/steamcmd
data/panel
```

删除容器不会删除这些数据。迁移时正常停服，备份整个 `data/` 目录并单独保存 `.env` 和自定义 Compose 配置。请妥善保管其中的密码。

正常停服时，游戏容器会尝试用 RCON 执行 `Save`、`Shutdown 1`，等待游戏退出。若 RCON 不可用或超时，再向启动脚本和游戏进程发送终止信号。Compose 预留 60 秒停服时间。请勿用强制结束进程代替正常停服。

MOD 相关文件位于以下目录。

```text
data/palworld/Pal/Content/Paks/~mods  # 已启用的 PAK/SIG MOD
data/palworld/Pal/Content/Paks/Mods/Workshop  # 旧版 Workshop 数据
data/panel/mod-library                # 禁用、导入记录、元数据、废纸篓
```

面板检查文件结构并管理部署，具体 MOD 的兼容性取决于游戏版本和客户端。手动备份前先保存世界并停服。详见 [MOD 管理](MODS.md)。

## 更新游戏服务端

Docker 使用手动更新。面板的“更新管理”负责游戏文件，面板本身按上方“升级面板”更新。

1. 检测本地与 Steam 最新 depot manifest。
2. 运行中的服务器先执行 RCON 保存。停服备份后，创建更新请求并启动 Palworld 容器。
3. SteamCMD 使用 TCP 模式下载更新并验证目标 manifest。
4. 核对本次请求 ID 和安装的清单。更新前运行的实例等待 RCON 恢复，原本停服的实例只运行 SteamCMD，面板核对结果后停止容器，不启动游戏。

更新中如果出现 Steam `Access Denied` 且 manifest 进入失败状态，入口脚本会备份旧 manifest、清理对应临时状态并重新获取。容器异常重启后，如果检测到非完整 manifest 或断点下载目录，也会自动续传。

安装完整时，`docker compose restart palworld` 只重启游戏，不会主动检查新版本。需要更新时，在“更新管理”中选择“检查更新”。发现新清单时选择“立即后台更新”。已有游戏但本地安装清单缺失或损坏时，选择“校验并修复”。此时 SteamCMD 会使用 `validate` 校验文件并从 Steam 补齐当前版本。校验可能会覆盖手动修改的发行文件，请提前备份。

下载期间若面板重启，面板会按请求 ID 继续核对原任务。游戏容器更新成功时，如果启动脚本先前复制的 `steamclient.so` 与旧版发行文件一致，容器会同步更新这份运行库。自定义文件和符号链接会保留。

运行以下命令查看 SteamCMD 进度。

```bash
docker compose logs -f palworld
```

## 常用命令

```bash
docker compose ps
docker compose logs -f panel
docker compose logs -f palworld
docker compose restart palworld
docker compose down
```

默认绑定挂载下，`docker compose down` 停止并移除容器，宿主机上的 `data/` 仍会保留。切勿把删除 `data/` 当作升级或故障恢复步骤。

## 安全提醒

面板挂载 `/var/run/docker.sock`。即使应用只操作指定容器，也应当将面板访问权限视为高权限。请阅读[访问边界与备份建议](SECURITY.md)。
