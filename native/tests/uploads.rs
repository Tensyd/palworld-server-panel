use std::fs::{self, File};
use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Output};
use std::sync::atomic::{AtomicUsize, Ordering};

use serde_json::{Value, json};
use zip::{ZipWriter, write::SimpleFileOptions};

struct Upload(PathBuf);

impl Upload {
    fn new() -> Self {
        static ID: AtomicUsize = AtomicUsize::new(0);
        let root = std::env::temp_dir().join(format!(
            "panel-files-{}-{}",
            std::process::id(),
            ID.fetch_add(1, Ordering::Relaxed)
        ));
        fs::create_dir(&root).unwrap();
        Self(root)
    }

    fn zip(&self, entries: &[(&str, &[u8])]) {
        let mut zip = ZipWriter::new(File::create(self.0.join("upload")).unwrap());
        for (name, body) in entries {
            zip.start_file(*name, SimpleFileOptions::default()).unwrap();
            zip.write_all(body).unwrap();
        }
        zip.finish().unwrap();
    }

    fn run(&self, mode: &str, name: &str, max: &str) -> Output {
        Command::new(env!("CARGO_BIN_EXE_panel-files"))
            .args([mode, name, max])
            .current_dir(&self.0)
            .output()
            .unwrap()
    }

    fn parsed(&self, mode: &str) -> Value {
        let result = self.run(mode, "Example.zip", "100000");
        assert!(
            result.status.success(),
            "{}",
            String::from_utf8_lossy(&result.stderr)
        );
        serde_json::from_slice(&result.stdout).unwrap()
    }
}

impl Drop for Upload {
    fn drop(&mut self) {
        fs::remove_dir_all(&self.0).unwrap();
    }
}

fn pak() -> Vec<u8> {
    let mut data = Vec::from(b"sample".as_slice());
    data.extend(0x5a6f12e1_u32.to_le_bytes());
    data.extend(3_u32.to_le_bytes());
    data.extend(0_u64.to_le_bytes());
    data.extend(6_u64.to_le_bytes());
    data.extend([0; 20]);
    data
}

#[test]
fn validates_direct_pak_index_bounds() {
    let mut bytes = pak();
    for ok in [true, false] {
        let u = Upload::new();
        fs::write(u.0.join("upload"), &bytes).unwrap();
        let result = u.run("mod", "demo.PAK", "100");
        assert_eq!(result.status.success(), ok);
        assert_eq!(u.0.join("content/demo.pak").is_file(), ok);
        bytes[14..22].copy_from_slice(&u64::MAX.to_le_bytes());
    }
}

#[test]
fn workshop_targets_and_archives() {
    for deploy in [true, false] {
        let u = Upload::new();
        let manifest=json!({"PackageName":"示例","InstallRule":[{"Type":"Paks","Targets":["Server"],"IsServer":deploy}]}).to_string();
        u.zip(&[
            ("pkg/info.json", manifest.as_bytes()),
            ("pkg/Server/Example.PAK", &pak()),
            ("pkg/Server/Example.SIG", b"sig"),
            ("pkg/Client/Other.pak", &pak()),
        ]);
        let result = u.parsed("mod");
        let root = u.0.join("content");
        assert_eq!(root.join("Example.pak").is_file(), deploy);
        assert!(!root.join("Other.pak").exists());
        if deploy {
            assert_eq!(result["file_names"], json!(["Example.pak", "Example.sig"]));
            assert!(root.join("workshop/Info.json").is_file());
        } else {
            assert_eq!(result["type"], "official");
            assert!(root.join("Info.json").is_file());
        }
    }
}

#[test]
fn rejects_ambiguous_or_unsupported_mod_bundles() {
    let file = pak();
    for name in [
        "dir/Example.pak",
        "example.PAK",
        "wrong.sig",
        "lib.dll",
        "data.ucas",
        "../unexpected",
        "a/../x",
    ] {
        let u = Upload::new();
        u.zip(&[("Example.pak", &file), (name, &file)]);
        assert_eq!(
            u.run("mod", "a.zip", "10240").status.code(),
            Some(2),
            "{name}"
        );
    }
}

#[test]
fn validates_save_before_extracting() {
    for name in [
        "/Level.sav",
        "../Level.sav",
        r"a\..\Level.sav",
        "C:/Level.sav",
        "a/Level.sav",
    ] {
        let u = Upload::new();
        u.zip(&[(name, b"world")]);
        assert_eq!(u.run("save", "save.zip", "4").status.code(), Some(2));
        assert!(!u.0.join("content").exists());
        if name == "a/Level.sav" {
            assert_eq!(u.parsed("save")["files"], 1);
            assert_eq!(fs::read(u.0.join("content/a/Level.sav")).unwrap(), b"world");
        } else {
            assert_eq!(u.run("save", "save.zip", "100").status.code(), Some(2));
        }
    }
}
