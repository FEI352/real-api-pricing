use std::collections::{BTreeMap, HashMap, HashSet};
use std::fs;
use std::path::{Path, PathBuf};
use std::time::UNIX_EPOCH;

use chrono::{DateTime, Local, SecondsFormat, Utc};
use serde_json::{Map, Value};
use walkdir::WalkDir;

use crate::util::{find_root, fnmatch, pretty_json, read_json, sha256_file};

fn is_ignored(rel: &str, patterns: &[String]) -> bool {
    let name = rel.rsplit('/').next().unwrap_or(rel);
    patterns
        .iter()
        .any(|p| fnmatch(rel, p) || fnmatch(name, p))
}

fn data_snapshot(root: &Path) -> Option<String> {
    read_json(&root.join("data/conventions.json"))
        .ok()
        .and_then(|d| d.get("updatedAt").and_then(|v| v.as_str()).map(|s| s.to_string()))
}

fn scan(root: &Path, ignore: &[String]) -> Result<Value, String> {
    let charts = root.join("charts");
    if !charts.is_dir() {
        return Err(format!("charts/ not found under {}", root.display()));
    }
    let mut paths: Vec<PathBuf> = WalkDir::new(&charts)
        .into_iter()
        .flatten()
        .filter(|e| e.file_type().is_file())
        .map(|e| e.path().to_path_buf())
        .collect();
    paths.sort();

    let mut files = Map::new();
    let mut by_dir: BTreeMap<String, usize> = BTreeMap::new();
    let mut total_bytes: u64 = 0;
    for path in paths {
        let rel = path
            .strip_prefix(root)
            .map(|p| p.to_string_lossy().replace('\\', "/"))
            .unwrap_or_else(|_| path.to_string_lossy().to_string());
        if is_ignored(&rel, ignore) {
            continue;
        }
        let meta = fs::metadata(&path).map_err(|e| e.to_string())?;
        let mtime = meta
            .modified()
            .ok()
            .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
            .map(|d| DateTime::<Utc>::from_timestamp(d.as_secs() as i64, 0))
            .flatten()
            .map(|dt| dt.format("%Y-%m-%dT%H:%M:%S+00:00").to_string())
            .unwrap_or_default();
        let sha = sha256_file(&path).map_err(|e| e.to_string())?;
        let size = meta.len();
        total_bytes += size;
        files.insert(
            rel.clone(),
            serde_json::json!({
                "sha256": sha,
                "bytes": size,
                "mtime": mtime,
            }),
        );
        let parent = Path::new(&rel)
            .parent()
            .map(|p| p.to_string_lossy().replace('\\', "/"))
            .unwrap_or_default();
        *by_dir.entry(parent).or_insert(0) += 1;
    }

    let by_dir_val: Map<String, Value> = by_dir
        .into_iter()
        .map(|(k, v)| (k, Value::from(v)))
        .collect();
    let root_name = root
        .file_name()
        .map(|s| s.to_string_lossy().to_string())
        .unwrap_or_default();
    let mut doc = Map::new();
    doc.insert(
        "generatedAt".to_string(),
        Value::String(Local::now().to_rfc3339_opts(SecondsFormat::Secs, false)),
    );
    doc.insert(
        "dataSnapshot".to_string(),
        data_snapshot(root)
            .map(Value::String)
            .unwrap_or(Value::Null),
    );
    doc.insert("root".to_string(), Value::String(root_name));
    doc.insert(
        "ignore".to_string(),
        Value::Array(ignore.iter().map(|s| Value::String(s.clone())).collect()),
    );
    let files_len = files.len();
    doc.insert("files".to_string(), Value::Object(files));
    doc.insert(
        "summary".to_string(),
        serde_json::json!({
            "total": files_len,
            "totalBytes": total_bytes,
            "byDir": Value::Object(by_dir_val),
        }),
    );
    Ok(Value::Object(doc))
}

fn diff(current: &Value, baseline: &Value) -> Value {
    let old = baseline
        .get("files")
        .and_then(|v| v.as_object())
        .cloned()
        .unwrap_or_default();
    let new = current
        .get("files")
        .and_then(|v| v.as_object())
        .cloned()
        .unwrap_or_default();
    let old_keys: HashSet<String> = old.keys().cloned().collect();
    let new_keys: HashSet<String> = new.keys().cloned().collect();
    let mut added: Vec<String> = new_keys.difference(&old_keys).cloned().collect();
    let mut removed: Vec<String> = old_keys.difference(&new_keys).cloned().collect();
    let mut common: Vec<String> = old_keys.intersection(&new_keys).cloned().collect();
    added.sort();
    removed.sort();
    common.sort();
    let mut changed = Vec::new();
    let mut unchanged = Vec::new();
    for k in &common {
        let os = old.get(k).and_then(|v| v.get("sha256")).and_then(|v| v.as_str()).unwrap_or("");
        let ns = new.get(k).and_then(|v| v.get("sha256")).and_then(|v| v.as_str()).unwrap_or("");
        if os != ns {
            changed.push(k.clone());
        } else {
            unchanged.push(k.clone());
        }
    }
    serde_json::json!({
        "added": added,
        "removed": removed,
        "changed": changed,
        "unchanged": unchanged,
        "counts": {
            "added": added_count(&new_keys, &old_keys, true),
            "removed": added_count(&new_keys, &old_keys, false),
            "changed": changed.len(),
            "unchanged": unchanged.len(),
        },
        "baselineGeneratedAt": baseline.get("generatedAt").cloned().unwrap_or(Value::Null),
        "baselineDataSnapshot": baseline.get("dataSnapshot").cloned().unwrap_or(Value::Null),
        "currentDataSnapshot": current.get("dataSnapshot").cloned().unwrap_or(Value::Null),
    })
}

fn added_count(new_keys: &HashSet<String>, old_keys: &HashSet<String>, added: bool) -> usize {
    if added {
        new_keys.difference(old_keys).count()
    } else {
        old_keys.difference(new_keys).count()
    }
}

#[allow(clippy::too_many_arguments)]
pub fn cmd_chart_fingerprint(
    repo_layout: Option<&str>,
    root_opt: Option<&str>,
    compare: Option<&str>,
    write: Option<&str>,
    ignore: &[String],
    show_unchanged: bool,
    json_out: bool,
    quiet: bool,
) -> i32 {
    let root = match root_opt {
        Some(r) => {
            let p = PathBuf::from(r);
            fs::canonicalize(&p).unwrap_or(p)
        }
        None => find_root(repo_layout),
    };
    let current = match scan(&root, ignore) {
        Ok(c) => c,
        Err(e) => {
            eprintln!("{}", e);
            return 1;
        }
    };
    let mut result = Map::new();
    result.insert("fingerprint".to_string(), current.clone());
    result.insert("compare".to_string(), Value::Null);

    if let Some(w) = write {
        let target = if Path::new(w).is_absolute() {
            PathBuf::from(w)
        } else {
            root.join(w)
        };
        if let Some(parent) = target.parent() {
            let _ = fs::create_dir_all(parent);
        }
        if let Err(e) = fs::write(&target, pretty_json(&current)) {
            eprintln!("ERROR: write {} failed: {}", target.display(), e);
            return 1;
        }
        if !quiet {
            let total = current.pointer("/summary/total").and_then(|v| v.as_u64()).unwrap_or(0);
            let total_bytes = current.pointer("/summary/totalBytes").and_then(|v| v.as_u64()).unwrap_or(0);
            println!(
                "wrote {} ({} files, {} bytes, dataSnapshot={})",
                target.display(),
                total,
                total_bytes,
                current.get("dataSnapshot").map(|v| v.to_string()).unwrap_or_default()
            );
        }
    }

    let mut exit_code = 0;
    if let Some(cmp) = compare {
        let baseline_path = if Path::new(cmp).is_absolute() {
            PathBuf::from(cmp)
        } else {
            root.join(cmp)
        };
        if !baseline_path.exists() {
            eprintln!("baseline not found: {}", baseline_path.display());
            return 2;
        }
        let baseline = match read_json(&baseline_path) {
            Ok(b) => b,
            Err(e) => {
                eprintln!("ERROR: {}", e);
                return 1;
            }
        };
        let mut d = diff(&current, &baseline);
        exit_code = if d.pointer("/counts/added").and_then(|v| v.as_u64()).unwrap_or(0) > 0
            || d.pointer("/counts/removed").and_then(|v| v.as_u64()).unwrap_or(0) > 0
            || d.pointer("/counts/changed").and_then(|v| v.as_u64()).unwrap_or(0) > 0
        {
            1
        } else {
            0
        };
        if let Some(obj) = d.as_object_mut() {
            obj.insert("exitCode".to_string(), Value::from(exit_code));
        }
        result.insert("compare".to_string(), d.clone());

        if !quiet {
            println!(
                "baseline {} (generatedAt={}, dataSnapshot={})",
                baseline_path.display(),
                d.get("baselineGeneratedAt").map(|v| v.as_str().unwrap_or("")).unwrap_or(""),
                d.get("baselineDataSnapshot").map(|v| v.as_str().unwrap_or("")).unwrap_or("")
            );
            println!(
                "current  dataSnapshot={} files={}",
                d.get("currentDataSnapshot").map(|v| v.as_str().unwrap_or("")).unwrap_or(""),
                current.pointer("/summary/total").and_then(|v| v.as_u64()).unwrap_or(0)
            );
            let old_files = baseline.get("files").and_then(|v| v.as_object());
            let cur_files = current.get("files").and_then(|v| v.as_object());
            for label in ["added", "removed", "changed"] {
                let list = d.get(label).and_then(|v| v.as_array()).cloned().unwrap_or_default();
                println!("{:<9}: {}", label, list.len());
                for item in list {
                    let rel = item.as_str().unwrap_or("");
                    if label == "changed" {
                        let old_sha = old_files
                            .and_then(|m| m.get(rel))
                            .and_then(|v| v.get("sha256"))
                            .and_then(|v| v.as_str())
                            .unwrap_or("");
                        let new_sha = cur_files
                            .and_then(|m| m.get(rel))
                            .and_then(|v| v.get("sha256"))
                            .and_then(|v| v.as_str())
                            .unwrap_or("");
                        println!(
                            "    {}  {} -> {}",
                            rel,
                            &old_sha[..old_sha.len().min(12)],
                            &new_sha[..new_sha.len().min(12)]
                        );
                    } else {
                        println!("    {}", rel);
                    }
                }
            }
            println!(
                "unchanged: {}",
                d.pointer("/counts/unchanged").and_then(|v| v.as_u64()).unwrap_or(0)
            );
            if show_unchanged {
                if let Some(arr) = d.get("unchanged").and_then(|v| v.as_array()) {
                    for rel in arr {
                        println!("    {}", rel.as_str().unwrap_or(""));
                    }
                }
            }
            println!(
                "verdict  : {}",
                if exit_code == 0 { "NO CHANGE (exit 0)" } else { "CHANGED (exit 1)" }
            );
        }
    }

    if json_out {
        let obj = Value::Object(result.clone());
        print!("{}", pretty_json(&obj));
    }
    let _ = HashMap::<String, String>::new();
    exit_code
}
