use std::collections::HashMap;
use std::fs;
use std::time::Duration;

use chrono::{SecondsFormat, Utc};
use serde_json::{Map, Value};

use crate::util::{http_client, pretty_json, sha256_bytes};

const UA: &str = "Mozilla/5.0";
const DEFAULT_TIMEOUT: f64 = 90.0;

struct Source {
    id: &'static str,
    url: &'static str,
    /// Each marker is either a single literal or alternatives (any-of).
    markers: Vec<Vec<&'static str>>,
    min_bytes: usize,
    max_bytes: usize,
    require_html: bool,
}

fn sources() -> Vec<Source> {
    vec![
        Source {
            id: "aa_models",
            url: "https://artificialanalysis.ai/leaderboards/models",
            markers: vec![
                vec!["intelligenceIndex"],
                vec!["terminalBench40", "terminalbench-4-0"],
            ],
            min_bytes: 1_200_000,
            max_bytes: 6_000_000,
            require_html: true,
        },
        Source {
            id: "aa_coding_agents",
            url: "https://artificialanalysis.ai/agents/coding-agents",
            markers: vec![vec!["displayLabel"], vec!["indexScore"]],
            min_bytes: 400_000,
            max_bytes: 3_000_000,
            require_html: true,
        },
        Source {
            id: "anthropic_pricing",
            url: "https://www.anthropic.com/claude-haiku-5-5",
            markers: vec![vec!["$0.10"], vec!["claude-haiku-5-5"]],
            min_bytes: 50_000,
            max_bytes: 1_500_000,
            require_html: true,
        },
    ]
}

fn looks_like_html(body: &[u8]) -> bool {
    let head = &body[..body.len().min(512)];
    let text = String::from_utf8_lossy(head);
    let trimmed = text.trim_start().to_lowercase();
    trimmed.starts_with("<!doctype html") || trimmed.starts_with("<html")
}

fn check_source(source: &Source, timeout_secs: f64, url_override: Option<&str>) -> Value {
    let url = url_override.unwrap_or(source.url);
    let mut row = Map::new();
    row.insert("id".into(), Value::String(source.id.into()));
    row.insert("url".into(), Value::String(url.into()));
    row.insert("status".into(), Value::Null);
    row.insert("bytes".into(), Value::from(0));
    row.insert("sha256".into(), Value::Null);
    row.insert("markers_found".into(), Value::Array(vec![]));
    row.insert("missing_markers".into(), Value::Array(vec![]));
    row.insert("verdict".into(), Value::String("undetermined".into()));
    row.insert("reason".into(), Value::String(String::new()));

    let client = match http_client(timeout_secs.max(1.0) as u64, UA) {
        Ok(c) => c,
        Err(e) => {
            row.insert(
                "reason".into(),
                Value::String(format!("请求失败或超时（{}）：无法判定，不当健康", e)),
            );
            return Value::Object(row);
        }
    };
    let resp = match client.get(url).send() {
        Ok(r) => r,
        Err(e) => {
            row.insert(
                "reason".into(),
                Value::String(format!("请求失败或超时（{}）：无法判定，不当健康", e)),
            );
            return Value::Object(row);
        }
    };
    let status = resp.status().as_u16();
    let body = match resp.bytes() {
        Ok(b) => b,
        Err(e) => {
            row.insert(
                "reason".into(),
                Value::String(format!("请求失败或超时（{}）：无法判定，不当健康", e)),
            );
            return Value::Object(row);
        }
    };
    row.insert("status".into(), Value::from(status));
    row.insert("bytes".into(), Value::from(body.len()));
    row.insert("sha256".into(), Value::String(sha256_bytes(&body)));
    if status != 200 {
        row.insert(
            "reason".into(),
            Value::String(format!("HTTP {}（非 200）：无法判定", status)),
        );
        return Value::Object(row);
    }
    if source.require_html && !looks_like_html(&body) {
        row.insert("verdict".into(), Value::String("malformed".into()));
        row.insert(
            "reason".into(),
            Value::String("响应体不是原始 HTML（页面可能已改成 JSON、跳转或人机校验页）".into()),
        );
        return Value::Object(row);
    }
    let text = String::from_utf8_lossy(&body).to_string();
    let mut found: Vec<String> = Vec::new();
    let mut missing: Vec<String> = Vec::new();
    for group in &source.markers {
        let mut hit: Option<&str> = None;
        for opt in group.iter() {
            if text.contains(*opt) {
                hit = Some(*opt);
                break;
            }
        }
        match hit {
            Some(h) => found.push(h.to_string()),
            None => missing.push(group.join("/")),
        }
    }
    row.insert(
        "markers_found".into(),
        Value::Array(found.iter().map(|s| Value::String(s.clone())).collect()),
    );
    row.insert(
        "missing_markers".into(),
        Value::Array(missing.iter().map(|s| Value::String(s.clone())).collect()),
    );
    let mut problems: Vec<String> = Vec::new();
    if !missing.is_empty() {
        problems.push(format!("缺结构标记 {}", crate::util::python_repr_list(&missing)));
    }
    if !(source.min_bytes..=source.max_bytes).contains(&body.len()) {
        problems.push(format!(
            "体积 {} 越界 [{}, {}]",
            body.len(),
            source.min_bytes,
            source.max_bytes
        ));
    }
    if !problems.is_empty() {
        row.insert("verdict".into(), Value::String("malformed".into()));
        row.insert("reason".into(), Value::String(problems.join("；")));
    } else {
        row.insert("verdict".into(), Value::String("healthy".into()));
        row.insert("reason".into(), Value::String("OK".into()));
    }
    Value::Object(row)
}

pub fn cmd_source_health(
    timeout: f64,
    json_path: Option<&str>,
    sources_filter: Option<&str>,
    url_maps: &[String],
) -> i32 {
    let mut wanted: Option<Vec<String>> = sources_filter
        .map(|s| s.split(',').map(|x| x.trim().to_string()).filter(|x| !x.is_empty()).collect());
    let mut overrides: HashMap<String, String> = HashMap::new();
    for item in url_maps {
        let Some((k, v)) = item.split_once('=') else {
            eprintln!("ERROR: --url-map 需要 id=URL 形式，收到 {:?}", item);
            return 2;
        };
        overrides.insert(k.trim().to_string(), v.trim().to_string());
    }
    let all = sources();
    if let Some(w) = wanted.as_mut() {
        let known: Vec<&str> = all.iter().map(|s| s.id).collect();
        let unknown: Vec<String> = w
            .iter()
            .filter(|x| !known.contains(&x.as_str()))
            .cloned()
            .collect();
        if !unknown.is_empty() {
            eprintln!(
                "ERROR: 未知源 id {}（可用：{}）",
                crate::util::python_repr_list(&unknown),
                crate::util::python_repr_list(&known.iter().map(|s| s.to_string()).collect::<Vec<_>>())
            );
            return 2;
        }
    }
    let selected: Vec<&Source> = all
        .iter()
        .filter(|s| {
            wanted
                .as_ref()
                .map(|w| w.iter().any(|x| x == s.id))
                .unwrap_or(true)
        })
        .collect();

    println!(
        "source health: {} source(s), timeout {}s, UA '{}'",
        selected.len(),
        format!("{:?}", timeout),
        UA
    );
    let mut rows: Vec<Value> = Vec::new();
    for s in &selected {
        let row = check_source(s, timeout, overrides.get(s.id).map(|x| x.as_str()));
        let verdict = row.get("verdict").and_then(|v| v.as_str()).unwrap_or("").to_string();
        let id = row.get("id").and_then(|v| v.as_str()).unwrap_or("").to_string();
        let status = match row.get("status") {
            Some(Value::Null) | None => "None".to_string(),
            Some(v) => v.to_string(),
        };
        let bytes = row.get("bytes").and_then(|v| v.as_u64()).unwrap_or(0);
        let found = row
            .get("markers_found")
            .and_then(|v| v.as_array())
            .map(|a| a.len())
            .unwrap_or(0);
        let mark = format!("{}/{}", found, s.markers.len());
        let reason = row.get("reason").and_then(|v| v.as_str()).unwrap_or("");
        println!(
            "  [{:<12}] {:<18} http={:<4} bytes={:<9} markers={:<4} {}",
            verdict, id, status, bytes, mark, reason
        );
        rows.push(row);
    }
    let count = |v: &str| {
        rows.iter()
            .filter(|r| r.get("verdict").and_then(|x| x.as_str()) == Some(v))
            .count()
    };
    let healthy = count("healthy");
    let malformed = count("malformed");
    let undetermined = count("undetermined");
    let failed = malformed + undetermined;
    let payload = serde_json::json!({
        "checkedAt": Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true),
        "timeout": timeout,
        "userAgent": UA,
        "sources": rows,
        "summary": {
            "healthy": healthy,
            "malformed": malformed,
            "undetermined": undetermined,
        },
        "verdict": if failed == 0 { "healthy" } else { "degraded" },
    });
    if let Some(jp) = json_path {
        if let Err(e) = fs::write(jp, pretty_json(&payload)) {
            eprintln!("ERROR: 写入 {} 失败：{}", jp, e);
            return 2;
        }
        println!("json -> {}", jp);
    }
    println!(
        "summary: {} healthy, {} malformed, {} undetermined -> exit {}",
        healthy,
        malformed,
        undetermined,
        if failed > 0 { 2 } else { 0 }
    );
    if failed > 0 {
        println!("exit 2: 本轮不要进入抓取；把失败写进 daily-log 并标 [需人工介入]。");
        2
    } else {
        0
    }
}
