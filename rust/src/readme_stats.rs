use std::collections::{HashMap, HashSet};
use std::fs;
use std::path::Path;

use regex::Regex;
use serde_json::Value;

use crate::util::{find_root, get_f64, get_str, read_json};

fn csv_count_rows(root: &Path) -> Vec<HashMap<String, String>> {
    let text = fs::read_to_string(root.join("data/adopted.csv"))
        .map(|s| s.trim_start_matches('\u{feff}').to_string())
        .unwrap_or_default();
    let mut reader = csv::ReaderBuilder::new()
        .has_headers(true)
        .flexible(true)
        .from_reader(text.as_bytes());
    let headers = reader.headers().cloned().unwrap_or_default();
    let mut out = Vec::new();
    for rec in reader.records().flatten() {
        let mut map = HashMap::new();
        for (i, h) in headers.iter().enumerate() {
            map.insert(h.to_string(), rec.get(i).unwrap_or("").to_string());
        }
        out.push(map);
    }
    out
}

fn compute_stats(root: &Path) -> Result<HashMap<String, String>, String> {
    let adopted = csv_count_rows(root);
    let points = read_json(&root.join("derived/points.json"))?;
    let configurations = read_json(&root.join("derived/benchmark-configurations.json"))?;
    let references = read_json(&root.join("derived/benchmark-points.json"))?;

    let points_arr = points.get("points").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    let configs_arr = configurations.as_array().cloned().unwrap_or_default();
    let refs_arr = references.as_array().cloned().unwrap_or_default();
    let boards: Vec<String> = points
        .get("boards")
        .and_then(|v| v.as_object())
        .map(|o| o.keys().cloned().collect())
        .unwrap_or_default();

    let mut stats: HashMap<String, Value> = HashMap::new();
    stats.insert(
        "snapshot".into(),
        points.get("generatedAt").cloned().unwrap_or(Value::Null),
    );
    stats.insert("points_total".into(), Value::from(adopted.len()));
    stats.insert(
        "points_subscription".into(),
        Value::from(adopted.iter().filter(|r| r.get("billing").map(|s| s == "subscription").unwrap_or(false)).count()),
    );
    stats.insert(
        "points_allowance".into(),
        Value::from(
            adopted
                .iter()
                .filter(|r| {
                    r.get("billing").map(|s| s == "subscription").unwrap_or(false)
                        && r.get("monthly_tokens").map(|s| !s.is_empty()).unwrap_or(false)
                })
                .count(),
        ),
    );
    stats.insert(
        "points_unmetered".into(),
        Value::from(adopted.iter().filter(|r| r.get("unmetered").map(|s| s == "true").unwrap_or(false)).count()),
    );
    stats.insert(
        "points_metered".into(),
        Value::from(adopted.iter().filter(|r| r.get("billing").map(|s| s == "metered").unwrap_or(false)).count()),
    );
    stats.insert(
        "points_priced".into(),
        Value::from(
            adopted
                .iter()
                .filter(|r| {
                    r.get("real_usd_per_mtok")
                        .and_then(|s| s.parse::<f64>().ok())
                        .map(|v| v > 0.0)
                        .unwrap_or(false)
                })
                .count(),
        ),
    );
    let prefix_counts = [
        ("plans_opencode_go", "opencode_go"),
        ("plans_command_code_goat", "command_code_goat"),
        ("plans_ollama", "ollama_"),
        ("plans_step_plan", "stepfun_"),
        ("plans_mimo_token", "mimo_token_"),
        ("plans_droid_max", "droid_max"),
    ];
    for (key, prefix) in prefix_counts {
        stats.insert(
            key.into(),
            Value::from(adopted.iter().filter(|r| r.get("plan_id").map(|s| s.starts_with(prefix)).unwrap_or(false)).count()),
        );
    }
    stats.insert("configs_total".into(), Value::from(configs_arr.len()));
    stats.insert("refs_total".into(), Value::from(refs_arr.len()));

    for board in &boards {
        let scored = points_arr
            .iter()
            .filter(|p| p.get(format!("{}__score", board)).map(|v| !v.is_null()).unwrap_or(false))
            .count();
        stats.insert(format!("scored_{}", board), Value::from(scored));
        stats.insert(format!("unscored_{}", board), Value::from(points_arr.len() - scored));
    }
    let mapped_ids: HashSet<String> = refs_arr.iter().map(|r| get_str(r, "configuration_id")).collect();
    for board in &boards {
        let cfgs: Vec<&Value> = configs_arr.iter().filter(|c| get_str(c, "board") == *board).collect();
        stats.insert(format!("configs_{}", board), Value::from(cfgs.len()));
        stats.insert(
            format!("configs_mapped_{}", board),
            Value::from(cfgs.iter().filter(|c| mapped_ids.contains(&get_str(c, "configuration_id"))).count()),
        );
        let models: HashSet<String> = cfgs.iter().map(|c| get_str(c, "model")).collect();
        stats.insert(format!("models_{}", board), Value::from(models.len()));
    }

    Ok(stats
        .into_iter()
        .map(|(k, v)| {
            let s = match v {
                Value::String(s) => s,
                Value::Number(n) => {
                    if let Some(i) = n.as_i64() {
                        i.to_string()
                    } else if let Some(u) = n.as_u64() {
                        u.to_string()
                    } else {
                        n.to_string()
                    }
                }
                Value::Null => "None".to_string(),
                other => other.to_string(),
            };
            (k, s)
        })
        .collect())
}

fn rewrite(
    path: &Path,
    stats: &HashMap<String, String>,
    check: bool,
    stale: &mut Vec<String>,
) -> Result<(), String> {
    let text = fs::read_to_string(path).map_err(|e| format!("{}: {}", path.display(), e))?;
    let re = Regex::new(r"<!--\s*stat:([A-Za-z0-9_]+)\s*-->(.*?)<!--\s*/stat\s*-->").unwrap();
    let mut unknown: Vec<String> = Vec::new();
    let mut out = String::new();
    let mut last = 0usize;
    let fname = path.file_name().map(|s| s.to_string_lossy().to_string()).unwrap_or_default();
    for caps in re.captures_iter(&text) {
        let whole = caps.get(0).unwrap();
        let name = caps.get(1).unwrap().as_str();
        let val = caps.get(2).unwrap();
        out.push_str(&text[last..whole.start()]);
        if let Some(new_val) = stats.get(name) {
            if val.as_str() != new_val {
                stale.push(format!(
                    "{}: {} is '{}', should be '{}'",
                    fname, name, val.as_str(), new_val
                ));
            }
            out.push_str(&text[whole.start()..val.start()]);
            out.push_str(new_val);
            out.push_str(&text[val.end()..whole.end()]);
        } else {
            unknown.push(format!("{}: unknown stat marker '{}'", fname, name));
            out.push_str(whole.as_str());
        }
        last = whole.end();
    }
    out.push_str(&text[last..]);
    if !unknown.is_empty() {
        return Err(unknown.join("\n"));
    }
    if !check && out != text {
        fs::write(path, out).map_err(|e| e.to_string())?;
    }
    Ok(())
}

pub fn cmd_readme_stats(repo: Option<&str>, check: bool) -> i32 {
    let root = find_root(repo);
    let stats = match compute_stats(&root) {
        Ok(s) => s,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    };
    let readmes = [
        root.join("README.md"),
        root.join("README.zh.md"),
        root.join("data/README.md"),
    ];
    let mut stale: Vec<String> = Vec::new();
    for path in &readmes {
        if let Err(e) = rewrite(path, &stats, check, &mut stale) {
            eprintln!("{}", e);
            return 1;
        }
    }
    if check {
        if !stale.is_empty() {
            println!("stale README stat markers:");
            println!("{}", stale.join("\n"));
            return 1;
        }
        println!("PASS: all README stat markers are up to date");
    } else {
        println!(
            "readme_stats: {} marker(s) updated across {} files",
            stale.len(),
            readmes.len()
        );
    }
    0
}
