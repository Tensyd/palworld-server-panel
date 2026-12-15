# Docker Compose 部署

Docker Compose 是推荐部署方式。它会启动两个容器：

- `palworld`：安装并运行 Palworld Dedicated Server
- `panel`：运行 Web 管理面板，并通过 Docker socket 控制固定 Palworld 容器

从 v3.0.0 升级请参考[Go 与 Rust 迁移指南](GO_RUST.md)。构建阶段会下载 Go 和 Rust 工具链镜像，宿主机无需安装编译器。

## 前置要求

- Linux 服务器
- Docker Engine，默认使用 Unix socket 和 API 1.44，可通过 `DOCKER_API_VERSION` 指定兼容版本
- Docker Compose v2
- 至少 8 GB 内存，建议 16 GB+
- 足够磁盘空间，建议预留 20 GB+

## 快速开始

```bash
git clone https://github.com/Tensyd/palworld-server-panel.git
cd palworld-server-panel
cp .env.example .env
```

编辑 `.env`：

```env
RCON_PASSWORD=your-strong-rcon-password
```

首次启动时，容器会通过 SteamCMD 匿名下载游戏服务端。`SERVER_NAME`、`SERVER_DESCRIPTION` 和 `SERVER_MAX_PLAYERS` 用于初始化 `PalWorldSettings.ini`。之后请在面板的“服务器配置”里修改已有设置并重启游戏。重建容器时会保留已有值，端口和管理员密码仍由部署环境管理。

```bash
docker compose up -d --build
```

查看启动日志：

```bash
docker compose logs -f palworld
```

面板默认仅绑定宿主机回环地址：

```text
http://127.0.0.1:8080
```

请通过同机 Nginx/Caddy、SSH 隧道或可信私有网络入口访问，不要将没有登录系统的面板直接暴露到公网。同机 Nginx 示例：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## 端口

默认端口：

| 用途 | 端口 |
| --- | --- |
| 面板 | `127.0.0.1:8080/tcp` |
| Palworld 游戏 | `8211/udp` |
| Query | `27015/udp` |
| RCON | `25575/tcp` |

游戏、Query 和 RCON 的自定义端口会同步写入容器端口映射和游戏配置。面板的容器端口固定为 `8080`，宿主机端口由 `PANEL_PORT` 决定。

如果服务器有防火墙，请至少放行游戏端口。

```bash
8211/udp
27015/udp
```

`25575/tcp` 是 RCON 端口，建议只在可信网络内开放。面板 `8080/tcp` 默认不需要对公网放行。

## 内部 REST 玩家列表

面板可以通过 Palworld REST API 获取准确的在线玩家列表。REST 默认仅在 Docker Compose 内部网络的 `palworld:8212` 上可访问，**不会**发布到宿主机或公网。

在 `.env` 中启用：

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

不要在 `ports:` 中添加 `8212:8212`。REST 使用 HTTP Basic Auth；如确有其他工具需要跨网络访问，请通过 TLS 反向代理和严格防火墙规则保护它。

## 数据持久化

默认目录：

```text
data/palworld
data/steamcmd
data/panel
```

删除容器不会删除这些数据。迁移时正常停服，备份整个 `data/` 目录并单独保存 `.env` 和自定义 Compose 配置。请妥善保管其中的密码。

正常停服时，游戏容器会尝试用 RCON 执行 `Save`、`Shutdown 1`，等待游戏退出。若 RCON 不可用或超时，再向启动脚本和游戏进程发送终止信号。Compose 预留 60 秒停服时间。请勿用强制结束进程代替正常停服。

MOD 管理相关路径：

```text
data/palworld/Pal/Content/Paks/~mods  # 已启用的 PAK/SIG MOD
data/palworld/Pal/Content/Paks/Mods   # 官方 Info.json / Workshop-style MOD
data/panel/mod-library                # 禁用、导入记录、元数据、废纸篓
```

面板只负责上传、识别、移动、启用状态维护和重启流程，不保证每个第三方 MOD 都能在 Linux/Docker Palworld 服务端正常运行。安装 MOD 前建议先在“存档管理”里备份当前存档。

## 更新

通过面板“更新管理”执行以下流程：

1. 检测本地与 Steam 最新 depot manifest。
2. 运行中的服务器先执行 RCON 保存。停服备份后，创建更新请求并启动 Palworld 容器。
3. SteamCMD 使用 TCP 模式下载更新并验证目标 manifest。
4. 核对本次请求 ID 和安装的清单。更新前运行的实例等待 RCON 恢复，原本停服的实例只运行 SteamCMD，面板核对结果后停止容器，不启动游戏。

更新中如果出现 Steam `Access Denied` 且 manifest 进入失败状态，入口脚本会备份旧 manifest、清理对应临时状态并重新获取。容器异常重启后，如果检测到非完整 manifest 或断点下载目录，也会自动续传。

安装完整时，`docker compose restart palworld` 只重启游戏，不会主动检查新版本。需要更新时，在“更新管理”中选择“检查更新”。发现新清单时选择“立即后台更新”。已有游戏但本地安装清单缺失或损坏时，选择“校验并修复”。此时 SteamCMD 会使用 `validate` 校验文件并从 Steam 补齐当前版本。校验可能会覆盖手动修改的发行文件，请提前备份。

下载期间若面板重启，面板会按请求 ID 继续核对原任务。游戏容器更新成功时，如果启动脚本先前复制的 `steamclient.so` 与旧版发行文件一致，容器会同步更新这份运行库。自定义文件和符号链接会保留。

如需观察 SteamCMD 进度：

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

彻底删除容器但保留数据：

```bash
docker compose down
docker compose up -d
```

彻底删除所有数据需要手动删除 `data/`，请谨慎：

```bash
rm -rf data/
```

## 安全提醒

Docker 模式会挂载：

```text
/var/run/docker.sock
```

面板代码只控制 `.env` 里配置的 `PALWORLD_CONTAINER_NAME`，但 Docker socket 本身权限很高。请只在自用、内网、Tailscale 或可信反代后部署。
