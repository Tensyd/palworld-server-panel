//! One invocation per upload. The caller owns a fresh private working directory
//! and publishes "content" only after this process exits successfully.
mod archive;
mod mods;

use serde_json::{Value, json};
use std::{env, error::Error, path::Path, process::ExitCode};

type Result<T> = std::result::Result<T, Box<dyn Error>>;

fn process() -> Result<Value> {
    let mut args = env::args().skip(1);
    let mode = args.next().ok_or("缺少上传类型")?;
    let name = args.next().ok_or("缺少文件名")?;
    let limit: u64 = args.next().ok_or("缺少解包上限")?.parse()?;
    let input = Path::new("upload");
    let output = Path::new("content");
    if !input.symlink_metadata()?.is_file() || input.metadata()?.len() == 0 {
        return Err("上传文件为空或无效".into());
    }
    let extension = archive::suffix(Path::new(&name));
    match mode.as_str() {
        "save" if extension == "zip" => {
            let files = archive::extract(input, output, limit, false)?;
            if !files.iter().any(|file| file.ends_with("Level.sav")) {
                return Err("上传包里没有找到 Level.sav".into());
            }
            Ok(json!({"files":files.len()}))
        }
        "save" => Err("目前只支持上传 .zip 存档包".into()),
        "mod" => mods::stage(input, output, &name, limit),
        _ => Err("未知上传类型".into()),
    }
}

fn main() -> ExitCode {
    if env::args().nth(1).as_deref() == Some("--version") {
        println!("panel-files {}", env!("CARGO_PKG_VERSION"));
        return ExitCode::SUCCESS;
    }
    match process() {
        Ok(metadata) => {
            println!("{metadata}");
            ExitCode::SUCCESS
        }
        Err(error) => {
            eprintln!("{error}");
            ExitCode::from(2)
        }
    }
}
