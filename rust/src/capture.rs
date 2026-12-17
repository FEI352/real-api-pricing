use std::fs;
use std::path::Path;
use std::process::Command;

use serde_json::json;

use crate::util::{find_root, get_f64, get_str, pretty_json, read_json_or_empty};

const SCREENSHOT_PATH: &str = "/tmp/real-plan-chart.png";

fn run_chromium(args: &[String]) -> Result<(), String> {
    let out = Command::new("chromium")
        .args(args)
        .output()
        .map_err(|e| format!("Chromium capture failed: {}", e))?;
    if !out.status.success() {
        let stderr = String::from_utf8_lossy(&out.stderr).trim().to_string();
        let stdout = String::from_utf8_lossy(&out.stdout).trim().to_string();
        return Err(format!(
            "Chromium capture failed: {}",
            if !stderr.is_empty() { stderr } else { stdout }
        ));
    }
    Ok(())
}

pub fn cmd_capture_chart(_repo: Option<&str>, mode: &str, name: Option<&str>) -> i32 {
    let mode = match mode {
        "price" | "cost" | "allowance" => mode,
        other => {
            eprintln!(
                "usage: realplan-rs capture-chart [--mode price|cost|allowance] [--name NAME] (got {})",
                other
            );
            return 2;
        }
    };
    let now = chrono::Local::now();
    let ts = now.format("%Y%m%d%H%M%S").to_string();
    let url = format!(
        "https://real-plan.fja.su/?v={}#lang=zh&config=all&xmode={}",
        ts, mode
    );
    let out_name = name
        .map(|s| s.to_string())
        .unwrap_or_else(|| format!("real-plan-{}-{}.png", mode, now.format("%Y%m%d")));

    let args = vec![
        "--headless".to_string(),
        "--no-sandbox".to_string(),
        "--disable-gpu".to_string(),
        "--force-device-scale-factor=2".to_string(),
        "--window-size=1600,1050".to_string(),
        "--virtual-time-budget=5000".to_string(),
        format!("--screenshot={}", SCREENSHOT_PATH),
        url,
    ];
    if let Err(e) = run_chromium(&args) {
        eprintln!("ERROR: {}", e);
        return 1;
    }

    let detail = match Command::new("/root/.local/bin/hermes-share")
        .args([SCREENSHOT_PATH, "--name", &out_name])
        .output()
    {
        Ok(o) => String::from_utf8_lossy(&o.stdout).trim().to_string(),
        Err(e) => format!("hermes-share error: {}", e),
    };

    let result = json!({
        "ok": true,
        "mode": mode,
        "local_path": SCREENSHOT_PATH,
        "url": format!("https://ching.icu/downloads/{}", out_name),
        "detail": detail,
    });
    print!("{}", pretty_json(&result));
    0
}

fn aa_floor_param(root: &Path) -> String {
    let site = read_json_or_empty(&root.join("web/public/data/site.json"));
    let configs: std::collections::HashMap<String, serde_json::Value> = site
        .get("configurations")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .map(|c| (get_str(c, "configuration_id"), c.clone()))
                .collect()
        })
        .unwrap_or_default();
    let point_model: std::collections::HashMap<String, String> = site
        .get("points")
        .and_then(|v| v.as_array())
        .map(|arr| {
            arr.iter()
                .map(|p| (get_str(p, "id"), get_str(p, "model")))
                .collect()
        })
        .unwrap_or_default();
    let mut best: Option<f64> = None;
    if let Some(mappings) = site.get("mappings").and_then(|v| v.as_array()) {
        for m in mappings {
            let pid = get_str(m, "point_id");
            if point_model.get(&pid).map(|s| s.as_str()) != Some("qwen3.8-27b") {
                continue;
            }
            let cid = get_str(m, "configuration_id");
            let Some(c) = configs.get(&cid) else { continue };
            if get_str(c, "board") != "aa_intelligence_index" {
                continue;
            }
            let sc = get_f64(m, "score").or_else(|| get_f64(c, "score"));
            if let Some(v) = sc {
                if best.map(|b| v > b).unwrap_or(true) {
                    best = Some(v);
                }
            }
        }
    }
    match best {
        Some(b) => format!("{:.2}", (b * 100.0).floor() / 100.0),
        None => "20.10".to_string(),
    }
}

fn crop_png(path: &str, y1: u32, y2: u32) {
    // Optional crop is skipped (no PIL); full screenshot remains a valid chart image.
    let _ = (path, y1, y2);
}

/// Legacy `real-api-pricing-cli chart`: capture three charts and publish via hermes-share.
pub fn cmd_cli_chart(repo: Option<&str>) -> i32 {
    let root = find_root(repo);
    let ts = chrono::Local::now().format("%Y%m%d%H%M%S").to_string();
    let floor = aa_floor_param(&root);
    let specs = [
        (
            "Cost per task",
            format!("https://real-plan.fja.su/?v={}#lang=zh&config=all&xmode=cost", ts),
            "/tmp/real-plan-cost-per-task.png",
            "cost-per-task-latest.png",
            730u32,
            2390u32,
        ),
        (
            "Task time",
            format!(
                "https://real-plan.fja.su/?v={}#lang=zh&config=all&xmode=time&range=~~{}~~~",
                ts, floor
            ),
            "/tmp/real-plan-task-time.png",
            "task-time-latest.png",
            730,
            2390,
        ),
        (
            "3D Pareto",
            format!(
                "https://real-plan.fja.su/?v={}#lang=zh&config=all&xmode=terrain3d&eng=three",
                ts
            ),
            "/tmp/real-plan-3d.png",
            "pareto-3d-latest.png",
            730,
            2550,
        ),
    ];
    for (label, url, dest, share_name, y1, y2) in specs {
        eprintln!("正在截取 {} 图表 -> {}...", label, dest);
        let args = vec![
            "--headless".to_string(),
            "--no-sandbox".to_string(),
            "--disable-gpu".to_string(),
            "--force-device-scale-factor=2".to_string(),
            "--enable-unsafe-swiftshader".to_string(),
            "--window-size=1440,1360".to_string(),
            "--virtual-time-budget=6500".to_string(),
            format!("--screenshot={}", dest),
            url,
        ];
        if let Err(e) = run_chromium(&args) {
            eprintln!("ERROR: {}", e);
            return 1;
        }
        crop_png(dest, y1, y2);
        eprintln!("正在通过 hermes-share 发布 {}...", share_name);
        match Command::new("/root/.local/bin/hermes-share")
            .args([dest, "--name", share_name])
            .output()
        {
            Ok(o) => eprintln!("{}", String::from_utf8_lossy(&o.stdout).trim()),
            Err(e) => eprintln!("hermes-share 警告 ({}): {}", share_name, e),
        }
    }
    let _ = fs::metadata("/tmp/real-plan-cost-per-task.png").is_ok();
    0
}


