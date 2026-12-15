# 服务器配置速查

在 **服务器配置** 页按中文名称、分组或 INI 键搜索。编辑后点 **保存配置** 查看差异，确认后面板会备份原文件，并只提交改过的字段。要让游戏读取新配置，可以在维护时段使用 **保存并重启**。切换面板页签会保留草稿，刷新浏览器会丢失尚未提交的修改。

![服务器配置与搜索](screenshots/config.png)

## 哪些选项需要在部署时修改

本表覆盖 Linux 专用服务器 `v1.0.5.102999` 的 `DefaultPalWorldSettings.ini` 中 122 个键及部署添加的 `QueryPort`。新版游戏、启动参数和 MOD 可能提供其他选项。**游戏默认值**来自随游戏提供的示例文件，现有服务器应以自己的配置为准。

| 部署方式 | 表单可编辑 | 部署管理 | 额外由启动流程写入的键 |
| --- | ---: | ---: | --- |
| 原生 systemd | 118 | 5 | 无 Docker 启动覆盖项 |
| Docker，默认关闭 REST | 117 | 6 | `bShowPlayerList` |
| Docker，`PALWORLD_REST_ENABLED=true` | 115 | 8 | `bShowPlayerList`、`RESTAPIEnabled`、`RESTAPIPort` |

所有部署都保留五项给安装器或容器入口管理。面板不通过配置接口返回这五项的值。管理员密码和玩家进服用的 `ServerPassword` 各自独立。

| 设置 | 部署变量 | 初始行为 |
| --- | --- | --- |
| 游戏端口 | `PALWORLD_PORT` | `8211/udp` |
| 查询端口 | `PALWORLD_QUERY_PORT` | `27015/udp` |
| RCON | `RCON_PORT` | 开启，默认 `25575/tcp` |
| 管理员密码 | `RCON_PASSWORD` | Docker 首次启动前设置，原生首次安装可自动生成 |

- **Docker** 在项目的 `.env` 修改部署变量，再运行 `docker compose up -d` 让容器读取新值。已存在的服名、描述和人数上限请在面板修改。关闭 `PALWORLD_REST_ENABLED` 后如需停用游戏的 REST 接口，还要核对 INI 中的 `RESTAPIEnabled`。
- **systemd** 使用 `/etc/palworld-panel.env`。游戏停止后，执行[原生部署文档](SYSTEMD.md)中的修复命令同步部署参数，再重启面板。若环境中启用了 REST，安装或修复也会重写对应开关和端口。
- 默认 INI 路径在游戏目录的 `Pal/Saved/Config/LinuxServer/PalWorldSettings.ini`。Docker 的备份位于 `data/panel/config-backups/`，原生部署默认位于 `/home/demo/palworld-panel/config-backups/`。

## 平台、列表和小数

| 想调整的项目 | 面板操作 | 写入 INI 的示例 |
| --- | --- | --- |
| 跨平台连接 | 在“连接与平台”至少勾选一个平台，可选 Steam、Xbox、PS5 和 Mac | `CrossplayPlatforms=(Steam,PS5)` |
| 禁用科技 | 输入逗号分隔的科技 ID，清空输入框可解除限制 | `DenyTechnologyList=("PalBox","RepairBench")` |
| 钓鱼难度 | 在 0.1 至 1.0 之间直接输入小数 | `FishingDifficultyRate=0.75` |
| 每名玩家的建筑上限 | 搜索完整键名，避免改到 `MaxBuildingLimitNum` | `MaxBuildingLimitNumPerPlayer=500` |

更多游戏参数说明见 [Palworld 官方文档](https://docs.palworldgame.com/settings-and-operation/configuration/)。平台选择使用 `CrossplayPlatforms`，旧键 `AllowConnectPlatform` 已弃用。

## 配置键与默认值

下表以开启 REST 的 Docker 部署为例。“启动时接管”的三项可参照上方部署表确认。**新增**标记面板 4.0 新增的十个表单项。

### 服务器基础（15 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 服务器名称 | `ServerName` | `Default Palworld Server` | 可编辑 |
| 服务器描述 | `ServerDescription` | 空 | 可编辑 |
| 服务器密码 | `ServerPassword` | 不展示 | 可编辑 |
| 最大玩家数 | `ServerPlayerMaxNum` | `32` | 可编辑 |
| 公会最大人数 | `GuildPlayerMaxNum` | `20` | 可编辑 |
| 合作模式最大玩家数 | `CoopPlayerMaxNum` | `4` | 可编辑 |
| 自动存档间隔(秒) | `AutoSaveSpan` | `30.000000` | 可编辑 |
| 聊天限速(条/分钟) | `ChatPostLimitPerMinute` | `30` | 可编辑 |
| 显示在线玩家列表 | `bShowPlayerList` | `False` | 启动时接管 |
| 启用多人模式 | `bIsMultiplay` | `False` | 可编辑 |
| 手柄瞄准辅助 | `bEnableAimAssistPad` | `True` | 可编辑 |
| 键鼠瞄准辅助 | `bEnableAimAssistKeyboard` | `False` | 可编辑 |
| 启用 UNKO 特殊规则 | `bActiveUNKO` | `False` | 可编辑 |
| 显示加入/离开消息 | `bIsShowJoinLeftMessage` | `True` | 可编辑 |
| 启用游戏内备份存档 | `bIsUseBackupSaveData` | `True` | 可编辑 |

### 连接与平台（9 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| **新增** 允许连接的平台 | `CrossplayPlatforms` | `(Steam,Xbox,PS5,Mac)` | 可编辑 |
| **新增** 公网 IP | `PublicIP` | 空 | 可编辑 |
| **新增** 服务器地区 | `Region` | 空 | 可编辑 |
| **新增** 日志格式 | `LogFormatType` | `Text` | 可编辑 |
| **新增** 玩家身份验证 | `bUseAuth` | `True` | 可编辑 |
| **新增** 封禁名单地址 | `BanListURL` | `https://b.palworldgame.com/api/banlist.txt` | 可编辑 |
| 允许客户端 MOD | `bAllowClientMod` | `True` | 可编辑 |
| 启用 REST API | `RESTAPIEnabled` | `False` | 启动时接管 |
| REST API 端口 | `RESTAPIPort` | `8212` | 启动时接管 |

### 倍率设置（13 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| **新增** 钓鱼难度倍率 | `FishingDifficultyRate` | `1.000000` | 可编辑 |
| 经验获取倍率 | `ExpRate` | `1.000000` | 可编辑 |
| 白天流逝速度倍率 | `DayTimeSpeedRate` | `1.000000` | 可编辑 |
| 夜晚流逝速度倍率 | `NightTimeSpeedRate` | `1.000000` | 可编辑 |
| 工作速度倍率 | `WorkSpeedRate` | `1.000000` | 可编辑 |
| 物品重量倍率 | `ItemWeightRate` | `1.000000` | 可编辑 |
| 物品腐败速度倍率 | `ItemCorruptionMultiplier` | `1.000000` | 可编辑 |
| 牧场放牧产出速度倍率 | `MonsterFarmActionSpeedRate` | `1.000000` | 可编辑 |
| 帕鲁捕获倍率 | `PalCaptureRate` | `1.000000` | 可编辑 |
| 帕鲁生成数量倍率 | `PalSpawnNumRate` | `1.000000` | 可编辑 |
| 可采集资源掉落数量倍率 | `CollectionDropRate` | `1.000000` | 可编辑 |
| 敌人掉落物数量倍率 | `EnemyDropItemRate` | `1.000000` | 可编辑 |
| 装备耐久损耗倍率 | `EquipmentDurabilityDamageRate` | `1.000000` | 可编辑 |

### 战斗与生存（16 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 帕鲁攻击力倍率 | `PalDamageRateAttack` | `1.000000` | 可编辑 |
| 帕鲁受伤倍率 | `PalDamageRateDefense` | `1.000000` | 可编辑 |
| 玩家攻击力倍率 | `PlayerDamageRateAttack` | `1.000000` | 可编辑 |
| 玩家受伤倍率 | `PlayerDamageRateDefense` | `1.000000` | 可编辑 |
| 玩家饱食度下降速度倍率 | `PlayerStomachDecreaceRate` | `1.000000` | 可编辑 |
| 玩家耐力消耗倍率 | `PlayerStaminaDecreaceRate` | `1.000000` | 可编辑 |
| 玩家自然生命恢复倍率 | `PlayerAutoHPRegeneRate` | `1.000000` | 可编辑 |
| 玩家睡眠生命恢复倍率 | `PlayerAutoHpRegeneRateInSleep` | `1.000000` | 可编辑 |
| 帕鲁饱食度下降速度倍率 | `PalStomachDecreaceRate` | `1.000000` | 可编辑 |
| 帕鲁耐力消耗倍率 | `PalStaminaDecreaceRate` | `1.000000` | 可编辑 |
| 帕鲁自然生命恢复倍率 | `PalAutoHPRegeneRate` | `1.000000` | 可编辑 |
| 帕鲁在 Palbox 内生命恢复倍率 | `PalAutoHpRegeneRateInSleep` | `1.000000` | 可编辑 |
| 玩家对战伤害 | `bEnablePlayerToPlayerDamage` | `False` | 可编辑 |
| 友军伤害 | `bEnableFriendlyFire` | `False` | 可编辑 |
| PvP 模式 | `bIsPvP` | `False` | 可编辑 |
| 入侵敌人 | `bEnableInvaderEnemy` | `True` | 可编辑 |

### 世界、建造与据点（19 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 世界难度 | `Difficulty` | `None` | 可编辑 |
| 帕鲁生成随机化模式 | `RandomizerType` | `None` | 可编辑 |
| 随机化种子 | `RandomizerSeed` | 空 | 可编辑 |
| 随机化帕鲁等级 | `bIsRandomizerPalLevelRandom` | `False` | 可编辑 |
| 死亡掉落惩罚 | `DeathPenalty` | `Item` | 可编辑 |
| 巨大帕鲁蛋孵化时间(时) | `PalEggDefaultHatchingTime` | `1.000000` | 可编辑 |
| 建筑生命倍率 | `BuildObjectHpRate` | `1.000000` | 可编辑 |
| 建筑受伤倍率 | `BuildObjectDamageRate` | `1.000000` | 可编辑 |
| 建筑腐蚀倍率 | `BuildObjectDeteriorationDamageRate` | `1.000000` | 可编辑 |
| 采集物生命倍率 | `CollectionObjectHpRate` | `1.000000` | 可编辑 |
| 采集物重生间隔倍率 | `CollectionObjectRespawnSpeedRate` | `1.000000` | 可编辑 |
| 据点最大数量 | `BaseCampMaxNum` | `128` | 可编辑 |
| 每个据点的帕鲁上限 | `BaseCampWorkerMaxNum` | `15` | 可编辑 |
| 每个公会的据点上限 | `BaseCampMaxNumInGuild` | `4` | 可编辑 |
| 限制建筑区域 | `bBuildAreaLimit` | `False` | 可编辑 |
| **新增** 允许敌方营地在据点附近生成 | `bAllowEnemyCampSpawnNearBaseCamp` | `False` | 可编辑 |
| **新增** 启用捕食者帕鲁 | `EnablePredatorBossPal` | `True` | 可编辑 |
| 允许全局 Palbox 导出 | `bAllowGlobalPalboxExport` | `True` | 可编辑 |
| 允许全局 Palbox 导入 | `bAllowGlobalPalboxImport` | `False` | 可编辑 |

### 玩法规则与社交（20 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 硬核模式（死亡后无法复活） | `bHardcore` | `False` | 可编辑 |
| 帕鲁永久丢失 | `bPalLost` | `False` | 可编辑 |
| 硬核死亡后允许重建角色 | `bCharacterRecreateInHardcore` | `False` | 可编辑 |
| 可拾取其他公会死亡掉落 | `bCanPickupOtherGuildDeathPenaltyDrop` | `False` | 可编辑 |
| 启用离线惩罚 | `bEnableNonLoginPenalty` | `True` | 可编辑 |
| 玩家离线后保留角色 | `bExistPlayerAfterLogout` | `False` | 可编辑 |
| 允许防御其他公会玩家 | `bEnableDefenseOtherGuildPlayer` | `False` | 可编辑 |
| 隐藏其他公会据点特效 | `bInvisibleOtherGuildBaseCampAreaFX` | `False` | 可编辑 |
| 快速旅行 | `bEnableFastTravel` | `True` | 可编辑 |
| 仅基地快速旅行 | `bEnableFastTravelOnlyBaseCamp` | `False` | 可编辑 |
| 地图选择出生点 | `bIsStartLocationSelectByMap` | `False` | 可编辑 |
| 启用语音聊天 | `bEnableVoiceChat` | `False` | 可编辑 |
| 语音保持最大音量的距离 | `VoiceChatMaxVolumeDistance` | `3000.000000` | 可编辑 |
| 语音音量降为零的距离 | `VoiceChatZeroVolumeDistance` | `15000.000000` | 可编辑 |
| 禁用科技列表 | `DenyTechnologyList` | 空 | 可编辑 |
| 允许强化生命 | `bAllowEnhanceStat_Health` | `True` | 可编辑 |
| 允许强化攻击 | `bAllowEnhanceStat_Attack` | `True` | 可编辑 |
| 允许强化体力 | `bAllowEnhanceStat_Stamina` | `True` | 可编辑 |
| 允许强化负重 | `bAllowEnhanceStat_Weight` | `True` | 可编辑 |
| 允许强化工作速度 | `bAllowEnhanceStat_WorkSpeed` | `True` | 可编辑 |

### 掉落、复活与公会（15 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 掉落物上限 | `DropItemMaxNum` | `3000` | 可编辑 |
| 特殊掉落物上限 | `DropItemMaxNum_UNKO` | `100` | 可编辑 |
| 掉落物保留时间(时) | `DropItemAliveMaxHours` | `1.000000` | 可编辑 |
| 陨石与补给空投间隔(分) | `SupplyDropSpan` | `180` | 可编辑 |
| 自动清理长期无人公会据点 | `bAutoResetGuildNoOnlinePlayers` | `False` | 可编辑 |
| 无人公会据点清理时限(时) | `AutoResetGuildTimeNoOnlinePlayers` | `72.000000` | 可编辑 |
| 重新加入公会冷却(分) | `GuildRejoinCooldownMinutes` | `0` | 可编辑 |
| 死亡后复活冷却(秒) | `BlockRespawnTime` | `5.000000` | 可编辑 |
| 触发复活惩罚的存活时长阈值(秒) | `RespawnPenaltyDurationThreshold` | `0.000000` | 可编辑 |
| 复活冷却倍率 | `RespawnPenaltyTimeScale` | `2.000000` | 可编辑 |
| 地图显示据点 PvP 掉落数 | `bDisplayPvPItemNumOnWorldMap_BaseCamp` | `False` | 可编辑 |
| 地图显示玩家 PvP 掉落数 | `bDisplayPvPItemNumOnWorldMap_Player` | `False` | 可编辑 |
| PvP 击杀额外掉落物 ID | `AdditionalDropItemWhenPlayerKillingInPvPMode` | `PlayerDropItem` | 可编辑 |
| PvP 额外掉落数量 | `AdditionalDropItemNumWhenPlayerKillingInPvPMode` | `1` | 可编辑 |
| 启用 PvP 额外掉落 | `bAdditionalDropItemWhenPlayerKillingInPvPMode` | `False` | 可编辑 |

### 高级与性能（11 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 物理掉落物上限 | `PhysicsActiveDropItemMaxNum` | `-1` | 可编辑 |
| 建筑数量上限 | `MaxBuildingLimitNum` | `0` | 可编辑 |
| **新增** 每名玩家建筑数量上限 | `MaxBuildingLimitNumPerPlayer` | `0` | 可编辑 |
| 帕鲁同步距离(cm) | `ServerReplicatePawnCullDistance` | `15000.000000` | 可编辑 |
| 容器同步间隔(秒) | `ItemContainerForceMarkDirtyInterval` | `1.000000` | 可编辑 |
| 帕鲁仓库检查间隔(秒) | `PlayerDataPalStorageUpdateCheckTickInterval` | `1.000000` | 可编辑 |
| 公会会长转移检查间隔(秒) | `AutoTransferMasterCheckIntervalSeconds` | `3600.000000` | 可编辑 |
| 公会会长自动转移阈值(天) | `AutoTransferMasterThresholdDays` | `14` | 可编辑 |
| 每帧处理公会数 | `MaxGuildsPerFrame` | `10` | 可编辑 |
| 建筑名称缓存时间(秒) | `BuildingNameDisplayCacheTTLSeconds` | `60` | 可编辑 |
| 显示建筑所属玩家 ID | `bEnableBuildingPlayerUIdDisplay` | `False` | 可编辑 |

### 部署管理（5 项）

| 界面名称 | INI 键 | 游戏默认值 | 编辑方式 |
| --- | --- | --- | --- |
| 游戏端口 | `PublicPort` | `8211` | 部署管理 |
| 查询端口 | `QueryPort` | 部署添加 | 部署管理 |
| RCON 服务 | `RCONEnabled` | `False` | 部署管理 |
| RCON 端口 | `RCONPort` | `25575` | 部署管理 |
| 管理员密码 | `AdminPassword` | 不展示 | 部署管理 |
