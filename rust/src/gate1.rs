use std::collections::HashSet;
use std::fs;
use std::path::{Path, PathBuf};

use chrono::{Local, SecondsFormat};
use serde_json::{Map, Value};

use crate::util::{get_str, pretty_json, read_json, truthy};

const SCHEMA_VERSION: i64 = 1;

fn load_points(path: &Path) -> Result<Vec<Value>, String> {
    let doc = read_json(path)?;
    let points = if doc.is_object() && doc.get("points").is_some() {
        doc.get("points").and_then(|v| v.as_array()).cloned()
    } else {
        doc.as_array().cloned()
    };
    points.ok_or_else(|| format!("{} 里没有 points 数组", path.display()))
}

fn is_subscription(p: &Value) -> bool {
    get_str(p, "billing") == "subscription" && !truthy(p.get("unmetered"))
}

fn snapshot_of(points: &[Value]) -> Value {
    let sub: Vec<&Value> = points.iter().filter(|p| is_subscription(p)).collect();
    let mut models: Vec<String> = points
        .iter()
        .map(|p| get_str(p, "model"))
        .filter(|m| !m.is_empty())
        .collect();
    models.sort();
    models.dedup();
    let nonnull = sub
        .iter()
        .filter(|p| p.get("list_blended_usd_per_mtok").map(|v| !v.is_null()).unwrap_or(false))
        .count();
    serde_json::json!({
        "schemaVersion": SCHEMA_VERSION,
        "generatedAt": Local::now().to_rfc3339_opts(SecondsFormat::Secs, false),
        "points": points.len(),
        "models": models,
        "subscriptionListBlended": {
            "rows": sub.len(),
            "nonnull": nonnull,
        }
    })
}

fn newest_snapshot(research: &Path) -> Option<PathBuf> {
    let mut cands: Vec<(std::time::SystemTime, PathBuf)> = fs::read_dir(research)
        .ok()?
        .flatten()
        .filter(|e| {
            let name = e.file_name().to_string_lossy().to_string();
            name.starts_with("scores-aa-round") && name.ends_with(".json")
        })
        .map(|e| {
            let mtime = e
                .metadata()
                .and_then(|m| m.modified())
                .unwrap_or(std::time::UNIX_EPOCH);
            (mtime, e.path())
        })
        .collect();
    cands.sort_by(|a, b| a.0.cmp(&b.0));
    cands.into_iter().last().map(|(_, p)| p)
}

fn models_of_snapshot(path: &Path) -> Result<HashSet<String>, String> {
    let doc = read_json(path)?;
    let set: HashSet<String> = doc
        .get("scores")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .map(|s| get_str(s, "model"))
                .filter(|m| !m.is_empty())
                .collect()
        })
        .unwrap_or_default();
    Ok(set)
}

#[allow(clippy::too_many_arguments)]
pub fn cmd_check_gate1(
    repo: Option<&str>,
    points: Option<&str>,
    save_baseline: Option<&str>,
    baseline: Option<&str>,
    new_models: Option<&str>,
    allow_no_price: &[String],
    diff_models: Option<&str>,
    snapshot: Option<&str>,
    json_out: Option<&str>,
) -> i32 {
    let root = crate::util::find_root(repo);
    let points_path = match points {
        Some(p) => {
            let pb = PathBuf::from(p);
            if pb.is_absolute() { pb } else { root.join(pb) }
        }
        None => root.join("derived/points.json"),
    };
    let research = root.join("data/research");

    // Mode A: save baseline
    if let Some(sb) = save_baseline {
        if !points_path.is_file() {
            eprintln!("ERROR: 读不到 {}；无法落基线。", points_path.display());
            return 2;
        }
        let pts = match load_points(&points_path) {
            Ok(p) => p,
            Err(e) => {
                eprintln!("ERROR: {}", e);
                return 2;
            }
        };
        let snap = snapshot_of(&pts);
        let out = PathBuf::from(sb);
        if let Some(parent) = out.parent() {
            let _ = fs::create_dir_all(parent);
        }
        if let Err(e) = fs::write(&out, pretty_json(&snap)) {
            eprintln!("ERROR: 写入 {} 失败：{}", out.display(), e);
            return 2;
        }
        let models_len = snap.get("models").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
        let sub_rows = snap.pointer("/subscriptionListBlended/rows").and_then(|v| v.as_u64()).unwrap_or(0);
        let sub_nonnull = snap.pointer("/subscriptionListBlended/nonnull").and_then(|v| v.as_u64()).unwrap_or(0);
        println!(
            "baseline saved: {} | points={} models={} subscription={} list_blended_nonnull={}",
            out.display(),
            snap.get("points").and_then(|v| v.as_u64()).unwrap_or(0),
            models_len,
            sub_rows,
            sub_nonnull
        );
        return 0;
    }

    // Mode B: model set diff
    if let Some(prior_arg) = diff_models {
        let mut prior = PathBuf::from(prior_arg);
        if !prior.is_file() {
            prior = research.join(prior_arg);
        }
        let cur = match snapshot {
            Some(s) => Some(PathBuf::from(s)),
            None => newest_snapshot(&research),
        };
        if !prior.is_file() || cur.is_none() || !cur.as_ref().unwrap().is_file() {
            eprintln!(
                "ERROR: 快照缺失（prior={} current={}）；无法判定。",
                prior.display(),
                cur.map(|c| c.display().to_string()).unwrap_or_else(|| "None".to_string())
            );
            return 2;
        }
        let cur = cur.unwrap();
        let old = match models_of_snapshot(&prior) {
            Ok(s) => s,
            Err(e) => {
                eprintln!("ERROR: {}", e);
                return 2;
            }
        };
        let new = match models_of_snapshot(&cur) {
            Ok(s) => s,
            Err(e) => {
                eprintln!("ERROR: {}", e);
                return 2;
            }
        };
        let mut added: Vec<String> = new.difference(&old).cloned().collect();
        let mut removed: Vec<String> = old.difference(&new).cloned().collect();
        added.sort();
        removed.sort();
        let prior_name = prior.file_name().unwrap_or_default().to_string_lossy().to_string();
        let cur_name = cur.file_name().unwrap_or_default().to_string_lossy().to_string();
        println!("prior={} current={}", prior_name, cur_name);
        println!("added({}): {}", added.len(), crate::util::python_repr_list(&added));
        println!("removed({}): {}", removed.len(), crate::util::python_repr_list(&removed));
        if let Some(jp) = json_out {
            let doc = serde_json::json!({
                "prior": prior_name,
                "current": cur_name,
                "added": added,
                "removed": removed,
            });
            if let Err(e) = fs::write(jp, pretty_json(&doc)) {
                eprintln!("ERROR: 写入 {} 失败：{}", jp, e);
                return 2;
            }
        }
        return 0;
    }

    // Mode C: assertions
    let Some(baseline_arg) = baseline else {
        eprintln!("ERROR: 需要 --save-baseline / --baseline / --diff-models 三者之一。");
        return 2;
    };
    let base_path = PathBuf::from(baseline_arg);
    if !base_path.is_file() || !points_path.is_file() {
        eprintln!(
            "ERROR: 读不到基线或 points.json（baseline={} points={}）；无法判定。",
            base_path.display(),
            points_path.display()
        );
        return 2;
    }
    let base_doc = match read_json(&base_path) {
        Ok(d) => d,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 2;
        }
    };
    if base_doc.get("schemaVersion").and_then(|v| v.as_i64()) != Some(SCHEMA_VERSION) {
        eprintln!(
            "ERROR: 基线 schemaVersion={} 与预期 {} 不符；重新 --save-baseline。",
            base_doc.get("schemaVersion").map(|v| v.to_string()).unwrap_or_default(),
            SCHEMA_VERSION
        );
        return 2;
    }
    let pts = match load_points(&points_path) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 2;
        }
    };
    let now = snapshot_of(&pts);
    let now_models: HashSet<String> = now
        .get("models")
        .and_then(|v| v.as_array())
        .map(|a| a.iter().filter_map(|v| v.as_str().map(|s| s.to_string())).collect())
        .unwrap_or_default();
    let base_models: HashSet<String> = base_doc
        .get("models")
        .and_then(|v| v.as_array())
        .map(|a| a.iter().filter_map(|v| v.as_str().map(|s| s.to_string())).collect())
        .unwrap_or_default();
    let new_models_list: Vec<String> = match new_models {
        Some(s) => s
            .split(',')
            .map(|x| x.trim().to_string())
            .filter(|x| !x.is_empty())
            .collect(),
        None => {
            let mut v: Vec<String> = now_models.difference(&base_models).cloned().collect();
            v.sort();
            v
        }
    };
    let allow: HashSet<String> = allow_no_price.iter().cloned().collect();
    let mut fails: Vec<String> = Vec::new();
    let mut results: Vec<Value> = Vec::new();

    let now_points = now.get("points").and_then(|v| v.as_u64()).unwrap_or(0);
    let base_points = base_doc.get("points").and_then(|v| v.as_u64()).unwrap_or(0);
    let ok1 = now_points >= base_points;
    println!(
        "[{}] 断言1 点数≥上一版: 实际 {} / 期望 ≥{}",
        if ok1 { "PASS" } else { "FAIL" },
        now_points,
        base_points
    );
    results.push(serde_json::json!({
        "assertion": "points_not_decreased",
        "ok": ok1,
        "actual": now_points,
        "expected": base_points,
    }));
    if !ok1 {
        fails.push("点数下降".to_string());
    }

    let missing: Vec<String> = new_models_list
        .iter()
        .filter(|m| !now_models.contains(*m))
        .cloned()
        .collect();
    let ok2 = missing.is_empty();
    println!(
        "[{}] 断言2 新模型出现在 points.json: 本轮新模型 {}{}",
        if ok2 { "PASS" } else { "FAIL" },
        if new_models_list.is_empty() {
            "（无）".to_string()
        } else {
            crate::util::python_repr_list(&new_models_list)
        },
        if missing.is_empty() {
            String::new()
        } else {
            format!("，缺失 {}", crate::util::python_repr_list(&missing))
        }
    );
    results.push(serde_json::json!({
        "assertion": "new_models_present",
        "ok": ok2,
        "newModels": new_models_list,
        "missing": missing,
    }));
    if !ok2 {
        fails.push("新模型缺失".to_string());
    }

    let mut bad_rows: Map<String, Value> = Map::new();
    for m in &new_models_list {
        let rows: Vec<&Value> = pts
            .iter()
            .filter(|p| get_str(p, "model") == *m && is_subscription(p))
            .collect();
        let nonnull = rows
            .iter()
            .filter(|p| p.get("list_blended_usd_per_mtok").map(|v| !v.is_null()).unwrap_or(false))
            .count();
        if allow.contains(m) {
            println!(
                "      · {}: 订阅点 {}/{} 有 list_blended（已列入 --allow-no-price，跳过）",
                m,
                nonnull,
                rows.len()
            );
            continue;
        }
        if !rows.is_empty() && nonnull != rows.len() {
            bad_rows.insert(
                m.clone(),
                serde_json::json!({"rows": rows.len(), "nonnull": nonnull}),
            );
        }
    }
    let ok3 = bad_rows.is_empty();
    println!(
        "[{}] 断言3 新模型订阅点 list_blended 非空: {}（缺 list_blended → 每任务成本走 3.51759 常数回退，前沿会画歪）",
        if ok3 { "PASS" } else { "FAIL" },
        if ok3 {
            "全部非空".to_string()
        } else {
            format!("空值 {}", Value::Object(bad_rows.clone()))
        }
    );
    results.push(serde_json::json!({
        "assertion": "new_models_list_blended",
        "ok": ok3,
        "bad": Value::Object(bad_rows),
    }));
    if !ok3 {
        fails.push("list_blended 为空".to_string());
    }

    let mut allow_sorted: Vec<String> = allow.into_iter().collect();
    allow_sorted.sort();
    let summary = serde_json::json!({
        "schemaVersion": SCHEMA_VERSION,
        "checkedAt": now.get("generatedAt").cloned().unwrap_or(Value::Null),
        "baseline": {"file": base_path.to_string_lossy(), "points": base_points},
        "current": {
            "file": points_path.to_string_lossy(),
            "points": now_points,
            "subscriptionListBlended": now.get("subscriptionListBlended").cloned().unwrap_or(Value::Null),
        },
        "newModels": new_models_list,
        "allowNoPrice": allow_sorted,
        "results": results,
        "passed": fails.is_empty(),
        "failures": fails,
    });
    if let Some(jp) = json_out {
        if let Err(e) = fs::write(jp, pretty_json(&summary)) {
            eprintln!("ERROR: 写入 {} 失败：{}", jp, e);
            return 2;
        }
    }
    if !fails.is_empty() {
        println!("GATE1 FAIL: {}", fails.join("；"));
        return 1;
    }
    println!(
        "GATE1 PASS: 点数 {}（基线 {}），新模型 {}，订阅点 list_blended 非空 {}/{}",
        now_points,
        base_points,
        if new_models_list.is_empty() {
            "（无）".to_string()
        } else {
            crate::util::python_repr_list(&new_models_list)
        },
        now.pointer("/subscriptionListBlended/nonnull").and_then(|v| v.as_u64()).unwrap_or(0),
        now.pointer("/subscriptionListBlended/rows").and_then(|v| v.as_u64()).unwrap_or(0)
    );
    0
}
