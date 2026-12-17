use std::collections::{BTreeMap, HashMap, HashSet};
use std::fs;
use std::path::Path;

use serde_json::{Map, Value};

use crate::util::{find_root, get_f64, get_str, read_json, read_json_or_empty};

const MATRIX_ROW_LIMIT: usize = 200;
const NO_SCORE_NOTE: &str = "无分数 → 该榜图不显示";

fn short(board: &str) -> String {
    match board {
        "aa_intelligence_index" => "aa-intel".to_string(),
        "terminal_bench_4" => "tb4".to_string(),
        "aa_terminal_bench_4" => "tb4-aa".to_string(),
        "arena_code" => "arena-code".to_string(),
        "arena_agent_mode" => "arena-agent".to_string(),
        "aa_coding_agent_index" => "aa-coding".to_string(),
        "open_design_arena" => "open-design".to_string(),
        "deepswe_1_1" => "deepswe".to_string(),
        other => other.chars().take(11).collect(),
    }
}

fn fmt_opt(v: Option<f64>) -> String {
    match v {
        None => "—".to_string(),
        Some(x) => {
            if x.fract() == 0.0 {
                format!("{}", x as i64)
            } else {
                format!("{}", x)
            }
        }
    }
}

fn md_cell(text: &str) -> String {
    text.replace('|', "\\|")
}

fn boards_of(data: &Value) -> Vec<String> {
    data.get("boards")
        .and_then(|v| v.as_object())
        .map(|o| o.keys().cloned().collect())
        .unwrap_or_default()
}

fn models_of(data: &Value) -> Vec<String> {
    let mut set: HashSet<String> = HashSet::new();
    if let Some(points) = data.get("points").and_then(|v| v.as_array()) {
        for p in points {
            set.insert(get_str(p, "model"));
        }
    }
    let mut v: Vec<String> = set.into_iter().collect();
    v.sort();
    v
}

fn load_site(root: &Path) -> Result<(Value, Vec<Value>), String> {
    let site_path = root.join("web/public/data/site.json");
    if !site_path.is_file() {
        return Err(format!(
            "missing {}; run `npm --prefix web run data` first",
            site_path
                .strip_prefix(root)
                .unwrap_or(&site_path)
                .display()
        ));
    }
    let data = read_json(&site_path)?;
    let mut configs: HashMap<String, Value> = HashMap::new();
    if let Some(arr) = data.get("configurations").and_then(|v| v.as_array()) {
        for c in arr {
            configs.insert(get_str(c, "configuration_id"), c.clone());
        }
    }
    let mut joined: Vec<Value> = Vec::new();
    if let Some(arr) = data.get("mappings").and_then(|v| v.as_array()) {
        for m in arr {
            let cid = get_str(m, "configuration_id");
            let Some(cfg) = configs.get(&cid) else {
                return Err(format!("orphan benchmark mapping: {}", cid));
            };
            let mut merged: Map<String, Value> = cfg.as_object().cloned().unwrap_or_default();
            merged.remove("model");
            if let Some(mobj) = m.as_object() {
                for (k, v) in mobj.iter() {
                    merged.insert(k.clone(), v.clone());
                }
            }
            merged.insert("model".to_string(), cfg.get("model").cloned().unwrap_or(Value::Null));
            joined.push(Value::Object(merged));
        }
    }
    Ok((data, joined))
}

fn scored_boards(joined: &[Value]) -> HashMap<String, HashSet<String>> {
    let mut per: HashMap<String, HashSet<String>> = HashMap::new();
    for m in joined {
        if m.get("score").map(|v| !v.is_null()).unwrap_or(false) {
            per.entry(get_str(m, "model"))
                .or_default()
                .insert(get_str(m, "board"));
        }
    }
    per
}

struct BoardStat {
    board: String,
    name: String,
    snapshot: String,
    configurations: usize,
    mappings: usize,
    models: usize,
    best_model: Option<String>,
    best_score: Option<f64>,
    best_variant: Option<String>,
}

fn board_stats(data: &Value, joined: &[Value]) -> Vec<BoardStat> {
    let mut stats = Vec::new();
    for board in boards_of(data) {
        let rows: Vec<&Value> = joined.iter().filter(|m| get_str(m, "board") == board).collect();
        let scored: Vec<&&Value> = rows
            .iter()
            .filter(|m| m.get("score").map(|v| !v.is_null()).unwrap_or(false))
            .collect();
        let mut best: Option<&Value> = None;
        for m in scored.iter() {
            let s = get_f64(m, "score").unwrap_or(f64::NEG_INFINITY);
            if best.is_none() || s > get_f64(best.unwrap(), "score").unwrap_or(f64::NEG_INFINITY) {
                best = Some(m);
            }
        }
        let configs: HashSet<String> = rows.iter().map(|m| get_str(m, "configuration_id")).collect();
        let models: HashSet<String> = scored.iter().map(|m| get_str(m, "model")).collect();
        let binfo = data.get("boards").and_then(|b| b.get(&board));
        stats.push(BoardStat {
            board: board.clone(),
            name: binfo.map(|b| get_str(b, "name")).unwrap_or_default(),
            snapshot: binfo.map(|b| get_str(b, "snapshot")).unwrap_or_default(),
            configurations: configs.len(),
            mappings: rows.len(),
            models: models.len(),
            best_model: best.map(|m| get_str(m, "model")),
            best_score: best.and_then(|m| get_f64(m, "score")),
            best_variant: best.map(|m| get_str(m, "variant")),
        });
    }
    stats
}

fn print_board_stats(data: &Value, joined: &[Value]) {
    println!("== 榜覆盖统计 / board coverage ==");
    println!("{:<24}{:>8}{:>9}{:>7}  best", "board", "configs", "mappings", "models");
    for s in board_stats(data, joined) {
        let best = if s.best_score.is_some() {
            format!(
                "{} · {} · {}",
                fmt_opt(s.best_score),
                s.best_model.clone().unwrap_or_default(),
                s.best_variant.clone().unwrap_or_default()
            )
        } else {
            "—".to_string()
        };
        println!(
            "{:<24}{:>8}{:>9}{:>7}  {}",
            s.board, s.configurations, s.mappings, s.models, best
        );
    }
}

fn print_matrix(data: &Value, joined: &[Value]) {
    let boards = boards_of(data);
    let per = scored_boards(joined);
    let models = models_of(data);
    let scored_models: Vec<String> = models
        .iter()
        .filter(|m| per.get(*m).map(|s| !s.is_empty()).unwrap_or(false))
        .cloned()
        .collect();
    let truncated = models.len() > MATRIX_ROW_LIMIT;
    let shown: Vec<String> = if truncated { scored_models.clone() } else { models.clone() };
    println!();
    println!("== 模型 × 榜 可见性 / visibility (✓ 有分, — 无分) ==");
    let mut header = format!("{:<34}", "model");
    for b in &boards {
        header.push_str(&format!("{:>13}", short(b)));
    }
    header.push_str(&format!("{:>9}", "#boards"));
    println!("{}", header);
    for model in &shown {
        let mut line = format!("{:<34}", model);
        for b in &boards {
            let has = per.get(model).map(|s| s.contains(b)).unwrap_or(false);
            line.push_str(&format!("{:>13}", if has { "✓" } else { "—" }));
        }
        line.push_str(&format!(
            "{:>9}",
            per.get(model).map(|s| s.len()).unwrap_or(0)
        ));
        println!("{}", line);
    }
    println!(
        "legend: {}",
        boards
            .iter()
            .map(|b| format!("{} = {}", short(b), b))
            .collect::<Vec<_>>()
            .join(" | ")
    );
    if truncated {
        println!(
            "(模型数 {} > {}：仅列有分模型 {} 个，其余 {} 个在所有榜均无分)",
            models.len(),
            MATRIX_ROW_LIMIT,
            scored_models.len(),
            models.len() - scored_models.len()
        );
    }
}

fn load_aliases(root: &Path) -> HashMap<String, String> {
    let mut map = HashMap::new();
    if let Ok(doc) = read_json(&root.join("data/models.json")) {
        if let Some(obj) = doc.get("servedModelAliases").and_then(|v| v.as_object()) {
            for (k, v) in obj {
                if let Some(s) = v.as_str() {
                    map.insert(k.clone(), s.to_string());
                }
            }
        }
    }
    map
}

fn query_model(root: &Path, data: &Value, joined: &[Value], model: &str) -> Result<(), String> {
    let boards = boards_of(data);
    let aliases = load_aliases(root);
    let base = aliases.get(model).cloned().unwrap_or_else(|| model.to_string());
    let points: Vec<&Value> = data
        .get("points")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .filter(|p| {
                    let m = get_str(p, "model");
                    m == model || m == base
                })
                .collect()
        })
        .unwrap_or_default();
    let rows: Vec<&Value> = joined
        .iter()
        .filter(|m| {
            let modd = get_str(m, "model");
            modd == model || modd == base
        })
        .collect();
    if points.is_empty() && rows.is_empty() {
        return Err(format!("unknown model: {}（可用 --list-models 查看全部）", model));
    }
    println!("== {} ==", model);
    let mut first = format!("订阅/API 点：{} 个", points.len());
    if !rows.is_empty() {
        first.push_str(&format!(" | 映射：{} 条", rows.len()));
    }
    println!("{}", first);
    let mut with_score: Vec<String> = Vec::new();
    println!();
    println!("{:<24}{:>10}  configuration", "board", "score");
    for board in &boards {
        let bms: Vec<&Value> = rows
            .iter()
            .filter(|m| get_str(m, "board") == *board)
            .cloned()
            .collect();
        let scored: Vec<&&Value> = bms
            .iter()
            .filter(|m| m.get("score").map(|v| !v.is_null()).unwrap_or(false))
            .collect();
        if scored.is_empty() {
            let reason = if bms.is_empty() { "无该榜映射" } else { "有映射但无分数" };
            println!("{:<24}{:>10}  {} → {}", board, "—", reason, NO_SCORE_NOTE);
            continue;
        }
        let mut best = scored[0];
        for m in scored.iter() {
            if get_f64(m, "score").unwrap_or(f64::NEG_INFINITY)
                > get_f64(best, "score").unwrap_or(f64::NEG_INFINITY)
            {
                best = m;
            }
        }
        with_score.push(board.clone());
        println!(
            "{:<24}{:>10}  {}",
            board,
            fmt_opt(get_f64(best, "score")),
            get_str(best, "variant")
        );
    }
    println!();
    let mut with_line = format!("有分榜：{}/{}", with_score.len(), boards.len());
    if !with_score.is_empty() {
        with_line.push_str(&format!("（{}）", with_score.join(", ")));
    }
    println!("{}", with_line);
    let has_sub = points.iter().any(|p| get_str(p, "billing") == "subscription");
    println!(
        "无分也能看到：真实单价轴（默认 X）、完整数据表（分数列空）{}",
        if has_sub { "、月额度视图（订阅点）" } else { "" }
    );
    let times: Vec<Option<f64>> = rows.iter().map(|m| get_f64(m, "response_time_seconds")).collect();
    let numeric_times = times.iter().filter(|t| t.is_some()).count();
    if !rows.is_empty() && numeric_times == 0 {
        println!(
            "任务用时轴：看不到 —— 该模型所有映射配置都没有 response_time_seconds（榜单未发布响应时间/速度档）。"
        );
    } else if !rows.is_empty() {
        println!(
            "任务用时轴：可见（response_time_seconds 覆盖 {}/{} 条映射）。",
            numeric_times,
            times.len()
        );
    }
    let blanks = points
        .iter()
        .filter(|p| p.get("list_blended_usd_per_mtok").map(|v| v.is_null()).unwrap_or(true))
        .count();
    if !points.is_empty() && blanks > 0 {
        println!(
            "每任务成本轴：{}/{} 个点无标价档 → 走 MEDIAN_AA_TASK_MTOK × 真实单价 的常数回退（多 effort 档压到同一 x）。",
            blanks,
            points.len()
        );
    } else if !points.is_empty() {
        println!("每任务成本轴：全部点都有标价档，无常数回退。");
    }
    Ok(())
}

fn build_doc(root: &Path, data: &Value, joined: &[Value]) -> String {
    let now = chrono::Local::now().format("%Y-%m-%d %H:%M %Z");
    let boards = boards_of(data);
    let per = scored_boards(joined);
    let models = models_of(data);
    let scored_models: Vec<String> = models
        .iter()
        .filter(|m| per.get(*m).map(|s| !s.is_empty()).unwrap_or(false))
        .cloned()
        .collect();
    let stats = board_stats(data, joined);
    let truncated = models.len() > MATRIX_ROW_LIMIT;
    let shown: Vec<String> = if truncated { scored_models.clone() } else { models.clone() };

    let rel_site = {
        let p = root.join("web/public/data/site.json");
        p.strip_prefix(root).unwrap_or(&p).display().to_string()
    };
    let mut out: Vec<String> = Vec::new();
    out.push("# 模型 × 榜 可见性矩阵 / Model-by-board visibility".to_string());
    out.push(String::new());
    out.push("> 由 `realplan-rs visibility-matrix --write-docs` 生成，请勿手改。".to_string());
    out.push(format!(
        "> 生成时间：{}；数据：`{}`（generatedAt={}）。",
        now,
        rel_site,
        get_str(data, "generatedAt")
    ));
    out.push(
        "> 口径：mappings 与 configurations 的 join 与 `web/src/loadData.ts` 的 `unpackData()` 完全一致；可见性判据与 `web/src/domain.ts` 一致。"
            .to_string(),
    );
    out.push(String::new());
    out.push("## 1. 榜覆盖统计".to_string());
    out.push(String::new());
    out.push("| 榜 | 名称 | 快照 | 配置数 | 映射数 | 有分模型 | 最高分 |".to_string());
    out.push("| --- | --- | --- | ---: | ---: | ---: | --- |".to_string());
    for s in &stats {
        let best = if s.best_score.is_some() {
            format!(
                "{} · `{}`",
                fmt_opt(s.best_score),
                s.best_model.clone().unwrap_or_default()
            )
        } else {
            "—".to_string()
        };
        out.push(format!(
            "| `{}` | {} | {} | {} | {} | {} | {} |",
            s.board,
            md_cell(&s.name),
            s.snapshot,
            s.configurations,
            s.mappings,
            s.models,
            best
        ));
    }
    out.push(String::new());
    out.push("## 2. 全模型 × 榜 可见性总表".to_string());
    out.push(String::new());
    out.push(format!(
        "`✓` = 该榜有分数（该榜 pareto / 前沿 / 表格可见）；`—` = {}。",
        NO_SCORE_NOTE
    ));
    if truncated {
        out.push(String::new());
        out.push(format!(
            "> 截断规则：模型数超过 {} 时只列「至少一个榜有分」的模型（当前 {} 个模型，其中 {} 个有分），其余 {} 个在所有榜均无分。",
            MATRIX_ROW_LIMIT,
            models.len(),
            scored_models.len(),
            models.len() - scored_models.len()
        ));
    }
    out.push(String::new());
    let mut header = "| 模型 | ".to_string();
    header.push_str(
        &boards
            .iter()
            .map(|b| format!("`{}`", b))
            .collect::<Vec<_>>()
            .join(" | "),
    );
    header.push_str(" | 有分榜数 |");
    out.push(header);
    out.push(format!(
        "| --- | {} | ---: |",
        boards.iter().map(|_| ":-:").collect::<Vec<_>>().join(" | ")
    ));
    for model in &shown {
        let cells = boards
            .iter()
            .map(|b| {
                if per.get(model).map(|s| s.contains(b)).unwrap_or(false) {
                    "✓"
                } else {
                    "—"
                }
            })
            .collect::<Vec<_>>()
            .join(" | ");
        out.push(format!(
            "| `{}` | {} | {} |",
            model,
            cells,
            per.get(model).map(|s| s.len()).unwrap_or(0)
        ));
    }
    out.push(String::new());
    out.push("## 3. 无分也能看到的位置".to_string());
    out.push(String::new());
    out.push("- **真实单价轴**（默认 X）：`real_usd_per_mtok`，任何点都能画，不需要榜分数。".to_string());
    out.push("- **月额度视图**：需要 `monthly_yi`（订阅点），同样不需要榜分数。".to_string());
    out.push("- **完整数据表**：该榜无分的点仍会列出，只是分数列为空。".to_string());
    out.push("- 反面：**能力图 / 前沿图**（Y 轴是榜分数）与 **按榜排序** 只对「该榜有分」的模型有效；`任务用时` 轴需要映射配置的 `response_time_seconds`，`每任务成本` 轴需要 `median_cost_usd_per_task`（缺失时走 `MEDIAN_AA_TASK_MTOK × 真实单价` 常数回退）。".to_string());
    out.push(String::new());
    out.push("## 4. 常见误判（2026-10-08 真实案例）".to_string());
    out.push(String::new());
    let haiku = "claude-haiku-5.5";
    let hb = {
        let mut v: Vec<String> = per.get(haiku).cloned().unwrap_or_default().into_iter().collect();
        v.sort();
        v
    };
    let hrows: Vec<&Value> = joined.iter().filter(|m| get_str(m, "model") == haiku).collect();
    out.push(format!("### 案例 1：「榜单没看到 {}」", haiku));
    out.push(String::new());
    out.push(format!(
        "`{}` 只在 **{}/{}** 个榜有分：{}；其余 {} 个榜没有它的配置映射，所以切到那些榜时图里看不到它——不是数据缺失，也不是过滤问题。",
        haiku,
        hb.len(),
        boards.len(),
        hb.iter().map(|b| format!("`{}`", b)).collect::<Vec<_>>().join("、"),
        boards.len() - hb.len()
    ));
    out.push(String::new());
    out.push("### 案例 2：「任务用时轴没有 Haiku」".to_string());
    out.push(String::new());
    out.push(format!(
        "`{}` 的 {} 条映射配置全部没有 `response_time_seconds`（榜单未发布响应时间/速度档），因此「任务用时」轴上没有任何一行可画；切回「真实单价」轴即可看到（该轴不需要榜分数）。",
        haiku,
        hrows.len()
    ));
    out.push(String::new());
    out.push("## 5. 自查命令".to_string());
    out.push(String::new());
    out.push("```sh".to_string());
    out.push("/usr/local/bin/realplan-rs visibility-matrix --model claude-haiku-5.5".to_string());
    out.push("/usr/local/bin/realplan-rs visibility-matrix            # 全量矩阵".to_string());
    out.push("/usr/local/bin/realplan-rs visibility-matrix --write-docs  # 重新生成本文件".to_string());
    out.push("```".to_string());
    out.push(String::new());
    out.push("不用脚本时，可直接查 join 后的配置：".to_string());
    out.push(String::new());
    out.push("```sh".to_string());
    out.push("node -e \"const d=require('./web/public/data/site.json');const c=Object.fromEntries(d.configurations.map(x=>[x.configuration_id,x]));console.log([...new Set(d.mappings.filter(m=>c[m.configuration_id].model==='claude-haiku-5.5'&&c[m.configuration_id].score!=null).map(m=>c[m.configuration_id].board))].sort())\"".to_string());
    out.push("```".to_string());
    out.push(String::new());
    out.push(format!(
        "（当前快照：{} 个模型 / {} 个榜 / {} 条映射；其中 {} 个模型在所有榜均无分。）",
        models.len(),
        boards.len(),
        joined.len(),
        models.len() - scored_models.len()
    ));
    out.push(String::new());
    out.join("\n")
}

pub fn cmd_visibility_matrix(repo: Option<&str>, model: Option<&str>, list_models: bool, write_docs: bool) -> i32 {
    let root = find_root(repo);
    let (data, joined) = match load_site(&root) {
        Ok(x) => x,
        Err(e) => {
            eprintln!("{}", e);
            return 1;
        }
    };
    if list_models {
        let per = scored_boards(&joined);
        for m in models_of(&data) {
            println!(
                "{:<34}{} boards",
                m,
                per.get(&m).map(|s| s.len()).unwrap_or(0)
            );
        }
        return 0;
    }
    if let Some(m) = model {
        return match query_model(&root, &data, &joined, m) {
            Ok(()) => 0,
            Err(e) => {
                eprintln!("{}", e);
                1
            }
        };
    }
    let rel_site = root
        .join("web/public/data/site.json")
        .strip_prefix(&root)
        .map(|p| p.display().to_string())
        .unwrap_or_else(|_| "web/public/data/site.json".to_string());
    println!(
        "site.json: {} | generatedAt={} | {} points / {} configurations / {} mappings",
        rel_site,
        data.get("generatedAt").map(|v| v.as_str().unwrap_or("")).unwrap_or(""),
        data.get("points").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0),
        data.get("configurations").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0),
        joined.len()
    );
    print_board_stats(&data, &joined);
    print_matrix(&data, &joined);
    if write_docs {
        let doc_path = root.join("docs/VISIBILITY.md");
        let text = build_doc(&root, &data, &joined);
        if let Some(parent) = doc_path.parent() {
            let _ = fs::create_dir_all(parent);
        }
        if let Err(e) = fs::write(&doc_path, &text) {
            eprintln!("ERROR: 写 VISIBILITY.md 失败：{}", e);
            return 1;
        }
        println!();
        println!(
            "wrote docs/VISIBILITY.md: {} lines, {} bytes",
            text.lines().count(),
            text.as_bytes().len()
        );
    }
    0
}

#[allow(dead_code)]
fn _unused(_m: BTreeMap<String, usize>) {}
