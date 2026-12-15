use crate::Result;
use std::{
    collections::HashMap,
    fs::{self, File},
    io::{self, BufReader, Read},
    path::{Path, PathBuf},
};
use zip::{ZipArchive, unstable::read::ZipIterable};

pub fn suffix(path: &Path) -> String {
    path.extension()
        .unwrap_or_default()
        .to_string_lossy()
        .to_ascii_lowercase()
}

pub fn safe_relative(name: &str) -> Result<PathBuf> {
    let name = name.replace('\\', "/");
    if name.starts_with('/')
        || name.len() > 4096
        || name
            .chars()
            .any(|c| c.is_control() || r#"<>:"|?*"#.contains(c))
    {
        return Err("压缩包包含不安全路径".into());
    }
    let mut path = PathBuf::new();
    for part in name.split('/').filter(|s| !s.is_empty() && *s != ".") {
        if part.ends_with(['.', ' ']) || part.len() > 255 {
            return Err("压缩包包含不安全路径".into());
        }
        path.push(part);
    }
    if path.as_os_str().is_empty() {
        return Err("压缩包包含空路径".into());
    }
    Ok(path)
}

// Store one component per node instead of copying the full path for
// every ancestor. This also checks the spelling of implicit directories.
#[derive(Default)]
struct Paths {
    entries: HashMap<(usize, String), (usize, Box<str>, bool)>,
}

impl Paths {
    fn register(&mut self, path: &Path, directory: bool) -> Result<()> {
        let mut parent = 0;
        let mut parts = path.iter().peekable();
        while let Some(component) = parts.next() {
            let part = component.to_str().ok_or("压缩包路径编码错误")?;
            let key = (parent, part.to_lowercase());
            let is_dir = directory || parts.peek().is_some();
            if let Some((id, previous, was_dir)) = self.entries.get(&key) {
                if previous.as_ref() != part || !is_dir || !was_dir {
                    return Err("压缩包存在重复路径、大小写或文件目录冲突".into());
                }
                parent = *id;
            } else {
                parent = self.entries.len() + 1;
                self.entries.insert(key, (parent, part.into(), is_dir));
            }
        }
        Ok(())
    }
}

pub fn extract(input: &Path, output: &Path, limit: u64, is_mod: bool) -> Result<Vec<PathBuf>> {
    let mut reader = BufReader::new(File::open(input)?);
    let count = ZipIterable::try_new(&mut reader, Default::default())
        .map_err(|_| "压缩包损坏或使用了不支持的压缩格式")?
        .len();
    if count > if is_mod { 10_000 } else { 100_000 } {
        return Err("压缩包包含过多条目".into());
    }
    let mut archive = ZipArchive::new(reader).map_err(|_| "压缩包损坏或使用了不支持的压缩格式")?;
    if archive.len() != count {
        return Err("压缩包目录重复或条目数不一致".into());
    }
    archive
        .validate_header_consistency()
        .map_err(|_| "压缩包目录重复或文件头不一致")?;
    if archive.has_overlapping_entries()? {
        return Err("压缩包数据范围重叠".into());
    }
    let mut paths = Paths::default();
    let mut entries = Vec::new();
    let mut remaining = limit;
    for index in 0..archive.len() {
        let entry = archive.by_index_raw(index)?;
        let name = entry.name()?;
        let mode = entry.unix_mode().unwrap_or(0) & 0o170000;
        let is_dir = entry.is_dir() || name.as_ref().ends_with('\\') || mode == 0o040000;
        if mode != 0 && mode != if is_dir { 0o040000 } else { 0o100000 } {
            return Err("压缩包不能包含符号链接或特殊文件".into());
        }
        if entry.encrypted() {
            return Err("压缩包不能加密".into());
        }
        if is_dir && matches!(name.as_ref(), "." | "./") {
            continue;
        }
        let relative = safe_relative(name.as_ref())?;
        paths.register(&relative, is_dir)?;
        if is_dir {
            continue;
        }
        if is_mod
            && matches!(
                suffix(&relative).as_str(),
                "app"
                    | "bat"
                    | "cmd"
                    | "com"
                    | "dll"
                    | "dylib"
                    | "exe"
                    | "msi"
                    | "ps1"
                    | "scr"
                    | "sh"
                    | "so"
            )
        {
            return Err("MOD 压缩包包含禁止的可执行文件".into());
        }
        remaining = remaining
            .checked_sub(entry.size())
            .ok_or("压缩包解压后太大")?;
        entries.push((index, relative, entry.size()));
    }
    drop(paths);
    fs::create_dir(output)?;
    let mut files = Vec::with_capacity(entries.len());
    for (index, relative, declared) in entries {
        let destination = output.join(&relative);
        fs::create_dir_all(destination.parent().unwrap())?;
        let mut target = File::create_new(destination)?;
        let mut source = archive.by_index(index)?.take(declared.saturating_add(1));
        if io::copy(&mut source, &mut target)? != declared {
            return Err("压缩包条目实际大小与声明不符".into());
        }
        files.push(relative);
    }
    Ok(files)
}
