use std::collections::{HashMap, HashSet};
use std::fs;
use std::path::Path;
use std::sync::OnceLock;

use regex::Regex;
use serde_json::{json, Map, Value};

use crate::util::{
    find_root, get_bool, get_f64, get_str, inherit_status, pretty_json, py_round, read_json,
    read_text, realplan_bin, truthy, val_str, write_atomic,
};

pub const MODELS_URL: &str = "https://artificialanalysis.ai/leaderboards/models";
pub const AGENTS_URL: &str = "https://artificialanalysis.ai/agents/coding-agents";
pub const UA: &str = "Mozilla/5.0";
pub const BOARD_IDX: &str = "aa_intelligence_index";
pub const BOARD_TB4: &str = "aa_terminal_bench_4";

pub fn raw_decode_value(s: &str) -> Option<(Value, usize)> {
    let mut stream = serde_json::Deserializer::from_str(s).into_iter::<Value>();
    match stream.next() {
        Some(Ok(v)) => Some((v, stream.byte_offset())),
        _ => None,
    }
}

/// Decode self.__next_f.push([1,"..."]) RSC flight chunks and concatenate.
pub fn decode_rsc(html: &str) -> String {
    let marker = "self.__next_f.push([1,";
    let bytes = html.as_bytes();
    let mut parts: Vec<String> = Vec::new();
    let mut i = 0usize;
    while let Some(found) = html[i..].find(marker) {
        let mut j = i + found + marker.len();
        while j < bytes.len() && matches!(bytes[j], b' ' | b'\t' | b'\n') {
            j += 1;
        }
        if j >= bytes.len() || bytes[j] != b'"' {
            i = j;
            continue;
        }
        let mut stream = serde_json::Deserializer::from_str(&html[j..]).into_iter::<String>();
        match stream.next() {
            Some(Ok(chunk)) => {
                let end = stream.byte_offset();
                parts.push(chunk);
                i = j + end;
            }
            _ => {
                i = j;
            }
        }
    }
    parts.concat()
}

pub fn biggest_models_array(text: &str) -> Vec<Value> {
    let re = Regex::new(r#"\[\s*\{"#).unwrap();
    let mut best: Vec<Value> = Vec::new();
    for m in re.find_iter(text) {
        let Some((v, _)) = raw_decode_value(&text[m.start()..]) else {
            continue;
        };
        let Some(arr) = v.as_array() else { continue };
        let Some(first) = arr.first().and_then(|x| x.as_object()) else {
            continue;
        };
        if !(first.contains_key("name")
            && first.contains_key("intelligenceIndex")
            && (first.contains_key("slug") || first.contains_key("release")))
        {
            continue;
        }
        if arr.len() > best.len() {
            best = arr.clone();
        }
    }
    // AA rows carry only release.slug + suffix; derive the flat slug exactly
    // like Go internal/aa/rsc.go (ParseModelsHTML) so downstream slug lookups
    // see the same keys on both engines.
    for row in best.iter_mut() {
        if !get_str(row, "slug").is_empty() {
            continue;
        }
        let release_slug = row
            .get("release")
            .and_then(|v| v.as_object())
            .and_then(|o| o.get("slug"))
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .to_string();
        let suffix = clean_suffix(&get_str(row, "suffix"));
        let slug = match (release_slug.is_empty(), suffix.is_empty()) {
            (false, false) => format!("{}-{}", release_slug, suffix),
            (_, false) => suffix,
            (false, _) => release_slug,
            _ => String::new(),
        };
        if let Some(obj) = row.as_object_mut() {
            obj.insert("slug".to_string(), Value::String(slug));
        }
    }
    best
}

// clean_suffix mirrors Go internal/aa/rsc.go::cleanSuffix:
// lowercase, every run of non-alphanumerics -> "-", trim leading/trailing "-".
pub fn clean_suffix(s: &str) -> String {
    let lower = s.trim().to_lowercase();
    let mut out = String::with_capacity(lower.len());
    let mut pending_dash = false;
    for ch in lower.chars() {
        if ch.is_ascii_alphanumeric() {
            if pending_dash && !out.is_empty() {
                out.push('-');
            }
            out.push(ch);
            pending_dash = false;
        } else {
            pending_dash = true;
        }
    }
    out
}

pub fn fetch_payload() -> Result<Vec<Value>, String> {
    let client = crate::util::http_client(90, UA)?;
    let resp = client
        .get(MODELS_URL)
        .send()
        .map_err(|e| format!("ERROR: 请求 AA models 榜失败：{}", e))?;
    let html = resp
        .text()
        .map_err(|e| format!("ERROR: 读取 AA models 榜响应失败：{}", e))?;
    let payload = biggest_models_array(&decode_rsc(&html));
    if payload.is_empty() {
        return Err("ERROR: 载荷解析为空（页面结构变了？先跑 realplan-rs source-health）".to_string());
    }
    Ok(payload)
}

fn norm_key(s: &str) -> String {
    s.to_lowercase()
        .replace(['-', '.', ' ', '_'], "")
}

fn row_ident(r: &Value) -> String {
    for key in ["slug", "id", "shortName", "name"] {
        let v = get_str(r, key);
        if !v.is_empty() {
            return v;
        }
    }
    String::new()
}

fn py_opt_str(v: Option<&Value>) -> String {
    match v {
        None | Some(Value::Null) => "None".to_string(),
        Some(Value::String(s)) => s.clone(),
        Some(Value::Bool(b)) => (if *b { "True" } else { "False" }).to_string(),
        Some(Value::Number(n)) => n.to_string(),
        Some(other) => other.to_string(),
    }
}

pub fn pick_row<'a>(payload: &'a [Value], model: &str, slug: Option<&str>) -> Result<&'a Value, String> {
    if let Some(slug) = slug {
        for r in payload {
            let r_slug = get_str(r, "slug");
            let r_name = {
                let sn = get_str(r, "shortName");
                if !sn.is_empty() { sn } else { get_str(r, "name") }
            };
            if r_slug == slug || norm_key(&r_name) == norm_key(slug) {
                return Ok(r);
            }
        }
        let near: Vec<String> = payload
            .iter()
            .filter(|r| {
                let s1 = get_str(r, "slug").to_lowercase();
                let s2 = get_str(r, "name").to_lowercase();
                s1.contains(&slug.to_lowercase()) || s2.contains(&slug.to_lowercase())
            })
            .take(5)
            .map(row_ident)
            .collect();
        return Err(format!(
            "ERROR: 载荷里没有 slug={:?}；近似项：{}",
            slug,
            crate::util::python_repr_list(&near)
        ));
    }
    let key = norm_key(model);
    let hits: Vec<&Value> = payload
        .iter()
        .filter(|r| {
            norm_key(&get_str(r, "name")).contains(&key)
                || norm_key(&get_str(r, "shortName")).contains(&key)
                || norm_key(&get_str(r, "slug")).contains(&key)
        })
        .collect();
    if hits.len() != 1 {
        let names: Vec<String> = hits
            .iter()
            .take(8)
            .map(|r| {
                let sn = get_str(r, "shortName");
                let name = if !sn.is_empty() { sn } else { get_str(r, "name") };
                format!("{} ({})", get_str(r, "slug"), name)
            })
            .collect();
        return Err(format!(
            "ERROR: --model {:?} 命中 {} 行，需用 --slug 指定：{}",
            model,
            hits.len(),
            crate::util::python_repr_list(&names)
        ));
    }
    Ok(hits[0])
}

fn num_or_null(v: Option<&Value>) -> Value {
    match v {
        Some(Value::Null) | None => Value::Null,
        Some(x) => x.clone(),
    }
}

pub fn build_snapshot(
    row: &Value,
    payload: &[Value],
    model: &str,
    collected_at: &str,
    _round_no: i32,
) -> Value {
    let mut row_map: Map<String, Value> = row.as_object().cloned().unwrap_or_default();
    if row_map.get("terminalBench40").map(|v| v.is_null()).unwrap_or(true) {
        if let Some(tb4) = row_map
            .get("scores")
            .and_then(|s| s.as_object())
            .and_then(|s| s.get("terminalbench-4-0"))
            .cloned()
        {
            if !tb4.is_null() {
                row_map.insert("terminalBench40".to_string(), tb4);
            }
        }
    }
    let row = Value::Object(row_map);

    let mut ranked: Vec<&Value> = payload
        .iter()
        .filter(|r| get_f64(r, "intelligenceIndex").is_some())
        .collect();
    ranked.sort_by(|a, b| {
        let av = get_f64(a, "intelligenceIndex").unwrap_or(f64::NEG_INFINITY);
        let bv = get_f64(b, "intelligenceIndex").unwrap_or(f64::NEG_INFINITY);
        bv.partial_cmp(&av).unwrap_or(std::cmp::Ordering::Equal)
    });
    let target_ident = row_ident(&row);
    let rank: Option<usize> = ranked
        .iter()
        .position(|r| row_ident(r) == target_ident)
        .map(|i| i + 1);

    let label = {
        let sn = get_str(&row, "shortName");
        if !sn.is_empty() { sn } else { get_str(&row, "name") }
    };
    let intel = get_f64(&row, "intelligenceIndex").unwrap_or(0.0);
    let idx = py_round(intel, 4);
    let row_slug = {
        let s = get_str(&row, "slug");
        if !s.is_empty() { s } else { get_str(&row, "id") }
    };

    let rank_value = match rank {
        Some(r) => Value::from(r as i64),
        None => Value::Null,
    };
    let secondary_idx = json!({
        "configurationRank": rank_value,
        "costPerTaskUsd": match get_f64(&row, "intelligenceIndexCostPerTask") {
            Some(v) => Value::from(py_round(v, 4)),
            None => Value::Null,
        },
        "scoreRoundedDisplay": py_round(intel, 0).round() as i64,
        "intelligenceIndexIsEstimated": num_or_null(row.get("intelligenceIndexIsEstimated")),
        "slug": row_slug,
        "shortName": label,
        "isReasoning": num_or_null(row.get("isReasoning")),
        "deprecated": num_or_null(row.get("deprecated")),
        "modelCreatorName": num_or_null(row.get("modelCreatorName")),
        "effort": Value::Null,
        "terminalBench40": num_or_null(row.get("terminalBench40")),
        "scicode": num_or_null(row.get("scicode")),
        "hle": num_or_null(row.get("hle")),
        "price1mInputTokens": num_or_null(row.get("price1mInputTokens")),
        "price1mOutputTokens": num_or_null(row.get("price1mOutputTokens")),
        "cacheHitPrice": num_or_null(row.get("cacheHitPrice")),
        "intelligenceIndex": Value::from(intel),
        "medianOutputTokensPerSecond": num_or_null(row.get("medianOutputTokensPerSecond")),
        "medianTimeToFirstTokenSeconds": num_or_null(row.get("medianTimeToFirstTokenSeconds")),
        "medianEndToEndResponseTimeSeconds": num_or_null(row.get("medianEndToEndResponseTimeSeconds")),
        "medianReasoningTimeSeconds": num_or_null(row.get("medianReasoningTimeSeconds")),
    });

    let mut scores: Vec<Value> = vec![json!({
        "boardId": BOARD_IDX,
        "model": model,
        "variantLabel": label,
        "score": idx,
        "secondary": secondary_idx,
        "source": MODELS_URL,
        "checkedAt": collected_at,
    })];

    if let Some(tb4) = get_f64(&row, "terminalBench40") {
        let tb4_score = py_round(tb4 * 100.0, 4);
        scores.push(json!({
            "boardId": BOARD_TB4,
            "model": model,
            "variantLabel": format!("Artificial Analysis - {}", label),
            "score": tb4_score,
            "secondary": {
                "configurationRank": rank_value,
                "agentHarness": "Artificial Analysis",
                "reasoningEffort": Value::Null,
                "slug": row_slug,
                "shortName": label,
                "terminalBench40Fraction": tb4,
            },
            "source": MODELS_URL,
            "checkedAt": collected_at,
            "note": "AA 自家 harness 独立实测的 Terminal-Bench 4.0（models 榜载荷 terminalBench40 字段，fraction×100）；与 tbench.ai 官方榜分开计分。",
        }));
    }

    let tb4_pct = get_f64(&row, "terminalBench40").unwrap_or(0.0) * 100.0;
    let supplement_note = format!(
        "{} 于 {} 从 AA models 榜载荷录入：intelligenceIndex {}、Terminal-Bench 4.0 {:.4}%。",
        label, collected_at, idx, tb4_pct
    );

    json!({
        "collectedAt": collected_at,
        "supplement": true,
        "supplementNote": supplement_note,
        "boards": [
            {
                "boardId": BOARD_IDX,
                "name": "Artificial Analysis Intelligence Index v4.3",
                "url": MODELS_URL,
                "metric": "Intelligence Index",
                "snapshotDate": collected_at,
                "note": format!("{} 抓取 AA models 榜载荷中的该模型行。", collected_at),
            },
            {
                "boardId": BOARD_TB4,
                "name": "Terminal-Bench 4.0 (AA)",
                "url": MODELS_URL,
                "metric": "Resolution Rate %",
                "snapshotDate": collected_at,
                "note": "AA 自家 harness 独立实测的 Terminal-Bench 4.0（models 榜载荷 terminalBench40 字段 × 100）。",
            }
        ],
        "scores": scores,
        "rawRecords": {
            "aa_intelligence_index": [row],
            "note": "AA 公开载荷原样留存，供 verify_aa_snapshot.py 交叉核对。",
        }
    })
}

fn register_manifest(root: &Path, name: &str) -> Result<bool, String> {
    let path = root.join("data/research/manifest.json");
    let mut man = read_json(&path)?;
    let obj = man.as_object_mut().ok_or_else(|| "manifest.json 顶层不是对象".to_string())?;
    let arr = obj
        .entry("scoreFiles".to_string())
        .or_insert_with(|| Value::Array(vec![]));
    if let Some(list) = arr.as_array_mut() {
        if list.iter().any(|v| v.as_str() == Some(name)) {
            return Ok(false);
        }
        list.push(Value::String(name.to_string()));
    }
    obj.insert(
        "updatedAt".to_string(),
        Value::String(chrono::Local::now().format("%Y-%m-%d").to_string()),
    );
    write_atomic(&path, pretty_json(&man).as_bytes()).map_err(|e| e.to_string())?;
    Ok(true)
}

fn py_num_repr(v: Option<&Value>) -> String {
    match v {
        None | Some(Value::Null) => "None".to_string(),
        Some(Value::Number(n)) => n.to_string(),
        Some(Value::String(s)) => s.clone(),
        Some(other) => other.to_string(),
    }
}

fn summarise(root: &Path, model: &str) -> Result<(), String> {
    let points_doc = read_json(&root.join("derived/points.json"))
        .map_err(|e| format!("ERROR: 读不到 derived/points.json：{}", e))?;
    let points = points_doc
        .get("points")
        .and_then(|v| v.as_array())
        .cloned()
        .unwrap_or_default();
    let mut rows: Vec<&Value> = points.iter().filter(|p| get_str(p, "model") == model).collect();
    if rows.is_empty() {
        println!(
            "⚠️  derived/points.json 里没有 {} 的订阅行（分数已入库，但没有套餐点引用它）",
            model
        );
        return Ok(());
    }
    let state = read_json(&root.join("data/research/frontier-state.json")).unwrap_or(json!({}));
    let frontier: Vec<(f64, f64)> = state
        .get("cost_frontier")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .filter_map(|p| {
                    Some((get_f64(p, "score")?, get_f64(p, "cost")?))
                })
                .collect()
        })
        .unwrap_or_default();
    rows.sort_by(|a, b| {
        let av = get_f64(a, "real_usd_per_mtok").unwrap_or(f64::INFINITY);
        let bv = get_f64(b, "real_usd_per_mtok").unwrap_or(f64::INFINITY);
        av.partial_cmp(&bv).unwrap_or(std::cmp::Ordering::Equal)
    });
    println!("\n{}：{} 个订阅点", model, rows.len());
    for p in rows {
        let score = p.get(format!("{}__score", BOARD_IDX));
        let cost = p.get(format!("{}__mean_cost_usd_per_task", BOARD_IDX));
        let bench = p.get(format!("{}__benchmark_list_price", BOARD_IDX));
        let real = get_f64(p, "real_usd_per_mtok");
        let task_cost = match (
            cost.and_then(|v| v.as_f64()),
            bench.and_then(|v| v.as_f64()),
            real,
        ) {
            (Some(c), Some(b), Some(r)) if c != 0.0 && b != 0.0 && r != 0.0 => Some(c * r / b),
            _ => None,
        };
        let score_f = score.and_then(|v| v.as_f64()).unwrap_or(0.0);
        let dom = frontier
            .iter()
            .find(|(s, c)| *s >= score_f && *c <= task_cost.unwrap_or(9e9));
        let mark = match dom {
            Some((s, c)) => format!("被 {:.2}分/${:.5} 支配", s, c),
            None => "★ 进成本前沿".to_string(),
        };
        let tc_str = match task_cost {
            Some(v) if v != 0.0 => format!("{}", py_round(v, 5)),
            _ => "None".to_string(),
        };
        println!(
            "  {:<52} 分={} 每任务成本={} {}",
            get_str(p, "id"),
            py_num_repr(score),
            tc_str,
            mark
        );
    }
    Ok(())
}

pub fn cmd_add_score(
    repo: Option<&str>,
    model: &str,
    slug: Option<&str>,
    date: Option<&str>,
    round_no: i32,
    deploy: bool,
    dry_run: bool,
) -> i32 {
    let root = find_root(repo);
    let payload = match fetch_payload() {
        Ok(p) => p,
        Err(e) => {
            eprintln!("{}", e);
            return 1;
        }
    };
    let row = match pick_row(&payload, model, slug) {
        Ok(r) => r,
        Err(e) => {
            eprintln!("{}", e);
            return 1;
        }
    };
    let today = chrono::Local::now().format("%Y-%m-%d").to_string();
    let collected_at = date.unwrap_or(&today);
    let doc = build_snapshot(row, &payload, model, collected_at, round_no);

    let stem_re = Regex::new(r"[^a-z0-9]+").unwrap();
    let replaced = stem_re.replace_all(&model.replace('.', ""), "-").to_string();
    let stem = replaced.trim_matches('-').to_string();
    let out_name = format!("scores-{}-round{}-{}.json", stem, round_no, collected_at);
    let research = root.join("data/research");
    let out = research.join(&out_name);
    if out.exists() {
        eprintln!(
            "ERROR: {} 已存在；确认要覆盖加 --round N 或先删旧档",
            out_name
        );
        return 1;
    }
    let scores = doc.get("scores").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    let label = scores.first().map(|s| get_str(s, "variantLabel")).unwrap_or_default();
    let idx_val = scores.first().and_then(|s| s.get("score")).map(|v| val_str(Some(v))).unwrap_or_default();
    let rank_val = scores
        .first()
        .and_then(|s| s.get("secondary"))
        .and_then(|s| s.get("configurationRank"))
        .map(|v| val_str(Some(v)))
        .unwrap_or_else(|| "None".to_string());
    println!("slug     : {}", {
        let s = get_str(row, "slug");
        if !s.is_empty() { s } else { get_str(row, "id") }
    });
    println!("model    : {}", model);
    println!("label    : {}", label);
    println!("index    : {}  (rank {})", idx_val, rank_val);
    if scores.len() > 1 {
        println!(
            "TB4      : {}%",
            scores.get(1).map(|s| val_str(s.get("score"))).unwrap_or_default()
        );
    }
    println!("file     : data/research/{}", out_name);
    if dry_run {
        println!("\n--dry-run：未写入");
        return 0;
    }
    if let Err(e) = write_atomic(&out, pretty_json(&doc).as_bytes()) {
        eprintln!("ERROR: 写入 {} 失败：{}", out.display(), e);
        return 1;
    }
    match register_manifest(&root, &out_name) {
        Ok(true) => println!("SCORE_FILES: 已注册"),
        Ok(false) => println!("SCORE_FILES: 已存在，跳过"),
        Err(e) => {
            eprintln!("ERROR: 注册 manifest 失败：{}", e);
            return 1;
        }
    }
    let bin = realplan_bin(&root);
    let args = vec!["--repo".to_string(), root.to_string_lossy().to_string(), "compute".to_string()];
    let rc = inherit_status(&bin, &args, Some(&root));
    if rc != 0 {
        eprintln!("ERROR: realplan compute 失败 (exit {})", rc);
        return rc;
    }
    if let Err(e) = summarise(&root, model) {
        eprintln!("{}", e);
        return 1;
    }
    if deploy {
        println!("\n[deploy] 完整图表链 + 前端 + 部署 + 守卫 ...");
        let args = vec!["--repo".to_string(), root.to_string_lossy().to_string(), "update".to_string()];
        let rc = inherit_status(&bin, &args, Some(&root));
        if rc != 0 {
            eprintln!("ERROR: realplan update 失败 (exit {})", rc);
            return rc;
        }
    } else {
        println!("\n下一步：--deploy 或 `realplan update` 后跑 realplan check");
    }
    0
}

// ---- _build/aa_fetch_parse.py ----
pub fn cmd_aa_fetch_parse(input: &str, output: &str) -> i32 {
    let html = match read_text(Path::new(input)) {
        Ok(s) => s,
        Err(e) => {
            eprintln!("ERROR: 读取 {} 失败：{}", input, e);
            return 1;
        }
    };
    let decoded = decode_rsc(&html);
    eprintln!("decoded rsc chars: {}", decoded.chars().count());
    let rows = biggest_models_array(&decoded);
    eprintln!("models rows: {}", rows.len());
    if rows.is_empty() {
        eprintln!("ERROR: 未解析到 models 行（页面结构变了？先跑 realplan-rs source-health）");
        return 1;
    }
    let mut s = serde_json::to_string(&rows).unwrap_or_else(|_| "[]".to_string());
    s.push('\n');
    if let Err(e) = fs::write(output, s) {
        eprintln!("ERROR: 写入 {} 失败：{}", output, e);
        return 1;
    }
    for r in rows.iter().filter(|r| get_str(r, "slug").contains("haiku")) {
        eprintln!(
            "  {}: idx={} est={} tb40={} in={} out={} cache={}",
            get_str(r, "slug"),
            py_opt_str(r.get("intelligenceIndex")),
            py_opt_str(r.get("intelligenceIndexIsEstimated")),
            py_opt_str(r.get("terminalBench40")),
            py_opt_str(r.get("price1mInputTokens")),
            py_opt_str(r.get("price1mOutputTokens")),
            py_opt_str(r.get("cacheHitPrice")),
        );
    }
    0
}

// ---- _build/aa_build_snapshot.py ----
fn effort_of(label: &str) -> Option<String> {
    static RE: OnceLock<Regex> = OnceLock::new();
    let re = RE.get_or_init(|| {
        Regex::new(r"(?i)(xhigh|high|medium|low|max|none|thinking)").unwrap()
    });
    for m in re.find_iter(label) {
        let prev_ok = label[..m.start()]
            .chars()
            .next_back()
            .map(|c| !c.is_ascii_alphanumeric())
            .unwrap_or(true);
        let next_ok = label[m.end()..]
            .chars()
            .next()
            .map(|c| !c.is_ascii_alphanumeric())
            .unwrap_or(true);
        if prev_ok && next_ok {
            return Some(m.as_str().to_lowercase());
        }
    }
    None
}

fn coding_rows(agents_html: &str) -> Vec<Value> {
    let decoded = decode_rsc(agents_html);
    let re = Regex::new(r#"\{"id":""#).unwrap();
    let mut order: Vec<String> = Vec::new();
    let mut out: HashMap<String, Value> = HashMap::new();
    for m in re.find_iter(&decoded) {
        let Some((obj, _)) = raw_decode_value(&decoded[m.start()..]) else {
            continue;
        };
        let Some(map) = obj.as_object() else { continue };
        if !(map.contains_key("displayLabel")
            && map.contains_key("hostModelSlug")
            && map.contains_key("indexScore"))
        {
            continue;
        }
        let id = get_str(&obj, "id");
        if !out.contains_key(&id) {
            order.push(id.clone());
        }
        out.insert(id, obj);
    }
    order.into_iter().filter_map(|k| out.remove(&k)).collect()
}

#[allow(clippy::too_many_arguments)]
pub fn cmd_aa_build_snapshot(
    repo: Option<&str>,
    models_json: &str,
    agents_html: &str,
    collected_at: &str,
    round_no: i32,
    output: Option<&str>,
    priors: &[String],
    new_slugs: &[(String, String)],
    new_hosts: &[(String, String)],
) -> i32 {
    let root = find_root(repo);
    let payload: Vec<Value> = match read_json(Path::new(models_json)) {
        Ok(Value::Array(a)) => a,
        Ok(_) => {
            eprintln!("ERROR: {} 不是 JSON 数组", models_json);
            return 1;
        }
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    };
    let prior_list: Vec<String> = if priors.is_empty() {
        vec![
            "scores-aa-round5-2026-10-01.json".to_string(),
            "scores-aa-round4-2026-09-22.json".to_string(),
        ]
    } else {
        priors.to_vec()
    };
    let mut slug_map: HashMap<String, String> = HashMap::new();
    let mut host_map: HashMap<String, String> = HashMap::new();
    let mut inherited: Vec<Value> = Vec::new();
    for name in &prior_list {
        let path = root.join("data/research").join(name);
        if let Ok(d) = read_json(&path) {
            for s in d.get("scores").and_then(|v| v.as_array()).cloned().unwrap_or_default() {
                let model = get_str(&s, "model");
                let sec = s.get("secondary").cloned().unwrap_or(json!({}));
                let slug = get_str(&sec, "slug");
                if !slug.is_empty() {
                    slug_map.entry(slug).or_insert_with(|| model.clone());
                }
                let host = get_str(&sec, "hostModelSlug");
                if !host.is_empty() {
                    host_map.entry(host).or_insert_with(|| model.clone());
                }
            }
        }
        inherited.push(json!({
            "file": name,
            "inheritedSlugs": slug_map.len(),
            "inheritedHosts": host_map.len(),
        }));
    }
    for (k, v) in new_slugs {
        slug_map.insert(k.clone(), v.clone());
    }
    for (k, v) in new_hosts {
        host_map.insert(k.clone(), v.clone());
    }

    let mut ranked: Vec<&Value> = payload
        .iter()
        .filter(|r| get_f64(r, "intelligenceIndex").is_some())
        .collect();
    ranked.sort_by(|a, b| {
        let av = get_f64(a, "intelligenceIndex").unwrap_or(f64::NEG_INFINITY);
        let bv = get_f64(b, "intelligenceIndex").unwrap_or(f64::NEG_INFINITY);
        bv.partial_cmp(&av).unwrap_or(std::cmp::Ordering::Equal)
    });
    let mut rank: HashMap<String, usize> = HashMap::new();
    for (i, r) in ranked.iter().enumerate() {
        rank.insert(get_str(r, "slug"), i + 1);
    }
    eprintln!("payload {} rows, scored {}", payload.len(), ranked.len());

    let mut scores: Vec<Value> = Vec::new();
    let mut intel_count = 0usize;
    for r in payload.iter() {
        let Some(model) = slug_map.get(&get_str(r, "slug")) else { continue };
        if get_f64(r, "intelligenceIndex").is_none() {
            continue;
        }
        let label = {
            let sn = get_str(r, "shortName");
            if !sn.is_empty() { sn } else { get_str(r, "name") }
        };
        let rank_val = match rank.get(&get_str(r, "slug")) {
            Some(v) => Value::from(*v as i64),
            None => Value::Null,
        };
        let sec = json!({
            "configurationRank": rank_val,
            "costPerTaskUsd": match get_f64(r, "intelligenceIndexCostPerTask") {
                Some(v) => Value::from(py_round(v, 4)),
                None => Value::Null,
            },
            "scoreRoundedDisplay": py_round(get_f64(r, "intelligenceIndex").unwrap_or(0.0), 0).round() as i64,
            "intelligenceIndexIsEstimated": num_or_null(r.get("intelligenceIndexIsEstimated")),
            "slug": get_str(r, "slug"),
            "shortName": label,
            "isReasoning": num_or_null(r.get("isReasoning")),
            "deprecated": num_or_null(r.get("deprecated")),
            "modelCreatorName": num_or_null(r.get("modelCreatorName")),
            "effort": effort_of(&label),
            "terminalBench40": num_or_null(r.get("terminalBench40")),
            "scicode": num_or_null(r.get("scicode")),
            "hle": num_or_null(r.get("hle")),
        });
        let mut s = json!({
            "model": model,
            "boardId": BOARD_IDX,
            "variantLabel": label,
            "score": py_round(get_f64(r, "intelligenceIndex").unwrap_or(0.0), 4),
            "secondary": sec,
            "source": MODELS_URL,
            "checkedAt": collected_at,
        });
        if truthy(r.get("note")) {
            s.as_object_mut()
                .unwrap()
                .insert("note".to_string(), r.get("note").cloned().unwrap());
        }
        scores.push(s);
        intel_count += 1;
    }
    eprintln!("curated intelligence rows: {}", intel_count);

    let mut tb4_count = 0usize;
    for r in payload.iter() {
        let Some(model) = slug_map.get(&get_str(r, "slug")) else { continue };
        let Some(tb4) = get_f64(r, "terminalBench40") else { continue };
        let label = {
            let sn = get_str(r, "shortName");
            if !sn.is_empty() { sn } else { get_str(r, "name") }
        };
        let rank_val = match rank.get(&get_str(r, "slug")) {
            Some(v) => Value::from(*v as i64),
            None => Value::Null,
        };
        scores.push(json!({
            "model": model,
            "boardId": BOARD_TB4,
            "variantLabel": format!("Artificial Analysis - {}", label),
            "score": py_round(tb4 * 100.0, 4),
            "secondary": {
                "configurationRank": rank_val,
                "agentHarness": "Artificial Analysis",
                "reasoningEffort": effort_of(&label),
                "slug": get_str(r, "slug"),
                "shortName": label,
                "terminalBench40Fraction": tb4,
            },
            "source": MODELS_URL,
            "checkedAt": collected_at,
            "note": "AA 自家 harness 独立实测的 Terminal-Bench 4.0（models 榜载荷 terminalBench40 字段，fraction×100）；与 tbench.ai 官方榜分开计分。",
        }));
        tb4_count += 1;
    }
    eprintln!("curated tb4 rows: {}", tb4_count);

    let agents = match read_text(Path::new(agents_html)) {
        Ok(s) => coding_rows(&s),
        Err(e) => {
            eprintln!("ERROR: 读取 {} 失败：{}", agents_html, e);
            return 1;
        }
    };
    let mut ca = 0usize;
    for a in agents.iter() {
        let Some(model) = host_map.get(&get_str(a, "hostModelSlug")) else { continue };
        let ev = a.get("mean").cloned().unwrap_or(json!({}));
        let deepswe = a
            .get("evals")
            .and_then(|v| v.as_array())
            .and_then(|arr| arr.first())
            .and_then(|x| x.get("score"))
            .cloned()
            .unwrap_or(Value::Null);
        let display_model = a
            .get("display")
            .and_then(|d| d.get("model"))
            .cloned()
            .unwrap_or(Value::Null);
        scores.push(json!({
            "model": model,
            "boardId": "aa_coding_agent_index",
            "variantLabel": get_str(a, "displayLabel"),
            "score": py_round(get_f64(a, "indexScore").unwrap_or(0.0) * 100.0, 4),
            "secondary": {
                "configurationRank": Value::Null,
                "agentHarness": get_str(a, "agentName"),
                "provider": num_or_null(a.get("provider")),
                "hostModelSlug": get_str(a, "hostModelSlug"),
                "displayModel": display_model,
                "isUnavailable": num_or_null(a.get("isUnavailable")),
                "variantOf": num_or_null(a.get("variantOf")),
                "deepSWE": deepswe,
                "meanCostUsdPerTask": num_or_null(ev.get("costUsd")),
                "agentWallTimeSec": num_or_null(ev.get("agentWallTimeSec")),
                "meanSteps": num_or_null(ev.get("steps")),
                "meanTotalTokens": num_or_null(ev.get("totalTokens")),
                "cacheHitRate": num_or_null(ev.get("cacheHitRate")),
                "hostConfigId": get_str(a, "id"),
                "versions": num_or_null(a.get("versions")),
            },
            "source": AGENTS_URL,
            "checkedAt": collected_at,
        }));
        ca += 1;
    }
    eprintln!("curated coding rows: {} (of {} configs)", ca, agents.len());

    let mut unmatched: Vec<(String, String)> = agents
        .iter()
        .filter(|a| !host_map.contains_key(&get_str(a, "hostModelSlug")))
        .map(|a| (get_str(a, "hostModelSlug"), get_str(a, "agentName")))
        .collect();
    unmatched.sort();
    unmatched.dedup();
    eprintln!("unmapped coding hosts: {}", unmatched.len());
    for (h, a) in unmatched.iter().take(15) {
        eprintln!("    ({:?}, {:?})", h, a);
    }

    let served_models: HashSet<String> = scores.iter().map(|s| get_str(s, "model")).collect();
    let new_slug_obj: Map<String, Value> = new_slugs
        .iter()
        .map(|(k, v)| (k.clone(), Value::String(v.clone())))
        .collect();
    let mapping_additions = json!({
        "intelligenceSlug": Value::Object(new_slug_obj),
        "codingHost": Value::Object(new_hosts.iter().map(|(k, v)| (k.clone(), Value::String(v.clone()))).collect()),
        "inheritedFiles": inherited,
    });
    let doc = json!({
        "collectedAt": collected_at,
        "revises": format!("data/research/{}", prior_list[0]),
        "revisionNote": "全量刷新 AA models 榜与 coding-agents 页。",
        "extraction": {
            "method": "curl 下载公开 HTML；RSC flight push 载荷解码后取 models 数组（去重按 slug）与 coding-agents 配置数组（按 id 去重）。",
            "tempDir": format!("_build/aa-update-round{}/", round_no),
            "pages": {"modelsLeaderboard": MODELS_URL, "codingAgents": AGENTS_URL},
            "counts": {
                "intelligencePayloadModels": payload.len(),
                "intelligenceScored": ranked.len(),
                "codingConfigurations": agents.len(),
                "adoptedServedModels": served_models.len(),
            },
            "mappingRule": "沿用前序快照的 slug 与 hostModelSlug 映射；新增项见 mappingAdditions，仅精确同名匹配，不做近似。",
            "mappingAdditions": mapping_additions,
        },
        "boards": [
            {
                "boardId": BOARD_IDX,
                "name": "Artificial Analysis Intelligence Index v4.3",
                "url": MODELS_URL,
                "metric": "Intelligence Index",
                "snapshotDate": collected_at,
                "note": "Fresh download; scores from public HTML RSC embedded model payload; page UI rounds to integer.",
            },
            {
                "boardId": "aa_coding_agent_index",
                "name": "Artificial Analysis Coding Agent Index v1.5",
                "url": AGENTS_URL,
                "metric": "Coding Agent Index",
                "snapshotDate": collected_at,
                "note": format!("Fresh download; {} configurations.", agents.len()),
            },
            {
                "boardId": BOARD_TB4,
                "name": "Terminal-Bench 4.0 (AA)",
                "url": MODELS_URL,
                "metric": "Resolution Rate %",
                "snapshotDate": collected_at,
                "note": "AA 自家 harness 独立实测的 Terminal-Bench 4.0：取 models 榜载荷 terminalBench40 字段（fraction×100）；与 tbench.ai 官方榜分开计分。",
            }
        ],
        "scores": scores,
        "unmappedPublicRows": {"aa_coding_agent_index": unmatched.iter().map(|(h,a)| json!([h,a])).collect::<Vec<_>>()},
        "notFound": [],
        "rawRecords": {
            "aa_coding_agent_index": agents,
            "aa_intelligence_index": payload,
            "note": "AA 公开载荷原样留存，供 verify_aa_snapshot.py 交叉核对。",
        }
    });

    let default_out = format!("data/research/scores-aa-round{}-{}.json", round_no, collected_at);
    let out_rel = output.unwrap_or(&default_out);
    let out_path = if Path::new(out_rel).is_absolute() {
        std::path::PathBuf::from(out_rel)
    } else {
        root.join(out_rel)
    };
    if let Some(parent) = out_path.parent() {
        let _ = fs::create_dir_all(parent);
    }
    if let Err(e) = fs::write(&out_path, pretty_json(&doc)) {
        eprintln!("ERROR: 写入 {} 失败：{}", out_path.display(), e);
        return 1;
    }
    println!("written {}", out_rel);

    for s in scores.iter().filter(|s| get_str(s, "model") == "claude-haiku-5.5") {
        println!(
            "  haiku: {} {} {} rank {}",
            get_str(s, "boardId"),
            get_str(s, "variantLabel"),
            py_round(get_f64(s, "score").unwrap_or(0.0), 4),
            s.get("secondary")
                .and_then(|x| x.get("configurationRank"))
                .map(|v| py_opt_str(Some(v)))
                .unwrap_or_else(|| "None".to_string())
        );
    }
    0
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rsc_push(chunk: &str) -> String {
        format!(
            "self.__next_f.push([1,{}])",
            serde_json::to_string(chunk).unwrap()
        )
    }

    #[test]
    fn biggest_models_array_derives_release_slug() {
        let payload = r#"[
            {"name":"Alpha","release":{"slug":"alpha"},"suffix":"High Effort","intelligenceIndex":50.5},
            {"name":"Beta","release":{"slug":"beta"},"intelligenceIndex":null},
            {"name":"Gamma","slug":"gamma-1","intelligenceIndex":10}
        ]"#;
        let html = format!("<html><script>{}</script></html>", rsc_push(payload));
        let rows = biggest_models_array(&decode_rsc(&html));
        assert_eq!(rows.len(), 3);
        assert_eq!(get_str(&rows[0], "slug"), "alpha-high-effort");
        assert_eq!(get_str(&rows[1], "slug"), "beta");
        assert_eq!(get_str(&rows[2], "slug"), "gamma-1");
    }

    #[test]
    fn biggest_models_array_rejects_payload_without_name_index() {
        let payload = r#"[{"name":"NoIndex","release":{"slug":"no-index"}},{"slug":"legacy"}]"#;
        let html = format!("<html><script>{}</script></html>", rsc_push(payload));
        assert!(biggest_models_array(&decode_rsc(&html)).is_empty());
    }

    #[test]
    fn aa_fetch_parse_fails_loudly_on_zero_rows() {
        let dir = tempfile::tempdir().unwrap();
        let input = dir.path().join("aa.html");
        let output = dir.path().join("out.json");
        fs::write(&input, "<html><body>no payload here</body></html>").unwrap();
        let rc = cmd_aa_fetch_parse(
            &input.to_string_lossy(),
            &output.to_string_lossy(),
        );
        assert_eq!(rc, 1, "zero-row parse must be a non-zero exit");
        assert!(!output.exists(), "zero-row parse must not write an empty array");
    }
}
