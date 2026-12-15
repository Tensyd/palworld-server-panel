const $ = (selector) => document.querySelector(selector);
const $$ = (selector) => Array.from(document.querySelectorAll(selector));

const systemTheme = window.matchMedia("(prefers-color-scheme: dark)");
const systemReducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
// Privacy settings can disable storage even on localhost.
function preference(key, value) {
    const name = "palworld-panel-" + key;
    try {
        if (value === undefined) return localStorage.getItem(name);
        localStorage.setItem(name, value);
    } catch { /* Keep settings in memory for this page. */ }
}
const savedTheme = preference("theme");
const savedOpacity = preference("opaque");

const state = {
    currentTab: "dashboard",
    opaque: savedOpacity == null ? null : savedOpacity === "true",
    logAutoRefresh: true,
    loadingAction: false,
    currentConfig: {},
    configDirty: false,
    configLoaded: false,
    configConfirmResolve: null,
    dialogResolve: null,
    modalInvokers: new WeakMap(),
    series: "cpu",
    tabLensTimer: null,
    saveStatus: null,
    saveSlots: [],
    saveLoading: false,
    saveBusy: false,
    systemHistory: [],
    auditRecords: [],
    auditFilter: "all",
    auditLoading: false,
    updateStatus: null,
    updateLoading: false,
    updateLoadPromise: null,
    installStatus: null,
    installLoading: false,
    installLoadPromise: null,
    modStatus: null,
    mods: [],
    modLoadPromise: null,
    modBusy: false,
    modTrash: [],
    modUploadTarget: null,
    theme: ["light", "dark"].includes(savedTheme) ? savedTheme : "system",
    rawLogLines: [],
    logLevel: "all",
    logSearch: "",
    logAutoScroll: true,
    progressStartedAt: 0,
    progressLastError: "",
    // Identifies the progress dialog that is currently on screen. Long-running
    // pollers capture it and stop writing as soon as it changes, so a stale
    // updater loop cannot paint into a dialog the user opened later.
    progressToken: 0,
    activeAbortController: null,
    saveUploadMaxBytes: 1024 * 1024 * 1024,
    modUploadMaxBytes: 1024 * 1024 * 1024,
    requestGenerations: { status: 0, system: 0, log: 0 },
};

const configGroups = [
    {
        icon: "☰",
        title: "服务器基础",
        fields: [
            ["ServerName", "服务器名称", "text"],
            ["ServerDescription", "服务器描述", "text"],
            ["ServerPassword", "服务器密码", "password"],
            ["ServerPlayerMaxNum", "最大玩家数", "number", { step: "1", min: 1, max: 128 }],
            ["GuildPlayerMaxNum", "公会最大人数", "number", { step: "1", min: 1, max: 100 }],
            ["CoopPlayerMaxNum", "合作模式最大玩家数", "number", { step: "1", min: 1, max: 32 }],
            ["AutoSaveSpan", "自动存档间隔(秒)", "number", { step: "any", min: 1, max: 3600 }],
            ["ChatPostLimitPerMinute", "聊天限速(条/分钟)", "number", { step: "1", min: 0, max: 1000 }],
            ["bShowPlayerList", "显示在线玩家列表", "bool", { hint: "在游戏菜单中显示玩家列表，也可供面板通过 RCON 读取。" }],
            ["bIsMultiplay", "启用多人模式", "bool"],
            ["bEnableAimAssistPad", "手柄瞄准辅助", "bool"],
            ["bEnableAimAssistKeyboard", "键鼠瞄准辅助", "bool"],
            ["bActiveUNKO", "启用 UNKO 特殊规则", "bool"],
            ["bIsShowJoinLeftMessage", "显示加入/离开消息", "bool"],
            ["bIsUseBackupSaveData", "启用游戏内备份存档", "bool"],
        ],
    },
    {
        icon: "◎",
        title: "连接与平台",
        fields: [
            ["CrossplayPlatforms", "允许连接的平台", "platforms"],
            ["PublicIP", "公网 IP", "text", { hint: "社区服务器可指定对外公布的地址，留空使用游戏默认行为。" }],
            ["Region", "服务器地区", "text", { hint: "对应 Region，默认留空。" }],
            ["LogFormatType", "日志格式", "select", [["Text", "纯文本"], ["Json", "JSON"]]],
            ["bUseAuth", "玩家身份验证", "bool", { hint: "默认开启。修改前请确认玩家登录方式。" }],
            ["BanListURL", "封禁名单地址", "text", { hint: "游戏读取的 HTTP 或 HTTPS 地址，请只填写可信来源。" }],
            ["bAllowClientMod", "允许客户端 MOD", "bool"],
            ["RESTAPIEnabled", "启用 REST API", "bool"],
            ["RESTAPIPort", "REST API 端口", "number", { step: "1", min: 1024, max: 65535, hint: "这里只修改游戏端口，容器映射需单独配置。" }],
        ],
    },
    {
        icon: "↗",
        title: "倍率设置",
        fields: [
            ["FishingDifficultyRate", "钓鱼难度倍率", "number", { step: "any", min: 0.1, max: 1 }],
            ["ExpRate", "经验获取倍率", "number", { step: "any", min: 0.1, max: 20 }],
            ["DayTimeSpeedRate", "白天流逝速度倍率", "number", { step: "any", min: 0.1, max: 5 }],
            ["NightTimeSpeedRate", "夜晚流逝速度倍率", "number", { step: "any", min: 0.1, max: 5 }],
            ["WorkSpeedRate", "工作速度倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["ItemWeightRate", "物品重量倍率", "number", { step: "any", min: 0.1, max: 10, hint: "越低物品越轻。" }],
            ["ItemCorruptionMultiplier", "物品腐败速度倍率", "number", { step: "any", min: 0, max: 10, hint: "数值越高，食物等有保质期的物品腐败越快。" }],
            ["MonsterFarmActionSpeedRate", "牧场放牧产出速度倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalCaptureRate", "帕鲁捕获倍率", "number", { step: "any", min: 0.1, max: 5 }],
            ["PalSpawnNumRate", "帕鲁生成数量倍率", "number", { step: "any", min: 0.1, max: 5, hint: "控制野生帕鲁的生成数量；调高会增加服务器性能压力。" }],
            ["CollectionDropRate", "可采集资源掉落数量倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["EnemyDropItemRate", "敌人掉落物数量倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["EquipmentDurabilityDamageRate", "装备耐久损耗倍率", "number", { step: "any", min: 0, max: 10, hint: "0 表示不损耗耐久。" }],
        ],
    },
    {
        icon: "⚔",
        title: "战斗与生存",
        fields: [
            ["PalDamageRateAttack", "帕鲁攻击力倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalDamageRateDefense", "帕鲁受伤倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerDamageRateAttack", "玩家攻击力倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerDamageRateDefense", "玩家受伤倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerStomachDecreaceRate", "玩家饱食度下降速度倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerStaminaDecreaceRate", "玩家耐力消耗倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerAutoHPRegeneRate", "玩家自然生命恢复倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PlayerAutoHpRegeneRateInSleep", "玩家睡眠生命恢复倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalStomachDecreaceRate", "帕鲁饱食度下降速度倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalStaminaDecreaceRate", "帕鲁耐力消耗倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalAutoHPRegeneRate", "帕鲁自然生命恢复倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["PalAutoHpRegeneRateInSleep", "帕鲁在 Palbox 内生命恢复倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["bEnablePlayerToPlayerDamage", "玩家对战伤害", "bool"],
            ["bEnableFriendlyFire", "友军伤害", "bool"],
            ["bIsPvP", "PvP 模式", "bool"],
            ["bEnableInvaderEnemy", "入侵敌人", "bool"],
        ],
    },
    {
        icon: "⌂",
        title: "世界、建造与据点",
        fields: [
            ["Difficulty", "世界难度", "select", [["None", "自定义"], ["Casual", "休闲"], ["Normal", "普通"], ["Hard", "困难"], ["Hardcore", "极限"]]],
            ["RandomizerType", "帕鲁生成随机化模式", "select", [["None", "关闭"], ["Region", "按区域随机"], ["All", "完全随机"]]],
            ["RandomizerSeed", "随机化种子", "text"],
            ["bIsRandomizerPalLevelRandom", "随机化帕鲁等级", "bool"],
            ["DeathPenalty", "死亡掉落惩罚", "select", [["None", "无掉落"], ["Item", "掉落物品（保留装备）"], ["ItemAndEquipment", "掉落物品和装备"], ["All", "掉落物品、装备和队伍帕鲁"]]],
            ["PalEggDefaultHatchingTime", "巨大帕鲁蛋孵化时间(时)", "number", { step: "any", min: 0, max: 240, hint: "其他尺寸的帕鲁蛋会按比例计算孵化时间。" }],
            ["BuildObjectHpRate", "建筑生命倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["BuildObjectDamageRate", "建筑受伤倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["BuildObjectDeteriorationDamageRate", "建筑腐蚀倍率", "number", { step: "any", min: 0, max: 10, hint: "0 表示关闭腐蚀。" }],
            ["CollectionObjectHpRate", "采集物生命倍率", "number", { step: "any", min: 0.1, max: 10 }],
            ["CollectionObjectRespawnSpeedRate", "采集物重生间隔倍率", "number", { step: "any", min: 0.1, max: 10, hint: "控制重生间隔；数值越高，采集物重生越慢。" }],
            ["BaseCampMaxNum", "据点最大数量", "number", { step: "1", min: 1, max: 512 }],
            ["BaseCampWorkerMaxNum", "每个据点的帕鲁上限", "number", { step: "1", min: 1, max: 50, hint: "官方上限为 50；调高会增加服务器性能压力。" }],
            ["BaseCampMaxNumInGuild", "每个公会的据点上限", "number", { step: "1", min: 1, max: 512, hint: "官方上限为 10。面板为兼容旧配置可保留更高值。调高会增加服务器性能压力。" }],
            ["bBuildAreaLimit", "限制建筑区域", "bool"],
            ["bAllowEnemyCampSpawnNearBaseCamp", "允许敌方营地在据点附近生成", "bool"],
            ["EnablePredatorBossPal", "启用捕食者帕鲁", "bool"],
            ["bAllowGlobalPalboxExport", "允许全局 Palbox 导出", "bool"],
            ["bAllowGlobalPalboxImport", "允许全局 Palbox 导入", "bool"],
        ],
    },
    {
        icon: "◎",
        title: "玩法规则与社交",
        fields: [
            ["bHardcore", "硬核模式（死亡后无法复活）", "bool"],
            ["bPalLost", "帕鲁永久丢失", "bool"],
            ["bCharacterRecreateInHardcore", "硬核死亡后允许重建角色", "bool"],
            ["bCanPickupOtherGuildDeathPenaltyDrop", "可拾取其他公会死亡掉落", "bool"],
            ["bEnableNonLoginPenalty", "启用离线惩罚", "bool"],
            ["bExistPlayerAfterLogout", "玩家离线后保留角色", "bool"],
            ["bEnableDefenseOtherGuildPlayer", "允许防御其他公会玩家", "bool"],
            ["bInvisibleOtherGuildBaseCampAreaFX", "隐藏其他公会据点特效", "bool"],
            ["bEnableFastTravel", "快速旅行", "bool"],
            ["bEnableFastTravelOnlyBaseCamp", "仅基地快速旅行", "bool"],
            ["bIsStartLocationSelectByMap", "地图选择出生点", "bool"],
            ["bEnableVoiceChat", "启用语音聊天", "bool"],
            ["VoiceChatMaxVolumeDistance", "语音保持最大音量的距离", "number", { step: "any", min: 0, max: 100000 }],
            ["VoiceChatZeroVolumeDistance", "语音音量降为零的距离", "number", { step: "any", min: 0, max: 100000 }],
            ["DenyTechnologyList", "禁用科技列表", "text", { hint: "用逗号分隔科技 ID，如 PALBOX, RepairBench。留空表示不限制。" }],
            ["bAllowEnhanceStat_Health", "允许强化生命", "bool"],
            ["bAllowEnhanceStat_Attack", "允许强化攻击", "bool"],
            ["bAllowEnhanceStat_Stamina", "允许强化体力", "bool"],
            ["bAllowEnhanceStat_Weight", "允许强化负重", "bool"],
            ["bAllowEnhanceStat_WorkSpeed", "允许强化工作速度", "bool"],
        ],
    },
    {
        icon: "✦",
        title: "掉落、复活与公会",
        fields: [
            ["DropItemMaxNum", "掉落物上限", "number", { step: "1", min: 0, max: 10000, hint: "过高会增加服务器性能压力。" }],
            ["DropItemMaxNum_UNKO", "特殊掉落物上限", "number", { step: "1", min: 0, max: 10000 }],
            ["DropItemAliveMaxHours", "掉落物保留时间(时)", "number", { step: "any", min: 0.1, max: 240 }],
            ["SupplyDropSpan", "陨石与补给空投间隔(分)", "number", { step: "1", min: 1, max: 1440 }],
            ["bAutoResetGuildNoOnlinePlayers", "自动清理长期无人公会据点", "bool", { hint: "达到离线时限后，删除该公会的建筑和据点帕鲁。" }],
            ["AutoResetGuildTimeNoOnlinePlayers", "无人公会据点清理时限(时)", "number", { step: "any", min: 0, max: 720 }],
            ["GuildRejoinCooldownMinutes", "重新加入公会冷却(分)", "number", { step: "1", min: 0, max: 10080 }],
            ["BlockRespawnTime", "死亡后复活冷却(秒)", "number", { step: "any", min: 0, max: 3600 }],
            ["RespawnPenaltyDurationThreshold", "触发复活惩罚的存活时长阈值(秒)", "number", { step: "any", min: 0, max: 3600 }],
            ["RespawnPenaltyTimeScale", "复活冷却倍率", "number", { step: "any", min: 0, max: 10 }],
            ["bDisplayPvPItemNumOnWorldMap_BaseCamp", "地图显示据点 PvP 掉落数", "bool"],
            ["bDisplayPvPItemNumOnWorldMap_Player", "地图显示玩家 PvP 掉落数", "bool"],
            ["AdditionalDropItemWhenPlayerKillingInPvPMode", "PvP 击杀额外掉落物 ID", "text", { hint: "填写游戏物品 ID；仅在启用 PvP 额外掉落时生效。" }],
            ["AdditionalDropItemNumWhenPlayerKillingInPvPMode", "PvP 额外掉落数量", "number", { step: "1", min: 0, max: 100 }],
            ["bAdditionalDropItemWhenPlayerKillingInPvPMode", "启用 PvP 额外掉落", "bool"],
        ],
    },
    {
        icon: "⚙",
        title: "高级与性能",
        fields: [
            ["PhysicsActiveDropItemMaxNum", "物理掉落物上限", "number", { step: "1", min: -1, max: 10000, hint: "-1 使用游戏默认值；调高会增加性能压力。" }],
            ["MaxBuildingLimitNum", "建筑数量上限", "number", { step: "1", min: 0, max: 100000, hint: "0 表示不限制。过高会增加性能压力。" }],
            ["MaxBuildingLimitNumPerPlayer", "每名玩家建筑数量上限", "number", { step: "1", min: 0, hint: "0 表示不限制每名玩家的建筑数。" }],
            ["ServerReplicatePawnCullDistance", "帕鲁同步距离(cm)", "number", { step: "any", min: 5000, max: 15000, hint: "官方支持 5000 - 15000；较高数值会增加网络与 CPU 压力。" }],
            ["ItemContainerForceMarkDirtyInterval", "容器同步间隔(秒)", "number", { step: "any", min: 0.1, max: 60, hint: "较低数值会增加服务器负载。" }],
            ["PlayerDataPalStorageUpdateCheckTickInterval", "帕鲁仓库检查间隔(秒)", "number", { step: "any", min: 0.1, max: 60, hint: "较低数值会增加服务器负载。" }],
            ["AutoTransferMasterCheckIntervalSeconds", "公会会长转移检查间隔(秒)", "number", { step: "any", min: 60, max: 604800 }],
            ["AutoTransferMasterThresholdDays", "公会会长自动转移阈值(天)", "number", { step: "1", min: 0, max: 365 }],
            ["MaxGuildsPerFrame", "每帧处理公会数", "number", { step: "1", min: 1, max: 1000, hint: "较高数值会增加 CPU 压力。" }],
            ["BuildingNameDisplayCacheTTLSeconds", "建筑名称缓存时间(秒)", "number", { step: "1", min: 0, max: 3600 }],
            ["bEnableBuildingPlayerUIdDisplay", "显示建筑所属玩家 ID", "bool"],
        ],
    },
];

const configDefaults = {
    Difficulty: "None",
    RandomizerType: "None",
    RandomizerSeed: "",
    bIsRandomizerPalLevelRandom: "False",
    DayTimeSpeedRate: "1.000000",
    NightTimeSpeedRate: "1.000000",
    ExpRate: "1.000000",
    PalCaptureRate: "1.000000",
    PalSpawnNumRate: "1.000000",
    PalDamageRateAttack: "1.000000",
    PalDamageRateDefense: "1.000000",
    PlayerDamageRateAttack: "1.000000",
    PlayerDamageRateDefense: "1.000000",
    PlayerStomachDecreaceRate: "1.000000",
    PlayerStaminaDecreaceRate: "1.000000",
    PlayerAutoHPRegeneRate: "1.000000",
    PlayerAutoHpRegeneRateInSleep: "1.000000",
    PalStomachDecreaceRate: "1.000000",
    PalStaminaDecreaceRate: "1.000000",
    PalAutoHPRegeneRate: "1.000000",
    PalAutoHpRegeneRateInSleep: "1.000000",
    BuildObjectHpRate: "1.000000",
    BuildObjectDamageRate: "1.000000",
    BuildObjectDeteriorationDamageRate: "1.000000",
    CollectionDropRate: "1.000000",
    CollectionObjectHpRate: "1.000000",
    CollectionObjectRespawnSpeedRate: "1.000000",
    EnemyDropItemRate: "1.000000",
    DeathPenalty: "Item",
    bEnablePlayerToPlayerDamage: "False",
    bEnableFriendlyFire: "False",
    bEnableInvaderEnemy: "True",
    DropItemMaxNum: "3000",
    PhysicsActiveDropItemMaxNum: "-1",
    DropItemMaxNum_UNKO: "100",
    BaseCampMaxNum: "128",
    BaseCampWorkerMaxNum: "15",
    BaseCampMaxNumInGuild: "4",
    DropItemAliveMaxHours: "1.000000",
    bAutoResetGuildNoOnlinePlayers: "False",
    AutoResetGuildTimeNoOnlinePlayers: "72.000000",
    GuildPlayerMaxNum: "20",
    PalEggDefaultHatchingTime: "1.000000",
    WorkSpeedRate: "1.000000",
    AutoSaveSpan: "30.000000",
    bIsPvP: "False",
    bHardcore: "False",
    bPalLost: "False",
    bCharacterRecreateInHardcore: "False",
    bCanPickupOtherGuildDeathPenaltyDrop: "False",
    bEnableNonLoginPenalty: "True",
    bEnableFastTravel: "True",
    bEnableFastTravelOnlyBaseCamp: "False",
    bIsStartLocationSelectByMap: "False",
    bExistPlayerAfterLogout: "False",
    bEnableDefenseOtherGuildPlayer: "False",
    bInvisibleOtherGuildBaseCampAreaFX: "False",
    bBuildAreaLimit: "False",
    ItemWeightRate: "1.000000",
    CoopPlayerMaxNum: "4",
    ServerName: "Default Palworld Server",
    ServerPlayerMaxNum: "32",
    CrossplayPlatforms: "(Steam,Xbox,PS5,Mac)",
    PublicIP: "",
    Region: "",
    LogFormatType: "Text",
    bUseAuth: "True",
    BanListURL: "https://b.palworldgame.com/api/banlist.txt",
    bAllowEnemyCampSpawnNearBaseCamp: "False",
    FishingDifficultyRate: "1.000000",
    MaxBuildingLimitNumPerPlayer: "0",
    ServerDescription: "",
    ServerPassword: "",
    bAllowClientMod: "True",
    RESTAPIEnabled: "False",
    RESTAPIPort: "8212",
    bShowPlayerList: "False",
    ChatPostLimitPerMinute: "30",
    bIsUseBackupSaveData: "True",
    EnablePredatorBossPal: "True",
    bIsMultiplay: "False",
    bActiveUNKO: "False",
    bEnableAimAssistPad: "True",
    bEnableAimAssistKeyboard: "False",
    bIsShowJoinLeftMessage: "True",
    SupplyDropSpan: "180",
    MaxBuildingLimitNum: "0",
    ServerReplicatePawnCullDistance: "15000.000000",
    bAllowGlobalPalboxExport: "True",
    bAllowGlobalPalboxImport: "False",
    EquipmentDurabilityDamageRate: "1.000000",
    ItemContainerForceMarkDirtyInterval: "1.000000",
    PlayerDataPalStorageUpdateCheckTickInterval: "1.000000",
    ItemCorruptionMultiplier: "1.000000",
    MonsterFarmActionSpeedRate: "1.000000",
    DenyTechnologyList: "",
    GuildRejoinCooldownMinutes: "0",
    AutoTransferMasterCheckIntervalSeconds: "3600.000000",
    AutoTransferMasterThresholdDays: "14",
    MaxGuildsPerFrame: "10",
    BlockRespawnTime: "5.000000",
    RespawnPenaltyDurationThreshold: "0.000000",
    RespawnPenaltyTimeScale: "2.000000",
    bDisplayPvPItemNumOnWorldMap_BaseCamp: "False",
    bDisplayPvPItemNumOnWorldMap_Player: "False",
    AdditionalDropItemWhenPlayerKillingInPvPMode: "PlayerDropItem",
    AdditionalDropItemNumWhenPlayerKillingInPvPMode: "1",
    bAdditionalDropItemWhenPlayerKillingInPvPMode: "False",
    bEnableVoiceChat: "False",
    VoiceChatMaxVolumeDistance: "3000.000000",
    VoiceChatZeroVolumeDistance: "15000.000000",
    bAllowEnhanceStat_Health: "True",
    bAllowEnhanceStat_Attack: "True",
    bAllowEnhanceStat_Stamina: "True",
    bAllowEnhanceStat_Weight: "True",
    bAllowEnhanceStat_WorkSpeed: "True",
    bEnableBuildingPlayerUIdDisplay: "False",
    BuildingNameDisplayCacheTTLSeconds: "60",
};

const booleanFields = new Set(configGroups.flatMap(group =>
    group.fields.filter(([, , type]) => type === "bool").map(([key]) => key)
));

const stringFields = new Set(configGroups.flatMap(group =>
    group.fields.filter(([, , type]) => type === "text" || type === "password").map(([key]) => key)
));

function stripQuotes(value) {
    const text = String(value ?? "");
    if (text.length >= 2 && text[0] === '"' && text.at(-1) === '"') {
        return text.slice(1, -1).replace(/\\(["\\])/g, "$1");
    }
    return text;
}

function normalizeSubmitValue(key, value) {
    const text = stripQuotes(value);
    if (key === "DenyTechnologyList" || key === "CrossplayPlatforms") {
        const list = text.trim().replace(/^\((.*)\)$/, "$1").replaceAll("，", ",");
        const items = list.split(",").map(item => stripQuotes(item.trim())).filter(Boolean);
        return [...new Set(items)].join(",");
    }
    if (stringFields.has(key)) return text;
    const trimmed = String(value ?? "").trim();
    if (booleanFields.has(key)) {
        if (/^(true|1)$/i.test(text)) return "True";
        if (/^(false|0)$/i.test(text)) return "False";
    }
    return trimmed;
}

function setMessage(el, text, type = "") {
    if (!el) return;
    el.textContent = text;
    el.className = `message ${type ? `is-${type}` : ""}`.trim();
    if (["configMsg", "saveMsg", "modMsg", "updateMsg", "installMsg", "auditMsg"].includes(el.id)) el.classList.add("panel-message");
}

function showModal(modal, initialFocus, invoker = document.activeElement) {
    if (!modal.classList.contains("is-open")) state.modalInvokers.set(modal, invoker);
    modal.setAttribute("aria-hidden", "false");
    modal.classList.add("is-open");
    const surface = modal.querySelector(".modal-card");
    surface.tabIndex = -1;
    surface.focus({ preventScroll: true });
    $(".app-shell").inert = true;
    if (initialFocus) {
        queueMicrotask(() => {
            if (modal.classList.contains("is-open") && initialFocus.isConnected) {
                initialFocus.focus({ preventScroll: true });
            }
        });
    }
}

function hideModal(modal) {
    const invoker = state.modalInvokers.get(modal);
    state.modalInvokers.delete(modal);
    modal.classList.remove("is-open");
    if (modal.contains(document.activeElement)) document.activeElement.blur();
    modal.setAttribute("aria-hidden", "true");
    if ($(".modal-backdrop.is-open")) return;
    $(".app-shell").inert = false;

    // A confirmation can immediately start a progress dialog or re-enable its
    // opener in the awaiting handler. Restore focus after that handler runs.
    queueMicrotask(() => {
        if ($(".modal-backdrop.is-open")) return;
        const target = invoker instanceof HTMLElement && invoker.isConnected
            && !invoker.matches("body, :disabled") ? invoker : $(".tab-button.is-active");
        target?.focus({ preventScroll: true });
    });
}

function handleModalKeydown(event) {
    const modal = $$(".modal-backdrop.is-open").at(-1);
    if (!modal) return;
    if (event.key === "Escape") {
        event.preventDefault();
        if (modal.id === "configConfirmModal") {
            closeConfigDiffConfirm(false);
        } else if (!modal.classList.contains("is-progress") || $("#dialogSubmit").style.display !== "none") {
            closeDialog(null);
        }
        return;
    }
    if (event.key !== "Tab") return;
    const controls = Array.from(modal.querySelectorAll("button, input, select, textarea, a[href], [role=slider][tabindex]"))
        .filter((control) => !control.matches(":disabled") && control.tabIndex >= 0 && control.getClientRects().length);
    if (!controls.length) {
        event.preventDefault();
        return;
    }
    const active = document.activeElement;
    const first = controls[0];
    const last = controls.at(-1);
    const boundary = event.shiftKey ? first : last;
    if (active === boundary || !controls.includes(active)) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
    }
}

function closeDialog(result = null) {
    const modal = $("#interactionModal");
    if (!modal) return;
    // Leaving a progress dialog invalidates whoever was driving it. Without
    // this, a poller would keep calling setProgressStep()/finishProgressDialog()
    // and those write into #dialogBody -- which by then may be a completely
    // different dialog.
    if (modal.classList.contains("is-progress")) state.progressToken += 1;
    modal.classList.remove("is-danger", "is-progress");
    setGlassConfirm("");
    if (state.dialogResolve) {
        state.dialogResolve(result);
        state.dialogResolve = null;
    }
    hideModal(modal);
    $("#dialogBody").replaceChildren();
}

function createDialogField(field) {
    const wrapper = document.createElement("div");
    wrapper.className = "dialog-field";
    const label = document.createElement("label");
    label.textContent = field.label;
    const input = document.createElement(field.type === "textarea" ? "textarea" : "input");
    input.name = field.name;
    input.id = "dialog-field-" + field.name;
    label.htmlFor = input.id;
    input.value = field.value || "";
    input.placeholder = field.placeholder || "";
    input.required = Boolean(field.required);
    if (field.type && field.type !== "textarea") input.type = field.type;
    if (field.pattern) input.pattern = field.pattern;
    if (field.inputMode) input.inputMode = field.inputMode;
    wrapper.append(label, input);
    if (field.hint) {
        const hint = document.createElement("small");
        hint.id = input.id + "-hint";
        hint.textContent = field.hint;
        input.setAttribute("aria-describedby", hint.id);
        wrapper.appendChild(hint);
    }
    return wrapper;
}

function openDialog(options = {}) {
    const modal = $("#interactionModal");
    const body = $("#dialogBody");
    const submit = $("#dialogSubmit");
    const cancel = $("#dialogCancel");
    if (!modal || !body || !submit || !cancel) return Promise.resolve(null);

    $("#dialogEyebrow").textContent = "";
    $("#dialogTitle").textContent = options.title || "确认操作";
    $("#dialogText").textContent = options.text || "";
    submit.textContent = options.submitText || "确认";
    cancel.textContent = options.cancelText || "取消";
    submit.className = `primary ${options.danger ? "danger" : ""}`.trim();
    cancel.style.display = options.hideCancel ? "none" : "";
    const slide = options.danger && !options.fields?.length && !options.progress && !options.hideSubmit;
    setGlassConfirm(slide ? submit.textContent : "");
    submit.style.display = options.hideSubmit || slide ? "none" : "";
    submit.removeAttribute("form");
    submit.type = "button";
    submit.onclick = null;
    body.replaceChildren();
    let form;
    modal.classList.toggle("is-danger", Boolean(options.danger));
    modal.classList.toggle("is-progress", Boolean(options.progress));

    if (options.progress) {
        state.progressToken += 1;
        state.progressStartedAt = Date.now();
        state.progressLastError = "";
        const list = document.createElement("div");
        list.className = "progress-steps";
        (options.steps || []).forEach((step, index) => {
            const item = document.createElement("div");
            item.className = `progress-step ${index === 0 ? "is-active" : ""}`;
            item.dataset.stepIndex = String(index);
            const dot = document.createElement("span");
            dot.className = "progress-dot";
            const text = document.createElement("div");
            const title = document.createElement("b");
            title.textContent = step;
            const msg = document.createElement("small");
            msg.textContent = index === 0 ? "准备中..." : "等待中";
            text.append(title, msg);
            item.append(dot, text);
            list.appendChild(item);
        });
        body.appendChild(list);
        const meter = document.createElement("div");
        meter.className = "progress-meter";
        meter.setAttribute("role", "progressbar");
        meter.setAttribute("aria-label", "任务进度");
        meter.setAttribute("aria-valuemin", "0");
        meter.setAttribute("aria-valuemax", "100");
        meter.setAttribute("aria-valuenow", "0");
        meter.innerHTML = `<span></span>`;
        const summary = document.createElement("div");
        summary.className = "progress-summary";
        summary.setAttribute("role", "status");
        summary.textContent = "准备执行...";
        body.append(meter, summary);
    } else if (options.fields?.length) {
        form = document.createElement("form");
        form.id = "interactionDialogForm";
        form.className = "dialog-form";
        form.noValidate = true;
        form.append(...options.fields.map(createDialogField));
        body.appendChild(form);
        submit.setAttribute("form", form.id);
        submit.type = "submit";
    } else if (options.details) {
        const details = document.createElement("div");
        details.className = "dialog-details";
        details.textContent = options.details;
        body.appendChild(details);
    }

    const firstField = body.querySelector("input, textarea");
    showModal(modal, firstField ?? (options.progress || options.hideCancel ? null : cancel));

    return new Promise((resolve) => {
        state.dialogResolve = resolve;
        const submitDialog = () => {
            if (options.progress) return;
            if (form) {
                const values = {};
                let firstInvalid;
                options.fields.forEach((field) => {
                    const input = form.elements.namedItem(field.name);
                    let error = "";
                    if (input.required && !input.value.trim()) error = "请填写此项";
                    else if (input.validity.patternMismatch) error = field.hint || input.validationMessage;
                    if (error) {
                        input.classList.add("is-invalid");
                        window.PalworldGlassFields?.showError(input, error, { focus: !firstInvalid });
                        firstInvalid ??= input;
                    } else {
                        input.classList.remove("is-invalid");
                        window.PalworldGlassFields?.clearError(input);
                    }
                    values[input.name] = input.value;
                });
                if (firstInvalid) {
                    showToast("请检查标记的内容", "warn");
                    return;
                }
                closeDialog(values);
                return;
            }
            closeDialog(true);
        };
        if (form) {
            form.addEventListener("submit", (event) => {
                event.preventDefault();
                submitDialog();
            });
        } else {
            submit.onclick = submitDialog;
        }
        cancel.onclick = () => {
            if (options.progress && typeof options.onCancel === "function") {
                options.onCancel();
                return;
            }
            closeDialog(null);
        };
        $("#dialogClose").onclick = () => {
            if (options.progress && typeof options.onCancel === "function") {
                options.onCancel();
                return;
            }
            closeDialog(null);
        };
    });
}

function setProgressStep(index, status = "active", message = "") {
    const item = $(`#interactionModal [data-step-index="${index}"]`);
    if (!item) return;
    item.classList.remove("is-active", "is-done", "is-error");
    item.classList.add(status === "done" ? "is-done" : status === "error" ? "is-error" : "is-active");
    const small = item.querySelector("small");
    if (small) small.textContent = message || (status === "done" ? "完成" : status === "error" ? "失败" : "进行中...");
    if (status === "error") state.progressLastError = message || "操作失败";
    const steps = $$("#interactionModal .progress-step");
    const done = steps.filter((step) => step.classList.contains("is-done")).length;
    const activeIndex = steps.findIndex((step) => step.classList.contains("is-active"));
    const progress = steps.length ? ((done + (activeIndex >= 0 ? 0.35 : 0)) / steps.length) * 100 : 0;
    const bar = $("#interactionModal .progress-meter span");
    if (bar) {
        bar.style.width = `${Math.max(5, Math.min(100, progress))}%`;
        bar.parentElement.setAttribute("aria-valuenow", String(Math.round(progress)));
    }
    const summary = $("#interactionModal .progress-summary");
    if (summary) summary.textContent = message || (status === "done" ? "步骤完成" : status === "error" ? "步骤失败" : "正在执行...");
}

function openProgressDialog(title, steps, text = "", options = {}) {
    return openDialog({
        eyebrow: "Progress",
        title,
        text,
        steps,
        progress: true,
        hideCancel: !options.cancelable,
        hideSubmit: true,
        cancelText: options.cancelText || "取消",
        onCancel: options.onCancel,
    });
}

function finishProgressDialog(message, type = "success") {
    const elapsed = state.progressStartedAt ? Math.max(0, Math.round((Date.now() - state.progressStartedAt) / 1000)) : 0;
    $("#dialogText").textContent = message;
    const summary = $("#interactionModal .progress-summary");
    if (summary) {
        const resultText = type === "error" ? "操作失败" : type === "warn" ? "需要确认" : "操作完成";
        summary.textContent = `${resultText} · 耗时 ${elapsed} 秒`;
    }
    const bar = $("#interactionModal .progress-meter span");
    if (bar && type === "success") {
        bar.style.width = "100%";
        bar.parentElement.setAttribute("aria-valuenow", "100");
    }
    if (bar) bar.parentElement.dataset.result = type;
    const body = $("#dialogBody");
    const oldCopy = $("#interactionModal .copy-error-btn");
    if (oldCopy) oldCopy.remove();
    if (type === "error" && body) {
        const copy = document.createElement("button");
        copy.type = "button";
        copy.className = "secondary copy-error-btn";
        copy.textContent = "复制错误日志";
        copy.addEventListener("click", async () => {
            try {
                await navigator.clipboard.writeText(state.progressLastError || message || "操作失败");
                showToast("错误日志已复制", "success");
            } catch {
                showToast("复制失败，请手动选择错误文本", "warn");
            }
        });
        body.appendChild(copy);
    }
    const submit = $("#dialogSubmit");
    const cancel = $("#dialogCancel");
    const shouldFocus = document.activeElement === cancel || document.activeElement === $("#interactionModal .modal-card");
    cancel.style.display = "none";
    $("#dialogClose").onclick = () => closeDialog(true);
    submit.textContent = "完成";
    submit.style.display = "";
    submit.className = `primary ${type === "error" ? "danger" : ""}`.trim();
    submit.onclick = () => closeDialog(true);
    if (shouldFocus) submit.focus({ preventScroll: true });
}

function formatBytes(bytes) {
    const value = Number(bytes || 0);
    if (!value) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
    return `${(value / (1024 ** index)).toFixed(index ? 1 : 0)} ${units[index]}`;
}

function formatOptional(value, fallback = "-") {
    return value === undefined || value === null || value === "" ? fallback : String(value);
}

function updateUploadLimit(kind, data) {
    const specificKey = kind === "save" ? "save_upload_max_bytes" : "mod_upload_max_bytes";
    const sources = [data, data?.status, data?.limits, data?.upload_limits, data?.status?.limits];
    const keys = [specificKey, "upload_max_bytes", "max_upload_bytes", "upload_limit_bytes", "max_file_size", "max_content_length"];
    for (const source of sources) {
        if (!source || typeof source !== "object") continue;
        for (const key of keys) {
            const value = Number(source[key]);
            if (Number.isFinite(value) && value > 0) {
                state[kind === "save" ? "saveUploadMaxBytes" : "modUploadMaxBytes"] = value;
                return;
            }
        }
    }
}

function effectiveMotion() {
    return systemReducedMotion.matches ? "off" : "luxe";
}

function resolvedTheme() {
    if (state.theme !== "system") return state.theme;
    return systemTheme.matches ? "dark" : "light";
}

function applyPreferences() {
    const theme = resolvedTheme();
    const motion = effectiveMotion();
    const themeChanged = document.body.dataset.theme !== theme;
    document.body.dataset.theme = theme;
    document.body.dataset.motion = motion;
    $("#themeSelect") && ($("#themeSelect").value = state.theme);
    if (motion === "off") $(".tabs")?.classList.remove("is-travelling");
    const nextTheme = theme === "dark" ? "切换到浅色" : "切换到深色";
    $("#themeShortcut").title = nextTheme;
    $("#themeShortcut").setAttribute("aria-label", nextTheme);
    if (themeChanged && state.systemHistory.length) renderSystemCharts();
}

function setTheme(value) {
    state.theme = value;
    preference("theme", value);
    applyPreferences();
}

function abortActiveRequest() {
    if (!state.activeAbortController) return;
    state.activeAbortController.abort();
    state.activeAbortController = null;
    state.progressLastError = "请求已取消";
    showToast("已取消当前请求", "warn");
}

async function api(path, options = {}) {
    const { timeout = 30000, controller, feedback, ...fetchOptions } = options;
    const completeFeedback = beginGlassAction(feedback);
    const activeController = controller || (timeout ? new AbortController() : null);
    let timer = null;
    if (activeController && timeout) {
        timer = setTimeout(() => activeController.abort(), timeout);
        fetchOptions.signal = activeController.signal;
    } else if (activeController) {
        fetchOptions.signal = activeController.signal;
    }
    try {
        const response = await fetch(path, fetchOptions);
        const data = await response.json().catch(() => ({}));
        if (!response.ok) {
            const error = new Error(data.message || `请求失败 (${response.status})`);
            // Keep the body: panels send structured detail (status, steps,
            // install checks) alongside the failure message, and throwing a
            // bare Error used to drop all of it on the floor.
            error.status = response.status;
            error.payload = data;
            throw error;
        }
        completeFeedback?.(data.success !== false);
        return data;
    } catch (error) {
        completeFeedback?.(false);
        if (error.name === "AbortError") {
            throw new Error("请求已取消或超时");
        }
        throw error;
    } finally {
        if (timer) clearTimeout(timer);
    }
}

const mobileLayout = window.matchMedia("(max-width: 960px)");
const transparencyMedia = window.matchMedia("(prefers-reduced-transparency: reduce)");

function applyTransparency() {
    const opaque = state.opaque ?? transparencyMedia.matches;
    document.body.toggleAttribute("data-opaque", opaque);
    $("#reduceTransparency").checked = opaque;
}

function openNavigation(open, restoreFocus = true) {
    const show = mobileLayout.matches && open;
    document.body.classList.toggle("nav-open", show);
    $("#morePages").setAttribute("aria-expanded", String(show));
    $(".workspace").inert = show;
    $(".phone-dock").inert = show;
    if (show) {
        $(".preferences").open = false;
        updateTabIndicator({ reveal: true });
        $(".tab-button.is-active").focus({ preventScroll: true });
    } else if (restoreFocus && mobileLayout.matches) {
        $(".phone-dock [aria-current]").focus({ preventScroll: true });
    }
}

function highlightPhoneTab(tab) {
    const items = $$(".phone-dock button");
    const item = items.find(button => button.dataset.page === tab) || $("#morePages");
    for (const button of items) {
        if (button === item) button.setAttribute("aria-current", "page");
        else button.removeAttribute("aria-current");
    }
    $(".phone-dock").style.setProperty("--index", items.indexOf(item));
}

function bindWorkspace() {
    const prefs = $(".preferences");
    const trigger = prefs.querySelector("summary");
    $("#themeShortcut").addEventListener("click", () => setTheme(resolvedTheme() === "dark" ? "light" : "dark"));
    $("#reduceTransparency").addEventListener("change", event => {
        state.opaque = event.target.checked;
        preference("opaque", state.opaque);
        applyTransparency();
    });
    transparencyMedia.addEventListener("change", applyTransparency);
    applyTransparency();
    document.addEventListener("pointerdown", event => {
        if (prefs.open && !prefs.contains(event.target)) prefs.open = false;
    });
    document.addEventListener("focusin", event => {
        if (prefs.open && !prefs.contains(event.target)) prefs.open = false;
    });
    document.addEventListener("keydown", event => {
        if (event.key !== "Escape") return;
        if (prefs.open) {
            prefs.open = false;
            trigger.focus();
        }
        if (document.body.classList.contains("nav-open")) openNavigation(false);
    });
    $("#morePages").addEventListener("click", () => openNavigation(true));
    $(".nav-curtain").addEventListener("click", () => openNavigation(false));
    $(".close-nav").addEventListener("click", () => openNavigation(false));
    mobileLayout.addEventListener("change", () => {
        if (document.body.classList.contains("nav-open")) openNavigation(false, false);
        updateTabIndicator({ reveal: true });
    });
    for (const button of $$("[data-page]")) {
        button.addEventListener("click", () => {
            switchTab(button.dataset.page);
            if (button.closest(".phone-dock")) window.scrollTo({ top: 0, behavior: "instant" });
        });
    }
    $("#copyWorld").addEventListener("click", async () => {
        const code = $("#dashboardSaveWorld");
        try {
            await navigator.clipboard.writeText(code.textContent);
            showToast("已复制世界 ID", "success");
        } catch {
            const range = document.createRange();
            range.selectNodeContents(code);
            const selection = getSelection();
            selection.removeAllRanges();
            selection.addRange(range);
            showToast("已选中世界 ID，可手动复制", "info");
        }
    });
    for (const button of $$("[data-metric], [data-series]")) {
        button.addEventListener("click", () => {
            const key = button.dataset.metric || button.dataset.series;
            if (key === "players") return switchTab("players");
            state.series = key;
            $$(".chart-options button").forEach(option => option.classList.toggle("is-active", option.dataset.series === key));
            renderSystemCharts();
            if (button.dataset.metric && mobileLayout.matches) {
                $(".telemetry").scrollIntoView({ block: "nearest", behavior: effectiveMotion() === "off" ? "instant" : "smooth" });
            }
        });
    }
    const plot = $("#systemChart");
    plot.addEventListener("pointermove", event => {
        const bounds = plot.getBoundingClientRect();
        renderSystemCharts(event.clientX - bounds.left);
    });
    plot.addEventListener("pointerleave", () => renderSystemCharts());
    plot.addEventListener("pointercancel", () => renderSystemCharts());
    new ResizeObserver(() => renderSystemCharts()).observe(plot);
}

function updateTabIndicator({ animate = false, reveal = false } = {}) {
    const list = $(".tabs");
    const active = list.querySelector(".tab-button.is-active");
    if (!active?.offsetWidth) return;
    if (animate && effectiveMotion() !== "off") {
        clearTimeout(state.tabLensTimer);
        list.classList.add("is-travelling");
        state.tabLensTimer = setTimeout(() => list.classList.remove("is-travelling"), 450);
    }
    const { offsetTop: top, offsetLeft: left, offsetHeight: height, offsetWidth: width } = active;
    list.style.setProperty("--tab-x", left + "px");
    list.style.setProperty("--tab-y", top + "px");
    list.style.setProperty("--tab-h", height + "px");
    list.style.setProperty("--tab-w", width + "px");
    list.classList.add("has-indicator");
    if (!reveal) return;
    const min = top + height - list.clientHeight;
    const target = Math.max(min, Math.min(list.scrollTop, top));
    if (target !== list.scrollTop) list.scrollTo({ top: target, behavior: animate && effectiveMotion() === "luxe" ? "smooth" : "instant" });
}

function handleTabKeydown(event, index, tabs) {
    const step = ["ArrowRight", "ArrowDown"].includes(event.key) ? 1 : ["ArrowLeft", "ArrowUp"].includes(event.key) ? -1 : 0;
    let next = null;
    if (step) next = (index + step + tabs.length) % tabs.length;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = tabs.length - 1;
    if (next === null) return;
    event.preventDefault();
    tabs[next].focus({ preventScroll: true });
    switchTab(tabs[next].dataset.tab);
}

function enhanceTabs() {
    // The strip is plain buttons with no ARIA wiring; announce it as a tablist
    // and let the keyboard reach it (arrow keys, Home/End) without editing ten
    // buttons by hand.
    const tabs = $$(".tab-button");
    const list = $(".tabs");
    if (!list) return;
    list.setAttribute("role", "tablist");
    list.setAttribute("aria-orientation", "vertical");
    const lensObserver = new ResizeObserver(() => updateTabIndicator());
    lensObserver.observe(list);
    tabs.forEach((button, index) => {
        const name = button.dataset.tab;
        const panel = $(`#tab-${name}`);
        button.id = `tabbtn-${name}`;
        button.setAttribute("role", "tab");
        button.setAttribute("aria-controls", `tab-${name}`);
        const active = button.classList.contains("is-active");
        button.setAttribute("aria-selected", active ? "true" : "false");
        button.tabIndex = active ? 0 : -1;
        if (panel) {
            panel.setAttribute("role", "tabpanel");
            panel.setAttribute("aria-labelledby", button.id);
            panel.tabIndex = 0;
            panel.hidden = !active;
        }
        lensObserver.observe(button);
        button.addEventListener("keydown", (event) => handleTabKeydown(event, index, tabs));
    });
}

function switchTab(tab) {
    if (state.currentTab === tab) {
        updateTabIndicator({ reveal: true });
        return;
    }
    const nextPanel = $(`#tab-${tab}`);
    if (!nextPanel) return;

    state.currentTab = tab;
    highlightPhoneTab(tab);
    $$(".tab-button").forEach((button) => {
        const active = button.dataset.tab === tab;
        button.classList.toggle("is-active", active);
        button.setAttribute("aria-selected", active ? "true" : "false");
        // Only the selected tab stays in the tab order, per the ARIA tabs
        // pattern: Tab moves into the strip, arrows move inside it.
        button.tabIndex = active ? 0 : -1;
    });
    updateTabIndicator({ animate: true, reveal: true });

    $$(".tab-panel").forEach((panel) => {
        const active = panel === nextPanel;
        panel.hidden = !active;
        panel.classList.toggle("is-active", active);
        panel.classList.toggle("is-entering", active && effectiveMotion() !== "off");
    });
    if (window.scrollY) window.scrollTo({ top: 0, behavior: "instant" });

    if (tab === "dashboard") {
        renderSystemCharts();
        refreshAll();
    }
    if (tab === "config") {
        if (state.configDirty) {
            setMessage($("#configMsg"), "保留了尚未保存的配置改动。", "warn");
        } else {
            loadConfig();
        }
    }
    if (tab === "log") loadLog();
    if (tab === "saves") loadSaves();
    if (tab === "mods") loadMods();
    if (tab === "update") loadUpdateStatus();
    if (tab === "install") loadInstallStatus();
    if (tab === "audit") loadAudit();
}

function setStatusBadge(text, status) {
    const badge = $("#statusBadge");
    if (badge.textContent !== text) {
        badge.textContent = text;
        if (effectiveMotion() !== "off") {
            badge.animate([
                { opacity: .58, scale: ".94 1.05" },
                { opacity: 1, scale: "1.035 1" },
                { opacity: 1, scale: "1 1" },
            ], { duration: 260, easing: "cubic-bezier(.2,.75,.25,1)" });
        }
    }
    badge.className = `status-pill ${status}`;
}

function renderStatus(data) {
    const { status, info } = data;
    const players = Array.isArray(info.online_players) ? info.online_players : [];
    const playersQueryOk = Boolean(info.players_query_ok);
    const playerListEnabled = Boolean(info.player_list_enabled);
    const playerTotal = players.length;
    const playerSource = info.players_source || "none";
    const playerSourceLabels = { rest: "REST API", rcon: "RCON 回退", none: "不可用" };
    const playerCountAvailable = playersQueryOk;
    const maxPlayers = info.max_players || "0";
    const dockerPending = status.backend === "docker" && status.container_running && !status.ready;
    const phaseLabels = {
        installing: "安装中",
        retrying: "重试中",
        steamcmd: "安装中",
        starting: "启动中",
        failed: "安装失败",
        error: "异常",
    };
    const statusText = dockerPending ? (phaseLabels[status.phase] || "准备中") : (status.running ? "运行中" : "已停止");
    const statusClass = dockerPending && status.phase !== "failed" && status.phase !== "error" ? "is-loading" : status.running ? "is-online" : "is-offline";

    setStatusBadge(statusText, statusClass);

    const available = value => value && value !== "N/A" && value !== "-";
    for (const [id, value] of [["gameVersion", info.game_version], ["gamePort", info.port]]) {
        const el = $("#" + id);
        el.parentElement.hidden = !available(value);
        el.textContent = value || "";
    }
    const maxPlayerNumber = Math.max(0, Number(maxPlayers || 0));
    const playerPercent = playerCountAvailable && maxPlayerNumber ? (playerTotal / maxPlayerNumber) * 100 : 0;
    renderMetric("playerRingCount", playerCountAvailable ? playerTotal : null, " / " + maxPlayers, playerPercent);
    $("#playerDetail").textContent = !playerCountAvailable ? "列表不可用"
        : maxPlayerNumber ? "剩余 " + Math.max(0, maxPlayerNumber - playerTotal) + " 个名额" : "人数上限未知";
    $("#serverName").textContent = available(info.server_name) ? info.server_name : "Palworld 服务器";
    $("#serverDesc").textContent = dockerPending ? (status.message || "Docker 正在准备 Palworld 服务端") : (info.server_description || "暂无服务器描述");
    $("#cockpitBackend").textContent = status.backend === "docker" ? "Docker" : "systemd";
    const started = Date.parse(status.start_time);
    const elapsed = $("#serverUptime");
    elapsed.title = status.start_time ? "启动时间 " + formatAuditTime(status.start_time) : "";
    elapsed.textContent = Number.isFinite(started) && status.running
        ? (Date.now() - started < 60000 ? "刚刚启动" : "已运行 " + formatDuration((Date.now() - started) / 1000))
        : status.start_time && status.running ? formatAuditTime(status.start_time) : "";
    elapsed.parentElement.hidden = !elapsed.textContent;
    $("#playerCountBadge").textContent = playerCountAvailable ? `${playerTotal} 人` : "不可用";
    $("#playerSourceBadge").textContent = playerSourceLabels[playerSource] || "不可用";

    updateActionButtons(status.running, status.container_running);
    renderPlayers(players, {
        queryOk: playersQueryOk,
        playerListEnabled,
        source: playerSource,
        error: info.players_error || "",
        responseEmpty: Boolean(info.players_response_empty),
    });
}

function formatBytes(bytes) {
    const value = Number(bytes || 0);
    if (!value) return "-";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let size = value;
    let unit = 0;
    while (size >= 1024 && unit < units.length - 1) {
        size /= 1024;
        unit += 1;
    }
    return `${size.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

function formatDuration(seconds) {
    const total = Math.max(0, Number(seconds || 0));
    const days = Math.floor(total / 86400);
    const hours = Math.floor((total % 86400) / 3600);
    const minutes = Math.floor((total % 3600) / 60);
    if (days > 0) return `${days} 天 ${hours} 小时`;
    if (hours > 0) return `${hours} 小时 ${minutes} 分钟`;
    return `${minutes} 分钟`;
}

const trendKey = "palworld-system-history";
const trendWindow = 5 * 60_000;
const clockFormat = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });

function recordSystemSample(system) {
    const now = Date.now();
    // Only keep measurements taken in this tab. A reload should not clear a
    // short trend, and an idle or disconnected session should not draw a bridge.
    if (!state.systemHistory.length) {
        try {
            const previous = JSON.parse(sessionStorage.getItem(trendKey));
            if (Array.isArray(previous) && previous.every(row => Number.isFinite(row?.ts))) {
                state.systemHistory = previous;
            }
        } catch { /* Storage is optional. */ }
    }
    const history = state.systemHistory.filter(row => row.ts > now - trendWindow && row.ts < now);
    const age = now - history.at(-1)?.ts;
    if (age > 20000) history.length = 0;
    if (age < 1500) history.pop();
    history.push({
        ts: now, cpu: system.cpu_percent, memory: system.memory?.percent,
        disk: system.disk?.percent, load: system.load?.[0],
    });
    state.systemHistory = history;
    try { sessionStorage.setItem(trendKey, JSON.stringify(history)); } catch { /* Private browsing. */ }
}

function renderSystemCharts(pointerX) {
    const canvas = $("#systemChart");
    if (!canvas || !canvas.clientWidth || !state.systemHistory.length) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const width = canvas.clientWidth || canvas.width / dpr;
    const height = canvas.clientHeight || canvas.height / dpr;
    if (canvas.width !== Math.round(width * dpr) || canvas.height !== Math.round(height * dpr)) {
        canvas.width = Math.round(width * dpr);
        canvas.height = Math.round(height * dpr);
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, width, height);
    const key = state.series;
    const history = state.systemHistory.filter(row => Number.isFinite(row[key]));
    const tooltip = $("#chartTooltip");
    tooltip.hidden = true;
    const label = key === "load" ? "1 分钟负载" : $(".chart-options .is-active").textContent;
    const unit = key === "load" ? "" : "%";
    const summary = $("#trendSummary");
    if (!history.length) {
        summary.textContent = "暂无数据";
        canvas.setAttribute("aria-label", label + "暂无数据");
        return;
    }
    const style = getComputedStyle(canvas);
    const token = name => style.getPropertyValue(name).trim();
    const color = token("--chart-" + key);
    const text = token("--subtle");
    const step = key === "load" ? .25 : 5;
    const min = Math.min(...history.map(row => row[key]));
    const max = Math.max(...history.map(row => row[key]));
    const top = Math.ceil(Math.max(max + step * .16, step * 2) / step) * step;
    const limit = key === "load" ? top : Math.min(100, top);
    const left = 38, right = width - 9, bottom = height - 24;
    const first = history[0].ts, last = history.at(-1).ts;
    const format = val => Number(val.toFixed(2)) + unit;
    summary.textContent = history.length > 1 ? "最低 " + format(min) + "  ·  最高 " + format(max) : "正在采样";
    canvas.setAttribute("aria-label", label + "趋势，当前 " + format(history.at(-1)[key]) + "，" + summary.textContent);
    ctx.fillStyle = text;
    ctx.font = "11px -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif";
    ctx.textAlign = "left";
    ctx.textBaseline = "middle";
    ctx.strokeStyle = token("--chart-grid");
    ctx.lineWidth = 1;
    ctx.setLineDash([3, 4]);
    for (let i = 0; i <= 4; i++) {
        const y = Math.round(9 + (bottom - 9) * i / 4) + .5;
        if (i % 2 === 0) ctx.fillText(format(limit * (1 - i / 4)), 0, y);
        ctx.beginPath();
        ctx.moveTo(left, y);
        ctx.lineTo(right, y);
        ctx.stroke();
    }
    ctx.setLineDash([]);
    const points = history.map(row => ({
        x: last === first ? right : left + (row.ts - first) / (last - first) * (right - left),
        y: bottom - (bottom - 9) * Math.min(1, row[key] / limit), row,
    }));
    const labels = Math.min(width < 390 ? 3 : 5, history.length);
    for (let i = 0; i < labels; i++) {
        const fraction = labels === 1 ? 1 : i / (labels - 1);
        ctx.textAlign = fraction === 1 ? "right" : fraction === 0 ? "left" : "center";
        ctx.fillText(clockFormat.format(first + fraction * (last - first)), left + fraction * (right - left), height - 6);
    }
    const line = new Path2D();
    for (const [i, point] of points.entries()) {
        if (!i) line.moveTo(point.x, point.y);
        else {
            const prev = points[i - 1];
            const mid = (prev.x + point.x) / 2;
            line.bezierCurveTo(mid, prev.y, mid, point.y, point.x, point.y);
        }
    }
    const fill = new Path2D(line);
    fill.lineTo(right, bottom);
    fill.lineTo(left, bottom);
    fill.closePath();
    const gradient = ctx.createLinearGradient(0, 0, 0, bottom);
    gradient.addColorStop(0, color);
    gradient.addColorStop(1, color + "00");
    ctx.fillStyle = gradient;
    ctx.globalAlpha = .36;
    if (points.length > 1) ctx.fill(fill);
    ctx.globalAlpha = 1;
    ctx.strokeStyle = color;
    ctx.lineWidth = 2.5;
    ctx.stroke(line);
    let point = points.at(-1);
    if (Number.isFinite(pointerX)) {
        point = points.reduce((best, item) => Math.abs(item.x - pointerX) < Math.abs(best.x - pointerX) ? item : best);
        ctx.beginPath();
        ctx.moveTo(point.x, 8);
        ctx.lineTo(point.x, bottom);
        ctx.lineWidth = 1;
        ctx.stroke();
        tooltip.textContent = clockFormat.format(point.row.ts) + " · " + format(point.row[key]);
        tooltip.hidden = false;
        const half = tooltip.offsetWidth / 2;
        tooltip.style.left = Math.min(width - half, Math.max(half, point.x)) + "px";
        tooltip.style.top = (point.y < 52 ? point.y + 12 : point.y - 46) + "px";
    }
    ctx.fillStyle = color;
    for (const r of [8, 4]) {
        ctx.globalAlpha = r === 8 ? .27 : 1;
        ctx.beginPath();
        ctx.arc(point.x, point.y, r, 0, 2 * Math.PI);
        ctx.fill();
    }
}

function renderMetric(id, value, unit, percent) {
    const el = $("#" + id);
    el.textContent = value ?? "—";
    if (unit && value != null) {
        const suffix = document.createElement("span");
        suffix.textContent = unit;
        el.append(suffix);
    }
    const metric = el.closest(".metric");
    const fill = Math.max(0, Math.min(100, Number(percent) || 0));
    metric.style.setProperty("--value", fill);
    metric.toggleAttribute("data-empty", !fill);
}

function renderSystem(data) {
    const system = data.system || {};
    const memory = system.memory || {};
    const disk = system.disk || {};
    const load = Array.isArray(system.load) ? system.load : [];
    renderMetric("systemCpu", system.cpu_percent, "%", system.cpu_percent);
    renderMetric("systemMemory", memory.percent, "%", memory.percent);
    renderMetric("systemDisk", disk.percent, "%", disk.percent);
    $("#systemLoad").textContent = load.length ? "负载 " + load[0] : "负载不可用";
    $("#systemLoad").title = "1 / 5 / 15 分钟负载 " + load.join(" / ");
    for (const [id, stat] of [["systemMemoryDetail", memory], ["systemDiskDetail", disk]]) {
        $("#" + id).textContent = formatBytes(stat.used) + " / " + formatBytes(stat.total);
    }
    $("#systemUptime").textContent = system.uptime_seconds == null ? "—" : formatDuration(system.uptime_seconds);
    $("#systemUpdated").textContent = clockFormat.format(Date.now()) + " 更新";
    recordSystemSample(system);
    renderSystemCharts();
}

async function refreshSystem() {
    const generation = ++state.requestGenerations.system;
    try {
        const data = await api("/api/system");
        if (generation !== state.requestGenerations.system) return;
        renderSystem(data);
    } catch (error) {
        if (generation !== state.requestGenerations.system) return;
        $("#systemUpdated").textContent = "机器状态读取失败";
    }
}

function updateActionButtons(isRunning, containerRunning = false) {
    if (state.loadingAction) return;
    const startButton = $('[data-action="start"]');
    const restartButton = $('[data-action="restart"]');
    const stopButton = $('[data-action="stop"]');
    const active = Boolean(isRunning || containerRunning);

    if (startButton) {
        startButton.disabled = active;
        startButton.title = active ? "服务器已在运行或启动中" : "启动服务器";
    }
    if (restartButton) {
        restartButton.disabled = !active;
        restartButton.title = active ? "重启服务器" : "服务器停止时不可重启";
    }
    if (stopButton) {
        stopButton.disabled = !active;
        stopButton.title = active ? "停止服务器" : "服务器已停止";
    }
}

function renderPlayers(players, stateInfo = {}) {
    const list = $("#playerList");
    if (!stateInfo.queryOk) {
        const detail = stateInfo.error === "auth_failed" ? "REST API 认证失败。" : "REST API 与 RCON 均无法获取玩家列表。";
        list.innerHTML = `<tr><td colspan="3" class="empty">${detail}</td></tr>`;
        return;
    }
    if (!players.length) {
        list.innerHTML = `<tr><td colspan="3" class="empty">暂无在线玩家</td></tr>`;
        return;
    }
    list.replaceChildren(...players.map((player) => {
        const row = document.createElement("tr");
        const identity = player.account_name || player.player_id || "-";
        const details = [player.level ? `等级 ${player.level}` : "", player.ping ? `${player.ping} ms` : ""].filter(Boolean).join(" · ") || "-";
        [player.name, identity, details].forEach((value) => {
            const cell = document.createElement("td");
            cell.textContent = value || "-";
            row.appendChild(cell);
        });
        return row;
    }));
}

async function refreshAll() {
    const generation = ++state.requestGenerations.status;
    try {
        const data = await api("/api/status");
        if (generation !== state.requestGenerations.status) return;
        updateUploadLimit("save", data);
        updateUploadLimit("mod", data);
        renderStatus(data);
        refreshSystem();
    } catch (error) {
        if (generation !== state.requestGenerations.status) return;
        setStatusBadge("连接失败", "is-offline");
        updateActionButtons(false);
        setMessage($("#actionMsg"), error.message, "error");
        refreshSystem();
    }

    if (state.currentTab === "log" && state.logAutoRefresh) {
        loadLog();
    }
    if (state.currentTab === "dashboard" || state.currentTab === "saves") {
        loadSaves(false);
    }
    if (state.currentTab === "mods") {
        loadMods(false);
    }
    if (state.currentTab === "update") {
        loadUpdateStatus(false);
    }
    if (state.currentTab === "install") {
        loadInstallStatus(false);
    }
    if (state.currentTab === "audit") {
        loadAudit(false);
    }
}

async function serverAction(action) {
    if (state.loadingAction) return;
    if (action === "stop" || action === "restart") {
        const confirmed = await openDialog({
            eyebrow: "Server Action",
            title: action === "stop" ? "确认停止服务器" : "确认重启服务器",
            text: action === "stop"
                ? "停止后玩家会断开连接，直到你重新启动 Palworld 服务。"
                : "重启会短暂中断连接，适合应用配置或刷新服务器状态。",
            submitText: action === "stop" ? "确认停止" : "确认重启",
            danger: action === "stop",
        });
        if (!confirmed) return;
    }

    state.loadingAction = true;
    const activeButton = document.querySelector(`[data-action="${action}"]`);
    const heroPanel = $("#tab-dashboard .hero-panel");
    if (activeButton) activeButton.classList.add("is-busy");
    if (heroPanel) heroPanel.classList.add("is-working");
    $$("[data-action]").forEach((button) => button.disabled = true);
    setMessage($("#actionMsg"), "正在执行操作...");

    try {
        const data = await api(`/api/${action}`, { method: "POST", feedback: activeButton });
        setMessage($("#actionMsg"), data.message || "操作完成", data.success ? "success" : "error");
        showToast(data.message || "操作完成", data.success ? "success" : "error");
    } catch (error) {
        setMessage($("#actionMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        state.loadingAction = false;
        if (activeButton) activeButton.classList.remove("is-busy");
        if (heroPanel) heroPanel.classList.remove("is-working");
        setTimeout(refreshAll, action === "restart" ? 5000 : 2000);
    }
}

async function loadLog() {
    const log = $("#logContainer");
    const generation = ++state.requestGenerations.log;
    try {
        const data = await api("/api/log?lines=80");
        if (generation !== state.requestGenerations.log) return;
        state.rawLogLines = data.lines || [];
        renderLogLines();
        if (state.logAutoScroll) log.scrollTop = log.scrollHeight;
    } catch (error) {
        if (generation !== state.requestGenerations.log) return;
        state.rawLogLines = [error.message];
        renderLogLines();
    }
}

function renderLogLines() {
    const log = $("#logContainer");
    const search = state.logSearch.trim().toLowerCase();
    const lines = (state.rawLogLines || []).filter((line) => {
        const level = classifyLogLine(line) || "info";
        const matchesLevel = state.logLevel === "all" || level === state.logLevel;
        const matchesSearch = !search || String(line).toLowerCase().includes(search);
        return matchesLevel && matchesSearch;
    });
    log.replaceChildren(...(lines.length ? lines : ["暂无匹配日志"]).map((line) => {
        const row = document.createElement("span");
        row.className = `log-line ${classifyLogLine(line)}`.trim();
        row.textContent = line;
        return row;
    }));
    if (state.logAutoScroll) log.scrollTop = log.scrollHeight;
}

function classifyLogLine(line) {
    const value = String(line).toLowerCase();
    if (value.includes("error") || value.includes("fail") || value.includes("exception")) return "error";
    if (value.includes("warn")) return "warn";
    if (value.includes("success") || value.includes("running") || value.includes("version")) return "success";
    return "";
}

const auditActionLabels = {
    "service.start": "启动服务",
    "service.stop": "停止服务",
    "service.restart": "重启服务",
    "config.save": "保存配置",
    "config.save_restart": "保存并重启",
    "rcon.command": "RCON 命令",
    "saves.backup_current": "备份当前存档",
    "saves.create_slot": "创建存档槽",
    "saves.import_slot": "导入存档",
    "saves.upload_slot": "上传存档",
    "saves.switch": "切换存档",
    "saves.delete_slot": "删除存档",
    "mods.upload": "上传 MOD",
    "mods.replace": "替换 MOD 文件",
    "mods.restore": "恢复 MOD",
    "mods.enable": "启用 MOD",
    "mods.disable": "禁用 MOD",
    "mods.delete": "删除 MOD",
    "mods.empty_trash": "清理 MOD 废纸篓",
    "mods.apply_restart": "应用 MOD 变更",
};

Object.assign(auditActionLabels, {
    "update.check": "检查更新",
    "update.apply": "执行更新",
    "update.failed": "更新失败",
    "install.check": "检查安装环境",
    "install.palworld": "安装 Palworld",
    "install.repair": "修复安装",
});

function formatAuditTime(value) {
    if (!value) return "-";
    const normalized = String(value).replace(/([+-]\d{2})(\d{2})$/, "$1:$2");
    const date = new Date(normalized);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString();
}

function auditDetails(record) {
    const details = [];
    if (record.message) details.push(record.message);
    if (record.command) details.push(`命令：${record.command}`);
    if (Array.isArray(record.changed_keys) && record.changed_keys.length) details.push(`配置项：${record.changed_keys.join(", ")}`);
    if (record.slot_id) details.push(`存档槽：${record.slot_id}`);
    if (record.mod_id) details.push(`MOD：${record.mod_id}`);
    if (record.mod_type) details.push(`类型：${record.mod_type}`);
    if (record.backup_id) details.push(`备份：${record.backup_id}`);
    if (record.filename) details.push(`文件：${record.filename}`);
    if (record.source_path) details.push(`来源：${record.source_path}`);
    return details;
}

function renderAudit() {
    const list = $("#auditList");
    if (!list) return;
    const records = state.auditRecords.filter((record) => {
        if (state.auditFilter === "success") return record.success;
        if (state.auditFilter === "failed") return !record.success;
        return true;
    });

    $$(".audit-filter").forEach((button) => {
        button.classList.toggle("is-active", button.dataset.auditFilter === state.auditFilter);
    });

    if (!records.length) {
        const empty = document.createElement("div");
        empty.className = "empty audit-empty";
        empty.textContent = "暂无匹配的操作记录。";
        list.replaceChildren(empty);
        return;
    }

    list.replaceChildren(...records.map((record) => {
        const item = document.createElement("article");
        item.className = `audit-item ${record.success ? "is-success" : "is-error"}`;

        const header = document.createElement("div");
        header.className = "audit-item-head";
        const title = document.createElement("div");
        const label = document.createElement("h3");
        label.textContent = auditActionLabels[record.action] || record.action || "未知操作";
        const meta = document.createElement("p");
        meta.className = "muted";
        meta.textContent = `${formatAuditTime(record.time || record.ts)} · ${record.source_ip || "unknown"}`;
        title.append(label, meta);
        const badge = document.createElement("span");
        badge.className = `soft-pill ${record.success ? "is-success" : "is-error"}`;
        badge.textContent = record.success ? "成功" : "失败";
        header.append(title, badge);

        const detailWrap = document.createElement("div");
        detailWrap.className = "audit-detail-list";
        const details = auditDetails(record);
        detailWrap.replaceChildren(...(details.length ? details : ["无附加信息"]).map((detail) => {
            const chip = document.createElement("span");
            chip.textContent = detail;
            return chip;
        }));

        item.append(header, detailWrap);
        return item;
    }));
}

async function loadAudit(showLoading = true) {
    if (state.auditLoading) return;
    state.auditLoading = true;
    if (showLoading) setMessage($("#auditMsg"), "正在读取操作记录...");
    try {
        const data = await api("/api/audit?limit=80");
        state.auditRecords = data.records || [];
        renderAudit();
        if (showLoading) setMessage($("#auditMsg"), "操作记录已刷新。", "success");
    } catch (error) {
        setMessage($("#auditMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        state.auditLoading = false;
    }
}

function setAuditFilter(filter) {
    state.auditFilter = filter;
    renderAudit();
}

const updateStepLabels = {
    detect: "检测版本",
    notify: "通知玩家",
    save: "保存世界",
    backup: "备份存档",
    stop: "停止服务",
    update: "SteamCMD 更新",
    permissions: "修复权限",
    start: "恢复服务状态",
    complete: "完成",
    failed: "失败",
};

function shortManifest(value) {
    const text = String(value || "-");
    return text.length > 16 ? `${text.slice(0, 8)}...${text.slice(-6)}` : text;
}

function renderUpdateStatus(status = {}) {
    state.updateStatus = status;
    const dockerMode = status.backend === "docker";
    $("#updateLocalManifest").textContent = shortManifest(status.local_manifest);
    $("#updateLocalBuild").textContent = status.local_buildid ? `Build ${status.local_buildid}` : "Build -";
    $("#updateLatestManifest").textContent = shortManifest(status.latest_manifest);
    $("#updateCheckedAt").textContent = status.checked_at ? `检查于 ${formatAuditTime(status.checked_at)}` : "尚未检查";
    const updating = status.running || status.service_active;
    const latest = Boolean(status.local_manifest && status.latest_manifest === status.local_manifest);
    let availability = status.checked_at ? "未能确认版本" : "尚未检查";
    if (updating) availability = "更新进行中";
    else if (status.success === false) availability = "上次失败";
    else if (status.repair_required) availability = "需要校验";
    else if (status.update_available) availability = "发现新版本";
    else if (latest) availability = "已是最新";
    $("#updateAvailability").textContent = availability;
    $("#updateAutoState").textContent = dockerMode ? "Docker Compose 模式 · 自动检测关闭" : `自动更新 ${status.auto_update_enabled ? "开启" : "关闭"} · 倒计时 ${status.warn_minutes || 0} 分钟`;
    $("#updateServiceState").textContent = dockerMode ? "容器触发" : status.service_active ? "运行中" : "空闲";
    $("#updateTimerState").textContent = dockerMode ? "手动检查，按需更新" : `Timer ${status.timer_active ? "已启用" : "未启用"}`;

    const applyButton = $("#applyUpdateBtn");
    if (applyButton) {
        const canApply = Boolean(status.update_available) && !updating;
        applyButton.disabled = !canApply;
        let action = latest && status.success ? "已是最新" : "先检查更新";
        if (updating) action = "更新进行中";
        else if (canApply) action = status.repair_required ? "校验并修复" : "立即后台更新";
        applyButton.textContent = action;
        applyButton.title = canApply ? action : availability;
    }

    const steps = Array.isArray(status.steps) ? status.steps : [];
    const stepWrap = $("#updateSteps");
    if (stepWrap) {
        stepWrap.replaceChildren(...(steps.length ? steps : [{ name: "detect", status: "idle", message: status.message || "等待检查" }]).map((step) => {
            const item = document.createElement("div");
            item.className = `update-step is-${step.status || "idle"}`;
            const dot = document.createElement("span");
            dot.className = "progress-dot";
            const text = document.createElement("div");
            const title = document.createElement("b");
            title.textContent = updateStepLabels[step.name] || step.name || "步骤";
            const msg = document.createElement("small");
            msg.textContent = step.message || step.status || "-";
            text.append(title, msg);
            item.append(dot, text);
            return item;
        }));
    }

    const log = $("#updateLog");
    if (log) {
        const lines = Array.isArray(status.log_tail) ? status.log_tail : [];
        log.textContent = lines.length ? lines.join("\n") : "等待更新日志...";
        log.scrollTop = log.scrollHeight;
    }

    const type = status.success === false ? "error" : status.update_available ? "warn" : status.running ? "" : "success";
    setMessage($("#updateMsg"), status.message || "更新状态已刷新", type);
}

function loadUpdateStatus(showLoading = true) {
    if (state.updateLoadPromise) return state.updateLoadPromise;
    state.updateLoading = true;
    if (showLoading) setMessage($("#updateMsg"), "正在读取更新状态...");
    const promise = (async () => {
        try {
            const data = await api("/api/update/status");
            renderUpdateStatus(data.status || {});
        } catch (error) {
            setMessage($("#updateMsg"), error.message, "error");
            showToast(error.message, "error");
        } finally {
            state.updateLoading = false;
            if (state.updateLoadPromise === promise) state.updateLoadPromise = null;
        }
    })();
    state.updateLoadPromise = promise;
    return promise;
}

async function checkUpdateNow() {
    const button = $("#checkUpdateBtn");
    if (button) button.classList.add("is-busy");
    setMessage($("#updateMsg"), "正在联网检查 Palworld 更新...");
    try {
        const data = await api("/api/update/check", { method: "POST", feedback: button });
        renderUpdateStatus(data.status || {});
        showToast(data.message || "检查完成", data.success ? "success" : "error");
    } catch (error) {
        setMessage($("#updateMsg"), error.message, "error");
        showToast(error.message, "error");
        if (error.payload?.status) renderUpdateStatus(error.payload.status);
        await loadUpdateStatus(false);
    } finally {
        if (button) button.classList.remove("is-busy");
    }
}

async function applyUpdateNow() {
    if (!state.updateStatus?.update_available) {
        showToast("当前没有检测到可用更新，请先检查更新", "info");
        setMessage($("#updateMsg"), "当前没有检测到可用更新，请先点击检查更新。", "info");
        return;
    }
    const docker = state.updateStatus.backend === "docker";
    const repair = state.updateStatus.repair_required;
    const operation = repair ? "校验并修复" : "更新";
    const confirmed = await openDialog({
        eyebrow: "SteamCMD",
        title: `确认${operation} Palworld`,
        text: (docker ? "运行中的服务器会立即保存世界并停服，不会广播倒计时。" : "运行中的服务器将按配置通知玩家、保存世界并停服。")
            + `面板会先备份已有存档，再通过 SteamCMD ${operation}文件。完成后恢复原来的开关服状态。`,
        submitText: `开始${operation}`,
        danger: true,
    });
    if (!confirmed) return;

    const button = $("#applyUpdateBtn");
    if (button) button.classList.add("is-busy");
    const steps = docker
        ? ["detect", "save", "stop", "backup", "update", "start", "complete"]
        : ["detect", "notify", "save", "stop", "backup", "update", "permissions", "start", "complete"];
    openProgressDialog(`Palworld ${operation}`, steps.map(name => updateStepLabels[name]),
        docker ? "游戏容器将运行 SteamCMD，完成后面板会核对版本和运行状态。" : "更新会在 systemd 后台执行，面板会持续读取进度。");
    const token = state.progressToken;
    try {
        const data = await api("/api/update/apply", { method: "POST", feedback: button });
        renderUpdateStatus(data.status || {});
        showToast(data.message || "后台更新已启动", "success");
        pollUpdateProgress(token, steps);
    } catch (error) {
        // A failed POST can still carry the real status (the updater may have
        // started and later failed, or the request timed out while it runs).
        if (error.payload?.status) renderUpdateStatus(error.payload.status);
        finishProgressDialog(error.message, "error");
        setMessage($("#updateMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        if (button) button.classList.remove("is-busy");
    }
}

async function pollUpdateProgress(token, map) {
    const mine = () => state.progressToken === token;
    for (let attempt = 0; attempt < 240; attempt += 1) {
        await new Promise((resolve) => setTimeout(resolve, 3000));
        if (!mine()) return;
        await loadUpdateStatus(false);
        if (!mine()) return;
        const status = state.updateStatus || {};
        const steps = Array.isArray(status.steps) ? status.steps : [];
        steps.forEach((step) => {
            const index = map.indexOf(step.name);
            if (index >= 0) {
                setProgressStep(index, step.status === "done" ? "done" : step.status === "error" ? "error" : "active", step.message || "");
            }
        });
        if (!status.running && !status.service_active && status.phase !== "running" && status.phase !== "checking") {
            if (status.success === false) {
                finishProgressDialog(status.message || "更新失败", "error");
            } else {
                setProgressStep(map.indexOf("complete"), "done", status.message || "更新完成");
                finishProgressDialog(status.message || "更新完成", "success");
            }
            await refreshAll();
            return;
        }
    }
    if (mine()) finishProgressDialog("更新仍在后台运行，请稍后查看更新日志", "warn");
}

const installStepLabels = {
    environment: "环境检查",
    user: "运行用户",
    dependencies: "系统依赖",
    steamcmd: "SteamCMD",
    panel: "面板目录",
    palworld: "下载 Palworld",
    config: "生成配置",
    systemd: "安装服务",
    permissions: "修复权限",
    complete: "完成",
    failed: "失败",
};

const installCheckLabels = {
    docker_backend: "Docker 模式",
    os_supported: "Ubuntu/Debian",
    apt_get: "apt",
    systemd: "systemd",
    panel_files: "Rust 文件处理程序",
    curl: "curl",
    tar: "tar",
    steamcmd_installed: "SteamCMD",
    palworld_installed: "Palworld",
    palworld_manifest: "Steam Manifest",
    panel_installed: "面板文件",
    env_file: "环境变量",
    container_running: "Palworld 容器",
    palworld_service_active: "游戏服务",
    panel_service_active: "面板服务",
};

function boolText(value, yes = "已就绪", no = "未就绪") {
    return value ? yes : no;
}

function renderInstallStatus(status = {}) {
    state.installStatus = status;
    const checks = status.checks || {};
    const dockerMode = status.backend === "docker";
    const running = Boolean(status.running || status.service_active);

    $("#installPalworldDir").textContent = status.palworld_dir || "-";
    $("#installPalworldState").textContent = boolText(checks.palworld_installed, "已安装", "未安装");
    $("#installSteamcmdState").textContent = checks.steamcmd_installed === undefined ? "待检查" : boolText(checks.steamcmd_installed, "已安装", "未安装");
    $("#installSteamcmdPath").textContent = status.steamcmd || "-";
    $("#installSystemState").textContent = dockerMode ? "Docker Compose" : checks.os_supported === false ? "系统不支持" : boolText(checks.systemd && checks.apt_get, "环境正常", "待检查");
    $("#installUserState").textContent = dockerMode ? "容器部署 · 无需 systemd 修复" : `用户 ${status.panel_user || "-"} · ${checks.panel_files ? "文件处理程序已就绪" : "文件处理程序待检查"}`;
    $("#installServiceState").textContent = dockerMode ? boolText(checks.container_running, "容器运行中", "容器未运行") : running ? "任务运行中" : "空闲";
    $("#installPanelState").textContent = dockerMode ? "面板容器已加载" : boolText(checks.panel_installed, "面板已安装", "面板待安装");

    const checkWrap = $("#installChecks");
    if (checkWrap) {
        const entries = Object.entries(installCheckLabels);
        checkWrap.replaceChildren(...entries.map(([key, label]) => {
            const item = document.createElement("span");
            const value = checks[key];
            item.className = `install-check ${value ? "is-ok" : value === false ? "is-missing" : "is-unknown"}`;
            item.textContent = `${label}: ${value === undefined ? "待检查" : value ? "正常" : "缺失"}`;
            return item;
        }));
    }

    const stepWrap = $("#installSteps");
    if (stepWrap) {
        const steps = Array.isArray(status.steps) ? status.steps : [];
        const visibleSteps = steps.length ? steps : [{ name: "environment", status: "idle", message: status.message || "等待检查或安装" }];
        stepWrap.replaceChildren(...visibleSteps.map((step) => {
            const item = document.createElement("div");
            item.className = `update-step install-step is-${step.status || "idle"}`;
            const dot = document.createElement("span");
            dot.className = "progress-dot";
            const text = document.createElement("div");
            const title = document.createElement("b");
            title.textContent = installStepLabels[step.name] || step.name || "步骤";
            const msg = document.createElement("small");
            msg.textContent = step.message || step.status || "-";
            text.append(title, msg);
            item.append(dot, text);
            return item;
        }));
    }

    const log = $("#installLog");
    if (log) {
        const lines = Array.isArray(status.log_tail) ? status.log_tail : [];
        log.textContent = lines.length ? lines.join("\n") : "等待安装日志...";
        log.scrollTop = log.scrollHeight;
    }

    const checkButton = $("#checkInstallBtn");
    const installButton = $("#installPalworldBtn");
    const repairButton = $("#repairInstallBtn");
    if (checkButton) checkButton.disabled = running;
    if (installButton) {
        const installed = Boolean(checks.palworld_installed);
        installButton.disabled = dockerMode || running || installed;
        installButton.textContent = dockerMode ? "Docker 已接管" : running ? "安装中..." : installed ? "Palworld 已安装" : "安装 Palworld";
        installButton.title = dockerMode ? "Docker 模式由 docker compose 和容器 entrypoint 完成安装" : installed ? "检测到已有 Palworld，不会重复安装；如需修复请点修复安装" : "下载并安装 Palworld Dedicated Server";
    }
    if (repairButton) {
        repairButton.disabled = dockerMode || running;
        repairButton.textContent = dockerMode ? "无需修复" : "修复安装";
    }

    const type = status.success === false ? "error" : running ? "" : status.success ? "success" : "info";
    setMessage($("#installMsg"), status.message || "安装状态已刷新", type);
}

function loadInstallStatus(showLoading = true) {
    if (state.installLoadPromise) return state.installLoadPromise;
    state.installLoading = true;
    if (showLoading) setMessage($("#installMsg"), "正在读取安装状态...");
    const promise = (async () => {
        try {
            const data = await api("/api/install/status");
            renderInstallStatus(data.status || {});
        } catch (error) {
            setMessage($("#installMsg"), error.message, "error");
            showToast(error.message, "error");
        } finally {
            state.installLoading = false;
            if (state.installLoadPromise === promise) state.installLoadPromise = null;
        }
    })();
    state.installLoadPromise = promise;
    return promise;
}

async function checkInstallNow() {
    const button = $("#checkInstallBtn");
    if (button) button.classList.add("is-busy");
    setMessage($("#installMsg"), "正在检查系统环境和安装状态...");
    try {
        const data = await api("/api/install/check", { method: "POST", feedback: button });
        renderInstallStatus(data.status || {});
        showToast(data.message || "环境检查完成", data.success ? "success" : "error");
    } catch (error) {
        setMessage($("#installMsg"), error.message, "error");
        showToast(error.message, "error");
        await loadInstallStatus(false);
    } finally {
        if (button) button.classList.remove("is-busy");
    }
}

async function startInstallAction(action) {
    const isRepair = action === "repair";
    const installed = Boolean(state.installStatus?.checks?.palworld_installed);
    if (!isRepair && installed) {
        showToast("检测到已有 Palworld，请使用修复安装。", "info");
        return;
    }

    const confirmed = await openDialog({
        eyebrow: "Installer",
        title: isRepair ? "确认修复安装" : "确认安装 Palworld 服务器",
        text: isRepair
            ? "修复会重新写入 systemd、sudoers、环境变量并修复权限，不会覆盖现有存档。"
            : "安装会下载 SteamCMD 和 Palworld Dedicated Server，生成配置、systemd 服务和面板环境变量。已有存档不会被覆盖。",
        submitText: isRepair ? "开始修复" : "开始安装",
        danger: false,
    });
    if (!confirmed) return;

    const button = isRepair ? $("#repairInstallBtn") : $("#installPalworldBtn");
    if (button) button.classList.add("is-busy");
    openProgressDialog(
        isRepair ? "修复安装" : "安装 Palworld",
        ["环境检查", "运行用户", "系统依赖", "SteamCMD", "下载 Palworld", "生成配置", "安装服务", "完成"],
        isRepair ? "后台会修复服务、权限和配置，不会触碰存档内容。" : "安装过程由 systemd 后台执行，下载可能需要较久。"
    );
    const token = state.progressToken;
    try {
        const endpoint = isRepair ? "/api/install/repair" : "/api/install/palworld";
        const data = await api(endpoint, { method: "POST", feedback: button });
        renderInstallStatus(data.status || {});
        showToast(data.message || (isRepair ? "修复任务已启动" : "安装任务已启动"), "success");
        pollInstallProgress(token);
    } catch (error) {
        if (error.payload?.status) renderInstallStatus(error.payload.status);
        finishProgressDialog(error.message, "error");
        setMessage($("#installMsg"), error.message, "error");
        showToast(error.message, "error");
        await loadInstallStatus(false);
    } finally {
        if (button) button.classList.remove("is-busy");
    }
}

async function pollInstallProgress(token = state.progressToken) {
    const mine = () => state.progressToken === token;
    const map = ["environment", "user", "dependencies", "steamcmd", "palworld", "config", "systemd", "complete"];
    for (let attempt = 0; attempt < 240; attempt += 1) {
        await new Promise((resolve) => setTimeout(resolve, 3000));
        if (!mine()) return;
        await loadInstallStatus(false);
        if (!mine()) return;
        const status = state.installStatus || {};
        const steps = Array.isArray(status.steps) ? status.steps : [];
        steps.forEach((step) => {
            const mappedName = step.name === "panel" ? "user" : step.name;
            const index = map.indexOf(mappedName);
            if (index >= 0) {
                setProgressStep(index, step.status === "done" ? "done" : step.status === "error" ? "error" : "active", step.message || "");
            }
        });
        if (!status.running && !status.service_active && status.phase !== "installing" && status.phase !== "repair") {
            if (status.success === false) {
                finishProgressDialog(status.message || "安装任务失败", "error");
            } else {
                setProgressStep(7, "done", status.message || "安装任务完成");
                finishProgressDialog(status.message || "安装任务完成", "success");
            }
            await refreshAll();
            return;
        }
    }
    if (mine()) finishProgressDialog("安装任务仍在后台运行，请稍后查看安装日志", "warn");
}

function modTypeLabel({ type, source }) {
    if (type === "official") return "Workshop 归档包";
    if (type === "sig") return "签名文件";
    return source === "workshop-zip" ? "从 Workshop 提取的服务端 PAK" : "PAK";
}

function modSourceLabel(source) {
    const labels = { uploaded: "上传导入", discovered: "服务器目录", workshop: "Steam 创意工坊", "workshop-zip": "Workshop ZIP" };
    return labels[source] || source || "-";
}

function modOperationBusy() {
    return state.modBusy || Boolean(state.modStatus?.job?.running);
}

function setModControlsBusy(isBusy) {
    state.modBusy = isBusy;
    renderModStatus();
}

function renderModStatus() {
    const status = state.modStatus || {};
    const pending = status.pending_count ?? state.mods.filter((mod) => mod.needs_restart).length;
    const busy = modOperationBusy();
    const running = status.server_running === true;
    $("#modBackend").textContent = status.backend === "docker" ? "Docker" : status.backend === "systemd" ? "systemd" : status.backend || "-";
    $("#modMode").textContent = status.installed === false ? "游戏未安装" : status.installed === true ? (running ? "游戏运行中" : "游戏已停止") : "正在读取游戏状态";
    $("#modCount").textContent = String(status.mods_count ?? state.mods.length);
    $("#modEnabledCount").textContent = `计划启用 ${status.enabled_count ?? state.mods.filter((mod) => mod.enabled).length} 个`;
    $("#modPendingCount").textContent = String(pending);
    $("#modPendingHint").textContent = pending ? (running ? "需应用并重启" : "需应用，仍保持停服") : "没有待应用变更";
    $("#modPakDir").textContent = status.pak_enabled_dir || "-";
    $("#modWarning").textContent = status.warning || "";

    const job = status.job;
    const jobInfo = $("#modJob");
    const jobMessage = $("#modJobMessage");
    const summary = job?.message
        ? [job.running ? "" : "最近一次应用", job.message, job.backup_id ? `存档备份 ${job.backup_id}` : ""].filter(Boolean).join(" · ")
        : "";
    jobInfo.hidden = !summary;
    if (jobMessage.textContent !== summary) jobMessage.textContent = summary;
    $("#modJobProgressBtn").hidden = !job?.running;

    $("#tab-mods .panel").classList.toggle("is-working", busy);
    $("#uploadModBtn").disabled = !state.modStatus || busy;
    $("#emptyModTrashBtn").disabled = busy || !state.modTrash.length;
    const apply = $("#applyModsRestartBtn");
    apply.textContent = status.installed === true && !running ? "应用变更" : "应用并重启";
    apply.disabled = !state.modStatus || busy || status.installed === false || !(status.needs_restart ?? pending > 0);
    $$("#modList button, #modTrashList button").forEach((button) => {
        button.disabled = busy || button.dataset.unavailable === "true";
    });
}

function needsWorkshopMigration(mod) {
    return mod.type === "official" && mod.needs_restart && !mod.deployed;
}

function modCardState(mod) {
    if (needsWorkshopMigration(mod)) return { text: "待迁移", tone: "warning" };
    if (mod.needs_restart) return { text: mod.enabled ? "待部署" : "待停用", tone: "warning" };
    if (mod.deployed) return { text: "已部署", tone: "success" };
    if (mod.can_enable === false && mod.type === "official") return { text: "仅归档", tone: "" };
    return { text: mod.enabled ? "待部署" : "未启用", tone: mod.enabled ? "warning" : "" };
}

function createModButton(label, className, onClick) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = className;
    button.textContent = label;
    button.setAttribute("data-glass-action", "");
    button.addEventListener("click", () => onClick(button));
    return button;
}

function renderModList() {
    const list = $("#modList");
    const search = $("#modSearch").value.trim().toLowerCase();
    const filter = $("#modFilter").value;
    const mods = state.mods.filter((mod) => {
        if (filter === "pending" && !mod.needs_restart) return false;
        if (filter === "deployed" && !mod.deployed) return false;
        if (filter === "disabled" && (mod.enabled || mod.deployed)) return false;
        if (!search) return true;
        return [mod.name, mod.id, mod.package_name, mod.version, mod.notes]
            .some((value) => String(value || "").toLowerCase().includes(search));
    });

    if (!mods.length) {
        const empty = document.createElement("div");
        empty.className = "empty mod-empty";
        empty.textContent = state.mods.length
            ? "没有匹配的 MOD。"
            : "还没有导入 MOD。可上传 .pak 文件，或包含配套文件或 Info.json 的 .zip。";
        list.replaceChildren(empty);
        return;
    }

    list.replaceChildren(...mods.map((mod) => {
        const card = document.createElement("article");
        card.className = `mod-card${mod.deployed ? " is-enabled" : ""}`;
        card.dataset.modId = mod.id;

        const head = document.createElement("div");
        head.className = "mod-card-head";
        const titleWrap = document.createElement("div");
        const title = document.createElement("h3");
        title.textContent = mod.name || mod.package_name || mod.id;
        const subtitle = document.createElement("p");
        subtitle.className = "muted";
        subtitle.textContent = mod.package_name || mod.id;
        titleWrap.append(title, subtitle);
        const badge = document.createElement("span");
        const { text, tone } = modCardState(mod);
        badge.className = `soft-pill${tone ? " is-" + tone : ""}`;
        badge.textContent = text;
        head.append(titleWrap, badge);

        const meta = document.createElement("div");
        meta.className = "save-slot-meta mod-meta";
        meta.append(
            createSaveMeta("类型", modTypeLabel(mod)),
            createSaveMeta("来源", modSourceLabel(mod.source)),
            createSaveMeta("大小", formatBytes(mod.size_bytes)),
        );
        if (mod.version) meta.append(createSaveMeta("版本", mod.version));
        card.append(head, meta);

        if (mod.compatibility) {
            const compatibility = document.createElement("p");
            compatibility.className = mod.can_enable === false ? "mod-compat is-warning" : "mod-compat";
            compatibility.textContent = mod.compatibility;
            card.appendChild(compatibility);
        }
        if (mod.notes) {
            const notes = document.createElement("p");
            notes.className = "save-notes";
            notes.textContent = mod.notes;
            card.appendChild(notes);
        }
        if (Array.isArray(mod.files) && mod.files.length) {
            const files = document.createElement("p");
            files.className = "muted mod-files";
            files.textContent = mod.files.map((file) => file.name || file).join(" · ");
            card.appendChild(files);
        }

        const actions = document.createElement("div");
        actions.className = "save-slot-actions mod-actions";
        const toggle = createModButton(mod.enabled ? "禁用" : "启用", mod.enabled ? "secondary" : "primary", (button) => toggleMod(mod, button));
        if (!mod.enabled && (mod.can_enable === false || state.modStatus?.installed === false)) {
            toggle.dataset.unavailable = "true";
            toggle.title = mod.can_enable === false ? (mod.compatibility || "此 MOD 当前只能归档") : "安装游戏后可启用 MOD";
        }
        const replace = createModButton("替换文件", "secondary", () => pickModUpload(mod));
        if (needsWorkshopMigration(mod)) {
            replace.dataset.unavailable = "true";
            replace.title = "应用变更以迁移旧版 Workshop 包后可替换";
        }
        actions.append(
            toggle,
            replace,
            createModButton("移入废纸篓", "secondary danger-soft", (button) => deleteMod(mod, button)),
        );
        card.appendChild(actions);
        return card;
    }));
}

function renderModTrash() {
    const items = state.modTrash;
    $("#modTrashCount").textContent = String(items.length);
    const list = $("#modTrashList");
    if (!items.length) {
        const empty = document.createElement("p");
        empty.className = "empty";
        empty.textContent = "废纸篓为空。";
        list.replaceChildren(empty);
        return;
    }

    list.replaceChildren(...items.map((item) => {
        const row = document.createElement("div");
        row.className = "mod-trash-item";
        const description = document.createElement("div");
        const name = document.createElement("strong");
        name.textContent = item.name || item.id;
        const detail = document.createElement("p");
        detail.className = "muted";
        detail.textContent = [
            modTypeLabel(item),
            item.version,
            item.size_bytes == null ? "" : formatBytes(item.size_bytes),
            item.deleted_at ? formatAuditTime(item.deleted_at) : "",
        ].filter(Boolean).join(" · ");
        description.append(name, detail);
        row.append(description, createModButton("恢复到库", "secondary", (button) => restoreMod(item, button)));
        return row;
    }));
}

function loadMods(showLoading = true, refresh = false) {
    if (state.modLoadPromise && !refresh) return state.modLoadPromise;
    if (showLoading) setMessage($("#modMsg"), "正在读取 MOD 状态...");
    const promise = (async () => {
        try {
            const [statusData, listData] = await Promise.all([
                api("/api/mods/status"),
                api("/api/mods/list"),
            ]);
            if (state.modLoadPromise !== promise) return;
            const status = statusData.status || {};
            const mods = listData.mods || [];
            const trash = listData.trash || [];
            const modsChanged = !state.modStatus || status.installed !== state.modStatus.installed
                || JSON.stringify(mods) !== JSON.stringify(state.mods);
            const trashChanged = !state.modStatus || JSON.stringify(trash) !== JSON.stringify(state.modTrash);
            state.modStatus = status;
            updateUploadLimit("mod", statusData);
            state.mods = mods;
            state.modTrash = trash;
            if (modsChanged) renderModList();
            if (trashChanged) renderModTrash();
            renderModStatus();
            if (showLoading) setMessage($("#modMsg"), "MOD 信息已刷新。", "success");
        } catch (error) {
            if (state.modLoadPromise !== promise) return;
            if (showLoading || !state.modStatus) {
                setMessage($("#modMsg"), error.message, "error");
                showToast(error.message, "error");
            }
        } finally {
            if (state.modLoadPromise === promise) state.modLoadPromise = null;
        }
    })();
    state.modLoadPromise = promise;
    return promise;
}

function pickModUpload(mod = null) {
    if (modOperationBusy()) return;
    state.modUploadTarget = mod;
    $("#modUploadInput").click();
}

async function uploadMod() {
    const input = $("#modUploadInput");
    const file = input.files[0];
    const target = state.modUploadTarget;
    state.modUploadTarget = null;
    input.value = "";
    if (!file || modOperationBusy()) return;

    let validationError = "";
    if (!/\.(pak|zip)$/i.test(file.name)) {
        validationError = "请选择 .pak 或 .zip。签名文件请与同名 PAK 一起打包为 ZIP。";
    } else if (!file.size) {
        validationError = "不能上传空文件。";
    } else if (file.size > state.modUploadMaxBytes) {
        validationError = `MOD 文件不能超过 ${formatBytes(state.modUploadMaxBytes)}。`;
    }
    if (validationError) {
        setMessage($("#modMsg"), validationError, "error");
        showToast(validationError, "error");
        return;
    }

    const label = target ? "替换 MOD 文件" : "上传 MOD";
    const values = await openDialog({
        title: label,
        text: `${file.name} · ${formatBytes(file.size)}（上传上限 ${formatBytes(state.modUploadMaxBytes)}）\n${target
            ? `替换「${target.name || target.id}」的文件。已部署的文件在应用变更时才会替换。`
            : "文件先导入 MOD 库，需要时再启用。"}`,
        submitText: target ? "导入替换文件" : "导入 MOD",
        fields: [
            { name: "name", label: "MOD 名称", required: true, value: target?.name || file.name.replace(/\.(pak|zip)$/i, "") },
            { name: "notes", label: "备注", type: "textarea", value: target?.notes || "", placeholder: "可填写来源、版本和客户端要求" },
        ],
    });
    if (!values || modOperationBusy()) return;

    const formData = new FormData();
    formData.append("file", file);
    formData.append("name", values.name.trim());
    formData.append("notes", values.notes || "");
    if (target) formData.append("replace_id", target.id);

    setModControlsBusy(true);
    openProgressDialog(label, ["上传并检查文件", "刷新列表"], "正在导入 MOD 库。");
    const token = state.progressToken;
    setProgressStep(0, "active", file.name);
    try {
        const data = await api("/api/mods/upload", { method: "POST", feedback: "#uploadModBtn", body: formData, timeout: 0 });
        const message = data.message || "MOD 已导入库。";
        setMessage($("#modMsg"), message, "success");
        if (state.progressToken === token) {
            setProgressStep(0, "done", message);
            setProgressStep(1, "active", "正在刷新列表");
        }
        await loadMods(false, true);
        if (state.progressToken === token) {
            setProgressStep(1, "done", "列表已刷新");
            finishProgressDialog(message, "success");
        }
    } catch (error) {
        setMessage($("#modMsg"), error.message, "error");
        showToast(error.message, "error");
        if (state.progressToken === token) {
            setProgressStep(0, "error", error.message);
            finishProgressDialog(error.message, "error");
        }
    } finally {
        setModControlsBusy(false);
    }
}

async function runModMutation(path, options, pendingMessage) {
    if (modOperationBusy()) return;
    setModControlsBusy(true);
    setMessage($("#modMsg"), pendingMessage);
    try {
        const data = await api(path, options);
        const text = data.message || "MOD 库已更新。";
        await loadMods(false, true);
        setMessage($("#modMsg"), text, "success");
        showToast(text, "success");
    } catch (error) {
        setMessage($("#modMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        setModControlsBusy(false);
    }
}

async function toggleMod(mod, feedback) {
    if (modOperationBusy() || (!mod.enabled && mod.can_enable === false)) return;
    const enabling = !mod.enabled;
    const action = enabling ? "启用" : "禁用";
    const confirmed = await openDialog({
        title: `${action} MOD「${mod.name || mod.id}」`,
        text: enabling
            ? "此 MOD 会列入下次部署。应用变更时才会更新游戏目录。"
            : "此 MOD 会从下次部署移除，文件仍保留在 MOD 库。",
        submitText: `确认${action}`,
    });
    if (!confirmed) return;
    await runModMutation(enabling ? "/api/mods/enable" : "/api/mods/disable", {
        method: "POST",
        feedback,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ mod_id: mod.id }),
    }, `正在${action} MOD...`);
}

async function deleteMod(mod, feedback) {
    if (modOperationBusy()) return;
    const confirmed = await openDialog({
        title: `移入废纸篓「${mod.name || mod.id}」`,
        text: mod.deployed ? "可从废纸篓恢复文件。当前部署会在下次应用变更时移除。" : "可从废纸篓恢复文件。",
        submitText: "确认移入废纸篓",
        danger: true,
    });
    if (!confirmed) return;
    await runModMutation(`/api/mods/${encodeURIComponent(mod.id)}`, { method: "DELETE", feedback }, "正在移入废纸篓...");
}

async function restoreMod(item, feedback) {
    await runModMutation("/api/mods/restore", {
        method: "POST",
        feedback,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ trash_id: item.trash_id }),
    }, "正在恢复 MOD...");
}

async function emptyModTrash() {
    if (modOperationBusy() || !state.modTrash.length) return;
    const confirmed = await openDialog({
        title: "清空 MOD 废纸篓",
        text: `将永久删除废纸篓中的 ${state.modTrash.length} 个项目。`,
        submitText: "确认清空",
        danger: true,
    });
    if (!confirmed) return;
    await runModMutation("/api/mods/empty_trash", { method: "POST", feedback: "#emptyModTrashBtn" }, "正在清空废纸篓...");
}

const modProgressLabels = ["保存并停止游戏", "备份当前存档", "部署 MOD 文件", "确认游戏状态"];
const modProgressStage = { save: 0, stop: 0, backup: 1, deploy: 2, apply: 2, start: 3, restart: 3, status: 3 };

function renderModProgress(job) {
    for (const { step, success, message } of job.steps || []) {
        const index = modProgressStage[step];
        if (index === undefined) continue;
        const done = success === true && (step !== "save" || !job.running);
        setProgressStep(index, success === false ? "error" : done ? "done" : "active", message);
    }
    if (job.message) $("#dialogText").textContent = job.message;
    if (!job.running && job.success === true) {
        $$("#interactionModal .progress-step").forEach((step, index) => {
            if (!step.matches(".is-error, .is-done")) setProgressStep(index, "done", "无需执行");
        });
    }
    if (job.running) {
        const waiting = $$("#interactionModal .progress-step").findIndex((step) => !step.matches(".is-error, .is-done"));
        if (waiting >= 0 && !$("#interactionModal .progress-step.is-active")) setProgressStep(waiting, "active");
    }
}

async function pollModApply(job, token) {
    const mine = () => state.progressToken === token;
    const deadline = Date.now() + 360000;
    while (mine() && Date.now() < deadline) {
        if (job) {
            renderModProgress(job);
            if (!job.running && typeof job.success === "boolean") {
                const message = job.message || (job.success ? "MOD 变更已部署" : "应用 MOD 失败");
                if (!job.success) state.progressLastError = (job.steps || []).map((step) => step.message).filter(Boolean).join("\n") || message;
                finishProgressDialog(message, job.success ? "success" : "error");
                await loadMods(false, true);
                await refreshAll();
                return;
            }
        }
        await new Promise((resolve) => setTimeout(resolve, 2000));
        if (!mine()) return;
        try {
            const data = await api("/api/mods/status", { timeout: 10000 });
            if (!mine()) return;
            state.modStatus = data.status || state.modStatus;
            renderModStatus();
            job = state.modStatus?.job;
        } catch (error) {
            if (mine()) $("#dialogText").textContent = `暂时无法读取进度，正在重试。${error.message}`;
        }
    }
    if (mine()) finishProgressDialog("暂未取得应用结果，可返回 MOD 页面查看任务进度。", "warn");
}

function showModJobProgress() {
    const job = state.modStatus?.job;
    if (!job?.running) return;
    openProgressDialog("应用 MOD 变更", modProgressLabels, job.message || "等待服务端报告进度。");
    void pollModApply(job, state.progressToken);
}

async function applyModsRestart() {
    if ($("#applyModsRestartBtn").disabled) return;
    const running = state.modStatus?.server_running === true;
    const confirmed = await openDialog({
        title: running ? "应用 MOD 变更并重启" : "应用 MOD 变更",
        text: running
            ? "面板会保存并备份当前世界，再部署变更并启动游戏。玩家将短暂断开连接。"
            : "面板会备份当前世界并部署变更，游戏保持停止。",
        submitText: running ? "备份并重启" : "确认应用",
        danger: true,
    });
    if (!confirmed || modOperationBusy()) return;

    setModControlsBusy(true);
    openProgressDialog("应用 MOD 变更", modProgressLabels, "正在提交任务。");
    const token = state.progressToken;
    let job;
    try {
        const data = await api("/api/mods/apply_restart", { method: "POST", feedback: "#applyModsRestartBtn" });
        job = data.job;
        if (!job) throw new Error("服务端没有返回 MOD 应用任务。");
        setMessage($("#modMsg"), "");
        state.modStatus = { ...state.modStatus, job };
    } catch (error) {
        setMessage($("#modMsg"), error.message, "error");
        showToast(error.message, "error");
        if (state.progressToken === token) {
            setProgressStep(0, "error", error.message);
            finishProgressDialog(error.message, "error");
        }
        await loadMods(false, true);
    } finally {
        setModControlsBusy(false);
    }
    if (job && state.progressToken === token) await pollModApply(job, token);
}


function toggleLogAutoRefresh() {
    state.logAutoRefresh = !state.logAutoRefresh;
    $("#logAutoBtn").setAttribute("aria-checked", String(state.logAutoRefresh));
}

function toggleLogAutoScroll() {
    state.logAutoScroll = !state.logAutoScroll;
    $("#logScrollBtn").setAttribute("aria-checked", String(state.logAutoScroll));
    renderLogLines();
}

function setLogLevel(level) {
    state.logLevel = level;
    $$(".terminal-filter").forEach((button) => {
        button.classList.toggle("is-active", button.dataset.logLevel === level);
    });
    renderLogLines();
}

// Deployment settings are searchable, but never request their values.
const deploymentSettings = [
    ["PublicPort", "游戏端口", "PALWORLD_PORT"],
    ["QueryPort", "查询端口", "PALWORLD_QUERY_PORT"],
    ["RCONEnabled", "RCON 服务", "部署时自动启用"],
    ["RCONPort", "RCON 端口", "RCON_PORT"],
    ["AdminPassword", "管理员密码", "RCON_PASSWORD"],
];

const startupHints = {
    bShowPlayerList: "Docker 启动游戏时会自动开启此项。",
    RESTAPIEnabled: "由部署变量 PALWORLD_REST_ENABLED 开启。",
    RESTAPIPort: "由部署变量 PALWORLD_REST_PORT 设置。",
};

function createDeploymentField([key, name, source]) {
    const row = document.createElement("div");
    row.className = "field deployment-field";
    const heading = document.createElement("strong");
    heading.textContent = name;
    const code = document.createElement("code");
    code.textContent = source;
    row.append(heading, code);
    return row;
}

function filterConfigFields() {
    const query = $("#configSearch").value.trim().toLowerCase();
    let count = 0, locked = 0;
    for (const section of $$("#configSections .config-group")) {
        let visible = 0;
        for (const field of section.querySelectorAll(".field")) {
            field.hidden = !field.dataset.search.includes(query) && !(field.classList.contains("startup-field") &&
                ("部署管理 " + field.querySelector(".startup-note").textContent).toLowerCase().includes(query));
            if (!field.hidden) {
                visible++;
                if (field.matches(".deployment-field, .startup-field")) locked++;
            }
        }
        if (query) {
            section.dataset.wasOpen ??= String(section.open);
            section.open = visible > 0;
        } else if (section.dataset.wasOpen !== undefined) {
            section.open = section.dataset.wasOpen === "true";
            delete section.dataset.wasOpen;
        }
        section.hidden = visible === 0;
        section.querySelector(".config-count").textContent = visible;
        count += visible;
    }
    $("#configStats").textContent = query ? "找到 " + count + " 项" :
        (count - locked) + " 项可编辑 · " + locked + " 项由部署管理";
    $("#configEmpty").hidden = count > 0;
}

function renderConfigForm() {
    const groups = [...configGroups, { title: "部署管理", icon: "↗", fields: deploymentSettings }];
    const container = $("#configSections");
    container.replaceChildren(...groups.map((group, index) => {
        const section = document.createElement("details");
        section.className = "config-group";
        section.open = index === 0;
        const title = document.createElement("summary");
        title.className = "config-title";
        const icon = document.createElement("span");
        icon.className = "config-icon";
        icon.setAttribute("aria-hidden", "true");
        icon.textContent = group.icon;
        const text = document.createElement("span");
        text.textContent = group.title;
        const count = document.createElement("span");
        count.className = "config-count";
        title.append(icon, text, count);
        section.appendChild(title);

        const grid = document.createElement("div");
        grid.className = "form-grid";
        for (const field of group.fields) {
            const [key, name] = field;
            const managed = group.fields === deploymentSettings;
            const row = managed ? createDeploymentField(field) : createField(field);
            row.dataset.search = [group.title, name, key, managed ? field[2] : "",
                key === "CrossplayPlatforms" ? "跨平台 联机 Steam Xbox PS5 Mac" : ""].join(" ").toLowerCase();
            row.title = key;
            grid.appendChild(row);
        }
        section.appendChild(grid);
        section.addEventListener("keydown", (event) => {
            if (event.key === "Escape" && section.open && !event.defaultPrevented && !event.target.matches("select")) {
                event.preventDefault();
                section.open = false;
                title.focus();
            }
        });
        return section;
    }));
    $("#configSearch").addEventListener("input", filterConfigFields);
    filterConfigFields();
}

function isRateField(key, meta) {
    return meta && typeof meta === "object" && (key.includes("Rate") || key.includes("Speed") || key.includes("Span"));
}

function getFieldHint(type, meta) {
    if (!meta || typeof meta !== "object" || Array.isArray(meta)) return "";
    const details = [];
    if (type === "number" && meta.min !== undefined && meta.max !== undefined) {
        details.push(`输入范围：${meta.min} - ${meta.max}`);
    }
    if (meta.hint) details.push(String(meta.hint).replace(/^范围：[^，。；]+[，。；]?\s*/, ""));
    return details.filter(Boolean).join("；");
}

function readFieldValue(input) {
    return input.type === "checkbox" ? (input.checked ? "True" : "False") : input.value;
}

function syncFieldState(input) {
    if (!input || !input.dataset.key) return;
    const field = input.closest(".field");
    if (!field) return;
    const key = input.dataset.key;
    const defaultValue = normalizeSubmitValue(key, configDefaults[key]);
    const currentValue = normalizeSubmitValue(key, readFieldValue(input));
    const range = field.querySelector("input[type='range']");
    const defaultBadge = field.querySelector("[data-default-badge]");
    if (range) {
        if (range.value !== input.value) range.value = input.value;
        window.PalworldGlassFields?.syncRange(range);
    }
    if (defaultBadge) {
        const isDefault = input.type === "number" && currentValue !== ""
            ? Number(currentValue) === Number(defaultValue) : currentValue === defaultValue;
        defaultBadge.textContent = input.disabled ? "部署管理" : isDefault ? "默认值" : "已自定义";
        defaultBadge.classList.toggle("is-default", isDefault && !input.disabled);
        const hint = field.querySelector(".is-recommend");
        if (hint) hint.hidden = input.disabled || isDefault;
    }
}

function updateConfigDirtyState() {
    const next = collectConfig();
    state.configDirty = Object.keys(next).some(key => state.currentConfig[key] !== next[key]);
    const message = $("#configMsg");
    if (message.textContent) setMessage(message, "");
}

function appendPlatformChoices(wrapper, input, label) {
    const group = document.createElement("div");
    group.className = "platform-options";
    group.setAttribute("role", "group");
    group.setAttribute("aria-label", label);
    for (const name of ["Steam", "Xbox", "PS5", "Mac"]) {
        const tag = document.createElement("label");
        const check = document.createElement("input");
        check.type = "checkbox";
        check.value = name;
        const text = document.createElement("span");
        text.textContent = name;
        tag.append(check, text);
        group.appendChild(tag);
    }
    group.addEventListener("change", () => {
        input.value = Array.from(group.querySelectorAll("input:checked"), item => item.value).join(",");
        input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    wrapper.classList.add("platform-field");
    wrapper.appendChild(group);
}

function applyStartupOverride(input, locked) {
    const hint = startupHints[input.dataset.key];
    if (!hint) return;
    const row = input.closest(".field");
    input.disabled = locked;
    row.classList.toggle("startup-field", locked);
    row.querySelector(".startup-note")?.remove();
    if (locked) {
        const note = document.createElement("p");
        note.className = "field-hint startup-note";
        note.textContent = hint;
        row.appendChild(note);
    }
}

function createField([key, label, type, meta]) {
    const wrapper = document.createElement("div");
    wrapper.className = "field";
    const fieldHint = getFieldHint(type, meta);
    if (fieldHint.includes("性能压力") || fieldHint.includes("服务器负载")) wrapper.classList.add("is-risk");

    const labelEl = document.createElement("label");
    labelEl.htmlFor = `cfg_${key}`;
    const labelText = document.createElement("span");
    labelText.textContent = label;
    const badgeRow = document.createElement("span");
    badgeRow.className = "field-badges";
    if (configDefaults[key] !== undefined) {
        const defaultBadge = document.createElement("b");
        defaultBadge.dataset.defaultBadge = "true";
        defaultBadge.textContent = "默认值";
        badgeRow.appendChild(defaultBadge);
    }
    if (type === "number" && configDefaults[key] !== undefined) {
        const recBadge = document.createElement("b");
        recBadge.className = "is-recommend";
        recBadge.textContent = "默认 " + Number(configDefaults[key]);
        badgeRow.appendChild(recBadge);
    }
    if (wrapper.classList.contains("is-risk")) {
        const riskBadge = document.createElement("b");
        riskBadge.className = "is-risk";
        riskBadge.textContent = "高影响";
        badgeRow.appendChild(riskBadge);
    }
    labelEl.append(labelText, badgeRow);
    wrapper.appendChild(labelEl);

    let input;
    if (type === "platforms") {
        input = document.createElement("input");
        input.type = "hidden";
    } else if (type === "bool") {
        input = document.createElement("input");
        input.type = "checkbox";
        input.className = "glass-switch";
        input.setAttribute("role", "switch");
        input.checked = normalizeSubmitValue(key, configDefaults[key]) === "True";
    } else if (type === "select") {
        input = document.createElement("select");
        meta.forEach(([value, text]) => {
            const option = document.createElement("option");
            option.value = value;
            option.textContent = text;
            input.appendChild(option);
        });
    } else {
        input = document.createElement("input");
        input.type = type;
        if (typeof meta === "string") input.step = meta;
        if (meta && typeof meta === "object") {
            if (meta.step) input.step = meta.step;
            if (meta.min !== undefined) input.min = meta.min;
            if (meta.max !== undefined) input.max = meta.max;
        }
    }

    input.id = `cfg_${key}`;
    input.dataset.key = key;
    wrapper.appendChild(input);
    if (type === "platforms") {
        labelEl.removeAttribute("for");
        appendPlatformChoices(wrapper, input, label);
    }
    if (type === "bool") {
        const track = document.createElement("label");
        track.className = "glass-switch-track";
        track.htmlFor = input.id;
        track.setAttribute("aria-hidden", "true");
        wrapper.appendChild(track);
    }
    input.addEventListener("input", () => {
        syncFieldState(input);
        updateConfigDirtyState();
    });

    if (type === "number" && isRateField(key, meta)) {
        const control = document.createElement("div");
        control.className = "field-slider-row";
        const slider = document.createElement("input");
        slider.type = "range";
        slider.setAttribute("aria-label", label);
        slider.min = input.min || "0";
        slider.max = input.max || "10";
        // The slider offers convenient increments without constraining typed values.
        slider.step = input.step === "1" || key.endsWith("Span") ? "1" : key === "FishingDifficultyRate" ? "0.01" : "0.1";
        slider.addEventListener("input", () => {
            input.value = slider.value;
            syncFieldState(input);
            updateConfigDirtyState();
        });
        const reset = document.createElement("button");
        reset.type = "button";
        reset.className = "field-reset";
        reset.textContent = "重置";
        reset.addEventListener("click", () => {
            input.value = stripQuotes(configDefaults[key] ?? "");
            syncFieldState(input);
            updateConfigDirtyState();
        });
        control.append(slider, reset);
        wrapper.appendChild(control);
    }

    if (fieldHint) {
        const hint = document.createElement("p");
        hint.className = "field-hint";
        if (fieldHint.includes("性能压力") || fieldHint.includes("服务器负载") || key.includes("Port")) hint.classList.add("is-warning");
        if (key.includes("Password")) hint.classList.add("is-danger");
        hint.id = input.id + "_hint";
        input.setAttribute("aria-describedby", hint.id);
        hint.textContent = fieldHint;
        wrapper.appendChild(hint);
    }
    return wrapper;
}

async function loadConfig() {
    if (state.configDirty) return;
    try {
        const data = await api("/api/config");
        if (state.configDirty) {
            setMessage($("#configMsg"), "配置读取完成，但保留了尚未保存的本地改动。", "warn");
            return;
        }
        const settings = { ...configDefaults, ...(data.settings || {}) };
        const overrides = new Set(data.startup_overrides || []);
        state.currentConfig = {};
        $$("[data-key]").forEach((input) => {
            const key = input.dataset.key;
            const value = normalizeSubmitValue(key, settings[key]);
            if (input.type === "checkbox") {
                input.checked = value === "True";
            } else if (key === "CrossplayPlatforms") {
                input.value = value;
                const selected = new Set(value.split(","));
                for (const check of input.closest(".field").querySelectorAll(".platform-options input")) {
                    check.checked = selected.has(check.value);
                }
            } else {
                if (input.tagName === "SELECT") {
                    input.querySelector("[data-existing]")?.remove();
                    if (!Array.from(input.options).some(option => option.value === value)) {
                        const option = new Option(value || "未设置", value);
                        option.dataset.existing = "";
                        input.add(option);
                    }
                }
                input.value = value;
            }
            applyStartupOverride(input, overrides.has(key));
            state.currentConfig[key] = value;
            syncFieldState(input);
        });
        state.configDirty = false;
        state.configLoaded = true;
        $("#configSections").inert = false;
        $("#saveConfigBtn").disabled = false;
        $("#saveRestartBtn").disabled = false;
        filterConfigFields();
        setMessage($("#configMsg"), "");
    } catch (error) {
        setMessage($("#configMsg"), `读取配置失败：${error.message}`, "error");
    }
}

function collectConfig() {
    const config = {};
    $$("[data-key]").forEach((input) => {
        if (input.disabled) return;
        const key = input.dataset.key;
        config[key] = normalizeSubmitValue(key, readFieldValue(input));
    });
    return config;
}

function getFieldLabel(key) {
    const input = document.getElementById("cfg_" + key);
    const label = input?.closest(".field")?.querySelector("label");
    return label?.querySelector("span:first-child")?.textContent || label?.textContent || key;
}

function formatDiffValue(key, value) {
    if (key.toLowerCase().includes("password")) return value ? "********" : "空";
    if (key === "CrossplayPlatforms" || key === "DenyTechnologyList") return value ? value.split(",").join("、") : "空";
    const text = stringFields.has(key) ? stripQuotes(value) : String(value ?? "");
    return text === "" ? "空" : text;
}

function getConfigDiff(nextConfig) {
    return Object.keys(nextConfig)
        .filter((key) => String(state.currentConfig[key] ?? "") !== String(nextConfig[key] ?? ""))
        .sort((a, b) => getFieldLabel(a).localeCompare(getFieldLabel(b), "zh-CN"))
        .map((key) => ({
            key,
            label: getFieldLabel(key),
            oldValue: formatDiffValue(key, state.currentConfig[key]),
            newValue: formatDiffValue(key, nextConfig[key]),
        }));
}

function getConfigGroupTitle(key) {
    return configGroups.find((group) => group.fields.some((field) => field[0] === key))?.title || "其他配置";
}

function showConfigDiffConfirm(diffs, restart, invoker) {
    const modal = $("#configConfirmModal");
    const list = $("#configDiffList");
    $("#configConfirmTitle").textContent = restart ? "确认保存并重启" : "确认保存配置";
    $("#configConfirmText").textContent = restart
        ? "这些改动会保存到配置文件，并立即重启 Palworld 服务器。"
        : "这些改动会保存到配置文件，重启 Palworld 后生效。";
    $("#configConfirmSubmit").textContent = restart ? "确认保存并重启" : "确认保存";

    const groups = new Map();
    diffs.forEach((diff) => {
        const title = getConfigGroupTitle(diff.key);
        if (!groups.has(title)) groups.set(title, []);
        groups.get(title).push(diff);
    });

    list.replaceChildren(...Array.from(groups.entries()).map(([titleText, groupDiffs]) => {
        const group = document.createElement("section");
        group.className = "diff-group";
        const title = document.createElement("h3");
        title.textContent = titleText;
        group.appendChild(title);
        groupDiffs.forEach((diff) => {
            const item = document.createElement("div");
            item.className = "diff-item";

            const label = document.createElement("span");
            label.className = "diff-label";
            label.textContent = diff.label;
            item.appendChild(label);

            const values = document.createElement("div");
            values.className = "diff-values";
            [diff.oldValue, "→", diff.newValue].forEach((value, index) => {
                const node = document.createElement("span");
                node.className = index === 1 ? "diff-arrow" : "diff-value";
                node.textContent = value;
                values.appendChild(node);
            });
            item.appendChild(values);
            group.appendChild(item);
        });
        return group;
    }));

    showModal(modal, null, invoker);

    return new Promise((resolve) => {
        state.configConfirmResolve = resolve;
    });
}

function closeConfigDiffConfirm(result) {
    const modal = $("#configConfirmModal");
    if (state.configConfirmResolve) {
        state.configConfirmResolve(result);
        state.configConfirmResolve = null;
    }
    hideModal(modal);
}

function validateConfig() {
    const errors = [];
    for (const input of $$("[data-key]")) {
        if (input.disabled) continue;
        window.PalworldGlassFields?.clearError(input);
        const key = input.dataset.key;
        if (normalizeSubmitValue(key, readFieldValue(input)) === state.currentConfig[key]) continue;
        let message = "";
        if (input.type === "number") {
            const validity = input.validity;
            if (validity.badInput || input.value === "") message = "请填写数字";
            else if (validity.rangeUnderflow) message = "不能低于 " + input.min;
            else if (validity.rangeOverflow) message = "不能高于 " + input.max;
            else if (validity.stepMismatch) message = "必须是整数";
        } else if (key === "CrossplayPlatforms" && !input.value) {
            message = "请至少保留一个可连接的平台";
        }
        if (!message) continue;
        if (!errors.length) {
            if (input.closest(".field").hidden) {
                $("#configSearch").value = "";
                filterConfigFields();
            }
            input.closest("details").open = true;
            if (key === "CrossplayPlatforms") input.closest(".field").querySelector(".platform-options input").focus();
        }
        if (input.type === "number") window.PalworldGlassFields?.showError(input, message, { focus: !errors.length });
        errors.push(getFieldLabel(key) + " " + message);
    }
    return errors;
}

async function saveConfig(restart) {
    if (!state.configLoaded) return;
    const saveButton = $("#saveConfigBtn");
    const restartButton = $("#saveRestartBtn");
    const configPanel = $("#tab-config .panel");
    const originalSaveText = saveButton.textContent;
    const originalRestartText = restartButton.textContent;

    saveButton.disabled = true;
    restartButton.disabled = true;
    const busyButton = restart ? restartButton : saveButton;
    busyButton.classList.add("is-busy");
    if (restart) restartButton.textContent = "保存并重启中...";
    else saveButton.textContent = "保存中...";

    const validationErrors = validateConfig();
    if (validationErrors.length) {
        const message = $("#configMsg");
        setMessage(message, validationErrors.slice(0, 3).join("；"), "error");
        message.classList.add("is-validation");
        showToast("配置校验未通过", "error");
        saveButton.disabled = false;
        restartButton.disabled = false;
        busyButton.classList.remove("is-busy");
        saveButton.textContent = originalSaveText;
        restartButton.textContent = originalRestartText;
        return;
    }

    const config = collectConfig();
    const diffs = getConfigDiff(config);
    if (!diffs.length) {
        setMessage($("#configMsg"), "没有配置改动，不需要保存。");
        showToast("没有配置改动", "info");
        saveButton.disabled = false;
        restartButton.disabled = false;
        busyButton.classList.remove("is-busy");
        saveButton.textContent = originalSaveText;
        restartButton.textContent = originalRestartText;
        return;
    }

    const confirmed = await showConfigDiffConfirm(diffs, restart, busyButton);
    if (!confirmed) {
        setMessage($("#configMsg"), "已取消保存，配置没有变化。");
        showToast("已取消保存", "info");
        saveButton.disabled = false;
        restartButton.disabled = false;
        busyButton.classList.remove("is-busy");
        saveButton.textContent = originalSaveText;
        restartButton.textContent = originalRestartText;
        return;
    }

    if (restart) {
        openProgressDialog("保存并重启", ["保存配置", "发送重启", "等待服务恢复", "刷新状态"], "配置会先写入文件，然后重启 Palworld 服务。");
        setProgressStep(0, "active", "正在保存配置...");
    }

    setMessage($("#configMsg"), restart ? "正在保存配置，并向服务器发送重启指令..." : "正在保存配置...");
    if (configPanel) configPanel.classList.add("is-working");
    try {
        const changes = Object.fromEntries(diffs.map((diff) => [diff.key, config[diff.key]]));
        const data = await api(restart ? "/api/config/apply_restart" : "/api/config", {
            method: "POST",
            feedback: busyButton,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(changes),
        });
        if (!data.success) {
            setMessage($("#configMsg"), data.message || "保存失败", "error");
            showToast(data.message || "保存失败", "error");
            if (restart) {
                setProgressStep(0, "error", data.message || "保存失败");
                finishProgressDialog(data.message || "保存失败", "error");
            }
            return;
        }

        if (restart) {
            setProgressStep(0, "done", "配置已保存");
            setProgressStep(1, "done", "重启指令已发送");
            setProgressStep(2, "active", "正在等待服务恢复...");
            restartButton.textContent = "等待服务器恢复...";
            setMessage($("#configMsg"), "配置已保存，服务器正在重启；正在等待状态恢复...");
            state.currentConfig = { ...config };
            updateConfigDirtyState();
            const restored = await waitForServerAfterRestart(true);
            if (restored) {
                setProgressStep(2, "done", "服务已恢复");
                setProgressStep(3, "done", "状态已刷新");
                finishProgressDialog("保存并重启完成，服务器已恢复运行。");
            }
        } else {
            state.currentConfig = { ...config };
            updateConfigDirtyState();
            setMessage($("#configMsg"), "配置已保存。重启 Palworld 后配置才会生效。", "success");
            showToast("配置已保存", "success");
        }
    } catch (error) {
        setMessage($("#configMsg"), error.message, "error");
        showToast(error.message, "error");
        if (restart) {
            setProgressStep(2, "error", error.message);
            finishProgressDialog(error.message, "error");
        }
    } finally {
        saveButton.disabled = false;
        restartButton.disabled = false;
        busyButton.classList.remove("is-busy");
        if (configPanel) configPanel.classList.remove("is-working");
        saveButton.textContent = originalSaveText;
        restartButton.textContent = originalRestartText;
    }
}

async function waitForServerAfterRestart(updateProgress = false) {
    const startedAt = Date.now();
    const timeoutMs = 90000;
    let attempt = 0;

    while (Date.now() - startedAt < timeoutMs) {
        attempt += 1;
        await new Promise((resolve) => setTimeout(resolve, attempt < 3 ? 3000 : 5000));

        try {
            const generation = ++state.requestGenerations.status;
            const data = await api("/api/status");
            if (generation === state.requestGenerations.status) renderStatus(data);
            if (data.status && data.status.running) {
                setMessage($("#configMsg"), "配置已保存，服务器重启完成并已恢复运行。", "success");
                showToast("服务器已恢复运行", "success");
                if (updateProgress) setProgressStep(3, "active", "正在刷新最终状态...");
                return true;
            }
            setMessage($("#configMsg"), "配置已保存，服务器仍在重启中...");
            if (updateProgress) setProgressStep(2, "active", `等待恢复中，第 ${attempt} 次检查`);
        } catch (error) {
            setMessage($("#configMsg"), `配置已保存，正在等待服务器恢复连接：${error.message}`);
            if (updateProgress) setProgressStep(2, "active", `等待连接恢复：${error.message}`);
        }
    }

    setMessage($("#configMsg"), "配置已保存，但 90 秒内没有确认服务器恢复。请查看实时日志或稍后刷新状态。", "error");
    showToast("未确认服务器恢复，请查看日志", "warn");
    if (updateProgress) {
        setProgressStep(2, "error", "90 秒内未确认恢复");
        finishProgressDialog("配置已保存，但未确认服务器恢复。请查看日志。", "error");
    }
    return false;
}

async function loadSaves(showLoading = true) {
    if (state.saveLoading) return;
    state.saveLoading = true;
    const msg = $("#saveMsg");
    if (showLoading) setMessage(msg, "正在读取存档信息...");
    try {
        const [statusData, slotsData] = await Promise.all([
            api("/api/saves/status"),
            api("/api/saves/slots"),
        ]);
        updateUploadLimit("save", statusData);
        state.saveStatus = statusData;
        state.saveSlots = slotsData.slots || [];
        renderSaveStatus();
        renderSaveSlots();
        if (showLoading) setMessage(msg, "存档信息已刷新。", "success");
    } catch (error) {
        setMessage(msg, error.message, "error");
        showToast(error.message, "error");
    } finally {
        state.saveLoading = false;
    }
}

function setSaveControlsBusy(isBusy) {
    state.saveBusy = isBusy;
    const savePanel = $("#tab-saves .panel");
    if (savePanel) savePanel.classList.toggle("is-working", isBusy);
    [
        "#refreshSavesBtn",
        "#backupCurrentSaveBtn",
        "#createSaveSlotBtn",
        "#importSaveSlotBtn",
        "#uploadSaveSlotBtn",
    ].forEach((selector) => {
        const button = $(selector);
        if (!button) return;
        button.disabled = isBusy;
        button.classList.toggle("is-busy", isBusy);
    });
    $$("#saveSlotList button").forEach((button) => {
        button.disabled = isBusy || button.dataset.locked === "true";
        button.classList.toggle("is-busy", isBusy);
    });
}

function createSaveMeta(label, value) {
    const item = document.createElement("span");
    const key = document.createElement("b");
    key.textContent = label;
    const text = document.createElement("span");
    text.textContent = value;
    item.append(key, text);
    return item;
}

function renderSaveStatus() {
    const card = $("#activeSaveCard");
    const active = state.saveStatus?.active || {};
    const service = state.saveStatus?.service || {};
    const worldId = active.world_id || "";
    const display = $("#dashboardSaveWorld");
    display.textContent = worldId || "暂无存档";
    display.title = worldId;
    $("#copyWorld").disabled = !worldId;
    $("#saveSize").textContent = worldId ? formatBytes(active.size_bytes) : "—";
    $("#saveTime").textContent = worldId ? formatAuditTime(active.updated_at) : "—";
    if (!card) return;

    const title = document.createElement("div");
    const eyebrow = document.createElement("p");
    eyebrow.className = "eyebrow";
    eyebrow.textContent = "当前世界";
    const name = document.createElement("h3");
    name.textContent = active.world_id || "未检测到当前世界 ID";
    const desc = document.createElement("p");
    desc.className = "muted";
    desc.textContent = active.path || "当前 SaveGames 目录暂无可识别存档";
    title.append(eyebrow, name, desc);

    const badge = document.createElement("span");
    badge.className = `status-pill ${service.running ? "is-online" : "is-offline"}`;
    badge.textContent = service.running ? "服务器运行中" : "服务器已停止";

    const meta = document.createElement("div");
    meta.className = "save-slot-meta";
    meta.append(
        createSaveMeta("大小", formatBytes(active.size_bytes)),
        createSaveMeta("更新时间", formatAuditTime(active.updated_at)),
        createSaveMeta("存档根目录", formatOptional(active.savegames_root))
    );

    card.replaceChildren(title, badge, meta);
}

function saveTimelineGroup(slot) {
    const raw = slot.last_used_at || slot.updated_at || slot.created_at;
    if (!raw) return "更早";
    const normalized = String(raw).replace(/([+-]\d{2})(\d{2})$/, "$1:$2");
    const date = new Date(normalized);
    if (Number.isNaN(date.getTime())) return "更早";
    const now = new Date();
    const startToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const startYesterday = startToday - 86400000;
    const time = date.getTime();
    if (time >= startToday) return "今天";
    if (time >= startYesterday) return "昨天";
    return "更早";
}

function saveSourceLabel(slot) {
    if (slot.is_active) return "当前使用";
    if (slot.is_same_world_copy) return "同世界副本";
    if (slot.source === "imported") return "导入";
    if (slot.is_new) return "新世界";
    return "备用";
}

function renderSaveSlots() {
    const list = $("#saveSlotList");
    if (!list) return;
    const slots = state.saveSlots || [];
    if (!slots.length) {
        const empty = document.createElement("div");
        empty.className = "empty save-empty";
        empty.textContent = "还没有存档槽。可以先创建新档，或把外部存档放到导入目录后导入。";
        list.replaceChildren(empty);
        return;
    }

    const groups = new Map();
    slots.forEach((slot) => {
        const group = slot.is_active ? "主存档保险箱" : saveTimelineGroup(slot);
        if (!groups.has(group)) groups.set(group, []);
        groups.get(group).push(slot);
    });

    const groupOrder = ["主存档保险箱", "今天", "昨天", "更早"];
    list.replaceChildren(...groupOrder.filter((group) => groups.has(group)).map((group) => {
        const section = document.createElement("section");
        section.className = "save-timeline-group";
        const heading = document.createElement("h3");
        heading.textContent = group;
        section.appendChild(heading);
        groups.get(group).forEach((slot) => {
        const card = document.createElement("article");
        card.className = `save-slot-card ${slot.is_active ? "is-active" : ""}`.trim();

        const header = document.createElement("div");
        header.className = "save-slot-head";
        const heading = document.createElement("div");
        const title = document.createElement("h3");
        title.textContent = slot.name || slot.id;
        const subtitle = document.createElement("p");
        subtitle.className = "muted";
        subtitle.textContent = slot.is_new ? "新世界槽，切换后由 Palworld 自动生成世界文件" : `World ID: ${slot.world_id || "-"}`;
        heading.append(title, subtitle);

        const badge = document.createElement("span");
        badge.className = `soft-pill ${slot.is_active ? "is-success" : ""}`.trim();
        badge.textContent = saveSourceLabel(slot);
        header.append(heading, badge);

        const meta = document.createElement("div");
        meta.className = "save-slot-meta";
        meta.append(
            createSaveMeta("槽 ID", slot.id),
            createSaveMeta("大小", formatBytes(slot.size_bytes)),
            createSaveMeta("更新时间", formatOptional(slot.updated_at)),
            createSaveMeta("最近使用", formatOptional(slot.last_used_at, "未使用")),
            createSaveMeta("来源", saveSourceLabel(slot))
        );

        const notes = document.createElement("p");
        notes.className = "save-notes";
        notes.textContent = slot.notes || "无备注";

        const actions = document.createElement("div");
        actions.className = "save-slot-actions";
        const switchButton = document.createElement("button");
        switchButton.className = "primary";
        switchButton.type = "button";
        switchButton.textContent = slot.is_active ? "当前存档" : "切换并启动";
        switchButton.disabled = slot.is_active;
        switchButton.dataset.locked = slot.is_active ? "true" : "false";
        switchButton.addEventListener("click", () => switchSaveSlot(slot.id, slot.name || slot.id, switchButton));

        const deleteButton = document.createElement("button");
        deleteButton.className = "save-more-action";
        deleteButton.type = "button";
        deleteButton.textContent = "删除";
        deleteButton.disabled = slot.is_active;
        deleteButton.dataset.locked = slot.is_active ? "true" : "false";
        deleteButton.addEventListener("click", () => deleteSaveSlot(slot.id, slot.name || slot.id, deleteButton));
        const more = document.createElement("details");
        more.className = "save-more";
        const summary = document.createElement("summary");
        summary.textContent = "更多";
        more.append(summary, deleteButton);
        actions.append(switchButton, more);

        card.append(header, meta, notes, actions);
        section.appendChild(card);
        });
        return section;
    }));
}

async function backupCurrentSave() {
    if (state.saveBusy) return;
    const confirmed = await openDialog({
        eyebrow: "Save Backup",
        title: "确认备份当前存档",
        text: "手动备份要求 Palworld 服务已停止。请确认当前状态适合备份。",
        submitText: "开始备份",
    });
    if (!confirmed) return;
    setSaveControlsBusy(true);
    setMessage($("#saveMsg"), "正在备份当前存档...");
    try {
        const data = await api("/api/saves/backup_current", { method: "POST", feedback: $("#backupCurrentSaveBtn") });
        setMessage($("#saveMsg"), data.message || "当前存档已备份。", "success");
        showToast(data.message || "当前存档已备份", "success");
        await loadSaves(false);
    } catch (error) {
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        setSaveControlsBusy(false);
    }
}

async function createSaveSlot() {
    if (state.saveBusy) return;
    const values = await openDialog({
        eyebrow: "New Save",
        title: "创建新存档槽",
        text: "切换到新存档槽后，Palworld 会自动生成新世界文件。",
        submitText: "创建存档",
        fields: [
            { name: "name", label: "存档名称", required: true, placeholder: "例如：新世界测试档" },
            { name: "notes", label: "备注", type: "textarea", placeholder: "可留空" },
        ],
    });
    if (!values) return;
    const name = values.name;
    const notes = values.notes || "";
    setSaveControlsBusy(true);
    setMessage($("#saveMsg"), "正在创建新存档槽...");
    try {
        const data = await api("/api/saves/create_slot", {
            method: "POST",
            feedback: "#createSaveSlotBtn",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name: name.trim(), notes }),
        });
        setMessage($("#saveMsg"), data.message || "新存档槽已创建。", "success");
        showToast(data.message || "新存档槽已创建", "success");
        await loadSaves(false);
    } catch (error) {
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        setSaveControlsBusy(false);
    }
}

async function importSaveSlot() {
    if (state.saveBusy) return;
    const hint = state.saveStatus?.import_hint || "/home/demo/palworld-panel/save-slots/imports";
    const values = await openDialog({
        eyebrow: "Import Save",
        title: "从服务器路径导入存档",
        text: "请输入服务器上的存档目录路径。建议先把外部存档放到导入目录。",
        submitText: "开始导入",
        fields: [
            { name: "sourcePath", label: "服务器存档路径", required: true, value: hint, hint: "可以是世界目录、SaveGames/0 目录或包含 SaveGames 的目录。" },
            { name: "name", label: "导入后的存档名称", required: true, placeholder: "例如：朋友发来的世界档" },
            { name: "notes", label: "备注", type: "textarea", placeholder: "可留空" },
        ],
    });
    if (!values) return;
    const sourcePath = values.sourcePath;
    const name = values.name;
    const notes = values.notes || "";
    setSaveControlsBusy(true);
    setMessage($("#saveMsg"), "正在导入存档...");
    try {
        const data = await api("/api/saves/import_slot", {
            method: "POST",
            feedback: "#importSaveSlotBtn",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ source_path: sourcePath.trim(), name: name.trim(), notes }),
        });
        setMessage($("#saveMsg"), data.message || "存档已导入。", "success");
        showToast(data.message || "存档已导入", "success");
        await loadSaves(false);
    } catch (error) {
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        setSaveControlsBusy(false);
    }
}

async function uploadSaveSlot() {
    if (state.saveBusy) return;
    const input = $("#saveUploadInput");
    const file = input?.files?.[0];
    if (!file) return;
    if (!file.name.toLowerCase().endsWith(".zip")) {
        setMessage($("#saveMsg"), "请上传 .zip 格式的存档包。", "error");
        showToast("只支持 .zip 存档包", "error");
        input.value = "";
        return;
    }

    if (file.size > state.saveUploadMaxBytes) {
        setMessage($("#saveMsg"), `存档包不能超过 ${formatBytes(state.saveUploadMaxBytes)}。`, "error");
        showToast("存档包太大", "error");
        input.value = "";
        return;
    }

    const defaultName = file.name.replace(/\.zip$/i, "");
    const values = await openDialog({
        eyebrow: "Upload Save",
        title: "上传并导入存档",
        text: `已选择：${file.name}`,
        submitText: "上传导入",
        fields: [
            { name: "name", label: "导入后的存档名称", required: true, value: defaultName },
            { name: "notes", label: "备注", type: "textarea", placeholder: "可留空" },
        ],
    });
    if (!values) {
        input.value = "";
        return;
    }
    const name = values.name;
    const notes = values.notes || "";
    const formData = new FormData();
    formData.append("file", file);
    formData.append("name", name.trim());
    formData.append("notes", notes);

    setSaveControlsBusy(true);
    state.activeAbortController = new AbortController();
    openProgressDialog(
        "上传并导入存档",
        ["选择文件", "上传 ZIP", "解压导入", "刷新列表"],
        "大存档可能需要一些时间，请保持页面打开。",
        { cancelable: true, onCancel: abortActiveRequest }
    );
    setProgressStep(0, "done", file.name);
    setProgressStep(1, "active", "正在上传...");
    setMessage($("#saveMsg"), `正在上传并导入 ${file.name}，大存档可能需要一些时间...`);
    showToast("开始上传存档", "info");
    try {
        const data = await api("/api/saves/upload_slot", {
            method: "POST",
            feedback: "#uploadSaveSlotBtn",
            body: formData,
            controller: state.activeAbortController,
            timeout: 0,
        });
        setProgressStep(1, "done", "上传完成");
        setProgressStep(2, "done", "解压并导入完成");
        setProgressStep(3, "active", "正在刷新列表...");
        setMessage($("#saveMsg"), data.message || "存档上传并导入完成。", "success");
        showToast(data.message || "存档上传完成", "success");
        await loadSaves(false);
        setProgressStep(3, "done", "列表已刷新");
        finishProgressDialog(data.message || "存档上传并导入完成。");
    } catch (error) {
        setProgressStep(1, "error", error.message);
        finishProgressDialog(error.message, "error");
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        input.value = "";
        state.activeAbortController = null;
        setSaveControlsBusy(false);
    }
}

function renderSwitchSteps(steps = []) {
    if (!steps.length) return "切换完成。";
    return steps.map((item) => {
        const status = item.success ? "完成" : "失败";
        return `${item.step}: ${status}${item.message ? ` - ${item.message}` : ""}`;
    }).join("\n");
}

async function switchSaveSlot(slotId, name, feedback) {
    if (state.saveBusy) return;
    const confirmed = await openDialog({
        eyebrow: "Switch Save",
        title: `切换到“${name}”`,
        text: "流程会自动停止 Palworld、备份当前存档、替换存档、修正权限，然后重新启动服务器。",
        submitText: "切换并启动",
        danger: true,
    });
    if (!confirmed) return;
    setSaveControlsBusy(true);
    openProgressDialog("切换存档", ["停止服务", "备份当前存档", "替换存档", "修复权限", "启动服务", "完成"], `目标存档：${name}`);
    setProgressStep(0, "active", "正在停止 Palworld...");
    setMessage($("#saveMsg"), "正在切换存档：停服、备份、替换、启动中，请等待...");
    showToast("开始切换存档，请等待完成", "info");
    try {
        const data = await api("/api/saves/switch", {
            method: "POST",
            feedback,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ slot_id: slotId }),
        });
        (data.steps || []).forEach((step, index) => {
            setProgressStep(index, step.success ? "done" : "error", step.message || (step.success ? "完成" : "失败"));
        });
        const hasFailedStep = (data.steps || []).some((step) => step.success === false);
        const ok = Boolean(data.success && data.running && !hasFailedStep);
        const resultMessage = ok
            ? (data.message || "存档切换完成，服务器已恢复运行")
            : (data.message || "存档切换流程结束，但未确认服务器恢复，请查看实时日志");
        setProgressStep(5, ok ? "done" : "error", resultMessage);
        setMessage($("#saveMsg"), `${resultMessage}\n${renderSwitchSteps(data.steps)}`, ok ? "success" : "error");
        showToast(resultMessage, ok ? "success" : "error");
        await refreshAll();
        await loadSaves(false);
        finishProgressDialog(resultMessage, ok ? "success" : "error");
    } catch (error) {
        setProgressStep(0, "error", error.message);
        finishProgressDialog(error.message, "error");
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
        await loadSaves(false);
    } finally {
        setSaveControlsBusy(false);
    }
}

async function deleteSaveSlot(slotId, name, feedback) {
    if (state.saveBusy) return;
    const confirmed = await openDialog({
        eyebrow: "Delete Save",
        title: `删除存档槽“${name}”`,
        text: "此操作不会删除当前正在使用的存档，但会删除该备用槽。删除后无法从面板恢复。",
        submitText: "确认删除",
        danger: true,
    });
    if (!confirmed) return;
    setSaveControlsBusy(true);
    setMessage($("#saveMsg"), "正在删除存档槽...");
    try {
        const data = await api(`/api/saves/slots/${encodeURIComponent(slotId)}`, { method: "DELETE", feedback });
        setMessage($("#saveMsg"), data.message || "存档槽已删除。", "success");
        showToast(data.message || "存档槽已删除", "success");
        await loadSaves(false);
    } catch (error) {
        setMessage($("#saveMsg"), error.message, "error");
        showToast(error.message, "error");
    } finally {
        setSaveControlsBusy(false);
    }
}

function appendConsoleLine(text, className = "") {
    const output = $("#rconOutput");
    if (output.textContent === "等待命令...") output.textContent = "";
    const line = document.createElement("span");
    line.className = `console-line ${className || "response"}`.trim();
    line.textContent = text;
    output.appendChild(line);
    output.scrollTop = output.scrollHeight;
}

async function sendRcon(event) {
    event.preventDefault();
    const input = $("#rconInput");
    const command = input.value.trim();
    if (!command) return;
    input.value = "";
    await executeRconCommand(command);
}

async function executeRconCommand(command, feedback = "#rconForm button[type=submit]") {
    appendConsoleLine(`> ${command}`, "command");

    try {
        const data = await api("/api/rcon", {
            method: "POST",
            feedback,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ command }),
            timeout: 15000,
        });
        if (data.success) {
            appendConsoleLine(data.response || data.message || "命令已送达", "response");
        } else {
            appendConsoleLine(`Error: ${data.message || "RCON command failed"}`, "error");
            showToast(data.message || "RCON command failed", "error");
        }
    } catch (error) {
        appendConsoleLine(`Error: ${error.message}`, "error");
        showToast(error.message, "error");
    }
}

const rconMessageField = {
    name: "message",
    label: "消息内容",
    placeholder: "Maintenance_in_5_minutes",
    pattern: "[\\x20-\\x7E]*",
    hint: "请使用英文、数字和 ASCII 符号。多个单词可用下划线连接。",
};

const rconPlayerField = {
    name: "playerId",
    label: "玩家 ID",
    required: true,
    placeholder: "steam_76561198012345678",
    pattern: " *(?:[0-9]{17}|[A-Za-z0-9]+_[A-Za-z0-9_\\-]+) *",
    hint: "请输入 ShowPlayers 返回的 17 位 SteamID，或带平台前缀的玩家 ID。",
};

const rconShortcutDialogs = {
    Broadcast: {
        title: "发送广播",
        text: "向当前在线的玩家发送公告。",
        submitText: "发送广播",
        fields: [{ ...rconMessageField, required: true }],
    },
    KickPlayer: {
        title: "踢出玩家",
        text: "断开该玩家的当前连接，玩家可以重新加入。",
        submitText: "确认踢出",
        danger: true,
        fields: [rconPlayerField],
    },
    BanPlayer: {
        title: "封禁玩家",
        text: "断开该玩家的连接，并禁止再次加入此服务器。",
        submitText: "确认封禁",
        danger: true,
        fields: [rconPlayerField],
    },
    UnBanPlayer: {
        title: "解除封禁",
        text: "允许该玩家再次加入此服务器。",
        submitText: "解除封禁",
        fields: [rconPlayerField],
    },
    Shutdown: {
        title: "定时关服",
        text: "倒计时结束后游戏进程会退出。启用了自动重启的容器随后会重新启动。",
        submitText: "确认定时关服",
        danger: true,
        fields: [
            { name: "seconds", label: "倒计时（秒）", value: "60", required: true, inputMode: "numeric",
                pattern: "[0-9]+", hint: "请输入整数秒数，0 表示立即关服。" },
            { ...rconMessageField, label: "关服公告（可选）", placeholder: "Server is shutting down" },
        ],
    },
};

async function quickRconCommand(command, button) {
    const dialog = rconShortcutDialogs[command];
    if (!dialog) {
        await executeRconCommand(command, button);
        return;
    }
    const values = await openDialog(dialog);
    if (!values) return;
    const args = dialog.fields.map(({ name }) => values[name].trim()).filter(Boolean);
    if (values.playerId && /^[0-9]{17}$/.test(args[0])) args[0] = "steam_" + args[0];
    await executeRconCommand([command, ...args].join(" "), button);
}

function bindEvents() {
    bindWorkspace();
    $("#refreshBtn").addEventListener("click", async event => {
        const refresh = event.currentTarget;
        if (refresh.hasAttribute("aria-busy")) return;
        refresh.setAttribute("aria-busy", "true");
        try {
            await refreshAll();
        } finally {
            refresh.removeAttribute("aria-busy");
        }
    });
    $("#themeSelect")?.addEventListener("change", (event) => setTheme(event.target.value));
    $("#loadLogBtn").addEventListener("click", loadLog);
    $("#logAutoBtn").addEventListener("click", toggleLogAutoRefresh);
    $("#logScrollBtn")?.addEventListener("click", toggleLogAutoScroll);
    $("#logSearchInput")?.addEventListener("input", (event) => {
        state.logSearch = event.target.value;
        renderLogLines();
    });
    $$(".terminal-filter").forEach((button) => {
        button.addEventListener("click", () => setLogLevel(button.dataset.logLevel));
    });
    $("#refreshSavesBtn").addEventListener("click", () => loadSaves(true));
    $("#backupCurrentSaveBtn").addEventListener("click", backupCurrentSave);
    $("#createSaveSlotBtn").addEventListener("click", createSaveSlot);
    $("#importSaveSlotBtn").addEventListener("click", importSaveSlot);
    $("#uploadSaveSlotBtn").addEventListener("click", () => {
        if (!state.saveBusy) $("#saveUploadInput").click();
    });
    $("#saveUploadInput").addEventListener("change", uploadSaveSlot);
    $("#refreshModsBtn").addEventListener("click", () => loadMods(true));
    $("#uploadModBtn").addEventListener("click", () => pickModUpload());
    $("#modUploadInput").addEventListener("change", uploadMod);
    $("#applyModsRestartBtn").addEventListener("click", applyModsRestart);
    $("#modJobProgressBtn").addEventListener("click", showModJobProgress);
    $("#emptyModTrashBtn").addEventListener("click", emptyModTrash);
    $("#modSearch").addEventListener("input", () => {
        renderModList();
        renderModStatus();
    });
    $("#modFilter").addEventListener("change", () => {
        renderModList();
        renderModStatus();
    });
    $("#saveConfigBtn").addEventListener("click", () => saveConfig(false));
    $("#saveRestartBtn").addEventListener("click", () => saveConfig(true));
    $("#checkUpdateBtn").addEventListener("click", checkUpdateNow);
    $("#applyUpdateBtn").addEventListener("click", applyUpdateNow);
    $("#checkInstallBtn").addEventListener("click", checkInstallNow);
    $("#installPalworldBtn").addEventListener("click", () => startInstallAction("install-palworld"));
    $("#repairInstallBtn").addEventListener("click", () => startInstallAction("repair"));
    $("#refreshAuditBtn").addEventListener("click", () => loadAudit(true));
    $$(".audit-filter").forEach((button) => {
        button.addEventListener("click", () => setAuditFilter(button.dataset.auditFilter));
    });
    $("#configConfirmCancel").addEventListener("click", () => closeConfigDiffConfirm(false));
    $("#configConfirmClose").addEventListener("click", () => closeConfigDiffConfirm(false));
    $("#configConfirmSubmit").addEventListener("click", () => closeConfigDiffConfirm(true));
    $("#configConfirmModal").addEventListener("click", (event) => {
        if (event.target.id === "configConfirmModal") closeConfigDiffConfirm(false);
    });
    $("#interactionModal").addEventListener("click", (event) => {
        if (event.target.id === "interactionModal" && !event.currentTarget.classList.contains("is-progress")) closeDialog(null);
    });
    document.addEventListener("keydown", handleModalKeydown);
    $("#rconForm").addEventListener("submit", sendRcon);
    $$(".quick-command").forEach((button) => {
        button.addEventListener("click", () => quickRconCommand(button.dataset.rconCommand, button));
    });
    enhanceTabs();
    $$(".tab-button").forEach((button) => {
        button.addEventListener("click", () => {
            switchTab(button.dataset.tab);
            if (document.body.classList.contains("nav-open")) openNavigation(false);
        });
    });
    $$("[data-action]").forEach((button) => {
        button.addEventListener("click", () => serverAction(button.dataset.action));
    });
    window.addEventListener("resize", () => {
        renderSystemCharts();
        updateTabIndicator({ reveal: true });
    });
    systemTheme.addEventListener("change", applyPreferences);
    systemReducedMotion.addEventListener("change", applyPreferences);
}

renderConfigForm();
applyPreferences();
bindEvents();
updateTabIndicator();
refreshAll();
// Keep the regular ten-second server poll. Take an extra chart sample halfway
// through each cycle only when the dashboard is on screen.
let halfStep = false;
setInterval(() => {
    halfStep = !halfStep;
    if (!halfStep) refreshAll();
    else if (state.currentTab === "dashboard" && !document.hidden) refreshSystem();
}, 5000);
