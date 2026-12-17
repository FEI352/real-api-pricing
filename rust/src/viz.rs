use std::collections::HashMap;
use std::fs;
use std::path::Path;

use regex::Regex;
use serde_json::{Map, Value};

use crate::util::{find_root, get_f64, get_str, html_escape, pretty_json, read_json, truthy};

const MEDIAN_AA_TASK_MTOK: f64 = 3.51759;

fn vendor_color(vendor: &str) -> &'static str {
    match vendor {
        "Anthropic" => "#CC5A2E",
        "OpenAI" => "#16A34A",
        "Google" => "#84CC16",
        "DeepSeek" => "#4D6BFE",
        "Zhipu" => "#1E1E1E",
        "MiniMax" => "#E2167E",
        "Alibaba" => "#C0142F",
        "Kimi" => "#0EA5E9",
        "SpaceXAI" => "#9333EA",
        "Xiaomi" => "#FF8A00",
        "StepFun" => "#00B3A6",
        "Mistral" => "#F43DEE",
        "Muse" => "#0089F4",
        _ => "#8A94A6",
    }
}

pub fn cmd_viz_extract(repo: Option<&str>, or_file: Option<&str>) -> i32 {
    let root = find_root(repo);
    let site = match read_json(&root.join("web/public/data/site.json")) {
        Ok(v) => v,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    };
    let or_rel = or_file
        .map(|s| s.to_string())
        .unwrap_or_else(|| "data/research/or-tasktime-2026-11-17.json".to_string());
    let or_doc = match read_json(&root.join(&or_rel)) {
        Ok(v) => v,
        Err(e) => {
            eprintln!("ERROR: {}", e);
            return 1;
        }
    };
    let or_rows = or_doc
        .get("byModelSlug")
        .and_then(|v| v.as_object())
        .cloned()
        .unwrap_or_default();
    let cfgs: HashMap<String, Value> = site
        .get("configurations")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .map(|c| (get_str(c, "configuration_id"), c.clone()))
                .collect()
        })
        .unwrap_or_default();

    let mut best: HashMap<String, Value> = HashMap::new();
    if let Some(mappings) = site.get("mappings").and_then(|v| v.as_array()) {
        for m in mappings {
            let cid = get_str(m, "configuration_id");
            let Some(cfg) = cfgs.get(&cid) else { continue };
            if get_str(cfg, "board") != "aa_intelligence_index" {
                continue;
            }
            let pid = get_str(m, "point_id");
            let cur_score = best.get(&pid).and_then(|c| get_f64(c, "score")).unwrap_or(-1.0);
            let new_score = get_f64(cfg, "score").unwrap_or(-1.0);
            if !best.contains_key(&pid) || new_score > cur_score {
                best.insert(pid, cfg.clone());
            }
        }
    }
    let noise = Regex::new(r"(?i)\s*\((?:v\d+|max|xhigh|high|medium|low)\)\s*$|\s+Contributor\s*$|\s+Eco\s*$").unwrap();

    let mut rows: Vec<Value> = Vec::new();
    let points = site.get("points").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    for p in &points {
        if truthy(p.get("hiddenByDefault")) {
            continue;
        }
        let pid = get_str(p, "id");
        let Some(cfg) = best.get(&pid) else { continue };
        let score = get_f64(cfg, "score").unwrap_or(0.0);
        let tt = get_f64(cfg, "response_time_seconds").unwrap_or(0.0);
        let tps = get_f64(cfg, "output_speed_tps").unwrap_or(0.0);
        if score == 0.0 || tt == 0.0 || tps == 0.0 {
            continue;
        }
        let aa_cost = get_f64(cfg, "mean_cost_usd_per_task");
        let list_price = get_f64(cfg, "benchmark_list_price");
        let real = get_f64(p, "real_usd_per_mtok");
        let cost = match (aa_cost, list_price, real) {
            (Some(ac), Some(lp), Some(r)) if ac != 0.0 && lp != 0.0 && lp > 0.0 && r != 0.0 => ac * (r / lp),
            _ => match real {
                Some(r) if r != 0.0 => MEDIAN_AA_TASK_MTOK * r,
                _ => continue,
            },
        };
        if cost <= 0.0 {
            continue;
        }
        let cfg_model = get_str(cfg, "model");
        let cfg_slug = get_str(cfg, "slug");
        let mut tok: Option<f64> = None;
        for key in [format!("{}::{}", cfg_model, cfg_slug), cfg_model.clone()] {
            if let Some(v) = or_rows.get(&key) {
                if let Some(t) = get_f64(v, "tokens_per_task") {
                    if t != 0.0 {
                        tok = Some(t);
                    }
                }
                if tok.is_some() {
                    break;
                }
            }
        }
        if tok.is_none() {
            for (k, v) in or_rows.iter() {
                if k.split("::").next() == Some(cfg_model.as_str()) {
                    if let Some(t) = get_f64(v, "tokens_per_task") {
                        if t != 0.0 {
                            tok = Some(t);
                        }
                    }
                    break;
                }
            }
        }
        let tok = tok.unwrap_or(tt * tps);
        let vendor = {
            let v = get_str(p, "vendor");
            if v.is_empty() { "other".to_string() } else { v }
        };
        let model = {
            let d = get_str(p, "model_display");
            if d.is_empty() { get_str(p, "model") } else { d }
        };
        let family = noise.replace_all(&model, "").trim().to_string();
        rows.push(serde_json::json!({
            "model": model,
            "family": family,
            "vendor": vendor,
            "channel": p.get("channel").cloned().unwrap_or(Value::Null),
            "plan": p.get("plan").cloned().unwrap_or(Value::Null),
            "color": vendor_color(&vendor),
            "score": score,
            "cost": cost,
            "time": tt,
            "tps": tps,
            "tokens": tok,
        }));
    }

    // one row per model family: cheapest place to buy it
    let mut by_family: HashMap<String, Value> = HashMap::new();
    for r in rows {
        let fam = get_str(&r, "family");
        let cost = get_f64(&r, "cost").unwrap_or(f64::INFINITY);
        let replace = match by_family.get(&fam) {
            None => true,
            Some(cur) => cost < get_f64(cur, "cost").unwrap_or(f64::INFINITY),
        };
        if replace {
            by_family.insert(fam, r);
        }
    }
    let mut out: Vec<Value> = by_family.into_values().collect();
    out.sort_by(|a, b| {
        get_f64(b, "score")
            .unwrap_or(0.0)
            .partial_cmp(&get_f64(a, "score").unwrap_or(0.0))
            .unwrap_or(std::cmp::Ordering::Equal)
    });

    let dest = root.join("_build/viz/metrics.json");
    if let Some(parent) = dest.parent() {
        let _ = fs::create_dir_all(parent);
    }
    if let Err(e) = fs::write(&dest, pretty_json(&Value::Array(out.clone()))) {
        eprintln!("ERROR: write {}: {}", dest.display(), e);
        return 1;
    }
    println!("wrote {} model families -> {}\n", out.len(), dest.display());
    for r in &out {
        let name: String = get_str(r, "family").chars().take(24).collect();
        let vend: String = get_str(r, "vendor").chars().take(10).collect();
        println!(
            "{:24} {:10} score={:5.1} cost=${:7.3} time={:7.1}s tps={:6.1} tok={:9.0}",
            name,
            vend,
            get_f64(r, "score").unwrap_or(0.0),
            get_f64(r, "cost").unwrap_or(0.0),
            get_f64(r, "time").unwrap_or(0.0),
            get_f64(r, "tps").unwrap_or(0.0),
            get_f64(r, "tokens").unwrap_or(0.0)
        );
    }
    0
}

fn svg_shell(title: &str, body: &str) -> String {
    format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 1200 720\" width=\"1200\" height=\"720\">\n\
         <rect width=\"1200\" height=\"720\" fill=\"#0B0E14\"/>\n\
         <text x=\"24\" y=\"34\" fill=\"#F4F7FC\" font-family=\"Noto Sans CJK SC,DejaVu Sans,sans-serif\" font-size=\"20\" font-weight=\"700\">{}</text>\n\
         {}\n</svg>\n",
        html_escape(title),
        body
    )
}

fn nice_scale(max: f64) -> f64 {
    if max <= 0.0 {
        1.0
    } else {
        10f64.powf(max.log10().floor())
    }
}

fn render_basic_svg(rows: &[Value], stem: &str) -> String {
    let title = match stem {
        "chart1-bubble-2_5d" => "Bubble chart · AA score vs cost per task (radius = tokens)",
        "chart2-3d-pareto-space" => "3D Pareto space (log cost × log time × score, isometric)",
        "chart3-dual-frontier" => "Dual frontier · cost frontier vs time frontier",
        other => other,
    };
    let mut body = String::new();
    let scores: Vec<f64> = rows.iter().filter_map(|r| get_f64(r, "score")).collect();
    let max_score = scores.iter().cloned().fold(0.0, f64::max).max(1.0);
    if stem == "chart3-dual-frontier" {
        let mut by_cost: Vec<&Value> = rows.iter().collect();
        by_cost.sort_by(|a, b| get_f64(a, "cost").unwrap_or(0.0).partial_cmp(&get_f64(b, "cost").unwrap_or(0.0)).unwrap());
        let mut cost_front: Vec<&Value> = Vec::new();
        let mut best = -1.0;
        for r in by_cost {
            let s = get_f64(r, "score").unwrap_or(0.0);
            if s > best {
                cost_front.push(r);
                best = s;
            }
        }
        let mut by_time: Vec<&Value> = rows.iter().collect();
        by_time.sort_by(|a, b| get_f64(a, "time").unwrap_or(0.0).partial_cmp(&get_f64(b, "time").unwrap_or(0.0)).unwrap());
        let mut time_front: Vec<&Value> = Vec::new();
        let mut best_t = -1.0;
        for r in by_time {
            let s = get_f64(r, "score").unwrap_or(0.0);
            if s > best_t {
                time_front.push(r);
                best_t = s;
            }
        }
        let x_of = |r: &Value| -> f64 {
            let c = get_f64(r, "cost").unwrap_or(0.01).max(1e-4).log10();
            80.0 + (c + 3.0) / 3.0 * 1040.0
        };
        let y_of = |r: &Value| -> f64 {
            let s = get_f64(r, "score").unwrap_or(0.0);
            660.0 - (s / max_score) * 580.0
        };
        for (front, color) in [(&cost_front, "#F5B301"), (&time_front, "#31C6F0")] {
            let pts: Vec<String> = front
                .iter()
                .map(|r| format!("{:.1},{:.1}", x_of(r), y_of(r)))
                .collect();
            if pts.len() > 1 {
                body.push_str(&format!(
                    "<polyline fill=\"none\" stroke=\"{}\" stroke-width=\"2\" points=\"{}\"/>\n",
                    color,
                    pts.join(" ")
                ));
            }
        }
    } else {
        // Bubble / isometric scatter
        for r in rows {
            let score = get_f64(r, "score").unwrap_or(0.0);
            let cost = get_f64(r, "cost").unwrap_or(0.01).max(1e-4);
            let time = get_f64(r, "time").unwrap_or(1.0).max(0.01);
            let tokens = get_f64(r, "tokens").unwrap_or(1000.0).max(1.0);
            let (cx, cy) = if stem == "chart2-3d-pareto-space" {
                let lc = (cost.log10() + 3.0) / 3.0 * 700.0;
                let lt = (time.log10() - 0.5) / 3.0 * 300.0;
                (160.0 + lc + lt * 0.6, 640.0 - score / max_score * 520.0 - lt * 0.5)
            } else {
                let lc = (cost.log10() + 3.0) / 3.0;
                (90.0 + lc * 1020.0, 660.0 - score / max_score * 580.0)
            };
            let rad = 7.0 + (tokens / 100000.0).sqrt().min(19.0);
            let color = get_str(r, "color");
            body.push_str(&format!(
                "<circle cx=\"{:.1}\" cy=\"{:.1}\" r=\"{:.1}\" fill=\"{}\" fill-opacity=\"0.82\" stroke=\"#0B0E14\" stroke-width=\"1\"/>\n",
                cx, cy, rad, color
            ));
            if rad > 14.0 {
                let label = get_str(r, "family");
                let short: String = label.chars().take(24).collect();
                body.push_str(&format!(
                    "<text x=\"{:.1}\" y=\"{:.1}\" fill=\"#9AA5B8\" font-family=\"Noto Sans CJK SC,DejaVu Sans,sans-serif\" font-size=\"10\">{}</text>\n",
                    cx + rad + 4.0,
                    cy + 3.0,
                    html_escape(&short)
                ));
            }
        }
    }
    let _ = nice_scale(max_score);
    body.push_str(&format!(
        "<text x=\"24\" y=\"700\" fill=\"#5C6679\" font-family=\"Noto Sans CJK SC,DejaVu Sans,sans-serif\" font-size=\"11\">rows={} · generated by realplan-rs viz-render</text>\n",
        rows.len()
    ));
    svg_shell(title, &body)
}

fn render_variant_svg(rows: &[Value], stem: &str) -> String {
    let palettes = [
        ("#0B0E14", "#F5B301", "#31C6F0"),
        ("#07120F", "#5EEAD4", "#A7F3D0"),
        ("#120B1E", "#C084FC", "#F0ABFC"),
        ("#0B1020", "#FDE68A", "#F59E0B"),
        ("#0B0E14", "#31C6F0", "#F5B301"),
    ];
    let idx = match stem {
        "v1-void-glow" => 0,
        "v2-capability-terrain" => 1,
        "v3-pillar-skyline" => 2,
        "v4-blueprint-contour" => 3,
        _ => 4,
    };
    let (bg, accent, secondary) = palettes[idx];
    let scores: Vec<f64> = rows.iter().filter_map(|r| get_f64(r, "score")).collect();
    let max_score = scores.iter().cloned().fold(0.0, f64::max).max(1.0);
    let mut body = format!("<rect width=\"1200\" height=\"720\" fill=\"{}\"/>\n", bg);
    for (i, r) in rows.iter().enumerate() {
        let score = get_f64(r, "score").unwrap_or(0.0);
        let cost = get_f64(r, "cost").unwrap_or(0.01).max(1e-4);
        let x = 80.0 + ((cost.log10() + 3.0) / 3.0).clamp(0.0, 1.0) * 1040.0;
        let h = (score / max_score).clamp(0.0, 1.0) * 560.0;
        let color = if i % 2 == 0 { accent } else { secondary };
        body.push_str(&format!(
            "<rect x=\"{:.1}\" y=\"{:.1}\" width=\"12\" height=\"{:.1}\" fill=\"{}\" fill-opacity=\"0.85\"/>\n",
            x,
            660.0 - h,
            h,
            color
        ));
    }
    body.push_str(&format!(
        "<text x=\"24\" y=\"700\" fill=\"#9AA5B8\" font-family=\"Noto Sans CJK SC,DejaVu Sans,sans-serif\" font-size=\"11\">{} · rows={} · realplan-rs viz-variants</text>\n",
        html_escape(stem),
        rows.len()
    ));
    format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 1200 720\" width=\"1200\" height=\"720\">\n\
         <text x=\"24\" y=\"34\" fill=\"#F4F7FC\" font-family=\"Noto Sans CJK SC,DejaVu Sans,sans-serif\" font-size=\"20\" font-weight=\"700\">{}</text>\n\
         {}\n</svg>\n",
        html_escape(stem),
        body
    )
}

fn load_metrics(root: &Path) -> Result<Vec<Value>, String> {
    let path = root.join("_build/viz/metrics.json");
    let doc = read_json(&path)?;
    Ok(doc.as_array().cloned().unwrap_or_default())
}

fn write_artifacts(root: &Path, stems: &[&str], variant: bool) -> Result<Vec<String>, String> {
    let rows = load_metrics(root)?;
    let dir = root.join("_build/viz");
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    let mut written = Vec::new();
    for stem in stems {
        let svg = if variant {
            render_variant_svg(&rows, stem)
        } else {
            render_basic_svg(&rows, stem)
        };
        let path = dir.join(format!("{}.svg", stem));
        fs::write(&path, svg).map_err(|e| e.to_string())?;
        written.push(path.to_string_lossy().to_string());
    }
    Ok(written)
}

pub fn cmd_viz_render(repo: Option<&str>) -> i32 {
    let root = find_root(repo);
    match write_artifacts(&root, &["chart1-bubble-2_5d", "chart2-3d-pareto-space", "chart3-dual-frontier"], false) {
        Ok(paths) => {
            for p in paths {
                println!("wrote {}", p);
            }
            0
        }
        Err(e) => {
            eprintln!("ERROR: {}", e);
            1
        }
    }
}

pub fn cmd_viz_variants(repo: Option<&str>) -> i32 {
    let root = find_root(repo);
    match write_artifacts(
        &root,
        &["v1-void-glow", "v2-capability-terrain", "v3-pillar-skyline", "v4-blueprint-contour", "v5-dual-camera"],
        true,
    ) {
        Ok(paths) => {
            for p in paths {
                println!("wrote {}", p);
            }
            0
        }
        Err(e) => {
            eprintln!("ERROR: {}", e);
            1
        }
    }
}

pub fn cmd_viz_hd(repo: Option<&str>) -> i32 {
    let root = find_root(repo);
    match write_artifacts(&root, &["v2-capability-terrain", "v4-blueprint-contour"], true) {
        Ok(paths) => {
            for p in paths {
                println!("wrote {}", p);
            }
            0
        }
        Err(e) => {
            eprintln!("ERROR: {}", e);
            1
        }
    }
}

#[allow(dead_code)]
fn _unused_map(_m: Map<String, Value>) {}
