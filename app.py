#!/usr/bin/env python3
"""
Palworld Server Web Management Panel.

Small Flask app for managing a Palworld dedicated server over systemd and RCON.
Runtime secrets and paths come from environment variables so the source file can
stay free of machine passwords.
"""

from __future__ import annotations

import base64
import math
import os
import json
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid
import zipfile
from contextlib import contextmanager
from datetime import datetime
from pathlib import Path
from typing import Any
from uuid import uuid4

from flask import Flask, Response, g, has_request_context, jsonify, render_template, request, stream_with_context

from mod_library import ModLibrary, save_object as save_mod_object
from rcon import execute_rcon_command, rcon_command as send_rcon_command


app = Flask(__name__)
app.secret_key = os.environ.get("PANEL_SECRET_KEY", os.urandom(24).hex())
SAVE_UPLOAD_MAX_BYTES = int(os.environ.get("SAVE_UPLOAD_MAX_BYTES", str(1024 * 1024 * 1024)))
app.config["MAX_CONTENT_LENGTH"] = SAVE_UPLOAD_MAX_BYTES

PALWORLD_DIR = Path(os.environ.get("PALWORLD_DIR", "/home/demo/palworld"))
# Every panel-owned path hangs off PANEL_DIR, matching panel_update.py and
# panel_install.py. These used to be spelled out one by one, which meant a
# custom PANEL_DIR moved the updater's state file but not the one the web UI
# reads -- the panel then waited forever on a status file nobody wrote.
PANEL_DIR = Path(os.environ.get("PANEL_DIR", "/home/demo/palworld-panel"))
PALWORLD_CONFIG = Path(
    os.environ.get(
        "PALWORLD_CONFIG",
        str(PALWORLD_DIR / "Pal" / "Saved" / "Config" / "LinuxServer" / "PalWorldSettings.ini"),
    )
)
DEFAULT_PALWORLD_SETTINGS = Path(os.environ.get("DEFAULT_PALWORLD_SETTINGS", str(PALWORLD_DIR / "DefaultPalWorldSettings.ini")))
DEPLOYMENT_MANAGED_CONFIG_KEYS = {"PublicPort", "QueryPort", "RCONPort", "RCONEnabled", "AdminPassword"}
CONFIG_LOCK_PATH = PALWORLD_CONFIG.with_name(f".{PALWORLD_CONFIG.name}.lock")
PALWORLD_SERVICE = os.environ.get("PALWORLD_SERVICE", "palworld.service")
PALWORLD_BACKEND = os.environ.get("PALWORLD_BACKEND", "systemd").strip().lower()
PALWORLD_CONTAINER_NAME = os.environ.get("PALWORLD_CONTAINER_NAME", "palworld-panel-palworld-1")
PANEL_USER = os.environ.get("PANEL_USER", "demo")

RCON_HOST = os.environ.get("RCON_HOST", "127.0.0.1")
RCON_PORT = int(os.environ.get("RCON_PORT", "25575"))
RCON_PASSWORD = os.environ.get("RCON_PASSWORD", "")
RCON_TIMEOUT_SECONDS = float(os.environ.get("RCON_TIMEOUT_SECONDS", "10"))
PALWORLD_REST_ENABLED = os.environ.get("PALWORLD_REST_ENABLED", "false").lower() in {"1", "true", "yes", "on"}
PALWORLD_REST_HOST = os.environ.get("PALWORLD_REST_HOST", "127.0.0.1")
PALWORLD_REST_PORT = int(os.environ.get("PALWORLD_REST_PORT", "8212"))
PALWORLD_REST_PATH = os.environ.get("PALWORLD_REST_PATH", "/v1/api/players")
PALWORLD_REST_USERNAME = os.environ.get("PALWORLD_REST_USERNAME", "admin")
PALWORLD_REST_PASSWORD = os.environ.get("PALWORLD_REST_PASSWORD", "") or RCON_PASSWORD
PALWORLD_REST_TIMEOUT_SECONDS = float(os.environ.get("PALWORLD_REST_TIMEOUT_SECONDS", "5"))
PLAYER_CACHE_TTL_SECONDS = float(os.environ.get("PLAYER_CACHE_TTL_SECONDS", "8"))
_player_response_cache: tuple[float, bool, dict[str, Any]] = (0.0, False, {})
_player_response_lock = threading.Lock()

SYSTEMCTL = os.environ.get("SYSTEMCTL", "/usr/bin/systemctl")
JOURNALCTL = os.environ.get("JOURNALCTL", "/usr/bin/journalctl")
APP_VERSION = os.environ.get("PANEL_ASSET_VERSION", str(int(time.time())))
CONFIG_BACKUP_DIR = Path(os.environ.get("CONFIG_BACKUP_DIR", str(PANEL_DIR / "config-backups")))
AUDIT_LOG = Path(os.environ.get("AUDIT_LOG", str(PANEL_DIR / "audit.log")))
SAVE_ROOT = PALWORLD_DIR / "Pal" / "Saved"
ACTIVE_SAVEGAMES_DIR = SAVE_ROOT / "SaveGames" / "0"
CONFIG_DIR = SAVE_ROOT / "Config" / "LinuxServer"
GAME_USER_SETTINGS = CONFIG_DIR / "GameUserSettings.ini"
SAVE_SLOT_ROOT = Path(os.environ.get("SAVE_SLOT_ROOT", str(PANEL_DIR / "save-slots")))
SAVE_SLOT_DIR = SAVE_SLOT_ROOT / "slots"
SAVE_BACKUP_DIR = SAVE_SLOT_ROOT / "backups"
SAVE_IMPORT_DIR = SAVE_SLOT_ROOT / "imports"
SAVE_LOCK_PATH = SAVE_SLOT_ROOT / ".operation.lock"
ACTIVE_SLOT_PATH = SAVE_SLOT_ROOT / "active-slot.json"
CHOWN = os.environ.get("CHOWN", "/usr/bin/chown")
MOD_LIBRARY_ROOT = Path(os.environ.get("MOD_LIBRARY_ROOT", str(PANEL_DIR / "mod-library")))
MOD_UPLOAD_MAX_BYTES = int(os.environ.get("MOD_UPLOAD_MAX_BYTES", str(1024 * 1024 * 1024)))
PALWORLD_MOD_MODE = os.environ.get("PALWORLD_MOD_MODE", "pak-safe")
MOD_PAK_DIR = PALWORLD_DIR / "Pal" / "Content" / "Paks" / "~mods"
PAL_MODS_DIR = PALWORLD_DIR / "Pal" / "Content" / "Paks" / "Mods"
OFFICIAL_MOD_WORKSHOP_DIR = PAL_MODS_DIR / "Workshop"
PAL_MOD_SETTINGS = PAL_MODS_DIR / "PalModSettings.ini"
app.config["MAX_CONTENT_LENGTH"] = max(app.config["MAX_CONTENT_LENGTH"], MOD_UPLOAD_MAX_BYTES)
UPDATE_SCRIPT = Path(os.environ.get("PANEL_UPDATE_SCRIPT", str(PANEL_DIR / "panel_update.py")))
UPDATE_STATUS = Path(os.environ.get("PANEL_UPDATE_STATUS", str(PANEL_DIR / "update-status.json")))
UPDATE_LOG = Path(os.environ.get("PANEL_UPDATE_LOG", str(PANEL_DIR / "update.log")))
PALWORLD_UPDATE_REQUEST = Path(os.environ.get("PALWORLD_UPDATE_REQUEST_FILE", str(PALWORLD_DIR / ".panel-update-request")))
DOCKER_STEAMCMD_LOG = Path(os.environ.get("STEAMCMD_UPDATE_LOG", str(PALWORLD_DIR / ".panel-steamcmd-update.log")))
UPDATE_SERVICE = os.environ.get("PANEL_UPDATE_SERVICE", "palworld-panel-update.service")
UPDATE_AUTO_SERVICE = os.environ.get("PANEL_AUTO_UPDATE_SERVICE", "palworld-panel-auto-update.service")
UPDATE_TIMER = os.environ.get("PANEL_UPDATE_TIMER", "palworld-panel-update.timer")
# 状态文件说"在跑"但后台进程已经不在时，多久之后回收成失败状态。
UPDATE_STALE_GRACE_SECONDS = int(os.environ.get("PANEL_UPDATE_STALE_GRACE_SECONDS", "90"))
INSTALL_SCRIPT = Path(os.environ.get("PANEL_INSTALL_SCRIPT", str(PANEL_DIR / "panel_install.py")))
INSTALL_STATUS = Path(os.environ.get("PANEL_INSTALL_STATUS", str(PANEL_DIR / "install-status.json")))
INSTALL_LOG = Path(os.environ.get("PANEL_INSTALL_LOG", str(PANEL_DIR / "install.log")))
INSTALL_REQUEST = Path(os.environ.get("PANEL_INSTALL_REQUEST", str(PANEL_DIR / "install-request.json")))
INSTALL_SERVICE = os.environ.get("PANEL_INSTALL_SERVICE", "palworld-panel-install.service")
VALID_SLOT_ID = re.compile(r"^[a-z0-9_-]{1,64}$")
VALID_WORLD_ID = re.compile(r"^[A-Fa-f0-9]{32}$")
CONFIG_KEY_RE = re.compile(r"^[A-Za-z][A-Za-z0-9_]*$")
STRING_FIELDS = {
    "ServerName",
    "ServerDescription",
    "ServerPassword",
    "AdminPassword",
    "RandomizerSeed",
    "DenyTechnologyList",
    "AdditionalDropItemWhenPlayerKillingInPvPMode",
}
UNQUOTED_STRING_FIELDS: set[str] = set()
SAVE_UPLOAD_MAX_EXTRACTED_BYTES = int(os.environ.get("SAVE_UPLOAD_MAX_EXTRACTED_BYTES", str(2 * 1024 * 1024 * 1024)))
# A log stream holds a request thread for its whole lifetime, and gunicorn runs
# workers=2 x threads=4. Five minutes per connection meant three idle log tabs
# could starve the control API. The stream is shorter now (clients reconnect for
# more) and capped per worker process -- with 2 workers the effective ceiling is
# 4 streams, and each worker always keeps 2 threads free for normal requests.
LOG_STREAM_MAX_SECONDS = int(os.environ.get("LOG_STREAM_MAX_SECONDS", "60"))
LOG_STREAM_MAX_CLIENTS = max(1, int(os.environ.get("LOG_STREAM_MAX_CLIENTS", "2")))
_log_stream_clients = 0
_log_stream_clients_lock = threading.Lock()
UPDATE_TIMEOUT_SECONDS = int(os.environ.get("PALWORLD_UPDATE_TIMEOUT_SECONDS", "2700"))

NUMERIC_RANGES = {
    "ServerPlayerMaxNum": (1, 128),
    "GuildPlayerMaxNum": (1, 100),
    "CoopPlayerMaxNum": (1, 32),
    "AutoSaveSpan": (1, 3600),
    "ChatPostLimitPerMinute": (0, 1000),
    "BaseCampMaxNum": (1, 512),
    "BaseCampWorkerMaxNum": (1, 50),
    "BaseCampMaxNumInGuild": (1, 512),
    "ExpRate": (0.1, 20),
    "PalCaptureRate": (0.1, 5),
    "PalSpawnNumRate": (0.1, 5),
    "DayTimeSpeedRate": (0.1, 5),
    "NightTimeSpeedRate": (0.1, 5),
    "WorkSpeedRate": (0.1, 10),
    "CollectionDropRate": (0.1, 10),
    "EnemyDropItemRate": (0.1, 10),
    "ItemWeightRate": (0.1, 10),
    "PalDamageRateAttack": (0.1, 10),
    "PalDamageRateDefense": (0.1, 10),
    "PlayerDamageRateAttack": (0.1, 10),
    "PlayerDamageRateDefense": (0.1, 10),
    "PlayerStomachDecreaceRate": (0.1, 10),
    "PlayerStaminaDecreaceRate": (0.1, 10),
    "PlayerAutoHPRegeneRate": (0.1, 10),
    "PlayerAutoHpRegeneRateInSleep": (0.1, 10),
    "PalStomachDecreaceRate": (0.1, 10),
    "PalStaminaDecreaceRate": (0.1, 10),
    "PalAutoHPRegeneRate": (0.1, 10),
    "PalAutoHpRegeneRateInSleep": (0.1, 10),
    "BuildObjectHpRate": (0.1, 10),
    "BuildObjectDamageRate": (0.1, 10),
    "BuildObjectDeteriorationDamageRate": (0, 10),
    "CollectionObjectHpRate": (0.1, 10),
    "CollectionObjectRespawnSpeedRate": (0.1, 10),
    "DropItemMaxNum": (0, 10000),
    "PhysicsActiveDropItemMaxNum": (-1, 10000),
    "DropItemMaxNum_UNKO": (0, 10000),
    "DropItemAliveMaxHours": (0.1, 240),
    "PalEggDefaultHatchingTime": (0, 240),
    "EquipmentDurabilityDamageRate": (0, 10),
    "SupplyDropSpan": (1, 1440),
    "AutoResetGuildTimeNoOnlinePlayers": (0, 720),
    "MaxBuildingLimitNum": (0, 100000),
    "ServerReplicatePawnCullDistance": (5000, 15000),
    "ItemContainerForceMarkDirtyInterval": (0.1, 60),
    "PlayerDataPalStorageUpdateCheckTickInterval": (0.1, 60),
    "ItemCorruptionMultiplier": (0, 10),
    "MonsterFarmActionSpeedRate": (0.1, 10),
    "GuildRejoinCooldownMinutes": (0, 10080),
    "AutoTransferMasterCheckIntervalSeconds": (60, 604800),
    "AutoTransferMasterThresholdDays": (0, 365),
    "MaxGuildsPerFrame": (1, 1000),
    "BlockRespawnTime": (0, 3600),
    "RespawnPenaltyDurationThreshold": (0, 3600),
    "RespawnPenaltyTimeScale": (0, 10),
    "AdditionalDropItemNumWhenPlayerKillingInPvPMode": (0, 100),
    "VoiceChatMaxVolumeDistance": (0, 100000),
    "VoiceChatZeroVolumeDistance": (0, 100000),
    "BuildingNameDisplayCacheTTLSeconds": (0, 3600),
    "RESTAPIPort": (1024, 65535),
}

INTEGER_CONFIG_KEYS = {
    "ServerPlayerMaxNum",
    "GuildPlayerMaxNum",
    "CoopPlayerMaxNum",
    "ChatPostLimitPerMinute",
    "BaseCampMaxNum",
    "BaseCampWorkerMaxNum",
    "BaseCampMaxNumInGuild",
    "DropItemMaxNum",
    "PhysicsActiveDropItemMaxNum",
    "DropItemMaxNum_UNKO",
    "SupplyDropSpan",
    "MaxBuildingLimitNum",
    "GuildRejoinCooldownMinutes",
    "AutoTransferMasterThresholdDays",
    "MaxGuildsPerFrame",
    "AdditionalDropItemNumWhenPlayerKillingInPvPMode",
    "BuildingNameDisplayCacheTTLSeconds",
    "RESTAPIPort",
}

FIELD_LABELS = {
    "ServerName": "服务器名称",
    "ServerDescription": "服务器描述",
    "ServerPassword": "服务器密码",
    "AdminPassword": "管理员密码",
    "ServerPlayerMaxNum": "最大玩家数",
    "GuildPlayerMaxNum": "公会最大人数",
    "CoopPlayerMaxNum": "合作模式最大玩家数",
    "AutoSaveSpan": "自动存档间隔",
    "ChatPostLimitPerMinute": "聊天限速",
    "BaseCampMaxNum": "据点最大数量",
    "BaseCampWorkerMaxNum": "每个据点的帕鲁上限",
    "BaseCampMaxNumInGuild": "公会据点上限",
    "ExpRate": "经验倍率",
    "PalCaptureRate": "帕鲁捕获倍率",
    "PalSpawnNumRate": "帕鲁生成数量倍率",
    "ItemCorruptionMultiplier": "物品腐败速度倍率",
    "MonsterFarmActionSpeedRate": "牧场放牧产出速度倍率",
    "DropItemMaxNum": "掉落物最大数量",
    "PhysicsActiveDropItemMaxNum": "物理掉落物上限",
    "MaxBuildingLimitNum": "每名玩家建筑数量上限",
    "ServerReplicatePawnCullDistance": "帕鲁同步距离",
    "DenyTechnologyList": "禁用科技列表",
    "RESTAPIPort": "REST API 端口",
}

BOOL_FIELDS = {
    "bIsRandomizerPalLevelRandom",
    "bEnablePlayerToPlayerDamage",
    "bEnableFriendlyFire",
    "bIsPvP",
    "bEnableInvaderEnemy",
    "bActiveUNKO",
    "bEnableAimAssistPad",
    "bEnableAimAssistKeyboard",
    "bAutoResetGuildNoOnlinePlayers",
    "bIsMultiplay",
    "bHardcore",
    "bPalLost",
    "bCharacterRecreateInHardcore",
    "bCanPickupOtherGuildDeathPenaltyDrop",
    "bEnableNonLoginPenalty",
    "bEnableFastTravel",
    "bEnableFastTravelOnlyBaseCamp",
    "bIsStartLocationSelectByMap",
    "bExistPlayerAfterLogout",
    "bEnableDefenseOtherGuildPlayer",
    "bInvisibleOtherGuildBaseCampAreaFX",
    "bBuildAreaLimit",
    "bAllowClientMod",
    "bIsShowJoinLeftMessage",
    "bShowPlayerList",
    "bIsUseBackupSaveData",
    "EnablePredatorBossPal",
    "bAllowGlobalPalboxExport",
    "bAllowGlobalPalboxImport",
    "bDisplayPvPItemNumOnWorldMap_BaseCamp",
    "bDisplayPvPItemNumOnWorldMap_Player",
    "bAdditionalDropItemWhenPlayerKillingInPvPMode",
    "bEnableVoiceChat",
    "bAllowEnhanceStat_Health",
    "bAllowEnhanceStat_Attack",
    "bAllowEnhanceStat_Stamina",
    "bAllowEnhanceStat_Weight",
    "bAllowEnhanceStat_WorkSpeed",
    "bEnableBuildingPlayerUIdDisplay",
    "RESTAPIEnabled",
}

CHOICE_FIELDS = {
    "Difficulty": {"None", "Casual", "Normal", "Hard", "Hardcore"},
    "RandomizerType": {"None", "Region", "All"},
    "DeathPenalty": {"None", "Item", "ItemAndEquipment", "All"},
}

ALLOWED_CONFIG_KEYS = STRING_FIELDS | set(NUMERIC_RANGES) | BOOL_FIELDS | set(CHOICE_FIELDS)


def run_command(args: list[str], timeout: int = 30, sudo: bool = False) -> tuple[str, str, int]:
    """Run a command and return stdout, stderr, and exit code."""
    cmd = ["sudo", "-n", *args] if sudo else args
    try:
        result = subprocess.run(
            cmd,
            capture_output=True,
            text=True,
            timeout=timeout,
            check=False,
        )
        return result.stdout.strip(), result.stderr.strip(), result.returncode
    except subprocess.TimeoutExpired:
        return "", "Command timed out", -1
    except Exception as exc:  # pragma: no cover - defensive boundary
        return "", str(exc), -1


def systemctl(*args: str, timeout: int = 30) -> tuple[str, str, int]:
    return run_command([SYSTEMCTL, *args], timeout=timeout, sudo=True)


def systemctl_query(*args: str, timeout: int = 15) -> tuple[str, str, int]:
    """Read-only systemctl queries (``is-active`` & friends) need no root.

    Routing them through ``sudo -n`` meant that a missing or mismatched
    ``/etc/sudoers.d/palworld-panel`` made every query fail, which was then
    read as "the service is not running". The updater trusted that answer and
    overwrote the game files underneath a live server.
    """
    out, err, code = run_command([SYSTEMCTL, *args], timeout=timeout, sudo=False)
    if out or err or code in (0, 3, 4):
        return out, err, code
    return run_command([SYSTEMCTL, *args], timeout=timeout, sudo=True)


# `systemctl is-active` also reports transitional states. A Type=oneshot unit
# spends the whole of its ExecStart in "activating", so testing for "active"
# alone made the reconciler treat a healthy 90-second update as a dead process
# and overwrite its status with "failed".
SERVICE_BUSY_STATES = frozenset({"active", "activating", "reloading", "deactivating"})


def service_state_is_busy(state: str) -> bool:
    return (state or "").strip() in SERVICE_BUSY_STATES


def journalctl(*args: str, timeout: int = 30) -> tuple[str, str, int]:
    return run_command([JOURNALCTL, *args], timeout=timeout, sudo=True)


def using_docker_backend() -> bool:
    return PALWORLD_BACKEND == "docker"


def get_docker_container():
    try:
        import docker  # type: ignore

        client = docker.from_env()
        return client.containers.get(PALWORLD_CONTAINER_NAME)
    except Exception as exc:
        raise RuntimeError(f"Docker backend unavailable: {exc}") from exc


def docker_container_running() -> bool:
    try:
        container = get_docker_container()
        container.reload()
        return container.status == "running"
    except Exception:
        return False


def docker_container_logs(lines: int = 80) -> list[str]:
    try:
        container = get_docker_container()
        raw = container.logs(tail=max(1, min(int(lines), 300)), stdout=True, stderr=True)
        text = raw.decode("utf-8", errors="replace") if isinstance(raw, bytes) else str(raw)
        return text.splitlines() or ["No log entries available"]
    except Exception as exc:
        return [f"Unable to read Docker logs: {exc}"]


def docker_exec_shell(command: str, timeout: int = 8) -> tuple[int, str]:
    try:
        container = get_docker_container()
        result = container.exec_run(["/bin/sh", "-lc", command], stdout=True, stderr=True, demux=False, tty=False)
        output = result.output.decode("utf-8", errors="replace") if isinstance(result.output, bytes) else str(result.output)
        return int(result.exit_code or 0), output.strip()
    except Exception as exc:
        return -1, str(exc)


def read_docker_install_marker() -> dict[str, Any]:
    marker = PALWORLD_DIR / ".panel-install-status.json"
    try:
        if marker.exists():
            data = json.loads(marker.read_text(encoding="utf-8"))
            return data if isinstance(data, dict) else {}
    except Exception:
        return {}
    return {}


def get_steamcmd_failure_detail() -> str:
    log_lines = tail_text(DOCKER_STEAMCMD_LOG, 40)
    if log_lines:
        useful_lines = [
            line.strip()
            for line in log_lines
            if any(token in line.lower() for token in ("error", "failed", "state is", "attempt", "network"))
        ]
        detail = " | ".join((useful_lines or log_lines)[-8:])
        if detail:
            return detail[:2000]

    code, output = docker_exec_shell(
        "log=/home/palworld/Steam/logs/content_log.txt; "
        "test -f \"$log\" && grep -E \"Access Denied|Failed downloading|No connection\" \"$log\" | tail -n 1 || true"
    )
    return output.strip() if code == 0 else ""


def tcp_port_open(host: str, port: int, timeout: float = 0.5) -> bool:
    try:
        with socket.create_connection((host, port), timeout=timeout):
            return True
    except OSError:
        return False


def get_docker_game_state() -> dict[str, Any]:
    container = get_docker_container()
    container.reload()
    state = container.attrs.get("State", {})
    container_running = container.status == "running"
    installed = (PALWORLD_DIR / "PalServer.sh").exists()
    marker = read_docker_install_marker()
    pal_process = False
    process_text = ""
    rcon_ready = False

    if container_running:
        code, output = docker_exec_shell(
            r'''for f in /proc/[0-9]*/cmdline; do cmd="$(tr '\0' ' ' < "$f" 2>/dev/null || true)"; case "$cmd" in *PalServer*) echo "$cmd"; exit 0;; esac; done; exit 1'''
        )
        pal_process = code == 0
        process_text = output
        rcon_ready = tcp_port_open(RCON_HOST, RCON_PORT)

    if not container_running:
        phase = "stopped"
        message = "Palworld container is stopped"
    elif pal_process and installed and rcon_ready:
        phase = "running"
        message = "Palworld server is running"
    elif pal_process and installed:
        phase = "starting"
        message = "Palworld server is starting; waiting for RCON"
    elif installed:
        phase = "starting"
        message = marker.get("message") or "Palworld files are installed; server is starting"
    else:
        phase = str(marker.get("phase") or "installing")
        message = str(marker.get("message") or "Palworld files are being installed by SteamCMD")

    ready = container_running and installed and pal_process and rcon_ready
    return {
        "running": ready,
        "container_running": container_running,
        "installed": installed,
        "ready": ready,
        "rcon_ready": rcon_ready,
        "phase": phase,
        "message": message,
        "process": process_text,
        "pid": str(state.get("Pid") or ""),
        "start_time": state.get("StartedAt", "") if container_running else "",
    }


def parse_palworld_settings(text: str | None = None) -> dict[str, str]:
    """Parse PalWorldSettings.ini's OptionSettings line into a dict."""
    if text is None:
        text = PALWORLD_CONFIG.read_text(encoding="utf-8") if PALWORLD_CONFIG.exists() else ""

    match = re.search(r"OptionSettings=\((.*)\)", text, re.DOTALL)
    if not match:
        return {}

    inner = match.group(1)
    parts: list[str] = []
    buf: list[str] = []
    depth = 0
    in_quote = False
    quote_char = ""

    escaped = False
    for char in inner:
        if in_quote:
            buf.append(char)
            if escaped:
                escaped = False
                continue
            if char == "\\":
                escaped = True
                continue
            if char == quote_char:
                in_quote = False
            continue
        if char in ('"', "'"):
            in_quote = True
            quote_char = char
            buf.append(char)
        elif char == "(":
            depth += 1
            buf.append(char)
        elif char == ")":
            depth -= 1
            buf.append(char)
        elif char == "," and depth == 0:
            parts.append("".join(buf).strip())
            buf = []
        else:
            buf.append(char)

    if "".join(buf).strip():
        parts.append("".join(buf).strip())

    options: dict[str, str] = {}
    for part in parts:
        if "=" not in part:
            continue
        key, value = part.split("=", 1)
        options[key.strip()] = value.strip()
    return options


def decode_setting_string(value: Any, fallback: str = "") -> str:
    if value is None:
        return fallback
    text = str(value)
    if len(text) >= 2 and text[0] == text[-1] == '"':
        body = text[1:-1]
        decoded: list[str] = []
        escaped = False
        for char in body:
            if escaped:
                decoded.append(char)
                escaped = False
            elif char == "\\":
                escaped = True
            else:
                decoded.append(char)
        if escaped:
            decoded.append("\\")
        return "".join(decoded)
    return text


def encode_setting_string(value: Any) -> str:
    text = str(value if value is not None else "")
    if any(ord(char) < 32 for char in text):
        raise ValueError("字符串配置不能包含换行或控制字符")
    if len(text) > 512:
        raise ValueError("字符串配置不能超过 512 个字符")
    return '"' + text.replace("\\", "\\\\").replace('"', '\\"') + '"'


def normalize_config_value(key: str, value: Any) -> str:
    if key in STRING_FIELDS:
        return decode_setting_string(value)
    return str(value if value is not None else "").strip()


def serialize_config_value(key: str, value: Any) -> str:
    if key in UNQUOTED_STRING_FIELDS:
        return str(value if value is not None else "").strip()
    if key in STRING_FIELDS:
        return encode_setting_string(value)
    return str(value if value is not None else "").strip()


def parse_default_palworld_settings() -> dict[str, str]:
    try:
        return parse_palworld_settings(DEFAULT_PALWORLD_SETTINGS.read_text(encoding="utf-8", errors="replace"))
    except Exception:
        return {}


def get_panel_settings() -> dict[str, str]:
    settings = parse_default_palworld_settings()
    settings.update(parse_palworld_settings())
    for key in DEPLOYMENT_MANAGED_CONFIG_KEYS:
        settings.pop(key, None)
    return settings


def build_palworld_settings(options: dict[str, str]) -> str:
    option_line = "OptionSettings=(" + ",".join(f"{key}={value}" for key, value in options.items()) + ")"
    return "[/Script/Pal.PalGameWorldSettings]\n" + option_line + "\n"


def validate_config_changes(changes: dict[str, Any]) -> list[str]:
    errors: list[str] = []
    for raw_key, value in changes.items():
        key = str(raw_key or "").strip()
        label = FIELD_LABELS.get(key, key or "配置项")

        if not key or not CONFIG_KEY_RE.match(key):
            errors.append(f"{label} 名称不合法")
            continue
        if key in DEPLOYMENT_MANAGED_CONFIG_KEYS:
            errors.append(f"{label} 由部署配置管理，不能在面板中修改")
            continue
        if key not in ALLOWED_CONFIG_KEYS:
            errors.append(f"不支持修改配置项：{key}")
            continue

        if key in STRING_FIELDS:
            try:
                encode_setting_string(decode_setting_string(value))
            except ValueError as exc:
                errors.append(f"{label}：{exc}")
            continue

        text = str(value if value is not None else "").strip()

        if key in NUMERIC_RANGES:
            try:
                number = float(text)
            except ValueError:
                errors.append(f"{label} 必须是数字")
                continue

            if not math.isfinite(number):
                errors.append(f"{label} 必须是有限数字")
                continue

            if key in INTEGER_CONFIG_KEYS and not number.is_integer():
                errors.append(f"{label} 必须是整数")
                continue

            minimum, maximum = NUMERIC_RANGES[key]
            if number < minimum or number > maximum:
                errors.append(f"{label} 必须在 {minimum} 到 {maximum} 之间")

        if key in BOOL_FIELDS and text not in {"True", "False"}:
            errors.append(f"{label} 必须是 True 或 False")

        if key in CHOICE_FIELDS and text not in CHOICE_FIELDS[key]:
            choices = ", ".join(sorted(CHOICE_FIELDS[key]))
            errors.append(f"{label} 必须是以下值之一：{choices}")

    return errors


def backup_config_file() -> None:
    if not PALWORLD_CONFIG.exists():
        return
    CONFIG_BACKUP_DIR.mkdir(parents=True, exist_ok=True)
    stamp = time.strftime("%Y%m%d-%H%M%S")
    shutil.copy2(PALWORLD_CONFIG, CONFIG_BACKUP_DIR / f"PalWorldSettings.ini.{stamp}.bak")


@contextmanager
def locked_file(lock_path: Path):
    lock_path.parent.mkdir(parents=True, exist_ok=True)
    handle = lock_path.open("a+b")
    locked_with = ""
    try:
        if os.name == "nt":
            import msvcrt

            if lock_path.stat().st_size == 0:
                handle.write(b"\0")
                handle.flush()
            handle.seek(0)
            msvcrt.locking(handle.fileno(), msvcrt.LK_LOCK, 1)
            locked_with = "msvcrt"
        else:
            import fcntl

            fcntl.flock(handle.fileno(), fcntl.LOCK_EX)
            locked_with = "fcntl"
        yield
    finally:
        try:
            handle.seek(0)
            if locked_with == "msvcrt":
                import msvcrt

                msvcrt.locking(handle.fileno(), msvcrt.LK_UNLCK, 1)
            elif locked_with == "fcntl":
                import fcntl

                fcntl.flock(handle.fileno(), fcntl.LOCK_UN)
        finally:
            handle.close()


def atomic_write_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp_name = ""
    try:
        with tempfile.NamedTemporaryFile("w", encoding="utf-8", dir=path.parent, prefix=f".{path.name}.", suffix=".tmp", delete=False) as handle:
            tmp_name = handle.name
            handle.write(text)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(tmp_name, path)
    finally:
        if tmp_name:
            Path(tmp_name).unlink(missing_ok=True)


def update_palworld_settings(changes: dict[str, Any]) -> dict[str, str]:
    errors = validate_config_changes(changes)
    if errors:
        raise ValueError("; ".join(errors[:5]))

    with locked_file(CONFIG_LOCK_PATH):
        current = parse_default_palworld_settings()
        current.update(parse_palworld_settings())
        for raw_key, value in changes.items():
            key = str(raw_key or "").strip()
            if key and value is not None:
                normalized = normalize_config_value(key, value)
                current[key] = serialize_config_value(key, normalized)

        backup_config_file()
        atomic_write_text(PALWORLD_CONFIG, build_palworld_settings(current))
    return {key: value for key, value in current.items() if key not in DEPLOYMENT_MANAGED_CONFIG_KEYS}


def get_changed_config_keys(changes: dict[str, Any]) -> list[str]:
    current = parse_palworld_settings()
    changed = []
    for raw_key, value in changes.items():
        key = str(raw_key or "").strip()
        if normalize_config_value(key, current.get(key, "")) != normalize_config_value(key, value):
            changed.append(key)
    return sorted(changed)


def audit_event(action: str, success: bool, **details: Any) -> None:
    """Append an audit event without interrupting the user-facing action."""
    try:
        source_ip = details.pop("source_ip", "")
        if has_request_context():
            source_ip = (request.headers.get("X-Forwarded-For") or request.remote_addr or "").split(",")[0].strip()
        record = {
            "ts": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
            "source_ip": source_ip,
            "action": action,
            "success": bool(success),
            **details,
        }
        AUDIT_LOG.parent.mkdir(parents=True, exist_ok=True)
        with AUDIT_LOG.open("a", encoding="utf-8") as handle:
            handle.write(json.dumps(record, ensure_ascii=False) + "\n")
    except Exception:
        pass


def read_audit_events(limit: int = 80) -> list[dict[str, Any]]:
    safe_limit = max(1, min(int(limit), 300))
    if not AUDIT_LOG.exists():
        return []

    try:
        lines = AUDIT_LOG.read_text(encoding="utf-8", errors="replace").splitlines()
    except Exception:
        return []

    records: list[dict[str, Any]] = []
    for line in lines[-safe_limit:]:
        if not line.strip():
            continue
        try:
            record = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(record, dict):
            records.append(record)
    return list(reversed(records))


def tail_text(path: Path, lines: int = 80, max_bytes: int = 256 * 1024) -> list[str]:
    """Return the last lines of a log without reading all of it.

    Every status poll asks for the tail of update.log, which grows for the
    whole life of the panel and can hold hours of SteamCMD output. Reading the
    file to return 80 lines makes a 2 Hz dashboard poll scale with log size.
    """
    if not path.exists():
        return []
    try:
        with path.open("rb") as handle:
            handle.seek(0, os.SEEK_END)
            size = handle.tell()
            window = min(size, max_bytes)
            handle.seek(size - window)
            chunk = handle.read(window)
    except OSError:
        return []
    rows = chunk.decode("utf-8", errors="replace").splitlines()
    if window < size and rows:
        rows = rows[1:]  # the first line in the window is probably truncated
    return rows[-lines:]


def parse_steam_manifest(manifest_path: Path | None = None) -> dict[str, str]:
    app_manifest = manifest_path or (PALWORLD_DIR / "steamapps" / "appmanifest_2394010.acf")
    text = app_manifest.read_text(encoding="utf-8", errors="replace") if app_manifest.exists() else ""
    build_match = re.search(r'"buildid"\s+"([^"]+)"', text)
    depot_match = re.search(r'"2394012"\s*\{(?P<body>.*?)\n\s*\}', text, flags=re.S)
    manifest = ""
    if depot_match:
        manifest_match = re.search(r'"manifest"\s+"([^"]+)"', depot_match.group("body"))
        if manifest_match:
            manifest = manifest_match.group(1)
    return {"buildid": build_match.group(1) if build_match else "", "manifest": manifest}


def fetch_latest_manifest() -> str:
    url = "https://api.steamcmd.net/v1/info/2394010"

    def fetch(opener: urllib.request.OpenerDirector) -> dict[str, Any]:
        with opener.open(url, timeout=30) as response:
            return json.loads(response.read().decode("utf-8"))

    proxies = urllib.request.getproxies()
    has_proxy = any(name in proxies for name in ("http", "https", "all"))
    if has_proxy:
        try:
            data = fetch(urllib.request.build_opener())
        except urllib.error.URLError:
            data = fetch(urllib.request.build_opener(urllib.request.ProxyHandler({})))
    else:
        data = fetch(urllib.request.build_opener(urllib.request.ProxyHandler({})))

    app_data = data["data"]["2394010"]
    return str(app_data["depots"]["2394012"]["manifests"]["public"]["gid"])


def run_docker_update_check() -> dict[str, Any]:
    existing = read_json(UPDATE_STATUS, {})
    if existing.get("running"):
        return reconcile_docker_update_status(existing)
    local = parse_steam_manifest()
    latest_manifest = fetch_latest_manifest()
    update_available = bool(latest_manifest and local.get("manifest") and latest_manifest != local["manifest"])
    status = {
        **read_json(UPDATE_STATUS, {}),
        "backend": "docker",
        "running": False,
        "phase": "checked",
        "checked_at": iso_now(),
        "auto_update_enabled": False,
        "local_buildid": local.get("buildid", ""),
        "local_manifest": local.get("manifest", ""),
        "latest_manifest": latest_manifest,
        "update_available": update_available,
        "message": "Update available" if update_available else "Already up to date",
        "success": True,
        "steps": [{"name": "detect", "status": "done", "message": "Update available" if update_available else "Already up to date", "time": iso_now()}],
    }
    write_json(UPDATE_STATUS, status)
    return status


ISO_OFFSET_WITHOUT_COLON = re.compile(r"([+-]\d{2})(\d{2})$")


def parse_iso_timestamp(value: Any) -> float:
    text = str(value or "").strip()
    if not text:
        return 0.0
    if text.endswith("Z"):
        text = text[:-1] + "+00:00"
    # iso_now() formats with %z, which emits "+0800". fromisoformat() only
    # accepts that colon-less form from Python 3.11 on, so every timestamp
    # written by the updater parsed as 0.0 on 3.10 (Ubuntu 22.04's default).
    text = ISO_OFFSET_WITHOUT_COLON.sub(r"\1:\2", text)
    try:
        return datetime.fromisoformat(text).timestamp()
    except (TypeError, ValueError):
        return 0.0


def marker_matches_request(marker: dict[str, Any], update_status: dict[str, Any]) -> bool:
    request_id = str(update_status.get("request_id") or "")
    marker_request_id = str(marker.get("request_id") or "")
    if marker_request_id:
        return bool(request_id and marker_request_id == request_id)
    return parse_iso_timestamp(marker.get("updated_at")) >= parse_iso_timestamp(update_status.get("requested_at")) > 0


def reconcile_docker_update_status(update_status: dict[str, Any]) -> dict[str, Any]:
    if not update_status.get("running"):
        return update_status
    target = str(update_status.get("target_manifest") or update_status.get("latest_manifest") or "")
    local = parse_steam_manifest()
    marker = read_docker_install_marker()
    marker_current = marker_matches_request(marker, update_status)
    container_running = docker_container_running()
    initially_running = bool(update_status.get("initially_running"))

    if target and local.get("manifest") == target and marker_current and marker.get("update_success") is True:
        if not initially_running and container_running:
            try:
                container = get_docker_container()
                container.stop(timeout=60)
                container.reload()
            except Exception as exc:
                update_status["message"] = f"Update installed, but failed to restore stopped state: {exc}"
                return update_status
        update_status.update(running=False, phase="complete", finished_at=iso_now(), success=True, message="SteamCMD update complete; target manifest verified" + ("" if initially_running else "; container restored to stopped state"), local_buildid=local.get("buildid", ""), local_manifest=local.get("manifest", ""), update_available=False)
        write_json(UPDATE_STATUS, update_status)
    elif marker_current and (marker.get("phase") == "failed" or marker.get("fallback_used")):
        update_status.update(running=False, phase="failed", finished_at=iso_now(), success=False, message=marker.get("message") or "SteamCMD update failed")
        write_json(UPDATE_STATUS, update_status)
    else:
        started = parse_iso_timestamp(update_status.get("started_at"))
        if started and time.time() - started > UPDATE_TIMEOUT_SECONDS + 60:
            update_status.update(running=False, phase="failed", finished_at=iso_now(), success=False, message="Update worker was lost or timed out before the target manifest was verified")
            write_json(UPDATE_STATUS, update_status)
        elif not container_running and not PALWORLD_UPDATE_REQUEST.exists() and marker_current:
            update_status.update(running=False, phase="failed", finished_at=iso_now(), success=False, message="Update container stopped before the target manifest was installed")
            write_json(UPDATE_STATUS, update_status)
    return update_status


def reconcile_systemd_update_status(update_status: dict[str, Any], service_active: bool) -> dict[str, Any]:
    """回收「状态说运行中、进程其实已经不在」的残留 running 标记。

    没有这一步，任何一次被 systemd 超时终止（或主机重启）的更新都会让面板
    永远停在"更新进行中"：按钮是灰的，每 30 分钟的定时任务也永远等不到结束。
    """
    if not update_status.get("running") or service_active:
        return update_status
    started = parse_iso_timestamp(update_status.get("started_at"))
    if started and time.time() - started < UPDATE_STALE_GRACE_SECONDS:
        return update_status
    message = "后台更新进程已退出但没有写入结果（可能被 systemd 超时终止或主机重启），请查看 update.log 后重试"
    steps = [item for item in update_status.get("steps", []) if item.get("name") != "failed"]
    steps.append({"name": "failed", "status": "error", "message": message, "time": iso_now()})
    update_status.update(running=False, phase="failed", finished_at=iso_now(), success=False, message=message, steps=steps)
    write_json(UPDATE_STATUS, update_status)
    return update_status


def read_update_status() -> dict[str, Any]:
    status = read_json(UPDATE_STATUS, {})
    if using_docker_backend():
        status = reconcile_docker_update_status(status)
        log_tail = tail_text(UPDATE_LOG, 60)
        steamcmd_log_tail = tail_text(DOCKER_STEAMCMD_LOG, 80)
        if steamcmd_log_tail:
            log_tail.extend(["--- SteamCMD update diagnostics ---", *steamcmd_log_tail])
        log_tail.extend(docker_container_logs(40))
        status.update(
            {
                "backend": "docker",
                "service_active": False,
                "timer_active": False,
                "auto_update_enabled": False,
                "log_tail": log_tail[-180:],
            }
        )
        return status

    active, _, _ = systemctl_query("is-active", UPDATE_SERVICE, timeout=10)
    auto_active, _, _ = systemctl_query("is-active", UPDATE_AUTO_SERVICE, timeout=10)
    timer_active, _, _ = systemctl_query("is-active", UPDATE_TIMER, timeout=10)
    auto_service_active = service_state_is_busy(auto_active)
    service_active = service_state_is_busy(active) or auto_service_active
    status = reconcile_systemd_update_status(status, service_active)
    status.update(
        {
            "backend": "systemd",
            "service_active": service_active,
            "auto_service_active": auto_service_active,
            "timer_active": timer_active.strip() == "active",
            "log_tail": tail_text(UPDATE_LOG, 80),
        }
    )
    return status


def run_update_check_now() -> tuple[bool, str]:
    if using_docker_backend():
        try:
            details = run_docker_update_check()
            return True, "检查完成：发现新版本" if details.get("update_available") else "检查完成：已是最新"
        except Exception as exc:
            status = read_update_status()
            write_json(
                UPDATE_STATUS,
                {
                    **status,
                    "backend": "docker",
                    "running": False,
                    "phase": "failed",
                    "checked_at": iso_now(),
                    "success": False,
                    "message": str(exc),
                },
            )
            return False, f"检查失败：{exc}"
    if not UPDATE_SCRIPT.exists():
        return False, "update script is not installed"
    out, err, code = run_command([sys.executable, str(UPDATE_SCRIPT), "--check"], timeout=120, sudo=False)
    message = out or err or ("检查完成" if code == 0 else f"检查失败：{code}")
    return code == 0, message


def start_update_service() -> tuple[bool, str]:
    if using_docker_backend():
        try:
            operation = acquire_save_operation_lock("docker-update")
        except SaveOperationBusy as exc:
            return False, str(exc)
        try:
            update_status = reconcile_docker_update_status(read_json(UPDATE_STATUS, {}))
            if update_status.get("running"):
                release_save_operation_lock(operation)
                return False, "更新任务正在运行"
            local = parse_steam_manifest()
            expected_manifest = fetch_latest_manifest()
            if not expected_manifest or not local.get("manifest"):
                release_save_operation_lock(operation)
                return False, "未获取到本地或目标 Manifest"
            if local.get("manifest") == expected_manifest:
                update_status.update(running=False, phase="idle", success=True, update_available=False, message="Already up to date")
                write_json(UPDATE_STATUS, update_status)
                release_save_operation_lock(operation)
                return False, "当前已是最新版本"
            request_id = uuid.uuid4().hex
            requested_at = iso_now()
            initially_running = bool(get_docker_game_state().get("container_running"))
            update_status = {
                **update_status,
                "backend": "docker",
                "running": True,
                "phase": "running",
                "request_id": request_id,
                "operation_id": request_id,
                "requested_at": requested_at,
                "target_manifest": expected_manifest,
                "latest_manifest": expected_manifest,
                "started_at": requested_at,
                "initially_running": initially_running,
                "backup_id": "",
                "recovery": None,
                "success": None,
                "message": "Preparing a consistent backup before requesting the Docker update",
                "steps": [{"name": "detect", "status": "done", "message": "Fresh target manifest confirmed", "time": requested_at}],
            }
            write_json(UPDATE_STATUS, update_status)
        except Exception:
            release_save_operation_lock(operation)
            raise

        def run_update() -> None:
            try:
                started_at = int(time.time())
                container = get_docker_container()
                game_state = get_docker_game_state()
                if game_state.get("ready"):
                    result = execute_panel_rcon_command("Save")
                    if not result.success or not result.acknowledged:
                        raise RuntimeError(result.message or "RCON Save was not acknowledged")
                    time.sleep(5)
                    update_status["steps"].append({"name": "save", "status": "done", "message": result.response or result.message or "Save acknowledged", "time": iso_now()})
                if game_state.get("container_running"):
                    container.stop(timeout=60)
                    container.reload()
                    if container.status == "running":
                        raise RuntimeError("Docker container did not stop before backup")
                update_status["steps"].append({"name": "stop", "status": "done", "message": "Container stopped", "time": iso_now()})
                backup = backup_current_save("before-update")
                update_status["backup_id"] = backup["id"]
                update_status["steps"].append({"name": "backup", "status": "done", "message": backup["id"], "time": iso_now()})
                write_json(UPDATE_STATUS, update_status)
                PALWORLD_UPDATE_REQUEST.parent.mkdir(parents=True, exist_ok=True)
                write_json(PALWORLD_UPDATE_REQUEST, {"mode": "update", "request_id": request_id, "requested_at": requested_at, "target_manifest": expected_manifest})
                container.start()
                deadline = time.monotonic() + UPDATE_TIMEOUT_SECONDS

                while True:
                    local = parse_steam_manifest()
                    game_state = get_docker_game_state()
                    marker = read_docker_install_marker()
                    marker_current = marker_matches_request(marker, update_status)
                    installed = local.get("manifest") == expected_manifest and marker_current and marker.get("update_success") is True
                    if installed and (game_state.get("ready") or not initially_running):
                        if not initially_running and game_state.get("container_running"):
                            container.stop(timeout=60)
                        write_json(
                            UPDATE_STATUS,
                            {
                                **update_status,
                                "backend": "docker",
                                "running": False,
                                "phase": "complete",
                                "finished_at": iso_now(),
                                "success": True,
                                "message": "SteamCMD update complete; target manifest verified" + (" and Palworld is ready" if initially_running else "; container restored to stopped state"),
                                "local_buildid": local.get("buildid", ""),
                                "local_manifest": local.get("manifest", ""),
                                "update_available": False,
                                "steps": [
                                    {"name": "detect", "status": "done", "message": "Update available", "time": iso_now()},
                                    {"name": "update", "status": "done", "message": f"Manifest {expected_manifest} installed", "time": iso_now()},
                                    {"name": "start", "status": "done", "message": "Palworld server ready" if initially_running else "Update required temporary startup; container stopped again", "time": iso_now()},
                                    {"name": "complete", "status": "done", "message": "Target manifest verified", "time": iso_now()},
                                ],
                            },
                        )
                        return

                    raw_logs = container.logs(since=started_at, tail=160, stdout=True, stderr=True)
                    log_text = raw_logs.decode("utf-8", errors="replace") if isinstance(raw_logs, bytes) else str(raw_logs)
                    if marker_current and (marker.get("phase") == "failed" or marker.get("fallback_used")):
                        detail = str(marker.get("steamcmd_detail") or get_steamcmd_failure_detail())
                        detail_suffix = f" Detail: {detail}" if detail else ""
                        raise RuntimeError(
                            f"SteamCMD update failed after retries; manifest is still {local.get('manifest') or 'unknown'} (expected {expected_manifest}).{detail_suffix}"
                        )

                    if time.monotonic() >= deadline:
                        raise TimeoutError(
                            f"Timed out waiting for SteamCMD to install manifest {expected_manifest}; current manifest is {local.get('manifest') or 'unknown'}"
                        )

                    write_json(
                        UPDATE_STATUS,
                        {
                            **update_status,
                            "backend": "docker",
                            "running": True,
                            "phase": "running",
                            "success": None,
                            "message": f"Waiting for SteamCMD update (current manifest: {local.get('manifest') or '-'})",
                            "local_buildid": local.get("buildid", ""),
                            "local_manifest": local.get("manifest", ""),
                            "steps": [
                                {"name": "detect", "status": "done", "message": "Update available", "time": iso_now()},
                                {"name": "update", "status": "active", "message": "SteamCMD update in progress", "time": iso_now()},
                                {"name": "start", "status": "pending", "message": game_state.get("message", "Waiting for Palworld"), "time": iso_now()},
                            ],
                        },
                    )
                    time.sleep(10)
            except Exception as exc:
                recovery = {"attempted": False, "success": False, "message": "not required"}
                if initially_running:
                    recovery["attempted"] = True
                    recovered, recovery_message = _service_action_unlocked("start")
                    recovery.update(success=recovered, message=recovery_message)
                current_status = read_json(UPDATE_STATUS, update_status)
                write_json(
                    UPDATE_STATUS,
                    {
                        **current_status,
                        "backend": "docker",
                        "running": False,
                        "phase": "failed",
                        "finished_at": iso_now(),
                        "success": False,
                        "message": str(exc),
                        "recovery": recovery,
                        "log_tail": docker_container_logs(120),
                        "steps": [
                            {"name": "detect", "status": "done", "message": "Update available", "time": iso_now()},
                            {"name": "update", "status": "error", "message": str(exc), "time": iso_now()},
                            {"name": "complete", "status": "error", "message": "Target manifest was not verified", "time": iso_now()},
                        ],
                    },
                )
            finally:
                release_save_operation_lock(operation)

        threading.Thread(target=run_update, name="palworld-update", daemon=True).start()
        return True, "更新任务已在后台启动；面板会在目标 Manifest 验证后才显示完成"

    active, _, _ = systemctl_query("is-active", UPDATE_SERVICE, timeout=10)
    auto_active, _, _ = systemctl_query("is-active", UPDATE_AUTO_SERVICE, timeout=10)
    if service_state_is_busy(active) or service_state_is_busy(auto_active):
        return False, "更新任务正在运行"
    update_status = read_update_status()
    if update_status.get("running"):
        return False, "更新任务正在运行（状态文件标记为运行中，请稍后再试或查看 update.log）"
    if not update_status.get("update_available"):
        return False, "当前没有检测到可用更新，请先点击检查更新"
    # --no-block: a oneshot update runs for many minutes. Blocking here made the
    # HTTP call die at 20s with "Command timed out" while the unit kept going,
    # so the panel reported failure for a job that was still working.
    _, err, code = systemctl("--no-block", "start", UPDATE_SERVICE, timeout=20)
    if code != 0:
        return False, err or f"systemctl start {UPDATE_SERVICE} exited with {code}"
    return True, "更新任务已在后台启动"


def read_install_status() -> dict[str, Any]:
    if using_docker_backend():
        try:
            game_state = get_docker_game_state()
        except Exception as exc:
            game_state = {
                "running": False,
                "container_running": False,
                "installed": False,
                "phase": "error",
                "message": str(exc),
            }
        checks = {
            "docker_backend": True,
            "palworld_installed": bool(game_state["installed"]),
            "palworld_manifest": (PALWORLD_DIR / "steamapps" / "appmanifest_2394010.acf").exists(),
            "panel_installed": Path(__file__).exists(),
            "env_file": True,
            "container_running": bool(game_state["container_running"]),
        }
        installed = bool(game_state["installed"])
        return {
            "backend": "docker",
            "running": bool(game_state["container_running"] and not installed),
            "service_active": False,
            "phase": game_state["phase"],
            "message": game_state["message"],
            "success": game_state["phase"] != "failed",
            "panel_user": "container",
            "panel_dir": str(Path.cwd()),
            "palworld_dir": str(PALWORLD_DIR),
            "steamcmd": "inside palworld container",
            "checks": checks,
            "steps": [
                {
                    "name": "docker",
                    "status": "done" if game_state["container_running"] else "error",
                    "message": "Palworld container running" if game_state["container_running"] else "Palworld container stopped",
                },
                {
                    "name": "install",
                    "status": "done" if installed else "active",
                    "message": "Palworld files installed" if installed else game_state["message"],
                },
            ],
            "log_tail": docker_container_logs(80),
        }

    status = read_json(INSTALL_STATUS, {})
    active, _, _ = systemctl_query("is-active", INSTALL_SERVICE, timeout=10)
    status.update(
        {
            "service_active": service_state_is_busy(active),
            "log_tail": tail_text(INSTALL_LOG, 100),
        }
    )
    return status


def run_install_check_now() -> tuple[bool, str]:
    if using_docker_backend():
        return True, "Docker Compose 部署模式检查完成"
    if not INSTALL_SCRIPT.exists():
        return False, "installer script is not installed"
    out, err, code = run_command([sys.executable, str(INSTALL_SCRIPT), "--check"], timeout=120, sudo=False)
    message = out or err or ("检查完成" if code == 0 else f"检查失败：{code}")
    return code == 0, message


def start_install_service(action: str) -> tuple[bool, str]:
    if using_docker_backend():
        return False, "Docker 模式不在面板内执行 systemd 安装；请使用 docker compose 管理部署"
    if action not in {"install-palworld", "repair"}:
        return False, "unsupported installer action"
    active, _, _ = systemctl_query("is-active", INSTALL_SERVICE, timeout=10)
    if service_state_is_busy(active):
        return False, "安装任务正在运行"
    write_json(INSTALL_REQUEST, {"action": action, "requested_at": iso_now()})
    _, err, code = systemctl("--no-block", "start", INSTALL_SERVICE, timeout=20)
    if code != 0:
        return False, err or f"systemctl start {INSTALL_SERVICE} exited with {code}"
    return True, "安装任务已在后台启动"


def iso_now() -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%S%z")


def ensure_save_dirs() -> None:
    SAVE_SLOT_DIR.mkdir(parents=True, exist_ok=True)
    SAVE_BACKUP_DIR.mkdir(parents=True, exist_ok=True)
    SAVE_IMPORT_DIR.mkdir(parents=True, exist_ok=True)


class SaveOperationBusy(RuntimeError):
    pass


@contextmanager
def save_operation_lock():
    operation = acquire_save_operation_lock("panel-operation")
    try:
        yield
    finally:
        release_save_operation_lock(operation)


def acquire_save_operation_lock(owner: str):
    ensure_save_dirs()
    handle = SAVE_LOCK_PATH.open("a+", encoding="utf-8")
    locked_with = ""
    try:
        if os.name == "nt":
            import msvcrt

            try:
                handle.seek(0)
                msvcrt.locking(handle.fileno(), msvcrt.LK_NBLCK, 1)
                locked_with = "msvcrt"
            except OSError as exc:
                raise SaveOperationBusy("已有存档、更新或服务操作正在进行，请等待完成后再试") from exc
        else:
            import fcntl

            try:
                fcntl.flock(handle.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
                locked_with = "fcntl"
            except BlockingIOError as exc:
                raise SaveOperationBusy("已有存档、更新或服务操作正在进行，请等待完成后再试") from exc
        handle.seek(0)
        handle.truncate()
        handle.write(f"{owner} {os.getpid()} {iso_now()}\n")
        handle.flush()
        return handle, locked_with
    except Exception:
        handle.close()
        raise


def release_save_operation_lock(operation) -> None:
    handle, locked_with = operation
    try:
        try:
            if locked_with == "msvcrt":
                import msvcrt

                handle.seek(0)
                msvcrt.locking(handle.fileno(), msvcrt.LK_UNLCK, 1)
            elif locked_with == "fcntl":
                import fcntl

                fcntl.flock(handle.fileno(), fcntl.LOCK_UN)
        except Exception:
            pass
        handle.close()
    except Exception:
        pass


def path_within(path: Path, root: Path) -> bool:
    try:
        path.resolve().relative_to(root.resolve())
        return True
    except ValueError:
        return False


def assert_safe_managed_path(path: Path) -> Path:
    resolved = path.resolve()
    if path_within(resolved, SAVE_ROOT) or path_within(resolved, SAVE_SLOT_ROOT):
        return resolved
    raise ValueError(f"Path is outside managed save roots: {path}")


def tree_stats(path: Path, use_cache: bool = True) -> tuple[int, float | None, bool]:
    """Walk a tree once and return (size, newest mtime, contains symlink).

    dir_size(), latest_mtime() and has_symlink() each walked the whole tree
    separately, and the save/mod status endpoints ask for the same slot several
    times per response (list, active-slot match, summary). That meant three or
    four full scans of a save directory for one JSON payload. One os.scandir
    walk replaces them, memoised for the duration of the request only -- a
    cross-request cache would serve stale sizes right after a save switch.
    """
    cache = None
    if use_cache and has_request_context():
        cache = getattr(g, "_tree_stats", None)
        if cache is None:
            cache = {}
            g._tree_stats = cache
    key = str(path)
    if cache is not None and key in cache:
        return cache[key]

    size = 0
    newest: float | None = None
    symlink = False
    if path.exists():
        stack = [path]
        while stack:
            current = stack.pop()
            try:
                entries = list(os.scandir(current))
            except OSError:
                continue
            for entry in entries:
                try:
                    if entry.is_symlink():
                        symlink = True
                    if entry.is_dir(follow_symlinks=False):
                        stack.append(Path(entry.path))
                    elif entry.is_file(follow_symlinks=False):
                        info = entry.stat(follow_symlinks=False)
                        size += info.st_size
                        if newest is None or info.st_mtime > newest:
                            newest = info.st_mtime
                except OSError:
                    continue
        if newest is None:
            try:
                newest = path.stat().st_mtime
            except OSError:
                newest = None

    result = (size, newest, symlink)
    if cache is not None:
        cache[key] = result
    return result


def has_symlink(path: Path) -> bool:
    if path.is_symlink():
        return True
    if path.is_dir():
        # Never served from the request cache: this is a safety check made just
        # before copying or replacing a tree.
        return tree_stats(path, use_cache=False)[2]
    return False


def dir_size(path: Path) -> int:
    if not path.exists():
        return 0
    return tree_stats(path)[0]


def latest_mtime(path: Path) -> float | None:
    if not path.exists():
        return None
    return tree_stats(path)[1]


def format_ts(timestamp: float | None) -> str:
    if timestamp is None:
        return ""
    return time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(timestamp))


def normalize_slot_id(raw: str) -> str:
    slot_id = re.sub(r"[^a-z0-9_-]+", "-", raw.lower()).strip("-_")
    return slot_id[:64] or f"slot-{int(time.time())}"


def require_slot_id(slot_id: str) -> str:
    slot_id = str(slot_id or "").strip()
    if not VALID_SLOT_ID.match(slot_id):
        raise ValueError("slot_id 只允许小写字母、数字、- 和 _，长度 1-64")
    return slot_id


def generate_world_id() -> str:
    return os.urandom(16).hex().upper()


def normalize_world_id(world_id: str) -> str:
    world_id = str(world_id or "").strip().upper()
    return world_id if VALID_WORLD_ID.match(world_id) else ""


def require_world_id(world_id: str) -> str:
    world_id = normalize_world_id(world_id)
    if not world_id:
        raise ValueError("world_id 必须是 32 位十六进制字符串")
    return world_id


def slot_path(slot_id: str) -> Path:
    return SAVE_SLOT_DIR / require_slot_id(slot_id)


def slot_savegames_dir(slot_id: str) -> Path:
    return slot_path(slot_id) / "SaveGames" / "0"


def metadata_path(slot_id: str) -> Path:
    return slot_path(slot_id) / "metadata.json"


def get_recorded_active_slot_id() -> str:
    payload = read_json(ACTIVE_SLOT_PATH, {})
    slot_id = str(payload.get("slot_id", "")).strip()
    if slot_id and VALID_SLOT_ID.match(slot_id) and slot_path(slot_id).exists():
        return slot_id
    return ""


def set_recorded_active_slot(slot_id: str, world_id: str) -> None:
    write_json(
        ACTIVE_SLOT_PATH,
        {
            "slot_id": require_slot_id(slot_id),
            "world_id": require_world_id(world_id),
            "updated_at": iso_now(),
        },
    )


def read_json(path: Path, default: dict[str, Any]) -> dict[str, Any]:
    # exists() raises when an ancestor is not traversable rather than returning
    # False, so a panel pointed at a directory it cannot read must degrade to
    # the default instead of 500-ing every endpoint that touches state.
    try:
        if not path.exists():
            return default
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return default


def write_json(path: Path, payload: dict[str, Any]) -> None:
    lock_path = path.with_name(f".{path.name}.lock")
    with locked_file(lock_path):
        atomic_write_text(path, json.dumps(payload, ensure_ascii=False, indent=2) + "\n")


def find_world_dirs(root: Path) -> list[Path]:
    if not root.exists():
        return []
    worlds = []
    for path in root.iterdir():
        if path.is_dir() and normalize_world_id(path.name) and (path / "Level.sav").exists():
            worlds.append(path)
    return sorted(worlds, key=lambda item: item.name)


def read_dedicated_server_name() -> str:
    if not GAME_USER_SETTINGS.exists():
        return ""
    match = re.search(r"^DedicatedServerName=(.+)$", GAME_USER_SETTINGS.read_text(encoding="utf-8", errors="replace"), re.M)
    return match.group(1).strip() if match else ""


def write_dedicated_server_name(world_id: str) -> None:
    world_id = require_world_id(world_id)
    CONFIG_DIR.mkdir(parents=True, exist_ok=True)
    text = GAME_USER_SETTINGS.read_text(encoding="utf-8", errors="replace") if GAME_USER_SETTINGS.exists() else ""
    line = f"DedicatedServerName={world_id}"
    if re.search(r"^DedicatedServerName=.*$", text, re.M):
        text = re.sub(r"^DedicatedServerName=.*$", line, text, flags=re.M)
    else:
        if text and not text.endswith("\n"):
            text += "\n"
        text += "[ServerSettings]\n" + line + "\n"
    tmp = GAME_USER_SETTINGS.with_suffix(".ini.tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.replace(GAME_USER_SETTINGS)


def current_world_id() -> str:
    configured = normalize_world_id(read_dedicated_server_name())
    worlds = find_world_dirs(ACTIVE_SAVEGAMES_DIR)
    if configured and any(normalize_world_id(world.name) == configured for world in worlds):
        return configured
    if worlds:
        return require_world_id(worlds[0].name)
    return configured


def savegames_payload_root(source: Path) -> tuple[Path, str, bool]:
    source = assert_safe_managed_path(source)
    if has_symlink(source):
        raise ValueError("存档目录不能包含符号链接")
    if (source / "Level.sav").exists():
        return source, require_world_id(source.name), True
    nested = source / "SaveGames" / "0"
    worlds = find_world_dirs(nested)
    if worlds:
        return nested, require_world_id(worlds[0].name), False
    worlds = find_world_dirs(source)
    if worlds:
        return source, require_world_id(worlds[0].name), False
    raise ValueError("未找到有效存档目录，至少需要 Level.sav")


def uploaded_save_payload_root(source: Path) -> Path:
    source = assert_safe_managed_path(source)
    try:
        savegames_payload_root(source)
        return source
    except ValueError:
        pass

    candidates = []
    for level_file in source.rglob("Level.sav"):
        world_dir = level_file.parent
        if has_symlink(world_dir):
            continue
        if world_dir.parent.name == "0" and world_dir.parent.parent.name == "SaveGames":
            candidates.append(world_dir.parent)
        else:
            candidates.append(world_dir)

    unique = []
    seen = set()
    for candidate in candidates:
        resolved = candidate.resolve()
        if resolved in seen:
            continue
        seen.add(resolved)
        unique.append(candidate)

    if not unique:
        raise ValueError("上传包里没有找到 Level.sav")
    if len(unique) > 1:
        raise ValueError("上传包里包含多个世界，请只上传一个存档世界")
    return unique[0]


def safe_extract_zip(zip_path: Path, target_dir: Path) -> None:
    target_dir = assert_safe_managed_path(target_dir)
    total_size = 0
    with zipfile.ZipFile(zip_path) as archive:
        for info in archive.infolist():
            name = info.filename.replace("\\", "/")
            if not name or name.startswith("/") or ".." in Path(name).parts:
                raise ValueError("压缩包包含不安全路径")
            mode = (info.external_attr >> 16) & 0o170000
            if mode == 0o120000:
                raise ValueError("压缩包不能包含符号链接")
            total_size += info.file_size
            if total_size > SAVE_UPLOAD_MAX_EXTRACTED_BYTES:
                raise ValueError("压缩包解压后太大")

        for info in archive.infolist():
            name = info.filename.replace("\\", "/")
            destination = (target_dir / name).resolve()
            if not path_within(destination, target_dir):
                raise ValueError("压缩包包含不安全路径")
            if name.endswith("/"):
                destination.mkdir(parents=True, exist_ok=True)
                continue
            destination.parent.mkdir(parents=True, exist_ok=True)
            with archive.open(info) as source_file, destination.open("wb") as target_file:
                shutil.copyfileobj(source_file, target_file)


def mod_library() -> ModLibrary:
    return ModLibrary(MOD_LIBRARY_ROOT, PALWORLD_DIR, MOD_PAK_DIR, OFFICIAL_MOD_WORKSHOP_DIR, MOD_UPLOAD_MAX_BYTES)


def get_mod_job() -> dict[str, Any]:
    return read_json(MOD_LIBRARY_ROOT / "job.json", {})


def save_mod_job(job: dict[str, Any]) -> None:
    save_mod_object(MOD_LIBRARY_ROOT / "job.json", job)


def get_mod_status() -> dict[str, Any]:
    recover_interrupted_mod_deployment()
    library = mod_library()
    catalog = library.catalog()
    pending = library.pending(catalog)
    status = get_server_status()
    return {
        "backend": PALWORLD_BACKEND,
        "mode": PALWORLD_MOD_MODE,
        "installed": (PALWORLD_DIR / "PalServer.sh").is_file(),
        "server_running": bool(status.get("running")),
        "mod_library_root": str(MOD_LIBRARY_ROOT),
        "pak_enabled_dir": str(MOD_PAK_DIR),
        "official_mod_dir": str(PAL_MODS_DIR),
        "official_server_mods_supported": False,
        "ue4ss_supported": False,
        "needs_restart": bool(pending) or library.transaction.is_dir(),
        "pending_count": len(pending),
        "mods_count": len(catalog["mods"]),
        "trash_count": len(catalog["trash"]),
        "enabled_count": sum(1 for mod in catalog["mods"].values() if mod["enabled"]),
        "job": get_mod_job(),
        "warning": "PAK 可部署到当前服务端。官方 Workshop 包可入库保留，官方加载器目前仅支持 Windows。",
    }


def record_mod_step(job: dict, name: str, success: bool | None, message: str) -> None:
    steps = job["steps"]
    step = next((item for item in steps if item["step"] == name), None)
    if step is None:
        step = {"step": name}
        steps.append(step)
    step.update({"success": success, "message": message})
    save_mod_job(job)


def mod_game_is_stopped() -> bool:
    if using_docker_backend():
        container = get_docker_container()
        container.reload()
        return container.status not in {"running", "restarting", "paused"}
    return game_is_stopped()


def stop_for_mod_deployment() -> None:
    if mod_game_is_stopped():
        return
    success, message = _service_action_unlocked("stop")
    if not success:
        raise RuntimeError(message)
    deadline = time.monotonic() + 90
    while time.monotonic() < deadline:
        if mod_game_is_stopped():
            return
        time.sleep(2)
    raise RuntimeError("未确认游戏进程已停止")


def start_after_mod_deployment() -> None:
    if mod_game_is_stopped():
        success, message = _service_action_unlocked("start")
        if not success:
            raise RuntimeError(message)
    if not wait_for_service_state(True, timeout=90):
        raise RuntimeError("Palworld 未在 90 秒内恢复就绪")


def observed_mod_packages(library: ModLibrary, catalog: dict) -> dict[str, list[str]]:
    if using_docker_backend():
        code, output = docker_exec_shell(
            r'''for proc in /proc/[0-9]*; do
                name="$(cat "$proc/comm" 2>/dev/null)" || continue
                case "$name" in
                    PalServer-Linux*) for fd in "$proc"/fd/*; do readlink "$fd" 2>/dev/null || true; done ;;
                esac
            done'''
        )
        paths = set(output.splitlines()) if code == 0 else set()
    else:
        pid = str(get_server_status().get("pid", ""))
        paths = set()
        if pid.isdecimal():
            for fd in (Path("/proc") / pid / "fd").glob("*"):
                try:
                    paths.add(os.readlink(fd))
                except OSError:
                    continue
    observed = {}
    for mod_id, item in catalog["deployed"].items():
        files = [name for name in item["files"] if name.lower().endswith(".pak")]
        matches = [name for name in files if str(library.pak_dir / name) in paths]
        if matches:
            observed[mod_id] = matches
    return observed


def recover_mod_files(library: ModLibrary, job: dict) -> None:
    catalog = library.catalog()
    if catalog.get("last_operation") == job["id"]:
        if library.transaction.is_dir():
            library.clear_transaction()
        if job["was_running"]:
            start_after_mod_deployment()
            job["observed_packages"] = observed_mod_packages(library, catalog)
        job.update(success=True, message="MOD 部署已完成")
        return
    if library.transaction.is_dir():
        record_mod_step(job, "rollback", None, "正在恢复上一次部署的文件")
        if (library.transaction / "swapping.json").is_file():
            stop_for_mod_deployment()
        library.rollback()
        job["rolled_back"] = True
    if job["was_running"]:
        start_after_mod_deployment()
    if job.get("rolled_back"):
        record_mod_step(job, "rollback", True, "已恢复原 MOD 文件和原服务状态")


def run_mod_deployment(job: dict, lock, recovering: bool = False) -> None:
    library = mod_library()
    try:
        if recovering:
            job.update(success=False, message="面板在应用过程中退出，正在恢复原配置")
            recover_mod_files(library, job)
            return

        catalog = library.catalog()
        record_mod_step(job, "prepare", None, "正在检查 MOD 文件与目标目录")
        library.prepare(catalog, job["id"], job["was_running"])
        record_mod_step(job, "prepare", True, "文件已通过部署预检")
        if job["was_running"]:
            record_mod_step(job, "save", None, "正在请求游戏保存")
            output = rcon_command("Save")
            if output.startswith("[RCON Error]"):
                raise RuntimeError(f"游戏未确认保存，已取消部署：{output}")
            record_mod_step(job, "save", True, output or "已保存")
        record_mod_step(job, "stop", None, "正在确认游戏已停止")
        stop_for_mod_deployment()
        record_mod_step(job, "stop", True, "游戏已停止")
        record_mod_step(job, "backup", None, "正在备份当前世界")
        if find_world_dirs(ACTIVE_SAVEGAMES_DIR):
            backup = backup_current_save("before-mod-restart")
            job["backup_id"] = backup["id"]
            record_mod_step(job, "backup", True, backup["id"])
        else:
            record_mod_step(job, "backup", True, "尚无世界存档")

        record_mod_step(job, "deploy", None, "正在切换游戏读取的 MOD 文件")
        library.swap()
        record_mod_step(job, "deploy", True, "已切换部署目录")
        if job["was_running"]:
            record_mod_step(job, "start", None, "正在等待 Palworld 启动")
            start_after_mod_deployment()
            record_mod_step(job, "start", True, "Palworld 已就绪")
        else:
            record_mod_step(job, "start", True, "服务器保持停止")
        library.commit_deployment(catalog, job["id"])
        if job["was_running"]:
            job["observed_packages"] = observed_mod_packages(library, catalog)
        job["server_start_time"] = get_server_status().get("start_time", "")
        job.update(success=True, message=(
            "MOD 已部署，Palworld 已恢复运行" if job["was_running"] else "MOD 已部署，服务器保持停止"
        ))
        library.clear_transaction()
        library.clean_packages(catalog)
    except Exception as exc:
        job.update(success=False, message=str(exc))
        for step in reversed(job["steps"]):
            if step["success"] is None:
                step.update(success=False, message=str(exc))
                break
        try:
            recover_mod_files(library, job)
            if job.get("rolled_back"):
                job["message"] += "。已恢复之前的 MOD 文件。"
        except Exception as recovery_exc:
            job["message"] += f"。自动恢复失败：{recovery_exc}"
            record_mod_step(job, "rollback", False, str(recovery_exc))
    finally:
        try:
            job.update(running=False, server_running=bool(get_server_status().get("running")), finished_at=iso_now())
            save_mod_job(job)
            audit_event(
                "mods.apply_restart", bool(job["success"]), source_ip=job.get("source_ip", ""),
                backup_id=job.get("backup_id"), running=job["server_running"],
                rolled_back=job.get("rolled_back", False), message=job["message"],
            )
        finally:
            release_save_operation_lock(lock)


def recover_interrupted_mod_deployment() -> None:
    if not get_mod_job().get("running"):
        return
    try:
        lock = acquire_save_operation_lock("mods-recovery")
    except SaveOperationBusy:
        return
    job = get_mod_job()
    if not job.get("running"):
        release_save_operation_lock(lock)
        return
    try:
        threading.Thread(target=run_mod_deployment, args=(job, lock, True), name="mods-recovery", daemon=True).start()
    except Exception:
        release_save_operation_lock(lock)
        raise


def start_mod_deployment() -> dict:
    lock = acquire_save_operation_lock("mods-deployment")
    try:
        library = mod_library()
        previous_job = get_mod_job()
        if previous_job.get("running"):
            raise SaveOperationBusy("MOD 部署正在进行，请刷新进度")
        if library.transaction.is_dir():
            if not previous_job.get("id"):
                raise RuntimeError("找不到待恢复的 MOD 部署记录")
            previous_job.update(running=True, success=None, message="正在恢复上一次部署")
            save_mod_job(previous_job)
            try:
                threading.Thread(target=run_mod_deployment, args=(previous_job, lock, True),
                                 name="mods-recovery", daemon=True).start()
            except Exception:
                previous_job.update(running=False, success=False, message="无法启动 MOD 恢复任务")
                save_mod_job(previous_job)
                raise
            return previous_job
        if not (PALWORLD_DIR / "PalServer.sh").is_file():
            raise ValueError("请等待 Palworld 安装完成后再部署 MOD")
        if not library.pending(library.catalog()):
            raise ValueError("没有待部署的 MOD 变更")
        status = get_server_status()
        if not status.get("running") and not mod_game_is_stopped():
            raise ValueError("Palworld 正在启动或停止，请稍后重试")
        job = {
            "id": uuid4().hex, "running": True, "success": None, "steps": [],
            "message": "正在应用 MOD 变更", "was_running": bool(status.get("running")),
            "server_running": bool(status.get("running")), "started_at": iso_now(),
            "source_ip": (request.headers.get("X-Forwarded-For") or request.remote_addr or "").split(",")[0].strip(),
        }
        save_mod_job(job)
        try:
            threading.Thread(target=run_mod_deployment, args=(job, lock), name="mods-deployment", daemon=True).start()
        except Exception:
            job.update(running=False, success=False, message="无法启动 MOD 部署任务")
            save_mod_job(job)
            raise
        return job
    except BaseException:
        release_save_operation_lock(lock)
        raise


def copytree_clean(source: Path, target: Path) -> None:
    source = assert_safe_managed_path(source)
    target = assert_safe_managed_path(target)
    if has_symlink(source):
        raise ValueError("存档目录不能包含符号链接")
    if target.is_symlink():
        raise ValueError("目标存档路径不能是符号链接")
    if target.exists():
        shutil.rmtree(target)
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copytree(source, target, symlinks=False)


def remove_children(path: Path) -> None:
    path = assert_safe_managed_path(path)
    path.mkdir(parents=True, exist_ok=True)
    for child in path.iterdir():
        if child.is_symlink():
            raise ValueError("存档目录不能包含符号链接")
        if child.is_dir():
            shutil.rmtree(child)
        else:
            child.unlink()


def get_active_save_info() -> dict[str, Any]:
    world_id = current_world_id()
    world_path = ACTIVE_SAVEGAMES_DIR / world_id if world_id else ACTIVE_SAVEGAMES_DIR
    return {
        "world_id": world_id,
        "path": str(world_path),
        "size_bytes": dir_size(world_path),
        "updated_at": format_ts(latest_mtime(world_path)),
        "savegames_root": str(ACTIVE_SAVEGAMES_DIR),
    }


def list_save_slots() -> list[dict[str, Any]]:
    ensure_save_dirs()
    slots = []
    active_world = current_world_id()
    recorded_active_slot_id = get_recorded_active_slot_id()
    for item in sorted(SAVE_SLOT_DIR.iterdir(), key=lambda path: path.name):
        if not item.is_dir():
            continue
        meta = read_json(item / "metadata.json", {})
        slot_id = meta.get("id") or item.name
        savegames = slot_savegames_dir(slot_id)
        worlds = find_world_dirs(savegames)
        meta_world_id = normalize_world_id(meta.get("world_id", ""))
        world_id = meta_world_id or (require_world_id(worlds[0].name) if worlds else "")
        slots.append(
            {
                "id": slot_id,
                "name": meta.get("name") or slot_id,
                "world_id": world_id,
                "source": meta.get("source", ""),
                "notes": meta.get("notes", ""),
                "created_at": meta.get("created_at", ""),
                "last_used_at": meta.get("last_used_at", ""),
                "is_new": bool(meta.get("is_new")),
                "matches_active_world": bool(world_id and world_id == active_world),
                "size_bytes": dir_size(savegames),
                "updated_at": format_ts(latest_mtime(savegames)),
            }
        )
    recorded_slot = next((slot for slot in slots if slot["id"] == recorded_active_slot_id), None)
    if not recorded_slot or (active_world and recorded_slot.get("world_id") != active_world):
        matching_slots = [slot for slot in slots if slot["matches_active_world"]]
        matching_slots.sort(
            key=lambda slot: (
                slot.get("last_used_at") or "",
                slot.get("updated_at") or "",
                slot.get("created_at") or "",
                slot.get("id") or "",
            ),
            reverse=True,
        )
        recorded_active_slot_id = matching_slots[0]["id"] if matching_slots else ""

    for slot in slots:
        slot["is_active"] = bool(recorded_active_slot_id and slot["id"] == recorded_active_slot_id)
        slot["is_same_world_copy"] = bool(slot["matches_active_world"] and not slot["is_active"])
    return slots


def create_slot(name: str, notes: str = "", slot_id: str | None = None, is_new: bool = True) -> dict[str, Any]:
    ensure_save_dirs()
    slot_id = require_slot_id(slot_id or normalize_slot_id(name or "new-world"))
    path = slot_path(slot_id)
    if path.exists():
        raise ValueError("存档槽已存在")
    (path / "SaveGames" / "0").mkdir(parents=True)
    metadata = {
        "id": slot_id,
        "name": name or slot_id,
        "world_id": generate_world_id(),
        "created_at": iso_now(),
        "last_used_at": None,
        "source": "new",
        "notes": notes,
        "is_new": is_new,
    }
    write_json(path / "metadata.json", metadata)
    return metadata


def import_slot(source_path: str, name: str, notes: str = "", slot_id: str | None = None) -> dict[str, Any]:
    ensure_save_dirs()
    source_root, world_id, direct_world = savegames_payload_root(Path(source_path).expanduser())
    world_id = require_world_id(world_id)
    if path_within(source_root, SAVE_ROOT) and get_server_status()["running"]:
        raise ValueError("服务器运行中不能从当前活跃存档目录导入，请先停止服务器或复制到导入目录")
    slot_id = require_slot_id(slot_id or normalize_slot_id(name or world_id))
    path = slot_path(slot_id)
    if path.exists():
        raise ValueError("存档槽已存在")
    target_root = path / "SaveGames" / "0"
    if direct_world:
        copytree_clean(source_root, target_root / world_id)
    else:
        copytree_clean(source_root, target_root)
        target_worlds = find_world_dirs(target_root)
        if len(target_worlds) == 1 and target_worlds[0].name != world_id:
            normalized_target = target_root / world_id
            if normalized_target.exists():
                raise ValueError("目标存档世界目录已存在")
            target_worlds[0].rename(normalized_target)
    config_source = source_root.parent.parent / "Config" if direct_world and source_root.parent.name == "0" else source_root / "Config"
    if config_source.exists() and path_within(config_source, SAVE_ROOT):
        copytree_clean(config_source, path / "Config")
    metadata = {
        "id": slot_id,
        "name": name or slot_id,
        "world_id": world_id,
        "created_at": iso_now(),
        "last_used_at": None,
        "source": "imported",
        "source_path": str(source_root),
        "notes": notes,
        "is_new": False,
    }
    write_json(path / "metadata.json", metadata)
    return metadata


def upload_save_slot(file_storage, name: str, notes: str = "", slot_id: str | None = None) -> dict[str, Any]:
    ensure_save_dirs()
    filename = Path(file_storage.filename or "").name
    if not filename:
        raise ValueError("请选择要上传的存档压缩包")
    if not filename.lower().endswith(".zip"):
        raise ValueError("目前只支持上传 .zip 存档包")

    upload_id = f"{time.strftime('%Y%m%d-%H%M%S')}-{normalize_slot_id(name or filename)}"
    upload_dir = SAVE_IMPORT_DIR / upload_id
    upload_dir.mkdir(parents=True, exist_ok=False)
    zip_path = upload_dir / "upload.zip"
    try:
        file_storage.save(zip_path)
        if zip_path.stat().st_size > SAVE_UPLOAD_MAX_BYTES:
            raise ValueError("存档文件太大")

        extract_dir = upload_dir / "extracted"
        extract_dir.mkdir()
        safe_extract_zip(zip_path, extract_dir)
        payload_root = uploaded_save_payload_root(extract_dir)
        slot = import_slot(str(payload_root), name=name, notes=notes, slot_id=slot_id)
        return slot
    finally:
        shutil.rmtree(upload_dir, ignore_errors=True)


def backup_current_save(reason: str = "manual") -> dict[str, Any]:
    ensure_save_dirs()
    if not ACTIVE_SAVEGAMES_DIR.exists() or not any(ACTIVE_SAVEGAMES_DIR.iterdir()):
        raise ValueError("当前存档目录为空，无法备份")
    world_id = current_world_id() or "unknown"
    backup_id = f"{time.strftime('%Y%m%d-%H%M%S')}-{reason}-{world_id}"
    target = SAVE_BACKUP_DIR / backup_id
    copytree_clean(ACTIVE_SAVEGAMES_DIR, target / "SaveGames" / "0")
    if CONFIG_DIR.exists():
        copytree_clean(CONFIG_DIR, target / "Config" / "LinuxServer")
    metadata = {
        "id": backup_id,
        "world_id": world_id,
        "created_at": iso_now(),
        "reason": reason,
        "size_bytes": dir_size(target),
    }
    write_json(target / "metadata.json", metadata)
    return metadata


def wait_for_service_state(active: bool, timeout: int = 80) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        if get_server_status()["running"] is active:
            return True
        time.sleep(2)
    return False


def game_is_stopped() -> bool:
    """True only when nothing is still using the game files.

    ``running`` in get_server_status() means "ready to serve": for Docker that
    is the RCON handshake, for systemd the literal ``active`` state. A container
    that is up but not ready, or a unit in ``activating``, used to read as
    "stopped" -- so switching saves deleted a world that was still open.
    An unanswerable query is treated as "not stopped".
    """
    if using_docker_backend():
        try:
            return not docker_container_running()
        except Exception:
            return False
    state, _, _ = systemctl_query("is-active", PALWORLD_SERVICE, timeout=10)
    return state.strip() in {"inactive", "failed"}


def wait_for_game_stopped(timeout: int = 90) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        if game_is_stopped():
            return True
        time.sleep(2)
    return False


def fix_save_ownership() -> None:
    if using_docker_backend():
        return
    owner = f"{PANEL_USER}:{PANEL_USER}"
    run_command([CHOWN, "-R", owner, str(SAVE_ROOT / "SaveGames")], timeout=60, sudo=True)
    run_command([CHOWN, "-R", owner, str(CONFIG_DIR)], timeout=60, sudo=True)


def switch_save_slot(slot_id: str) -> dict[str, Any]:
    slot_id = require_slot_id(slot_id)
    path = slot_path(slot_id)
    if not path.exists():
        raise ValueError("目标存档槽不存在")
    metadata = read_json(path / "metadata.json", {"id": slot_id, "name": slot_id})
    slot_savegames = slot_savegames_dir(slot_id)
    worlds = find_world_dirs(slot_savegames)
    is_new = bool(metadata.get("is_new"))
    if not worlds and not is_new:
        raise ValueError("目标存档槽无有效存档")

    steps: list[dict[str, Any]] = []

    def step(name: str, success: bool = True, message: str = "") -> None:
        steps.append({"step": name, "success": success, "message": message})

    original_game_user = GAME_USER_SETTINGS.read_text(encoding="utf-8", errors="replace") if GAME_USER_SETTINGS.exists() else None
    was_running = not game_is_stopped()
    if was_running:
        success, message = _service_action_unlocked("stop")
        step("stop", success, message)
        if not success:
            raise RuntimeError("停止服务器失败，已取消切换")
        if not wait_for_game_stopped(90):
            raise RuntimeError("服务器未能在限定时间内停止，已取消切换")
    else:
        step("stop", True, "server already stopped")

    backup = None
    try:
        backup = backup_current_save("before-switch")
        step("backup", True, backup["id"])
    except ValueError as exc:
        if "当前存档目录为空" not in str(exc):
            raise
        step("backup", True, "当前存档目录为空，跳过备份")

    world_id = ""

    def rollback_after_failure(reason: Exception) -> None:
        try:
            # Previously keyed off status["container_running"], which systemd
            # never sets, so a failed start left the server running while the
            # rollback deleted and restored its save.
            if not game_is_stopped():
                _service_action_unlocked("stop")
                if not wait_for_game_stopped(60):
                    raise RuntimeError("回滚前无法确认服务器已停止")
            remove_children(ACTIVE_SAVEGAMES_DIR)
            if backup:
                copytree_clean(SAVE_BACKUP_DIR / backup["id"] / "SaveGames" / "0", ACTIVE_SAVEGAMES_DIR)
            if original_game_user is None:
                if GAME_USER_SETTINGS.exists():
                    GAME_USER_SETTINGS.unlink()
            else:
                CONFIG_DIR.mkdir(parents=True, exist_ok=True)
                tmp = GAME_USER_SETTINGS.with_suffix(".ini.tmp")
                tmp.write_text(original_game_user, encoding="utf-8")
                tmp.replace(GAME_USER_SETTINGS)
            fix_save_ownership()
            if was_running:
                _service_action_unlocked("start")
            step("rollback", True, "已回滚到切换前存档")
        except Exception as rollback_exc:
            step("rollback", False, str(rollback_exc))
            raise RuntimeError(f"{reason}; 回滚失败：{rollback_exc}") from rollback_exc

    try:
        remove_children(ACTIVE_SAVEGAMES_DIR)
        if worlds:
            copytree_clean(slot_savegames, ACTIVE_SAVEGAMES_DIR)
            world_id = require_world_id(metadata.get("world_id") or worlds[0].name)
        else:
            world_id = normalize_world_id(metadata.get("world_id", "")) or generate_world_id()
        write_dedicated_server_name(world_id)
        fix_save_ownership()
        step("switch", True, world_id)
        step("permissions", True, "权限已修复")

        if was_running:
            success, message = _service_action_unlocked("start")
            step("start", success, message)
            if not success:
                raise RuntimeError(message)
            restored = wait_for_service_state(True, timeout=90)
            step("status", restored, "server running" if restored else "server did not report running in time")
            if not restored:
                raise RuntimeError("服务器启动后未在限定时间内恢复运行")
        else:
            step("start", True, "server was stopped; leaving it stopped")
    except Exception as exc:
        rollback_after_failure(exc)
        raise RuntimeError(f"{exc}; 已回滚到切换前存档") from exc

    metadata["last_used_at"] = iso_now()
    metadata["world_id"] = world_id
    write_json(path / "metadata.json", metadata)
    set_recorded_active_slot(slot_id, world_id)
    return {"slot": metadata, "backup": backup, "steps": steps, "running": get_server_status()["running"]}


def delete_save_slot(slot_id: str) -> dict[str, Any]:
    slot_id = require_slot_id(slot_id)
    path = slot_path(slot_id)
    if not path.exists():
        raise ValueError("存档槽不存在")
    meta = read_json(path / "metadata.json", {"id": slot_id, "name": slot_id})
    active_slot_id = get_recorded_active_slot_id()
    if not active_slot_id:
        active_slot = next((slot for slot in list_save_slots() if slot.get("is_active")), None)
        active_slot_id = active_slot.get("id", "") if active_slot else ""
    if slot_id == active_slot_id:
        raise ValueError("不能删除当前正在使用的存档")
    if not path_within(path, SAVE_SLOT_DIR):
        raise ValueError("存档槽路径异常")
    shutil.rmtree(path)
    return meta


def unquote_setting(value: str, fallback: str = "") -> str:
    return decode_setting_string(value, fallback=fallback)


def rcon_command(command: str) -> str:
    """Send an RCON command to the configured Palworld server."""
    return send_rcon_command(RCON_HOST, RCON_PORT, RCON_PASSWORD, command, timeout=RCON_TIMEOUT_SECONDS)


def execute_panel_rcon_command(command: str):
    """Run a command and retain its acknowledgement metadata for the API."""
    command_name = command.split(maxsplit=1)[0].casefold()
    return execute_rcon_command(
        RCON_HOST,
        RCON_PORT,
        RCON_PASSWORD,
        command,
        timeout=RCON_TIMEOUT_SECONDS,
        allow_no_response=command_name in {"broadcast", "showplayers"},
    )


def get_server_status() -> dict[str, Any]:
    if using_docker_backend():
        try:
            game_state = get_docker_game_state()
            return {
                "running": game_state["running"],
                "pid": game_state["pid"],
                "start_time": game_state["start_time"] if game_state["container_running"] else "",
                "service_name": PALWORLD_CONTAINER_NAME,
                "backend": "docker",
                "container_running": game_state["container_running"],
                "installed": game_state["installed"],
                "ready": game_state["ready"],
                "rcon_ready": game_state["rcon_ready"],
                "phase": game_state["phase"],
                "message": game_state["message"],
            }
        except Exception as exc:
            return {
                "running": False,
                "pid": "",
                "start_time": "",
                "service_name": PALWORLD_CONTAINER_NAME,
                "backend": "docker",
                "container_running": False,
                "installed": False,
                "ready": False,
                "rcon_ready": False,
                "phase": "error",
                "message": str(exc),
                "error": str(exc),
            }

    out, _, _ = systemctl_query("is-active", PALWORLD_SERVICE, timeout=10)
    running = out.strip() == "active"
    pid = ""
    start_time = ""

    if running:
        pid, _, _ = systemctl("show", PALWORLD_SERVICE, "--property=MainPID", "--value", timeout=10)
        start_time, _, _ = systemctl(
            "show",
            PALWORLD_SERVICE,
            "--property=ActiveEnterTimestamp",
            "--value",
            timeout=10,
        )

    return {
        "running": running,
        "pid": pid.strip(),
        "start_time": start_time.strip(),
        "service_name": PALWORLD_SERVICE,
        "backend": "systemd",
    }


def parse_players(rcon_response: str) -> list[dict[str, str]]:
    players: list[dict[str, str]] = []
    if not rcon_response or rcon_response.startswith("[RCON Error]"):
        return players

    lines = [line.strip() for line in rcon_response.splitlines() if line.strip()]
    if lines and lines[0].lower().startswith("name,"):
        lines = lines[1:]

    for line in lines:
        parts = [part.strip() for part in line.split(",")]
        if len(parts) < 2:
            continue
        players.append(
            {
                "name": parts[0],
                "account_name": "",
                "player_id": parts[1],
                "level": "",
                "ping": "",
            }
        )
    return players


def get_rest_players() -> tuple[list[dict[str, str]], str]:
    if not PALWORLD_REST_ENABLED:
        raise RuntimeError("disabled")
    if not PALWORLD_REST_PASSWORD:
        raise RuntimeError("not_configured")

    path = "/" + PALWORLD_REST_PATH.lstrip("/")
    url = f"http://{PALWORLD_REST_HOST}:{PALWORLD_REST_PORT}{path}"
    credentials = f"{PALWORLD_REST_USERNAME}:{PALWORLD_REST_PASSWORD}".encode("utf-8")
    request_headers = {
        "Accept": "application/json",
        "Authorization": "Basic " + base64.b64encode(credentials).decode("ascii"),
    }

    try:
        with urllib.request.urlopen(urllib.request.Request(url, headers=request_headers), timeout=PALWORLD_REST_TIMEOUT_SECONDS) as response:
            payload = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        if exc.code == 401:
            raise RuntimeError("auth_failed") from exc
        raise RuntimeError("request_failed") from exc
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError, OSError) as exc:
        raise RuntimeError("unreachable") from exc

    raw_players = payload.get("players") if isinstance(payload, dict) else None
    if not isinstance(raw_players, list):
        raise RuntimeError("bad_response")

    players: list[dict[str, str]] = []
    for raw_player in raw_players:
        if not isinstance(raw_player, dict):
            continue
        players.append(
            {
                "name": str(raw_player.get("name") or ""),
                "account_name": str(raw_player.get("accountName") or ""),
                "player_id": str(raw_player.get("playerId") or raw_player.get("userId") or ""),
                "level": str(raw_player.get("level") or ""),
                "ping": str(raw_player.get("ping") or ""),
            }
        )
    return players, "rest"


def get_online_players(player_list_enabled: bool) -> dict[str, Any]:
    global _player_response_cache
    with _player_response_lock:
        if len(_player_response_cache) == 3:
            cached_at, cached_policy, cached_result = _player_response_cache
        else:
            cached_at, cached_result = _player_response_cache
            cached_policy = None
        if cached_policy == player_list_enabled and time.monotonic() - cached_at < PLAYER_CACHE_TTL_SECONDS:
            return dict(cached_result)

    result: dict[str, Any] = {
        "players": [],
        "source": "none",
        "query_ok": False,
        "error": "disabled",
        "fallback_used": False,
    }
    try:
        players, source = get_rest_players()
        result.update({"players": players, "source": source, "query_ok": True, "error": ""})
    except RuntimeError as rest_error:
        result["error"] = str(rest_error)
        if player_list_enabled:
            response = rcon_command("ShowPlayers")
            if not response.startswith("[RCON Error]"):
                result.update({"players": parse_players(response), "source": "rcon", "query_ok": True, "error": "", "fallback_used": True})
            else:
                result["error"] = "rcon_failed"

    with _player_response_lock:
        _player_response_cache = (time.monotonic(), player_list_enabled, result)
    return dict(result)


def get_game_version() -> str:
    lines = docker_container_logs(120) if using_docker_backend() else journalctl("-u", PALWORLD_SERVICE, "-n", "80", "--no-pager", timeout=10)[0].splitlines()
    for line in reversed(lines):
        match = re.search(r"Game version is (v?[\d.]+)", line)
        if match:
            return match.group(1)
    return ""


def get_server_info() -> dict[str, Any]:
    settings = parse_palworld_settings()
    player_list_enabled = settings.get("bShowPlayerList", "False") == "True"
    player_result = get_online_players(player_list_enabled)
    players = player_result["players"]
    players_query_ok = player_result["query_ok"]
    players_response_empty = players_query_ok and not players
    return {
        "server_name": unquote_setting(settings.get("ServerName", "")),
        "server_description": unquote_setting(settings.get("ServerDescription", "")),
        "port": settings.get("PublicPort", "8211"),
        "rcon_port": settings.get("RCONPort", str(RCON_PORT)),
        "game_version": get_game_version(),
        "online_players": players,
        "players_query_ok": players_query_ok,
        "player_list_enabled": player_list_enabled,
        "players_response_empty": players_response_empty,
        "players_source": player_result["source"],
        "players_error": player_result["error"],
        "players_fallback_used": player_result["fallback_used"],
        "max_players": settings.get("ServerPlayerMaxNum", "32"),
        "exp_rate": settings.get("ExpRate", "1.0"),
    }


def read_cpu_times() -> tuple[int, int] | None:
    try:
        first = Path("/proc/stat").read_text(encoding="utf-8").splitlines()[0].split()
        values = [int(item) for item in first[1:]]
    except Exception:
        return None
    idle = values[3] + (values[4] if len(values) > 4 else 0)
    total = sum(values)
    return idle, total


def get_cpu_percent() -> float | None:
    first = read_cpu_times()
    if first is None:
        return None
    time.sleep(0.08)
    second = read_cpu_times()
    if second is None:
        return None
    idle_delta = second[0] - first[0]
    total_delta = second[1] - first[1]
    if total_delta <= 0:
        return None
    return round(max(0, min(100, (1 - idle_delta / total_delta) * 100)), 1)


def get_memory_info() -> dict[str, Any]:
    values: dict[str, int] = {}
    try:
        for line in Path("/proc/meminfo").read_text(encoding="utf-8").splitlines():
            key, value = line.split(":", 1)
            values[key] = int(value.strip().split()[0]) * 1024
    except Exception:
        return {"total": 0, "used": 0, "percent": None}
    total = values.get("MemTotal", 0)
    available = values.get("MemAvailable", 0)
    used = max(0, total - available)
    percent = round((used / total) * 100, 1) if total else None
    return {"total": total, "used": used, "percent": percent}


def get_system_info() -> dict[str, Any]:
    load = os.getloadavg() if hasattr(os, "getloadavg") else (0.0, 0.0, 0.0)
    disk = shutil.disk_usage(PALWORLD_DIR if PALWORLD_DIR.exists() else "/")
    uptime_seconds = 0.0
    try:
        uptime_seconds = float(Path("/proc/uptime").read_text(encoding="utf-8").split()[0])
    except Exception:
        pass
    return {
        "cpu_percent": get_cpu_percent(),
        "load": [round(item, 2) for item in load],
        "memory": get_memory_info(),
        "disk": {
            "total": disk.total,
            "used": disk.used,
            "free": disk.free,
            "percent": round((disk.used / disk.total) * 100, 1) if disk.total else None,
        },
        "uptime_seconds": int(uptime_seconds),
    }


def get_server_log(lines: int = 80) -> list[str]:
    if using_docker_backend():
        return docker_container_logs(lines)

    safe_lines = str(max(1, min(int(lines), 300)))
    out, err, code = journalctl(
        "-u",
        PALWORLD_SERVICE,
        "-n",
        safe_lines,
        "--no-pager",
        "--output=cat",
        timeout=15,
    )
    if code != 0:
        return [err or "Unable to read logs"]
    return out.splitlines() or ["No log entries available"]


def get_server_log_stream(max_seconds: int | None = None):
    previous: list[str] = []
    deadline = time.monotonic() + (LOG_STREAM_MAX_SECONDS if max_seconds is None else max(0, max_seconds))
    while time.monotonic() < deadline:
        current = get_server_log(100)[-100:]
        overlap = 0
        for size in range(min(len(previous), len(current)), 0, -1):
            if previous[-size:] == current[:size]:
                overlap = size
                break
        for line in current[overlap:]:
            yield f"data: {line}\n\n"
        previous = current
        yield "data: \n\n"
        time.sleep(3)


def _service_action_unlocked(action: str) -> tuple[bool, str]:
    if action not in {"start", "stop", "restart"}:
        return False, "Unsupported action"

    if using_docker_backend():
        try:
            container = get_docker_container()
            if action == "start":
                container.start()
            elif action == "stop":
                container.stop(timeout=60)
            elif action == "restart":
                container.restart(timeout=90)
            time.sleep(3 if action == "restart" else 2)
            container.reload()
            container_running = container.status == "running"
            if action in {"start", "restart"}:
                if container_running:
                    messages = {
                        "start": "Server container started; Palworld is starting",
                        "restart": "Server container restarted; Palworld is starting",
                    }
                    return True, messages[action]
                return False, f"Docker container {action} did not enter running state"
            if not container_running:
                return True, "Server container stopped"
            return False, "Docker container stop did not reach expected state"
        except Exception as exc:
            return False, str(exc)

    _, err, code = systemctl(action, PALWORLD_SERVICE, timeout=60)
    time.sleep(2 if action != "restart" else 3)
    running = get_server_status()["running"]
    success = running if action in {"start", "restart"} else not running
    if success:
        messages = {"start": "Server started", "stop": "Server stopped", "restart": "Server restarted"}
        return True, messages[action]
    return False, err or f"systemctl {action} exited with {code}"


def service_action(action: str) -> tuple[bool, str]:
    try:
        with save_operation_lock():
            return _service_action_unlocked(action)
    except SaveOperationBusy as exc:
        return False, str(exc)


@app.route("/")
def index():
    return render_template("index.html", app_version=APP_VERSION)


@app.after_request
def add_cache_headers(response):
    if request.path == "/" or request.path.startswith("/api/"):
        response.headers["Cache-Control"] = "no-store, max-age=0"
    return response


@app.route("/api/status")
def api_status():
    status = get_server_status()
    offline_info = {
        "server_name": "N/A",
        "server_description": "",
        "port": "N/A",
        "rcon_port": "N/A",
        "game_version": "N/A",
        "online_players": [],
        "players_query_ok": False,
        "player_list_enabled": False,
        "players_response_empty": False,
        "players_source": "none",
        "players_error": "not_running",
        "players_fallback_used": False,
        "max_players": "N/A",
        "exp_rate": "N/A",
    }
    return jsonify({
        "status": status,
        "info": get_server_info() if status["running"] else offline_info,
        "upload_limits": {
            "save_upload_max_bytes": SAVE_UPLOAD_MAX_BYTES,
            "save_upload_max_extracted_bytes": SAVE_UPLOAD_MAX_EXTRACTED_BYTES,
            "mod_upload_max_bytes": MOD_UPLOAD_MAX_BYTES,
        },
    })


@app.route("/api/system")
def api_system():
    return jsonify({"success": True, "system": get_system_info()})


@app.route("/api/audit")
def api_audit():
    try:
        limit = int(request.args.get("limit", "80"))
    except ValueError:
        limit = 80
    return jsonify({"success": True, "records": read_audit_events(limit)})


@app.route("/api/update/status")
def api_update_status():
    return jsonify({"success": True, "status": read_update_status()})


@app.route("/api/update/check", methods=["POST"])
def api_update_check():
    success, message = run_update_check_now()
    audit_event("update.check", success, message=message)
    return jsonify({"success": success, "message": message, "status": read_update_status()}), (200 if success else 500)


@app.route("/api/update/apply", methods=["POST"])
def api_update_apply():
    success, message = start_update_service()
    audit_event("update.apply", success, message=message)
    return jsonify({"success": success, "message": message, "status": read_update_status()}), (202 if success else 409)


@app.route("/api/install/status")
def api_install_status():
    return jsonify({"success": True, "status": read_install_status()})


@app.route("/api/install/check", methods=["POST"])
def api_install_check():
    success, message = run_install_check_now()
    audit_event("install.check", success, message=message)
    return jsonify({"success": success, "message": message, "status": read_install_status()}), (200 if success else 500)


@app.route("/api/install/palworld", methods=["POST"])
def api_install_palworld():
    success, message = start_install_service("install-palworld")
    audit_event("install.palworld", success, message=message)
    return jsonify({"success": success, "message": message, "status": read_install_status()}), (202 if success else 409)


@app.route("/api/install/repair", methods=["POST"])
def api_install_repair():
    success, message = start_install_service("repair")
    audit_event("install.repair", success, message=message)
    return jsonify({"success": success, "message": message, "status": read_install_status()}), (202 if success else 409)


@app.route("/api/start", methods=["POST"])
def api_start():
    success, message = service_action("start")
    audit_event("service.start", success, message=message)
    return jsonify({"success": success, "message": message})


@app.route("/api/stop", methods=["POST"])
def api_stop():
    success, message = service_action("stop")
    audit_event("service.stop", success, message=message)
    return jsonify({"success": success, "message": message})


@app.route("/api/restart", methods=["POST"])
def api_restart():
    success, message = service_action("restart")
    audit_event("service.restart", success, message=message)
    return jsonify({"success": success, "message": message})


@app.route("/api/log")
def api_log():
    lines = request.args.get("lines", "80")
    try:
        line_count = int(lines)
    except ValueError:
        line_count = 80
    return jsonify({"lines": get_server_log(line_count)})


@app.route("/api/log/stream")
def api_log_stream():
    global _log_stream_clients
    with _log_stream_clients_lock:
        if _log_stream_clients >= LOG_STREAM_MAX_CLIENTS:
            return (
                jsonify({"message": "日志流连接数已达上限，请稍后重试"}),
                503,
                {"Retry-After": "30"},
            )
        _log_stream_clients += 1

    def generate():
        global _log_stream_clients
        try:
            yield from get_server_log_stream()
        finally:
            with _log_stream_clients_lock:
                _log_stream_clients = max(0, _log_stream_clients - 1)

    return Response(
        stream_with_context(generate()),
        mimetype="text/event-stream",
        headers={"Cache-Control": "no-cache", "X-Accel-Buffering": "no"},
    )


@app.route("/api/rcon", methods=["POST"])
def api_rcon():
    data = request.get_json(silent=True) or {}
    command = str(data.get("command", "")).strip()
    if not command:
        return jsonify({"success": False, "message": "No command provided"}), 400
    command_name = command.split(maxsplit=1)[0].casefold()
    if command_name == "broadcast" and any(ord(char) > 127 for char in command):
        message = "Palworld RCON 广播仅可靠支持英文/ASCII 字符；中文或表情会被游戏端错误解析"
        audit_event("rcon.command", False, command=command, message=message)
        return jsonify({"success": False, "acknowledged": False, "response": "", "message": message}), 400

    result = execute_panel_rcon_command(command)
    audit_event(
        "rcon.command",
        result.success,
        command=command,
        acknowledged=result.acknowledged,
        message=result.message,
    )
    return jsonify(
        {
            "success": result.success,
            "acknowledged": result.acknowledged,
            "response": result.response,
            "message": result.message,
        }
    ), (200 if result.success else 502)


@app.route("/api/saves/status")
def api_saves_status():
    try:
        ensure_save_dirs()
        return jsonify(
            {
                "success": True,
                "active": get_active_save_info(),
                "service": get_server_status(),
                "slot_root": str(SAVE_SLOT_ROOT),
                "import_hint": str(SAVE_IMPORT_DIR),
            }
        )
    except Exception as exc:
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/slots")
def api_saves_slots():
    try:
        return jsonify({"success": True, "slots": list_save_slots()})
    except Exception as exc:
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/backup_current", methods=["POST"])
def api_saves_backup_current():
    if get_server_status()["running"]:
        message = "服务器运行中不能手动备份，请先停止服务器，或使用切换流程自动备份"
        audit_event("saves.backup_current", False, message=message)
        return jsonify({"success": False, "message": message}), 409
    try:
        with save_operation_lock():
            backup = backup_current_save("manual")
        audit_event("saves.backup_current", True, backup_id=backup["id"])
        return jsonify({"success": True, "backup": backup, "message": "当前存档已备份"})
    except SaveOperationBusy as exc:
        audit_event("saves.backup_current", False, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except Exception as exc:
        audit_event("saves.backup_current", False, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/create_slot", methods=["POST"])
def api_saves_create_slot():
    data = request.get_json(silent=True) or {}
    name = str(data.get("name", "")).strip()
    notes = str(data.get("notes", "")).strip()
    slot_id = str(data.get("slot_id", "")).strip() or None
    if not name:
        return jsonify({"success": False, "message": "请输入存档名称"}), 400
    try:
        with save_operation_lock():
            slot = create_slot(name=name, notes=notes, slot_id=slot_id, is_new=True)
        audit_event("saves.create_slot", True, slot_id=slot["id"])
        return jsonify({"success": True, "slot": slot, "message": "新存档槽已创建"})
    except SaveOperationBusy as exc:
        audit_event("saves.create_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("saves.create_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("saves.create_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/import_slot", methods=["POST"])
def api_saves_import_slot():
    data = request.get_json(silent=True) or {}
    source_path = str(data.get("source_path", "")).strip()
    name = str(data.get("name", "")).strip()
    notes = str(data.get("notes", "")).strip()
    slot_id = str(data.get("slot_id", "")).strip() or None
    if not source_path or not name:
        return jsonify({"success": False, "message": "请输入导入路径和存档名称"}), 400
    try:
        with save_operation_lock():
            slot = import_slot(source_path=source_path, name=name, notes=notes, slot_id=slot_id)
        audit_event("saves.import_slot", True, slot_id=slot["id"], source_path=source_path)
        return jsonify({"success": True, "slot": slot, "message": "存档已导入"})
    except SaveOperationBusy as exc:
        audit_event("saves.import_slot", False, slot_id=slot_id, source_path=source_path, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("saves.import_slot", False, slot_id=slot_id, source_path=source_path, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("saves.import_slot", False, slot_id=slot_id, source_path=source_path, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/upload_slot", methods=["POST"])
def api_saves_upload_slot():
    file_storage = request.files.get("file")
    name = str(request.form.get("name", "")).strip()
    notes = str(request.form.get("notes", "")).strip()
    slot_id = str(request.form.get("slot_id", "")).strip() or None
    if not file_storage or not name:
        return jsonify({"success": False, "message": "请选择 zip 文件并输入存档名称"}), 400
    try:
        with save_operation_lock():
            slot = upload_save_slot(file_storage, name=name, notes=notes, slot_id=slot_id)
        audit_event("saves.upload_slot", True, slot_id=slot["id"], filename=file_storage.filename)
        return jsonify({"success": True, "slot": slot, "message": "存档上传并导入完成"})
    except SaveOperationBusy as exc:
        audit_event("saves.upload_slot", False, slot_id=slot_id, filename=file_storage.filename, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("saves.upload_slot", False, slot_id=slot_id, filename=file_storage.filename, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("saves.upload_slot", False, slot_id=slot_id, filename=file_storage.filename, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/switch", methods=["POST"])
def api_saves_switch():
    data = request.get_json(silent=True) or {}
    slot_id = str(data.get("slot_id", "")).strip()
    if not slot_id:
        return jsonify({"success": False, "message": "缺少目标存档槽"}), 400
    try:
        with save_operation_lock():
            result = switch_save_slot(slot_id)
        audit_event(
            "saves.switch",
            True,
            slot_id=slot_id,
            backup_id=(result.get("backup") or {}).get("id"),
            running=result.get("running"),
        )
        message = "存档切换完成，服务器已启动" if result.get("running") else "存档切换完成，服务器保持停止"
        return jsonify({"success": True, "message": message, **result})
    except SaveOperationBusy as exc:
        audit_event("saves.switch", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("saves.switch", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("saves.switch", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/saves/slots/<slot_id>", methods=["DELETE"])
def api_saves_delete_slot(slot_id: str):
    try:
        with save_operation_lock():
            slot = delete_save_slot(slot_id)
        audit_event("saves.delete_slot", True, slot_id=slot_id)
        return jsonify({"success": True, "slot": slot, "message": "存档槽已删除"})
    except SaveOperationBusy as exc:
        audit_event("saves.delete_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("saves.delete_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("saves.delete_slot", False, slot_id=slot_id, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/mods/status")
def api_mods_status():
    try:
        return jsonify({"success": True, "status": get_mod_status()})
    except Exception as exc:
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/mods/list")
def api_mods_list():
    try:
        mods, trash = mod_library().listing()
        return jsonify({"success": True, "mods": mods, "trash": trash})
    except Exception as exc:
        return jsonify({"success": False, "message": str(exc)}), 500


def mutate_mod(action: str, operation, message: str, **details):
    try:
        with save_operation_lock():
            if get_mod_job().get("running") or mod_library().transaction.is_dir():
                raise SaveOperationBusy("MOD 部署尚未结束，请先查看部署进度")
            result = operation()
        if result.get("mod"):
            details["mod_id"] = result["mod"]["id"]
        audit_event(f"mods.{action}", True, **details)
        return jsonify({"success": True, "message": message, **result})
    except SaveOperationBusy as exc:
        status, error = 409, str(exc)
    except ValueError as exc:
        status, error = 400, str(exc)
    except Exception as exc:
        status, error = 500, str(exc)
    audit_event(f"mods.{action}", False, message=error, **details)
    return jsonify({"success": False, "message": error}), status


@app.route("/api/mods/upload", methods=["POST"])
def api_mods_upload():
    upload = request.files.get("file")
    if not upload:
        return jsonify({"success": False, "message": "请选择 PAK 或 ZIP 文件"}), 400
    replace_id = str(request.form.get("replace_id", "")).strip()
    name = str(request.form.get("name", "")).strip()
    notes = str(request.form.get("notes", "")).strip()
    return mutate_mod(
        "replace" if replace_id else "upload",
        lambda: {"mod": mod_library().upload(upload, name, notes, replace_id)},
        "MOD 文件已更新" if replace_id else "MOD 已导入，默认禁用",
        filename=upload.filename, mod_id=replace_id,
    )


@app.route("/api/mods/enable", methods=["POST"])
@app.route("/api/mods/disable", methods=["POST"])
def api_mods_enable():
    data = request.get_json(silent=True) or {}
    mod_id = str(data.get("mod_id", "")).strip()
    enabled = request.path.endswith("/enable")
    return mutate_mod(
        "enable" if enabled else "disable",
        lambda: {"mod": mod_library().enable(mod_id, enabled)},
        "已标记启用，请应用变更" if enabled else "已标记禁用，请应用变更",
        mod_id=mod_id,
    )


@app.route("/api/mods/<mod_id>", methods=["DELETE"])
def api_mods_delete(mod_id: str):
    return mutate_mod(
        "delete", lambda: {"mod": mod_library().delete(mod_id)},
        "MOD 已移入废纸篓", mod_id=mod_id,
    )


@app.route("/api/mods/restore", methods=["POST"])
def api_mods_restore():
    data = request.get_json(silent=True) or {}
    trash_id = str(data.get("trash_id", "")).strip()
    return mutate_mod(
        "restore", lambda: {"mod": mod_library().restore(trash_id)},
        "MOD 已恢复到库中，当前为禁用状态", trash_id=trash_id,
    )


@app.route("/api/mods/empty_trash", methods=["POST"])
def api_mods_empty_trash():
    return mutate_mod("empty_trash", lambda: {"count": mod_library().empty_trash()}, "MOD 废纸篓已清理")


@app.route("/api/mods/apply_restart", methods=["POST"])
def api_mods_apply_restart():
    try:
        job = start_mod_deployment()
        return jsonify({"success": True, "message": job["message"], "job": job}), 202
    except SaveOperationBusy as exc:
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/config", methods=["GET"])
def api_get_config():
    return jsonify({"settings": get_panel_settings()})


@app.route("/api/config", methods=["POST"])
def api_update_config():
    data = request.get_json(silent=True) or {}
    if not data:
        return jsonify({"success": False, "message": "No data provided"}), 400
    changed_keys = get_changed_config_keys(data)
    try:
        with save_operation_lock():
            updated = update_palworld_settings(data)
        audit_event("config.save", True, changed_keys=changed_keys)
        return jsonify({"success": True, "settings": updated})
    except SaveOperationBusy as exc:
        audit_event("config.save", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("config.save", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("config.save", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


@app.route("/api/config/apply_restart", methods=["POST"])
def api_apply_config_restart():
    data = request.get_json(silent=True) or {}
    if not data:
        return jsonify({"success": False, "message": "No data provided"}), 400
    changed_keys = get_changed_config_keys(data)
    try:
        with save_operation_lock():
            updated = update_palworld_settings(data)
            success, message = _service_action_unlocked("restart")
        audit_event("config.save_restart", success, changed_keys=changed_keys, message=message)
        return jsonify({"success": success, "settings": updated, "message": message}), (200 if success else 502)
    except SaveOperationBusy as exc:
        audit_event("config.save_restart", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 409
    except ValueError as exc:
        audit_event("config.save_restart", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 400
    except Exception as exc:
        audit_event("config.save_restart", False, changed_keys=changed_keys, message=str(exc))
        return jsonify({"success": False, "message": str(exc)}), 500


if __name__ == "__main__":
    port = int(os.environ.get("PANEL_PORT", "8080"))
    app.run(host="0.0.0.0", port=port, debug=False, threaded=True)
