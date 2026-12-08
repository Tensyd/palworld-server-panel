"""Validate and stage Palworld MOD uploads before changing the library."""

from __future__ import annotations

import json
import lzma
import re
import shutil
import stat
import struct
import zipfile
import zlib
from pathlib import Path, PurePosixPath

EXECUTABLE_SUFFIXES = {
    ".app", ".bat", ".cmd", ".com", ".dll", ".dylib", ".exe", ".msi",
    ".ps1", ".scr", ".sh", ".so",
}
IOSTORE_SUFFIXES = {".ucas", ".utoc"}
MAX_ARCHIVE_ENTRIES = 10_000
MAX_INFO_BYTES = 1024 * 1024
MAX_PAK_FOOTER_BYTES = 256
PAK_MAGIC = b"\xe1\x12\x6f\x5a"
UNSAFE_PATH_CHARACTERS = re.compile(r'[\x00-\x1f\x7f\ud800-\udfff<>:"|?*]')


def _archive_path(name: str) -> PurePosixPath:
    name = name.replace("\\", "/")
    path = PurePosixPath(name)
    if (
        name.startswith("/")
        or not path.parts
        or UNSAFE_PATH_CHARACTERS.search(name)
        or any(part == ".." or part.endswith((".", " ")) or len(part.encode("utf-8")) > 255 for part in path.parts)
    ):
        raise ValueError("MOD 压缩包包含不安全路径")
    return path


def _archive_files(archive: zipfile.ZipFile, max_bytes: int) -> dict[PurePosixPath, zipfile.ZipInfo]:
    entries = archive.infolist()
    if len(entries) > MAX_ARCHIVE_ENTRIES:
        raise ValueError("MOD 压缩包包含过多条目")

    files = {}
    path_spellings = {}
    file_keys = set()
    directory_keys = set()
    total_size = 0

    for entry in entries:
        mode = stat.S_IFMT(entry.external_attr >> 16)
        is_directory = entry.orig_filename.endswith(("/", "\\")) or mode == stat.S_IFDIR
        if is_directory and entry.orig_filename in {".", "./"}:
            continue
        path = _archive_path(entry.orig_filename)
        if mode not in {0, stat.S_IFDIR if is_directory else stat.S_IFREG}:
            raise ValueError("MOD 压缩包不能包含符号链接或特殊文件")
        if entry.flag_bits & 1:
            raise ValueError("MOD 压缩包不能加密")

        key = path.as_posix().casefold()
        for part in (path, *path.parents):
            part_key = part.as_posix().casefold()
            if path_spellings.setdefault(part_key, part) != part:
                raise ValueError("MOD 压缩包包含仅大小写不同的路径")
        directory_keys.update(parent.as_posix().casefold() for parent in path.parents)
        if is_directory:
            directory_keys.add(key)
            continue

        suffix = path.suffix.lower()
        if suffix in EXECUTABLE_SUFFIXES:
            raise ValueError(f"MOD 压缩包包含禁止的文件类型：{suffix}")
        if key in file_keys:
            raise ValueError("MOD 压缩包包含重复路径")
        file_keys.add(key)
        total_size += entry.file_size
        if total_size > max_bytes:
            raise ValueError("MOD 压缩包解压后太大")
        files[path] = entry

    if file_keys & directory_keys:
        raise ValueError("MOD 压缩包的文件和目录路径冲突")
    return files


def _write_archive_entry(archive: zipfile.ZipFile, entry: zipfile.ZipInfo, destination: Path) -> None:
    destination.parent.mkdir(parents=True, exist_ok=True)
    with archive.open(entry) as source, destination.open("xb") as target:
        shutil.copyfileobj(source, target)


def _validate_pak(path: Path) -> None:
    """Check the Unreal PAK footer structure without parsing game assets."""
    size = path.stat().st_size
    tail_size = min(size, MAX_PAK_FOOTER_BYTES)
    with path.open("rb") as source:
        source.seek(size - tail_size)
        tail = source.read(tail_size)

    # The magic precedes the version, index offset, size and SHA-1.
    # V8 added compression slots and V9 an extra frozen-index byte.
    for footer_size in (44, 172, 204, 205):
        if len(tail) < footer_size:
            continue
        footer = tail[-footer_size:]
        if not footer.startswith(PAK_MAGIC):
            continue
        version, offset, index_size = struct.unpack_from("<IQQ", footer, 4)
        if 1 <= version <= 7:
            expected = (44,)
        elif version == 8:
            expected = (172, 204)
        elif version == 9:
            expected = (205,)
        elif version in {10, 11}:
            expected = (204,)
        else:
            continue
        prefix_size = 17 if version >= 7 else int(version >= 4)
        if footer_size in expected and index_size > 0 and offset + index_size <= size - footer_size - prefix_size:
            return
    raise ValueError(f"{path.name} 不是有效的 Unreal Engine PAK 文件")


def _official_info(data: bytes) -> dict:
    try:
        payload = json.loads(data.decode("utf-8-sig"))
    except (UnicodeDecodeError, json.JSONDecodeError, RecursionError) as exc:
        raise ValueError("Info.json 必须是有效的 UTF-8 JSON") from exc
    if not isinstance(payload, dict):
        raise ValueError("Info.json 格式不正确")
    name = payload.get("PackageName")
    if not isinstance(name, str) or not name.strip():
        raise ValueError("Info.json 缺少 PackageName")
    name = name.strip()
    if _archive_path(name).parts != (name,):
        raise ValueError("Info.json 的 PackageName 不是有效的名称")

    rules = payload.get("InstallRule", payload.get("InstallRules", []))
    if not isinstance(rules, list) or any(not isinstance(rule, dict) for rule in rules):
        raise ValueError("Info.json 的 InstallRule 必须是对象数组")

    return {
        "type": "official",
        "source": "workshop-zip",
        "file_names": [],
        "default_name": name,
        "package_name": name,
        "version": str(payload.get("Version") or payload.get("ModVersion") or ""),
        "is_server": any(rule.get("IsServer") is True for rule in rules),
        "install_rules": rules,
        "dependencies": payload.get("Dependencies"),
    }


def _workshop_pak_targets(
    metadata: dict, files: dict[PurePosixPath, zipfile.ZipInfo]
) -> tuple[dict[PurePosixPath, zipfile.ZipInfo], str]:
    server_rules = []
    package_targets = set()
    for rule in metadata["install_rules"]:
        declared = rule.get("Targets")
        targets = []
        if isinstance(declared, list):
            for value in declared:
                if isinstance(value, str):
                    targets.append(_archive_path(value))
        if rule.get("IsServer") is True:
            if not isinstance(declared, list) or len(targets) != len(declared):
                targets.clear()
            server_rules.append((rule.get("Type"), targets))
            package_targets.update(targets)

    if not server_rules:
        return {}, "此 Workshop 包未声明服务端安装规则。"
    if any(kind != "Paks" for kind, _ in server_rules):
        return {}, "此 Workshop 包含 Linux 面板无法部署的服务端安装规则。"
    if metadata["dependencies"] not in (None, []):
        return {}, "此 Workshop 包声明了依赖，需由相应加载器处理。"
    if any(not targets for _, targets in server_rules):
        return {}, "此 Workshop 包的服务端 PAK 规则缺少有效的 Targets。"

    selected = {}
    matched_targets = set()
    for name, entry in files.items():
        matches = package_targets.intersection((name, *name.parents))
        if matches:
            matched_targets.update(matches)
            selected[name] = entry
    if matched_targets != package_targets:
        return {}, "此 Workshop 包的服务端规则引用了未包含的文件或目录。"
    suffixes = {name.suffix.lower() for name in selected}
    if suffixes & IOSTORE_SUFFIXES:
        return {}, "此 Workshop 包需要 IoStore（.utoc/.ucas）。"
    if suffixes - {".pak", ".sig"} or ".pak" not in suffixes:
        return {}, "此 Workshop 包的服务端目标须为独立 PAK 及其配套 SIG。"
    return selected, ""


def _stage_official(
    archive: zipfile.ZipFile, files: dict[PurePosixPath, zipfile.ZipInfo], info: PurePosixPath, root: Path
) -> dict:
    entry = files[info]
    if entry.file_size > MAX_INFO_BYTES:
        raise ValueError("Info.json 文件太大")
    with archive.open(entry) as content:
        metadata = _official_info(content.read(MAX_INFO_BYTES + 1))
    package = {path.relative_to(info.parent): entry for path, entry in files.items() if path.is_relative_to(info.parent)}
    package[PurePosixPath("Info.json")] = package.pop(PurePosixPath(info.name))
    metadata["size_bytes"] = sum(entry.file_size for entry in package.values())

    selected, reason = _workshop_pak_targets(metadata, package)
    bundle = _flat_pak_files(selected) if selected else {}
    archive_root = root / "workshop" if bundle else root
    for relative, entry in package.items():
        _write_archive_entry(archive, entry, archive_root.joinpath(*relative.parts))

    if bundle:
        for name, relative in bundle.items():
            source = archive_root.joinpath(*relative.parts)
            if name.endswith(".pak"):
                _validate_pak(source)
            destination = root / name
            try:
                destination.hardlink_to(source)
            except OSError:
                shutil.copyfile(source, destination)
        metadata.update(type="pak", file_names=list(bundle))
    else:
        metadata["archive_reason"] = reason
    return metadata


def _flat_pak_files(files: dict[PurePosixPath, zipfile.ZipInfo]) -> dict[str, PurePosixPath]:
    paks = {}
    signatures = {}
    for path, entry in files.items():
        suffix = path.suffix.lower()
        if suffix in IOSTORE_SUFFIXES:
            raise ValueError("此 MOD 需要 IoStore（.utoc/.ucas），请使用 Linux 服务端兼容的独立 .pak")
        if suffix not in {".pak", ".sig"}:
            continue
        if entry.file_size == 0:
            raise ValueError(f"MOD 文件不能为空：{path.name}")
        group = paks if suffix == ".pak" else signatures
        key = path.stem.casefold()
        if key in group:
            raise ValueError(f"MOD 压缩包包含同名文件：{path.name}")
        group[key] = path

    if not paks:
        raise ValueError("MOD 压缩包中未找到 .pak 文件")
    if signatures.keys() - paks.keys():
        raise ValueError("压缩包内的 .sig 必须和同名 .pak 一起上传")

    file_names = {}
    for key, path in sorted(paks.items()):
        file_names[path.stem + ".pak"] = path
        if key in signatures:
            file_names[path.stem + ".sig"] = signatures[key]
    return file_names


def _stage_pak_bundle(
    archive: zipfile.ZipFile, files: dict[PurePosixPath, zipfile.ZipInfo], root: Path, bundle_name: str
) -> dict:
    bundle = _flat_pak_files(files)
    pak_stems = []
    for name, relative in bundle.items():
        destination = root / name
        _write_archive_entry(archive, files[relative], destination)
        if name.endswith(".pak"):
            _validate_pak(destination)
            pak_stems.append(destination.stem)
    default_name = pak_stems[0] if len(pak_stems) == 1 else bundle_name
    return {"type": "pak", "file_names": list(bundle), "default_name": default_name}


def inspect_mod_upload(upload_path: Path, files_root: Path, max_bytes: int) -> dict:
    """Stage a direct PAK, a PAK bundle or one official package in an empty directory."""
    size = upload_path.stat().st_size
    if size == 0:
        raise ValueError("MOD 文件不能为空")
    if size > max_bytes:
        raise ValueError("MOD 文件太大")

    suffix = upload_path.suffix.lower()
    if suffix == ".pak":
        _archive_path(upload_path.name)
        _validate_pak(upload_path)
        name = upload_path.stem + ".pak"
        with upload_path.open("rb") as source, (files_root / name).open("xb") as target:
            shutil.copyfileobj(source, target)
        return {"type": "pak", "file_names": [name], "default_name": upload_path.stem}
    if suffix == ".sig":
        raise ValueError("请将同名 .pak 和 .sig 打包为 ZIP 后一起上传")
    if suffix in IOSTORE_SUFFIXES:
        raise ValueError("此 MOD 需要 IoStore（.utoc/.ucas），请使用 Linux 服务端兼容的独立 .pak")
    if suffix != ".zip":
        raise ValueError("只支持上传 .pak 或 .zip")

    try:
        with zipfile.ZipFile(upload_path) as archive:
            files = _archive_files(archive, max_bytes)
            info_files = [path for path in files if path.name.casefold() == "info.json"]
            if len(info_files) > 1:
                raise ValueError("压缩包含多个 Info.json，请分别上传官方 MOD")
            if info_files:
                return _stage_official(archive, files, info_files[0], files_root)
            return _stage_pak_bundle(archive, files, files_root, upload_path.stem)
    except (zipfile.BadZipFile, NotImplementedError, RuntimeError, EOFError, zlib.error, lzma.LZMAError) as exc:
        raise ValueError("MOD 压缩包损坏或使用了不支持的压缩格式") from exc
