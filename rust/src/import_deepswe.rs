use std::collections::HashMap;
use std::fs;
use std::path::Path;

use serde_json::{Map, Value};

use crate::util::{get_f64, get_str, pretty_json, read_json};

const URL: &str = "https://deepswe.datacurve.ai/artifacts/v1.1/leaderboard-live.json";

fn models_map() -> HashMap<&'static str, &'static str> {
    let mut m = HashMap::new();
    let pairs = [
        ("claude-opus-4-8", "claude-opus-4.8"),
        ("claude-sonnet-4-6", "claude-sonnet-4.6"),
        ("gemini-3-1-pro-preview", "gemini-3.1-pro-preview"),
        ("gemini-3-5-flash", "gemini-3.5-flash"),
        ("gemini-3-6-flash", "gemini-3.6-flash"),
        ("gemini-3-7-flash", "gemini-3.7-flash"),
        ("gemini-3-8-flash", "gemini-3.8-flash"),
        ("glm-5-2", "glm-5.2"),
        ("glm-5-3", "glm-5.3"),
        ("glm-5-3-flash", "glm-5.3-flash"),
        ("gpt-5-6-luna", "gpt-5.6-luna"),
        ("gpt-5-6-sol", "gpt-5.6-sol"),
        ("gpt-5-6-terra", "gpt-5.6-terra"),
        ("gpt-5-4", "gpt-5.4"),
        ("gpt-5-5", "gpt-5.5"),
        ("grok-4-5", "grok-4.5"),
        ("grok-4-6", "grok-4.6"),
        ("kimi-k2-7-code", "kimi-k2.7-code"),
        ("qwen3-8-max", "qwen3.8-max"),
        ("muse-spark-1-1", "muse-spark-1.1"),
        ("muse-spark-1-2", "muse-spark-1.2"),
    ];
    for (a, b) in pairs {
        m.insert(a, b);
    }
    m
}

pub fn cmd_import_deepswe(input: &Path, date: &str, output: &Path) -> i32 {
    let data = match read_json(input) {
        Ok(d) => d,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    };
    if get_f64(&data, "n_tasks_in_set") != Some(113.0) {
        eprintln!("ERROR: n_tasks_in_set != 113");
        return 1;
    }
    let mmap = models_map();
    let rows = data.get("rows").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    let mut scores: Vec<Value> = Vec::new();
    for row in &rows {
        let pass = match get_f64(row, "pass_at_1") {
            Some(v) => v,
            None => continue,
        };
        let value = pass * 100.0;
        if !(0.0..=100.0).contains(&value) {
            eprintln!("ERROR: pass_at_1 out of range: {}", value);
            return 1;
        }
        let ci_lo = get_f64(row, "ci_lo").unwrap_or(f64::NAN);
        let ci_hi = get_f64(row, "ci_hi").unwrap_or(f64::NAN);
        if !(ci_lo <= pass && pass <= ci_hi) {
            eprintln!("ERROR: ci_lo <= pass_at_1 <= ci_hi assertion failed");
            return 1;
        }
        let raw_model = get_str(row, "model");
        let model = mmap
            .get(raw_model.as_str())
            .map(|s| s.to_string())
            .unwrap_or(raw_model.clone());
        let harness = get_str(row, "harness");
        let effort = get_str(row, "reasoning_effort");
        let mut secondary = Map::new();
        secondary.insert("agentHarness".into(), Value::String(harness.clone()));
        secondary.insert("reasoningEffort".into(), Value::String(effort.clone()));
        secondary.insert("ciMinus".into(), Value::from(value - ci_lo * 100.0));
        secondary.insert("ciPlus".into(), Value::from(ci_hi * 100.0 - value));
        secondary.insert("ciMethod".into(), row.get("ci_method").cloned().unwrap_or(Value::Null));
        secondary.insert("meanCostUsdPerTask".into(), row.get("mean_cost_usd").cloned().unwrap_or(Value::Null));
        secondary.insert("medianCostPerTaskUsd".into(), row.get("median_cost_usd").cloned().unwrap_or(Value::Null));
        secondary.insert("attempted".into(), row.get("n_attempted").cloned().unwrap_or(Value::Null));
        secondary.insert("passed".into(), row.get("n_passed").cloned().unwrap_or(Value::Null));
        secondary.insert("tasksAttempted".into(), row.get("n_tasks_attempted").cloned().unwrap_or(Value::Null));
        secondary.insert("runs".into(), row.get("n_runs").cloned().unwrap_or(Value::Null));
        secondary.insert("config".into(), row.get("config").cloned().unwrap_or(Value::Null));
        secondary.insert("costBasis".into(), row.get("cost_basis").cloned().unwrap_or(Value::Null));
        scores.push(serde_json::json!({
            "boardId": "deepswe_1_1",
            "model": model,
            "variantLabel": format!("{} - {} ({})", harness, raw_model, effort),
            "score": value,
            "secondary": Value::Object(secondary),
            "source": URL,
            "checkedAt": date,
        }));
    }
    let generated_at = get_str(&data, "generated_at");
    let archive = serde_json::json!({
        "collectedAt": date,
        "generatedAt": generated_at,
        "taskCount": data.get("n_tasks_in_set").cloned().unwrap_or(Value::Null),
        "unit": data.get("unit").cloned().unwrap_or(Value::Null),
        "boards": [{
            "boardId": "deepswe_1_1",
            "name": "DeepSWE v1.1",
            "metric": "Pass@1 %",
            "url": "https://deepswe.datacurve.ai/",
            "snapshotDate": generated_at.chars().take(10).collect::<String>(),
        }],
        "scores": scores,
    });
    if let Some(parent) = output.parent() {
        if !parent.as_os_str().is_empty() {
            let _ = fs::create_dir_all(parent);
        }
    }
    if let Err(e) = fs::write(output, pretty_json(&archive)) {
        eprintln!("ERROR: 写入 {} 失败：{}", output.display(), e);
        return 1;
    }
    println!(
        "{} configurations -> {}",
        archive.get("scores").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0),
        output.display()
    );
    0
}
