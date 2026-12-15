# Palworld 面板的 Go 与 Rust 迁移

本次迁移以 v3.0.0 的 `8125691` 为基线。原有浏览器界面、37 组 HTTP 方法和路径、环境文件、存档槽与 MOD 数据布局继续使用。面板运行时由两个 Linux 程序组成，不需要安装 Python、Gunicorn 或 Node。

## 分工与实施顺序

| 阶段 | 原有问题 | 本次实现 |
| --- | --- | --- |
| 固定兼容范围 | 前端同时依赖 API、状态文件和 SSE 日志格式 | 以原路由和旧版生成的数据做对照，保留 HTML、CSS 和 JavaScript 交互 |
| 合并管理逻辑 | Web、更新器、安装器和容器入口各自处理配置、路径与状态 | Go 的 `panel` 提供 HTTP 服务、RCON、REST、操作锁、更新与安装命令。游戏容器也使用同一套 INI 解析和状态标记 |
| 隔离上传处理 | 存档和 MOD 要验证路径、文件类型、解压体积与包内依赖 | Go 将文件流写入私有暂存目录，按需启动一次 Rust `panel-files`。Rust 输出 JSON 和通过检查的文件，Go 持锁后才发布到库中 |
| 保护切换和回滚 | 切档或部署中断会让目录、INI 和服务状态不一致 | 在游戏卷保留原目录与事务记录。切换失败时还原，进程重启后按记录继续恢复。原本停服的实例继续停服 |
| 验证两条部署路径 | 部分问题只在容器重启或 systemd 后台任务中出现 | 构建并运行两个镜像，验证旧数据、更新、故障回退和服务状态。另行验证原生安装、单元文件及用户级服务交接 |

Go 负责拥有状态的长驻服务和系统操作。Rust 专注解析外部文件，工作进程只在上传时占用内存。两者通过私有目录和标准输出通信，无需额外端口、消息队列或数据库。Rust 进程与面板使用相同的系统身份，进程隔离本身不提供权限沙箱。

## 服务器配置

在“服务器配置”页可按中文名称、分组或英文配置键搜索。以 Linux 专用服务器 v1.0.5.102999 为例，默认文件有 122 个键，部署另外写入 `QueryPort`。面板提供 118 个配置字段，并列出 5 个由部署控制的项目。游戏端口、查询端口、RCON 开关及端口、管理员密码继续由部署管理，配置接口不返回这五项的值。

Docker 每次启动时都会打开 `bShowPlayerList`。启用部署变量 `PALWORLD_REST_ENABLED` 时，启动过程还会写回 `RESTAPIEnabled` 和 `RESTAPIPort`。配置页根据 `GET /api/config` 返回的 `startup_overrides` 将这些字段标为只读。以该组合部署时，115 项可编辑，8 项由部署管理。需要调整服务连接参数时请同步检查部署环境和端口映射。

在“连接与平台”中选择 Steam、Xbox、PS5 或 Mac。禁用科技列表接受逗号分隔的 ID，留空清除。面板将平台和科技以两种不同的 INI 数组格式写回，例如 `CrossplayPlatforms=(Steam,PS5)` 和 `DenyTechnologyList=("PalBox","RepairBench")`。已弃用的 `AllowConnectPlatform` 由 `CrossplayPlatforms` 替代。详见[官方配置说明](https://docs.palworldgame.com/settings-and-operation/configuration/)。

保存前确认差异。切换面板标签会保留未提交的修改，刷新整个网页前请先处理草稿。配置文件写入前会备份，修改通常在游戏下次启动时生效。

## 构建和开发

在 Linux 仓库根目录操作。源码构建需要 Go 1.25+、Rust 1.89+、Cargo、Make 和系统链接器。运行检查和竞态检测还需要 rustfmt、Clippy 和 C 编译器。

```bash
make check
make test
make build
```

`bin/panel` 内嵌静态资源、HTML 与部署模板。`bin/panel-files` 默认与它位于同一目录，开发时可以通过 `PANEL_FILES_BIN` 指定路径。Rust 依赖由 `native/Cargo.lock` 固定。修改静态文件或服务模板后需重新构建。

| 入口 | 职责 |
| --- | --- |
| `internal/gameini` | 解析带引号、嵌套括号的配置，校验字段并保留未知项 |
| `internal/rcon` | 认证、分包、空响应和端到端超时 |
| `internal/panel` | HTTP、systemd、Docker Engine、存档、MOD、审计、更新和安装 |
| `native/src/archive.rs` | ZIP 条目、路径、重复项、链接、加密和展开体积 |
| `native/src/mods.rs` | PAK 索引边界、配套 SIG 和 Workshop 服务端规则 |
| `deploy/` | systemd 单元与 sudoers 的配置来源 |

日常启动命令为 `panel serve`。更新单元使用 `panel update --apply` 和 `panel update --auto`。原生安装器使用 `panel install --install-panel`、`--repair`、`--install-palworld` 和 `--service`。容器中的游戏入口使用 `panel game` 处理配置、更新标记和运行库，随后以普通用户执行 `panel game run`。旧的脚本路径变量和 `PANEL_SECRET_KEY` 可以保留在既有环境文件中，新服务不依赖它们。

## 迁移已有部署

1. 选择维护窗口，确认当前没有上传、更新、切档或 MOD 部署。记录游戏原来的开停服状态、当前世界 ID、游戏版本和部署的 MOD。让游戏保存后再正常停服，暂停旧面板和定时更新。
2. 备份完整数据和启动配置到部署目录之外，保留旧镜像或 v3.0.0 源码。先用副本完成一次恢复演练。不同版本不能同时操作同一个游戏目录。
3. Docker 部署保留原来的 `.env`、`data/palworld`、`data/steamcmd` 和 `data/panel`。在同一 Compose 项目和相同挂载路径下，使用新源代码重新构建两个镜像。先运行 `docker compose config --quiet`。`docker compose up -d --build` 会启动游戏，即使迁移前是停服状态，也要按计划决定启动时机。
4. 原生部署保留 `/etc/palworld-panel.env`、`PANEL_DIR`、`PALWORLD_DIR`、SteamCMD 目录、自定义路径、旧服务文件、sudoers 和旧程序。使用 `sudo env INSTALL_PALWORLD=false bash install.sh` 只切换面板。安装器会刷新托管的服务定义，重新启用定时器，并保留已有环境文件中的非空值。核对自动更新开关和自定义服务参数。
5. 启动后核对配置、旧存档槽、MOD 启用状态、历史审计、版本与端口。确认游戏服务处于预期状态后再开放访问。内置页面没有账号登录，请使用可信网络或带身份验证的访问入口。

## 验收与回退

已用 v3.0.0 生成的样本验证所有旧路由，覆盖配置保存、RCON、日志、存档导入、MOD 部署、回收、更新、后台互斥与异常中断。第一轮兼容性演练使用实际 HTTP 服务、浏览器、Docker 和用户级 systemd，配合模拟游戏和 Steam 接口。系统级安装仅在临时容器中验证。

第二轮在隔离的 Docker 环境使用真实 Palworld 服务端和 SteamCMD。全新安装、同版本缺失文件修复、停服备份、更新期间重启面板、RCON、REST 及真实存档导入与切换均通过。使用 [Pocketpair 的官方容器镜像](https://github.com/pocketpairjp/palworld-dedicated-server-docker/pkgs/container/palserver) 中的 `v1.0.4.102642` 游戏文件，经 `app_update 2394010 validate` 升至 `v1.0.5.102999`。升级后 16 个发行文件的 SHA-256 与独立全新安装逐个相同，世界 ID、服名和人数上限保持一致。旧镜像不含 Steam 安装清单，本轮未覆盖持有旧版完整清单的增量更新。停服修复时，游戏进程保持关闭，修复后重新开服可读到原世界。

生产切换前，应在副本上验证真实游戏进服、落盘、RCON、现用 MOD 兼容性、Steam 下载及首次重启。PAK 结构校验无法判断某个 MOD 是否适配具体游戏版本。

回退时先停止新任务和新服务，单独保存迁移后新增的世界及配置。若有未完成事务，先使用新程序完成恢复，再切换版本。恢复原镜像或旧程序、服务文件及其对应的环境和数据副本。不要直接覆盖迁移后的新进度。恢复后再次核对世界 ID、游戏版本、MOD 清单、开停服及定时器状态。

[Docker 部署](DOCKER.md) · [原生部署](SYSTEMD.md) · [访问与权限说明](SECURITY.md)
