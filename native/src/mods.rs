use crate::{
    Result,
    archive::{extract, safe_relative, suffix},
};
use serde_json::{Value, json};
use std::{
    collections::{BTreeMap, HashSet},
    fs::{self, File},
    io::{Read, Seek, SeekFrom},
    path::{Path, PathBuf},
};

fn validate_pak(path: &Path) -> Result<()> {
    let mut file = File::open(path)?;
    let size = file.metadata()?.len();
    let mut tail = vec![0; size.min(256) as usize];
    file.seek(SeekFrom::End(-(tail.len() as i64)))?;
    file.read_exact(&mut tail)?;
    // Unreal added compression slots in v8 and a frozen-index flag in v9.
    for footer_len in [44, 172, 204, 205] {
        if tail.len() < footer_len {
            continue;
        }
        let footer = &tail[tail.len() - footer_len..];
        if !footer.starts_with(&[0xe1, 0x12, 0x6f, 0x5a]) {
            continue;
        }
        let version = u32::from_le_bytes(footer[4..8].try_into()?);
        let offset = u64::from_le_bytes(footer[8..16].try_into()?);
        let length = u64::from_le_bytes(footer[16..24].try_into()?);
        let valid = matches!(
            (version, footer_len),
            (1..=7, 44) | (8, 172 | 204) | (9, 205) | (10 | 11, 204)
        );
        let prefix = match version {
            7.. => 17,
            4..=6 => 1,
            _ => 0,
        };
        let boundary = size.saturating_sub(footer_len as u64 + prefix);
        if valid
            && length > 0
            && offset
                .checked_add(length)
                .is_some_and(|end| end <= boundary)
        {
            return Ok(());
        }
    }
    Err("不是有效的 Unreal Engine PAK 文件".into())
}

// Some bind mounts do not support hard links. Both paths belong to
// this request's private workspace and the target is always new.
fn link_or_copy(from: &Path, to: &Path) -> Result<()> {
    if fs::hard_link(from, to).is_err() {
        std::io::copy(&mut File::open(from)?, &mut File::create_new(to)?)?;
    }
    Ok(())
}

fn link_bundle(dir: &Path, files: &[PathBuf], output: &Path) -> Result<Vec<String>> {
    let mut paks = BTreeMap::new();
    let mut signatures = BTreeMap::new();
    for file in files {
        let group = match suffix(file).as_str() {
            "pak" => &mut paks,
            "sig" => &mut signatures,
            "utoc" | "ucas" => return Err("此 MOD 需要 IoStore，请使用独立 .pak".into()),
            _ => continue,
        };
        if dir.join(file).metadata()?.len() == 0 {
            return Err("MOD 文件不能为空".into());
        }
        let key = file.file_stem().unwrap().to_string_lossy().to_lowercase();
        if group.insert(key, file).is_some() {
            return Err("MOD 压缩包包含同名文件".into());
        }
    }
    if paks.is_empty() {
        return Err("MOD 压缩包中未找到 .pak 文件".into());
    }
    if signatures.keys().any(|key| !paks.contains_key(key)) {
        return Err("压缩包内的 .sig 必须和同名 .pak 一起上传".into());
    }
    let mut names = Vec::new();
    for (key, path) in paks {
        let stem = path.file_stem().unwrap().to_string_lossy();
        validate_pak(&dir.join(path))?;
        let name = format!("{stem}.pak");
        link_or_copy(&dir.join(path), &output.join(&name))?;
        names.push(name);
        if let Some(signature) = signatures.get(&key) {
            let name = format!("{stem}.sig");
            link_or_copy(&dir.join(signature), &output.join(&name))?;
            names.push(name);
        }
    }
    Ok(names)
}

// A valid Workshop archive may be useful for download/storage even when its
// server-side install rules need a loader that isn't available on Linux.
fn selection(metadata: &Value, files: &[PathBuf]) -> Result<(Vec<PathBuf>, &'static str)> {
    let mut targets = HashSet::new();
    let mut reason = "";
    if metadata["is_server"] != true {
        reason = "此 Workshop 包未声明服务端安装规则。";
    } else if !metadata["dependencies"].is_null() && metadata["dependencies"] != json!([]) {
        reason = "此 Workshop 包声明了依赖，需由相应加载器处理。";
    }
    for rule in metadata["install_rules"].as_array().unwrap() {
        let server = rule["IsServer"] == true;
        let entries = rule["Targets"].as_array().map_or(&[][..], Vec::as_slice);
        if server && rule["Type"] != "Paks" {
            reason = "此 Workshop 包含 Linux 面板无法部署的服务端安装规则。";
        } else if server && (entries.is_empty() || entries.iter().any(|target| !target.is_string()))
        {
            reason = "此 Workshop 包的服务端 PAK 规则缺少有效的 Targets。";
        }
        for target in entries.iter().filter_map(Value::as_str) {
            let relative = safe_relative(target)?;
            if server {
                targets.insert(relative);
            }
        }
    }
    if !reason.is_empty() {
        return Ok((vec![], reason));
    }
    let mut matched = HashSet::new();
    let mut selected = Vec::new();
    for file in files {
        let mut include = false;
        for part in file.ancestors() {
            if targets.contains(part) {
                matched.insert(part);
                include = true;
            }
        }
        if include {
            selected.push(file.clone());
        }
    }
    if matched.len() != targets.len() {
        return Ok((
            vec![],
            "此 Workshop 包的服务端规则引用了未包含的文件或目录。",
        ));
    }
    if selected
        .iter()
        .any(|p| matches!(suffix(p).as_str(), "utoc" | "ucas"))
    {
        return Ok((vec![], "此 Workshop 包需要 IoStore（.utoc/.ucas）。"));
    }
    if !selected.iter().any(|p| suffix(p) == "pak")
        || selected
            .iter()
            .any(|p| !matches!(suffix(p).as_str(), "pak" | "sig"))
    {
        return Ok((
            vec![],
            "此 Workshop 包的服务端目标须为独立 PAK 及其配套 SIG。",
        ));
    }
    Ok((selected, ""))
}

fn workshop(unpacked: &Path, info: &Path, files: &[PathBuf], output: &Path) -> Result<Value> {
    let manifest = unpacked.join(info);
    if manifest.metadata()?.len() > 1024 * 1024 {
        return Err("Info.json 文件太大".into());
    }
    let text = fs::read_to_string(&manifest)?;
    let data: Value = serde_json::from_str(text.trim_start_matches('\u{feff}'))?;
    let name = data["PackageName"].as_str().unwrap_or_default().trim();
    if name.is_empty() || safe_relative(name)?.as_os_str() != name || name.contains('/') {
        return Err("Info.json 的 PackageName 不是有效的名称".into());
    }
    let rules = data.get("InstallRule").or_else(|| data.get("InstallRules"));
    let rules = match rules {
        Some(Value::Array(entries)) if entries.iter().all(Value::is_object) => entries.as_slice(),
        Some(_) => return Err("Info.json 的 InstallRule 必须是对象数组".into()),
        None => &[],
    };
    let parent = info.parent().unwrap();
    let root = unpacked.join(parent);
    let package: Vec<_> = files
        .iter()
        .filter_map(|file| file.strip_prefix(parent).ok().map(Path::to_owned))
        .collect();
    let mut size = 0;
    for file in &package {
        size += root.join(file).metadata()?.len();
    }
    let version = [&data["Version"], &data["ModVersion"]]
        .into_iter()
        .find(|v| !v.is_null() && v.as_str() != Some(""))
        .map(|v| {
            v.as_str()
                .map(String::from)
                .unwrap_or_else(|| v.to_string())
        })
        .unwrap_or_default();
    let mut metadata = json!({
        "type":"official", "source":"workshop-zip", "file_names":[],
        "default_name":name, "package_name":name, "version":version, "size_bytes":size,
        "is_server":rules.iter().any(|v| v["IsServer"] == true),
        "install_rules":rules, "dependencies":data["Dependencies"]
    });
    let (targets, reason) = selection(&metadata, &package)?;
    if manifest != root.join("Info.json") {
        fs::rename(&manifest, root.join("Info.json"))?;
    }
    if targets.is_empty() {
        metadata["archive_reason"] = reason.into();
        fs::rename(root, output)?;
    } else {
        fs::create_dir(output)?;
        metadata["file_names"] = json!(link_bundle(&root, &targets, output)?);
        metadata["type"] = "pak".into();
        fs::rename(root, output.join("workshop"))?;
    }
    Ok(metadata)
}

pub fn stage(input: &Path, output: &Path, filename: &str, limit: u64) -> Result<Value> {
    if input.metadata()?.len() > limit {
        return Err("MOD 文件太大".into());
    }
    let path = safe_relative(filename)?;
    if path.components().count() != 1 {
        return Err("MOD 文件名无效".into());
    }
    let stem = path.file_stem().unwrap().to_string_lossy();
    match suffix(&path).as_str() {
        "pak" => {
            validate_pak(input)?;
            fs::create_dir(output)?;
            let name = format!("{stem}.pak");
            fs::rename(input, output.join(&name))?;
            Ok(json!({"type":"pak","file_names":[name],"default_name":stem}))
        }
        "zip" => {
            let unpacked = Path::new("unpacked");
            let files = extract(input, unpacked, limit, true)?;
            let mut manifests = files
                .iter()
                .filter(|p| p.file_name().unwrap().eq_ignore_ascii_case("Info.json"));
            if let Some(info) = manifests.next() {
                if manifests.next().is_some() {
                    return Err("压缩包含多个 Info.json，请分别上传官方 MOD".into());
                }
                return workshop(unpacked, info, &files, output);
            }
            fs::create_dir(output)?;
            let names = link_bundle(unpacked, &files, output)?;
            let mut paks = names.iter().filter(|name| name.ends_with(".pak"));
            let first = paks.next().unwrap().strip_suffix(".pak").unwrap();
            let default_name = if paks.next().is_none() { first } else { &stem };
            Ok(json!({"type":"pak","file_names":names,"default_name":default_name}))
        }
        "sig" => Err("请将同名 .pak 和 .sig 打包为 ZIP 后一起上传".into()),
        "ucas" | "utoc" => Err("此 MOD 需要 IoStore，请使用独立 .pak".into()),
        _ => Err("只支持上传 .pak 或 .zip".into()),
    }
}
