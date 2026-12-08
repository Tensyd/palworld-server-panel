"""Persistent MOD library and transactional deployment of raw Unreal packages."""

from __future__ import annotations

from hashlib import sha256
import json
import os
from pathlib import Path
import re
import shutil
from datetime import datetime, timezone
from uuid import uuid4

from mod_packages import inspect_mod_upload


PAK_SUFFIXES = {".pak", ".sig", ".utoc", ".ucas"}
MOD_ID = re.compile(r"[a-z0-9][a-z0-9_.-]{0,79}")


def now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def read_object(path: Path) -> dict:
    value = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(value, dict):
        raise ValueError(f"无效的 MOD 数据：{path.name}")
    return value


def save_object(path: Path, value: dict) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_name(f".{path.name}.{uuid4().hex}.tmp")
    try:
        with temp.open("x", encoding="utf-8") as output:
            json.dump(value, output, ensure_ascii=False, indent=2)
            output.flush()
            os.fsync(output.fileno())
        temp.replace(path)
        if hasattr(os, "O_DIRECTORY"):
            directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(directory)
            finally:
                os.close(directory)
    finally:
        temp.unlink(missing_ok=True)


def file_info(path: Path) -> dict:
    stats = path.stat()
    return {
        "name": path.name,
        "path": str(path),
        "size_bytes": stats.st_size,
        "updated_at": datetime.fromtimestamp(stats.st_mtime, timezone.utc).isoformat(timespec="seconds"),
    }


def identifier(name: str) -> str:
    value = re.sub(r"[^a-zA-Z0-9_.-]+", "-", name.strip()).strip("-_.").lower()
    return value[:80] or f"mod-{sha256(os.fsencode(name)).hexdigest()[:12]}"


def clone_file(source, destination):
    try:
        os.link(source, destination)
    except OSError:
        shutil.copy2(source, destination)


class ModLibrary:
    def __init__(self, root: Path, game_root: Path, pak_dir: Path, legacy_official: Path, max_bytes: int):
        self.root = root
        self.game_root = game_root
        self.pak_dir = pak_dir
        self.legacy_official = legacy_official
        self.max_bytes = max_bytes

    @property
    def catalog_path(self) -> Path:
        return self.root / "catalog.json"

    @property
    def transaction(self) -> Path:
        # Keep previous PAK files outside Unreal's recursively scanned Paks tree.
        return self.game_root / ".panel-mod-transaction"

    def package_path(self, entry: dict) -> Path:
        if revision := entry.get("revision"):
            if re.fullmatch(r"[0-9a-f]{32}", revision) is None:
                raise ValueError("MOD 文件版本无效")
            return self.root / "packages" / revision
        location = entry["legacy"]
        roots = {
            "active": self.pak_dir, "disabled": self.root / "disabled",
            "official": self.legacy_official, "trash": self.root / "trash",
        }
        base = roots[location]
        if entry.get("subdir"):
            subdir = entry["subdir"]
            if Path(subdir).name != subdir or subdir in {".", ".."}:
                raise ValueError("旧版 MOD 目录无效")
            base = base / subdir
        if location == "trash" and entry.get("type") == "official":
            base = base / entry["id"]
        return base

    def files(self, entry: dict) -> dict[str, Path]:
        directory = self.package_path(entry)
        if directory.is_symlink():
            raise ValueError("MOD 目录不能是符号链接")
        files = {}
        for name in entry.get("file_names", []):
            if Path(name).name != name or Path(name).suffix.lower() not in PAK_SUFFIXES:
                raise ValueError("MOD 文件名无效")
            path = directory / name
            if path.is_symlink() or not path.is_file():
                raise ValueError(f"找不到 MOD 文件：{name}")
            files[name] = path
        return files

    def target(self, entry: dict) -> dict:
        content = entry.get("revision") or entry["legacy"]
        return {"revision": content, "files": sorted(entry["file_names"])}

    def desired(self, catalog: dict) -> dict:
        return {
            mod_id: self.target(entry)
            for mod_id, entry in catalog["mods"].items()
            if entry.get("enabled") and entry.get("type") in {"pak", "sig"}
        }

    def pending(self, catalog: dict) -> set[str]:
        desired = self.desired(catalog)
        applied = catalog["deployed"]
        changed = {key for key in desired.keys() | applied.keys() if desired.get(key) != applied.get(key)}
        for mod_id, target in applied.items():
            entry = catalog["mods"].get(mod_id, {})
            source = self.package_path(entry) if entry.get("revision") == target.get("revision") else None
            for name in target["files"]:
                path = self.pak_dir / name
                if path.is_symlink() or not path.is_file():
                    changed.add(mod_id)
                    break
                if source and (source / name).is_file():
                    try:
                        actual, expected = path.stat(), (source / name).stat()
                    except FileNotFoundError:
                        changed.add(mod_id)
                        break
                    if (actual.st_size, actual.st_mtime_ns) != (expected.st_size, expected.st_mtime_ns):
                        changed.add(mod_id)
                        break
        for items in (catalog["mods"], catalog["trash"]):
            changed.update(entry["id"] for entry in items.values() if entry.get("legacy") == "official")
        return changed

    def catalog(self) -> dict:
        if self.catalog_path.exists():
            return read_object(self.catalog_path)
        return self.legacy_catalog()

    def legacy_catalog(self) -> dict:
        catalog = {"mods": {}, "trash": {}, "deployed": {}}
        metadata = {}
        for path in (self.root / "metadata").glob("*.json"):
            if path.is_symlink():
                continue
            try:
                entry = read_object(path)
            except (OSError, ValueError):
                continue
            mod_id = entry.get("id")
            if isinstance(mod_id, str) and MOD_ID.fullmatch(mod_id):
                metadata[mod_id] = entry

        def base_entry(mod_id, kind, location, files):
            old = metadata.get(mod_id, {})
            return {
                "id": mod_id, "name": old.get("name") or mod_id, "notes": old.get("notes") or "",
                "source": old.get("source") or "discovered", "type": kind, "legacy": location,
                "file_names": sorted(files), "enabled": False, "created_at": old.get("created_at") or "",
                "updated_at": old.get("updated_at") or "",
            }

        for location, directory in (("active", self.pak_dir), ("disabled", self.root / "disabled")):
            groups = {}
            for path in sorted(directory.glob("*")):
                if path.is_file() and not path.is_symlink() and path.suffix.lower() in PAK_SUFFIXES:
                    groups.setdefault(identifier(path.stem), []).append(path.name)
            for mod_id, files in groups.items():
                kind = "pak" if any(Path(name).suffix.lower() == ".pak" for name in files) else "sig"
                entry = base_entry(mod_id, kind, location, files)
                if mod_id in catalog["mods"]:
                    entry["id"] = mod_id = identifier(f"{mod_id}-{location}")
                entry["enabled"] = location == "active"
                catalog["mods"][mod_id] = entry
                if location == "active":
                    catalog["deployed"][mod_id] = self.target(entry)

        for directory in sorted(self.legacy_official.glob("*")):
            if directory.is_symlink() or not (directory / "Info.json").is_file():
                continue
            mod_id = identifier(directory.name)
            try:
                info = read_object(directory / "Info.json")
            except (OSError, ValueError):
                info = {}
            entry = base_entry(mod_id, "official", "official", [])
            if mod_id in catalog["mods"]:
                entry["id"] = mod_id = identifier(f"{mod_id}-official")
            entry.update({
                "subdir": directory.name, "package_name": info.get("PackageName") or directory.name,
                "version": str(info.get("Version") or ""), "is_server": info.get("IsServer"),
            })
            catalog["mods"][mod_id] = entry

        for mod_id, old in metadata.items():
            if not old.get("deleted_at") or not old.get("trash_path"):
                continue
            path = Path(old["trash_path"])
            if path.parent != self.root / "trash" or path.is_symlink() or not path.is_dir():
                continue
            kind = old.get("type") or "pak"
            names = [file.name for file in path.iterdir()
                     if file.is_file() and not file.is_symlink() and file.suffix.lower() in PAK_SUFFIXES]
            entry = base_entry(mod_id, kind, "trash", names)
            trash_id = identifier(f"legacy-{path.name}")
            entry.update({
                "subdir": path.name, "deleted_at": old["deleted_at"], "trash_id": trash_id,
                "package_name": old.get("package_name"), "version": old.get("version"),
            })
            catalog["trash"][trash_id] = entry
        return catalog

    def describe(self, entry: dict, catalog: dict, pending: set[str]) -> dict:
        files = []
        error = ""
        try:
            files = [file_info(path) for path in self.files(entry).values()]
        except (ValueError, OSError) as exc:
            error = str(exc)
        mod_id = entry["id"]
        kind = entry["type"]
        if error:
            compatibility = error
        elif kind == "official":
            reason = entry.get("archive_reason") or "官方 Workshop 包已归档。"
            compatibility = reason + " Pocketpair 的服务端 Workshop 加载器目前仅支持 Windows。"
        elif entry.get("source") == "workshop-zip":
            compatibility = "已提取清单声明的服务端 PAK。客户端要求以 MOD 作者说明为准。"
        elif kind == "sig":
            compatibility = "单独的签名文件无法加载。请上传包含同名 PAK 和 SIG 的 ZIP。"
        else:
            compatibility = "请使用 MOD 作者提供的服务端版本。部分 PAK 也要求玩家安装同一版本。"
        return {
            **{key: value for key, value in entry.items() if key not in {"revision", "legacy", "subdir"}},
            "files": files,
            "size_bytes": sum(item["size_bytes"] for item in files) or entry.get("size_bytes", 0),
            "deployed": mod_id in catalog["deployed"],
            "needs_restart": mod_id in pending,
            "can_enable": kind == "pak" and not error,
            "compatibility": compatibility,
        }

    def listing(self) -> tuple[list[dict], list[dict]]:
        catalog = self.catalog()
        pending = self.pending(catalog)
        mods = [self.describe(item, catalog, pending) for item in catalog["mods"].values()]
        trash = [self.describe(item, catalog, pending) for item in catalog["trash"].values()]
        mods.sort(key=lambda item: (not item["enabled"], item["name"].casefold(), item["id"]))
        trash.sort(key=lambda item: item["deleted_at"], reverse=True)
        return mods, trash

    def adopt(self, catalog: dict, entry: dict) -> None:
        if entry.get("revision"):
            return
        revision = uuid4().hex
        destination = self.root / "packages" / revision
        destination.mkdir(parents=True)
        try:
            if entry["type"] == "official":
                source = self.package_path(entry)
                if source.is_symlink() or any(path.is_symlink() for path in source.rglob("*")):
                    raise ValueError("官方 MOD 目录不能包含符号链接")
                shutil.copytree(source, destination, dirs_exist_ok=True)
            else:
                for name, source in self.files(entry).items():
                    shutil.copy2(source, destination / name)
        except BaseException:
            shutil.rmtree(destination)
            raise
        mod_id = entry["id"]
        applied = catalog["deployed"].get(mod_id)
        if applied and applied["revision"] == entry["legacy"] and applied["files"] == entry["file_names"]:
            applied["revision"] = revision
        entry["revision"] = revision
        entry.pop("legacy")
        entry.pop("subdir", None)

    def upload(self, upload, name: str, notes: str, replace_id: str) -> dict:
        catalog = self.catalog()
        previous = self.get(catalog, replace_id) if replace_id else None
        filename = Path((upload.filename or "").replace("\\", "/")).name
        if not filename:
            raise ValueError("请选择 MOD 包")
        if Path(filename).suffix.lower() not in {".pak", ".zip", ".sig", ".ucas", ".utoc"}:
            raise ValueError("只支持上传 .pak 或 .zip")
        revision = uuid4().hex
        staging = self.root / "imports" / revision
        content = staging / "content"
        content.mkdir(parents=True)
        final = self.root / "packages" / revision
        try:
            upload_path = staging / filename
            with upload_path.open("xb") as output:
                size = 0
                while chunk := upload.stream.read(1024 * 1024):
                    size += len(chunk)
                    if size > self.max_bytes:
                        raise ValueError("MOD 上传超过大小限制")
                    output.write(chunk)
            if not size:
                raise ValueError("MOD 文件不能为空")
            parsed = inspect_mod_upload(upload_path, content, self.max_bytes)
            mod_id = replace_id or identifier(parsed.get("package_name") or parsed["default_name"])
            if mod_id in catalog["mods"] and previous is None:
                raise ValueError("已存在相同标识的 MOD，请使用更新文件")
            converts_workshop = previous and previous["type"] == "official" and parsed.get("source") == "workshop-zip"
            if previous and previous["type"] not in {parsed["type"], "sig"} and not converts_workshop:
                raise ValueError("更新包的类型必须与现有 MOD 一致")
            if previous and previous.get("package_name") and previous["package_name"] != parsed.get("package_name"):
                raise ValueError("更新包的 PackageName 与现有 MOD 不一致")
            if previous and previous.get("legacy") == "official":
                raise ValueError("请先应用变更，把旧版 Workshop 包迁出游戏目录")
            entry = {
                **parsed, "id": mod_id, "revision": revision,
                "name": name or (previous or {}).get("name") or parsed["default_name"],
                "notes": notes, "enabled": bool(previous and previous["enabled"]),
                "source": parsed.get("source", "uploaded"), "created_at": (previous or {}).get("created_at") or now(),
                "updated_at": now(),
            }
            catalog["mods"][mod_id] = entry
            final.parent.mkdir(parents=True, exist_ok=True)
            content.rename(final)
            save_object(self.catalog_path, catalog)
            return self.describe(entry, catalog, self.pending(catalog))
        finally:
            shutil.rmtree(staging, ignore_errors=True)

    def get(self, catalog: dict, mod_id: str) -> dict:
        if not MOD_ID.fullmatch(mod_id) or mod_id not in catalog["mods"]:
            raise ValueError("未找到指定 MOD")
        return catalog["mods"][mod_id]

    def enable(self, mod_id: str, enabled: bool) -> dict:
        catalog = self.catalog()
        entry = self.get(catalog, mod_id)
        if enabled and entry["type"] != "pak":
            raise ValueError("此包不能在 Linux Palworld 服务端部署")
        if entry["enabled"] != enabled:
            self.adopt(catalog, entry)
            entry.update({"enabled": enabled, "updated_at": now()})
            save_object(self.catalog_path, catalog)
        return self.describe(entry, catalog, self.pending(catalog))

    def delete(self, mod_id: str) -> dict:
        catalog = self.catalog()
        entry = self.get(catalog, mod_id)
        if entry.get("legacy") != "official":
            self.adopt(catalog, entry)
        trash_id = uuid4().hex
        entry.update({"trash_id": trash_id, "deleted_at": now(), "enabled": False})
        catalog["trash"][trash_id] = catalog["mods"].pop(mod_id)
        save_object(self.catalog_path, catalog)
        return self.describe(entry, catalog, self.pending(catalog))

    def restore(self, trash_id: str) -> dict:
        catalog = self.catalog()
        entry = catalog["trash"].get(trash_id)
        if entry is None:
            raise ValueError("废纸篓中没有这个 MOD")
        mod_id = entry["id"]
        if mod_id in catalog["mods"]:
            raise ValueError("MOD 库中已有相同标识，请先处理现有版本")
        if entry.get("legacy") != "official":
            self.adopt(catalog, entry)
        entry.pop("trash_id")
        entry.pop("deleted_at")
        entry.update({"enabled": False, "updated_at": now()})
        catalog["mods"][mod_id] = catalog["trash"].pop(trash_id)
        save_object(self.catalog_path, catalog)
        return self.describe(entry, catalog, self.pending(catalog))

    def clean_packages(self, catalog: dict) -> None:
        referenced = {entry.get("revision") for entries in (catalog["mods"], catalog["trash"], catalog["deployed"])
                      for entry in entries.values()}
        for path in (self.root / "packages").glob("*"):
            if path.name not in referenced and re.fullmatch(r"[0-9a-f]{32}", path.name):
                if path.is_symlink():
                    path.unlink()
                elif path.is_dir():
                    shutil.rmtree(path)

    def empty_trash(self) -> int:
        catalog = self.catalog()
        trash = catalog["trash"]
        if any(entry.get("legacy") == "official" for entry in trash.values()):
            raise ValueError("请先应用变更，把旧版 Workshop 包迁出游戏目录")
        catalog["trash"] = {}
        save_object(self.catalog_path, catalog)
        self.clean_packages(catalog)
        legacy_trash = self.root / "trash"
        if legacy_trash.is_symlink():
            legacy_trash.unlink()
        for item in legacy_trash.glob("*"):
            if item.is_symlink() or item.is_file():
                item.unlink()
            elif item.is_dir():
                shutil.rmtree(item)
        return len(trash)

    def prepare(self, catalog: dict, operation: str, was_running: bool) -> None:
        if self.transaction.exists() or self.transaction.is_symlink():
            raise RuntimeError("有未完成的 MOD 部署，请先恢复")
        if self.pak_dir.is_symlink():
            raise ValueError("游戏的 MOD 目录不能是符号链接")
        self.transaction.mkdir(mode=0o755)
        try:
            old_official = []
            for items in (catalog["mods"], catalog["trash"]):
                for entry in items.values():
                    if entry.get("legacy") == "official":
                        old_official.append(self.package_path(entry).name)
                        self.adopt(catalog, entry)
            save_object(self.transaction / "operation.json", {
                "id": operation, "was_running": was_running, "old_official": old_official,
            })
            new = self.transaction / "next"
            new.mkdir()
            owned = {name for item in catalog["deployed"].values() for name in item["files"]}
            reserved = set()
            if self.pak_dir.exists():
                for source in self.pak_dir.iterdir():
                    name = source.name
                    if name in owned:
                        continue
                    target = new / name
                    if source.is_symlink():
                        target.symlink_to(os.readlink(source))
                    elif source.is_dir():
                        shutil.copytree(source, target, symlinks=True, copy_function=clone_file)
                    elif source.is_file():
                        clone_file(source, target)
                    reserved.add(name.casefold())
            used = set(reserved)
            for mod_id in self.desired(catalog):
                for name, source in self.files(catalog["mods"][mod_id]).items():
                    if name.casefold() in used:
                        raise ValueError(f"MOD 文件名冲突：{name}")
                    shutil.copy2(source, new / name)
                    (new / name).chmod(0o644)
                    used.add(name.casefold())
        except BaseException:
            self.clear_transaction()
            raise

    def swap(self) -> None:
        self.pak_dir.parent.mkdir(parents=True, exist_ok=True)
        previous_exists = self.pak_dir.exists()
        save_object(self.transaction / "swapping.json", {"previous_exists": previous_exists})
        if previous_exists:
            self.pak_dir.rename(self.transaction / "previous")
        (self.transaction / "next").rename(self.pak_dir)
        old_official = read_object(self.transaction / "operation.json")["old_official"]
        if old_official:
            archive = self.transaction / "previous-official"
            archive.mkdir()
            for name in old_official:
                (self.legacy_official / name).rename(archive / name)

    def rollback(self) -> None:
        previous = self.transaction / "previous"
        prepared = self.transaction / "next"
        if previous.exists():
            if self.pak_dir.exists():
                shutil.rmtree(self.pak_dir)
            previous.rename(self.pak_dir)
        else:
            marker = self.transaction / "swapping.json"
            created_new = marker.is_file() and read_object(marker).get("previous_exists") is False
            if created_new and not prepared.exists() and self.pak_dir.exists():
                shutil.rmtree(self.pak_dir)
        archived = self.transaction / "previous-official"
        if archived.exists():
            for package in archived.iterdir():
                package.rename(self.legacy_official / package.name)
        self.clear_transaction()

    def clear_transaction(self) -> None:
        shutil.rmtree(self.transaction)

    def commit_deployment(self, catalog: dict, operation: str) -> None:
        catalog["deployed"] = self.desired(catalog)
        catalog["applied_at"] = now()
        catalog["last_operation"] = operation
        save_object(self.catalog_path, catalog)
