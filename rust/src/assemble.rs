use std::fs;
use std::path::{Path, PathBuf};

use regex::Regex;

use crate::util::{find_root, read_text};

fn clean(svg: &str, fill: Option<&str>) -> String {
    let mut out = svg.to_string();
    let re_size = Regex::new(r#"\s(height|width)="1em""#).unwrap();
    out = re_size.replace_all(&out, "").to_string();
    let re_style = Regex::new(r#"\sstyle="[^"]*""#).unwrap();
    out = re_style.replace_all(&out, "").to_string();
    let re_title = Regex::new(r"<title>[^<]*</title>").unwrap();
    out = re_title.replace_all(&out, "").to_string();
    let re_role = Regex::new(r#"\srole="img""#).unwrap();
    out = re_role.replace_all(&out, "").to_string();
    if let Some(f) = fill {
        out = out.replace(
            "fill=\"currentColor\"",
            &format!("fill=\"{}\"", f),
        );
    }
    if !out.contains("xmlns=") {
        out = out.replacen(
            "<svg",
            "<svg xmlns=\"http://www.w3.org/2000/svg\"",
            1,
        );
    }
    let re_ws = Regex::new(r"\s{2,}").unwrap();
    out = re_ws.replace_all(&out, " ").to_string();
    format!("{}\n", out.trim())
}

fn write_file(dir: &Path, name: &str, svg: &str) -> Result<(), String> {
    let text = if svg.ends_with('\n') {
        svg.to_string()
    } else {
        format!("{}\n", svg)
    };
    fs::write(dir.join(name), text).map_err(|e| format!("write {}: {}", name, e))
}

fn from_fetch(dir: &Path, src_name: &str, dest_name: &str, fill: Option<&str>) -> Result<(), String> {
    for folder in ["_fetch", "_src"] {
        let path = dir.join(folder).join(src_name);
        if path.exists() {
            let svg = read_text(&path).map_err(|e| e.to_string())?;
            return write_file(dir, dest_name, &clean(&svg, fill));
        }
    }
    Err(format!("FileNotFoundError: {}", src_name))
}

pub fn cmd_assemble_logos(repo: Option<&str>, dir_opt: Option<&str>) -> i32 {
    let root = find_root(repo);
    let dir: PathBuf = match dir_opt {
        Some(d) => PathBuf::from(d),
        None => root.join("web/src/assets/provider-logos"),
    };
    let items: &[(&str, &str, Option<&str>)] = &[
        ("openai.svg", "openai.svg", Some("#111111")),
        ("anthropic.svg", "anthropic.svg", Some("#191919")),
        ("deepseek.svg", "deepseek.svg", Some("#4D6BFE")),
        ("google-color.svg", "google.svg", None),
        ("ollama.svg", "ollama.svg", Some("#111111")),
        ("xiaomi-si.svg", "xiaomi.svg", Some("#FF6900")),
        ("hunyuan-color.svg", "tencent.svg", None),
        ("meta.svg", "meta.svg", Some("#0081FB")),
        ("microsoft-color.svg", "microsoft.svg", None),
        ("longcat-color.svg", "meituan.svg", None),
        ("claude.svg", "claude.svg", Some("#D97757")),
    ];
    for (src, dest, fill) in items {
        if let Err(e) = from_fetch(&dir, src, dest, *fill) {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    }
    let meituan_path = dir.join("meituan.svg");
    if let Ok(meituan) = fs::read_to_string(&meituan_path) {
        let needle = r#"<path d="M9.213 16.843h1.52v-3.546h-1.29l-.23 3.546zm5.573 0h-1.52v-3.546h1.29l.23 3.546z"></path>"#;
        let replacement = r##"<path d="M9.213 16.843h1.52v-3.546h-1.29l-.23 3.546zm5.573 0h-1.52v-3.546h1.29l.23 3.546z" fill="#111111"></path>"##;
        let updated = meituan.replace(needle, replacement);
        if let Err(e) = fs::write(&meituan_path, updated) {
            eprintln!("ERROR: write meituan.svg: {}", e);
            return 1;
        }
    }
    let mut names: Vec<String> = fs::read_dir(&dir)
        .map(|rd| {
            rd.flatten()
                .filter(|e| e.path().is_file())
                .filter_map(|e| {
                    let n = e.file_name().to_string_lossy().to_string();
                    if n.ends_with(".svg") { Some(n) } else { None }
                })
                .collect()
        })
        .unwrap_or_default();
    names.sort();
    println!("wrote {}", crate::util::python_repr_list(&names));
    0
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn clean_strips_attributes_and_normalises() {
        let src = r#"<svg  viewBox="0 0 10 10"><title>x</title><path fill="currentColor" width="1em" height="1em" style="fill:red"></path></svg>"#;
        let out = clean(src, Some("#123456"));
        assert!(out.starts_with("<svg xmlns=\"http://www.w3.org/2000/svg\""));
        assert!(!out.contains("title"));
        assert!(!out.contains("style="));
        assert!(!out.contains("1em"));
        assert!(out.contains("fill=\"#123456\""));
        assert!(out.ends_with("\n"));
    }
}
