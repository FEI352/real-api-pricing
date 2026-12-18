use std::collections::{HashMap, HashSet};
use std::fs;
use std::io::Write;
use std::path::Path;
use std::process::{Command, Stdio};

use serde_json::{Map, Value};

use crate::util::{
    find_root, get_bool, get_f64, get_str, inherit_status, pretty_json, py_round, read_json,
    realplan_bin,
};

fn parse_args(
    args: &[String],
    value_flags: &[&str],
    bool_flags: &[&str],
) -> (HashMap<String, String>, HashSet<String>, Vec<String>) {
    let mut vals = HashMap::new();
    let mut bools = HashSet::new();
    let mut pos = Vec::new();
    let mut i = 0usize;
    while i < args.len() {
        let a = &args[i];
        if let Some(rest) = a.strip_prefix("--") {
            let (key, inline) = match rest.split_once('=') {
                Some((k, v)) => (k.to_string(), Some(v.to_string())),
                None => (rest.to_string(), None),
            };
            if bool_flags.contains(&key.as_str()) {
                bools.insert(key);
                i += 1;
                continue;
            }
            if value_flags.contains(&key.as_str()) {
                if let Some(v) = inline {
                    vals.insert(key, v);
                } else if i + 1 < args.len() {
                    vals.insert(key, args[i + 1].clone());
                    i += 1;
                }
                i += 1;
                continue;
            }
            // Unknown flag: preserve as positional (or ignore if it looks like --something)
            pos.push(a.clone());
            i += 1;
            continue;
        }
        pos.push(a.clone());
        i += 1;
    }
    (vals, bools, pos)
}

fn run_realplan_capture(root: &Path, subargs: &[String]) -> Result<String, String> {
    let bin = realplan_bin(root);
    let mut args = vec!["--repo".to_string(), root.to_string_lossy().to_string()];
    args.extend(subargs.iter().cloned());
    let out = Command::new(&bin)
        .args(&args)
        .current_dir(root)
        .output()
        .map_err(|e| format!("failed to run {}: {}", bin, e))?;
    if !out.status.success() {
        return Err(format!(
            "{} {} failed (exit {}): {}",
            bin,
            subargs.join(" "),
            out.status.code().unwrap_or(-1),
            String::from_utf8_lossy(&out.stderr).trim()
        ));
    }
    Ok(String::from_utf8_lossy(&out.stdout).to_string())
}

fn run_realplan_inherit(root: &Path, subargs: &[String]) -> i32 {
    let bin = realplan_bin(root);
    let mut args = vec![
        "--repo".to_string(),
        root.to_string_lossy().to_string(),
    ];
    args.extend(subargs.iter().cloned());
    inherit_status(&bin, &args, Some(root))
}

fn fee_line(item: &Value) -> String {
    let fee = get_f64(item, "fee");
    match fee {
        Some(f) => format!("${}/mo", f),
        None => "按量".to_string(),
    }
}

fn print_report_text(report: &Value) {
    let date = {
        let d = get_str(report, "date");
        if d.is_empty() { "unknown".to_string() } else { d }
    };
    let total = report.get("total_points").and_then(|v| v.as_i64()).unwrap_or(0);
    println!("=== Real API Pricing 前沿简报 ({}) ===", date);
    println!();
    println!("数据快照：{}", date);
    println!("已收录套餐点：{} 个", total);
    println!("线上交互看板：https://real-plan.fja.su");
    if let Some(cf) = report.get("cost_frontier").and_then(|v| v.as_array()) {
        println!("--------------------------------------------------");
        println!("★ 01 任务成本前沿 (Cost per Task Frontier)");
        println!("--------------------------------------------------");
        for (i, item) in cf.iter().enumerate() {
            println!(
                "{:2}. {} ({}, {})",
                i + 1,
                get_str(item, "variant"),
                get_str(item, "id"),
                fee_line(item)
            );
            println!(
                "    - 任务成本: ${:.5} / 任务 | 智力分数: {:.2}",
                get_f64(item, "cost").unwrap_or(0.0),
                get_f64(item, "score").unwrap_or(0.0)
            );
        }
    }
    if let Some(pf) = report.get("price_frontier").and_then(|v| v.as_array()) {
        println!("--------------------------------------------------");
        println!("★ 02 真实单价前沿 (Real Price Frontier)");
        println!("--------------------------------------------------");
        for (i, item) in pf.iter().enumerate() {
            println!(
                "{:2}. {} ({}, {})",
                i + 1,
                get_str(item, "variant"),
                get_str(item, "id"),
                fee_line(item)
            );
            println!(
                "    - 真实单价: ${:.6} / MTok | 智力分数: {:.2}",
                get_f64(item, "real_price").unwrap_or(0.0),
                get_f64(item, "score").unwrap_or(0.0)
            );
        }
    }
}

fn build_simple_email(report: &Value, diff: &Value) -> (String, String) {
    let date = {
        let d = get_str(report, "date");
        if d.is_empty() { "unknown".to_string() } else { d }
    };
    let total = report.get("total_points").and_then(|v| v.as_i64()).unwrap_or(0);
    let changed = get_bool(diff, "changed");
    let baseline = get_bool(diff, "baseline");
    let alert = get_bool(diff, "alert");
    let mut text = format!(
        "=== Real API Pricing {} ({}) ===\n\n数据快照：{}\n已收录套餐点：{} 个\n线上交互看板：https://real-plan.fja.su\n",
        if alert && !baseline { "前沿变动通知" } else { "前沿简报" },
        date,
        date,
        total
    );
    if changed {
        text.push_str("\n本轮变动：\n");
        if baseline {
            text.push_str("★ 首次基线（建立前沿监控快照，非变动）\n");
        }
        let added = diff.get("added").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
        let removed = diff.get("removed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
        let score_changed = diff.get("score_changed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
        let delta = diff.get("total_points_delta").and_then(|v| v.as_i64()).unwrap_or(0);
        text.push_str(&format!(
            "· 新增前沿 {} / 掉出 {} / 分数变化 {} / 点数Δ {:+}\n",
            added, removed, score_changed, delta
        ));
        if let Some(arr) = diff.get("added").and_then(|v| v.as_array()) {
            for r in arr {
                text.push_str(&format!(
                    "· 新进前沿：{} ({})\n",
                    get_str(r, "variant"),
                    get_str(r, "id")
                ));
            }
        }
        if let Some(arr) = diff.get("removed").and_then(|v| v.as_array()) {
            for r in arr {
                text.push_str(&format!(
                    "· 掉出前沿：{} ({})\n",
                    get_str(r, "variant"),
                    get_str(r, "id")
                ));
            }
        }
    }
    text.push_str("\n--------------------------------------------------\n★ 任务成本前沿\n--------------------------------------------------\n");
    if let Some(cf) = report.get("cost_frontier").and_then(|v| v.as_array()) {
        for (i, item) in cf.iter().enumerate() {
            text.push_str(&format!(
                "{:2}. {} ({})\n    - 任务成本: ${:.5} / 任务 | 智力分数: {:.2}\n",
                i + 1,
                get_str(item, "variant"),
                get_str(item, "id"),
                get_f64(item, "cost").unwrap_or(0.0),
                get_f64(item, "score").unwrap_or(0.0)
            ));
        }
    }
    text.push_str("\n--------------------------------------------------\n★ 真实单价前沿\n--------------------------------------------------\n");
    if let Some(pf) = report.get("price_frontier").and_then(|v| v.as_array()) {
        for (i, item) in pf.iter().enumerate() {
            text.push_str(&format!(
                "{:2}. {} ({})\n    - 真实单价: ${:.6} / MTok | 智力分数: {:.2}\n",
                i + 1,
                get_str(item, "variant"),
                get_str(item, "id"),
                get_f64(item, "real_price").unwrap_or(0.0),
                get_f64(item, "score").unwrap_or(0.0)
            ));
        }
    }
    text.push_str("\n此邮件由 Real API Pricing 自动化监控管道（每日巡检 · 有变动才发出）生成。\n\nAll the best,\nHermes (Real API Pricing Monitor)\n");

    let mut html = format!(
        "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>Real API Pricing 前沿简报 ({})</title></head><body style=\"margin:0;padding:20px;background:#f5f3ed;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;color:#16191d;\"><div style=\"max-width:760px;margin:0 auto;background:#fff;border:1px solid #e4e0d6;border-radius:14px;padding:28px 30px;\"><h1 style=\"margin:0 0 8px 0;font-size:23px;\">Real API Pricing {}</h1><div style=\"font-size:13px;color:#5c646e;\">数据快照 {} &middot; 已收录 <strong>{}</strong> 个方案</div>",
        crate::util::html_escape(&date),
        if alert && !baseline { "前沿变动通知" } else { "前沿简报" },
        crate::util::html_escape(&date),
        total
    );
    if changed {
        let delta = diff.get("total_points_delta").and_then(|v| v.as_i64()).unwrap_or(0);
        html.push_str(&format!(
            "<div style=\"margin:18px 0;padding:14px 16px;background:#fffcf4;border:1px solid #eedcae;border-radius:10px;\"><strong>本轮变动</strong> · 点数Δ {:+}<br/>新增前沿 {} / 掉出 {} / 分数变化 {}</div>",
            delta,
            diff.get("added").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0),
            diff.get("removed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0),
            diff.get("score_changed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0)
        ));
    }
    for (title, key, metric, val_key) in [
        ("任务成本前沿 (Cost per Task)", "cost_frontier", "单任务成本", "cost"),
        ("真实单价前沿 (Real Price)", "price_frontier", "真实单价", "real_price"),
    ] {
        html.push_str(&format!("<h2 style=\"font-size:17px;margin-top:26px;\">{}</h2><table style=\"width:100%;border-collapse:collapse;font-size:13px;\"><thead><tr style=\"background:#fafaf7;\"><th style=\"text-align:left;padding:8px;\">模型 / 套餐</th><th style=\"text-align:right;padding:8px;\">{}</th><th style=\"text-align:right;padding:8px;\">AA 智力分</th></tr></thead><tbody>", title, metric));
        if let Some(arr) = report.get(key).and_then(|v| v.as_array()) {
            for item in arr {
                html.push_str(&format!(
                    "<tr><td style=\"padding:8px;border-bottom:1px solid #ece8de;\">{}<div style=\"font-size:12px;color:#5c646e;\">{}</div></td><td style=\"padding:8px;border-bottom:1px solid #ece8de;text-align:right;\">{:.6}</td><td style=\"padding:8px;border-bottom:1px solid #ece8de;text-align:right;\">{:.2}</td></tr>",
                    crate::util::html_escape(&get_str(item, "variant")),
                    crate::util::html_escape(&get_str(item, "id")),
                    get_f64(item, val_key).unwrap_or(0.0),
                    get_f64(item, "score").unwrap_or(0.0)
                ));
            }
        }
        html.push_str("</tbody></table>");
    }
    html.push_str("<div style=\"margin-top:26px;padding-top:14px;border-top:1px solid #ece8de;font-size:12px;color:#6b737e;\">此邮件由 Real API Pricing 自动化监控管道（每日巡检 · 有变动才发出）生成 &middot; <a href=\"https://real-plan.fja.su\" style=\"color:#0b7a55;\">real-plan.fja.su</a></div></div></body></html>");
    (text, html)
}

fn send_mail(to: &str, subject: &str, text: &str, html: &str) -> bool {
    eprintln!("正在发送邮件至 {}... [主题] {}", to, subject);
    let payload = serde_json::json!({
        "op": "send",
        "to": to,
        "subject": subject,
        "text": text,
        "html": html,
    });
    let mut child = match Command::new("sh")
        .arg("-c")
        .arg("ssh hermes 'python3 /root/.local/bin/mail-rpc.py'")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
    {
        Ok(c) => c,
        Err(e) => {
            eprintln!("[ERROR] 邮件发送失败: {}", e);
            return false;
        }
    };
    if let Some(mut stdin) = child.stdin.take() {
        let _ = stdin.write_all(payload.to_string().as_bytes());
    }
    let out = match child.wait_with_output() {
        Ok(o) => o,
        Err(e) => {
            eprintln!("[ERROR] 邮件发送失败: {}", e);
            return false;
        }
    };
    if !out.status.success() {
        eprintln!("[ERROR] 邮件发送失败: {}", String::from_utf8_lossy(&out.stderr).trim());
        return false;
    }
    let stdout = String::from_utf8_lossy(&out.stdout).to_string();
    match serde_json::from_str::<Value>(&stdout) {
        Ok(res) => {
            if res.get("ok").and_then(|v| v.as_bool()) == Some(true) {
                eprintln!("✅ 邮件已成功送达 {}！", to);
                true
            } else {
                eprintln!("❌ 发信错误: {}", res.get("error").map(|v| v.to_string()).unwrap_or_default());
                false
            }
        }
        Err(e) => {
            eprintln!(
                "[ERROR] 发信通道返回非 JSON 输出（{}）：{:?}",
                e,
                stdout.chars().take(200).collect::<String>()
            );
            false
        }
    }
}

fn load_recipient() -> String {
    if let Ok(v) = std::env::var("REAL_PLAN_RECIPIENT") {
        if !v.trim().is_empty() {
            return v.trim().to_string();
        }
    }
    if let Ok(v) = fs::read_to_string("/etc/real-api-pricing/recipient") {
        let s = v.trim().to_string();
        if !s.is_empty() {
            return s;
        }
    }
    String::new()
}

fn frontier_state_from_report(report: &Value) -> Value {
    let mut cost_front = Vec::new();
    if let Some(arr) = report.get("cost_frontier").and_then(|v| v.as_array()) {
        for r in arr {
            let mut m = Map::new();
            m.insert("id".into(), Value::String(get_str(r, "id")));
            let variant = get_str(r, "variant");
            if !variant.is_empty() {
                m.insert("variant".into(), Value::String(variant));
            }
            m.insert(
                "score".into(),
                Value::from(py_round(get_f64(r, "score").unwrap_or(0.0), 4)),
            );
            m.insert(
                "cost".into(),
                Value::from(py_round(get_f64(r, "cost").unwrap_or(0.0), 6)),
            );
            cost_front.push(Value::Object(m));
        }
    }
    let mut price_front = Vec::new();
    if let Some(arr) = report.get("price_frontier").and_then(|v| v.as_array()) {
        for r in arr {
            let mut m = Map::new();
            m.insert("id".into(), Value::String(get_str(r, "id")));
            let variant = get_str(r, "variant");
            if !variant.is_empty() {
                m.insert("variant".into(), Value::String(variant));
            }
            m.insert(
                "score".into(),
                Value::from(py_round(get_f64(r, "score").unwrap_or(0.0), 4)),
            );
            let rp = get_f64(r, "real_price").unwrap_or(0.0);
            m.insert("real_price".into(), Value::from(rp));
            price_front.push(Value::Object(m));
        }
    }
    serde_json::json!({
        "date": report.get("date").cloned().unwrap_or(Value::Null),
        "total_points": report.get("total_points").cloned().unwrap_or(Value::Null),
        "cost_frontier": cost_front,
        "price_frontier": price_front,
    })
}

fn append_daily_log(root: &Path, diff: &Value, note: &str) -> String {
    let log = root.join(format!(
        "data/research/daily-log-{}.md",
        chrono::Local::now().format("%Y-%m")
    ));
    if let Ok(existing) = fs::read_to_string(&log) {
        if existing.is_empty() {
            let _ = fs::write(&log, "# Real API Pricing 每日同步日志\n\n");
        }
    } else if let Some(parent) = log.parent() {
        let _ = fs::create_dir_all(parent);
        let _ = fs::write(&log, "# Real API Pricing 每日同步日志\n\n");
    }
    let stamp = chrono::Local::now().format("%Y-%m-%d %H:%M").to_string();
    let degraded: Vec<String> = diff
        .get("degraded")
        .and_then(|v| v.as_array())
        .map(|a| a.iter().filter_map(|v| v.as_str().map(|s| s.to_string())).collect())
        .unwrap_or_default();
    let degraded_part = if degraded.is_empty() {
        String::new()
    } else {
        format!(" | 降级 {}", degraded.join(","))
    };
    let clean_note = note.replace('|', "/").replace('\n', " ");
    let note_part = if clean_note.is_empty() {
        String::new()
    } else {
        format!(" | {}", clean_note)
    };
    let changed = get_bool(diff, "changed");
    let baseline_mark = if get_bool(diff, "baseline") { "（首次基线）" } else { "" };
    let delta = diff.get("total_points_delta").and_then(|v| v.as_i64()).unwrap_or(0);
    let added = diff.get("added").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
    let removed = diff.get("removed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
    let score_changed = diff.get("score_changed").and_then(|v| v.as_array()).map(|a| a.len()).unwrap_or(0);
    let line = format!(
        "- {} | 变动={}{} | 点数Δ={} | 新增前沿 {} / 掉出 {} / 分数变化 {}{}{}\n",
        stamp, changed, baseline_mark, delta, added, removed, score_changed, degraded_part, note_part
    );
    if let Ok(mut f) = fs::OpenOptions::new().create(true).append(true).open(&log) {
        let _ = f.write_all(line.as_bytes());
    }
    log.display().to_string()
}

fn cmd_cron_run(root: &Path, to: Option<&str>, force: bool) -> i32 {
    eprintln!("=== 开始执行自动化巡检（更新部署 → 比对前沿 → 有变动才发信）===");
    let rc = run_realplan_inherit(root, &["update".to_string()]);
    if rc != 0 {
        eprintln!("❌ [需人工介入] 巡检执行失败：realplan update exit {}", rc);
        return 3;
    }
    let report_text = match run_realplan_capture(root, &["report".to_string()]) {
        Ok(t) => t,
        Err(e) => {
            eprintln!("❌ [需人工介入] 读取 report 失败：{}", e);
            return 2;
        }
    };
    let diff_text = match run_realplan_capture(root, &["diff".to_string()]) {
        Ok(t) => t,
        Err(e) => {
            eprintln!("❌ [需人工介入] 读取 diff 失败：{}", e);
            return 2;
        }
    };
    let report: Value = match serde_json::from_str(&report_text) {
        Ok(v) => v,
        Err(e) => {
            eprintln!("❌ [需人工介入] report JSON 解析失败：{}", e);
            append_daily_log(root, &Value::Object(Map::new()), &format!("[需人工介入] report JSON 解析失败: {}", e));
            return 2;
        }
    };
    let diff: Value = match serde_json::from_str(&diff_text) {
        Ok(v) => v,
        Err(e) => {
            eprintln!("❌ [需人工介入] diff JSON 解析失败：{}", e);
            append_daily_log(root, &Value::Object(Map::new()), &format!("[需人工介入] diff JSON 解析失败: {}", e));
            return 2;
        }
    };
    let changed = get_bool(&diff, "changed");
    let alert = get_bool(&diff, "alert");
    let baseline = get_bool(&diff, "baseline");
    if changed || force {
        if crate::capture::cmd_cli_chart(Some(&root.to_string_lossy())) != 0 {
            eprintln!("❌ [需人工介入] 图表截图失败");
            return 3;
        }
        let (text, html) = build_simple_email(&report, &diff);
        let date = get_str(&report, "date");
        let subject = if alert && !baseline {
            format!("大模型性价比前沿变动通知 ({})", date)
        } else {
            format!("大模型性价比前沿简报 ({})", date)
        };
        let recipient = to.map(|s| s.to_string()).unwrap_or_else(load_recipient);
        if recipient.is_empty() {
            eprintln!("❌ 收件人未配置：请设置环境变量 REAL_PLAN_RECIPIENT，或写入 /etc/real-api-pricing/recipient。");
            return 2;
        }
        if !send_mail(&recipient, &subject, &text, &html) {
            eprintln!("❌ [需人工介入] 邮件发送失败；已保留旧基线，下轮会重试（退出码 2）");
            append_daily_log(
                root,
                &diff,
                "[需人工介入] 邮件发送失败；已保留旧基线，下轮会重试（退出码 2）",
            );
            return 2;
        }
    } else {
        eprintln!("ℹ️ 前沿无变动，跳过发信（如需强制发信加 --force）。");
    }
    let state = frontier_state_from_report(&report);
    let state_path = root.join("data/research/frontier-state.json");
    if let Err(e) = fs::write(&state_path, pretty_json(&state)) {
        eprintln!("❌ [需人工介入] 写基线失败：{}", e);
        return 3;
    }
    let log = append_daily_log(root, &diff, "");
    eprintln!(
        "ℹ️ 状态已更新：data/research/frontier-state.json | 日志 {}",
        log
    );
    eprintln!("=== 任务完成 ===");
    0
}

fn wants_help(rest: &[String]) -> bool {
    rest.iter().any(|a| a == "-h" || a == "--help")
}

fn subcommand_usage(cmd: &str) -> Option<&'static str> {
    match cmd {
        "update" => Some("usage: real-api-pricing-cli update"),
        "chart" => Some("usage: real-api-pricing-cli chart"),
        "report" => Some("usage: real-api-pricing-cli report"),
        "diff" => Some("usage: real-api-pricing-cli diff [--json-only]"),
        "send-email" => Some("usage: real-api-pricing-cli send-email [--to <address>]"),
        "cron-run" => Some("usage: real-api-pricing-cli cron-run [--to <address>] [--force]"),
        "add-plan" => Some("usage: real-api-pricing-cli add-plan --plan-id <id> --plan-name <name> --price-usd <n> --model <id> --source-zh <text> --note-zh <text> [options]"),
        "add-score" => Some("usage: real-api-pricing-cli add-score --model <id> [--slug <slug>] [--date <YYYY-MM-DD>] [--round <n>] [--deploy] [--dry-run]"),
        "sync-aa" => Some("usage: real-api-pricing-cli sync-aa [--date <YYYY-MM-DD>] [--skip-fetch] [--deploy]"),
        "clone-subscriptions" => Some("usage: real-api-pricing-cli clone-subscriptions --anchor-model <id> --target-model <id> [options]"),
        "query" => Some("usage: real-api-pricing-cli query <model>"),
        _ => None,
    }
}

pub fn run_cli(args: &[String], repo_global: Option<&str>) -> i32 {
    if args.is_empty() || args[0] == "--help" || args[0] == "-h" {
        println!("Real API Pricing CLI Tool (Rust compat wrapper for legacy cli.py)");
        println!("commands: update | chart | report | diff | send-email | cron-run | add-plan | add-score | sync-aa | clone-subscriptions | query");
        return 0;
    }
    let root = find_root(repo_global);
    let cmd = args[0].as_str();
    let rest = &args[1..];
    // -h/--help must be handled before dispatch: send-email (and every other
    // side-effecting subcommand) previously ignored the unknown flag and sent
    // a real email (2026-12-18 09:21 incident).
    if wants_help(rest) {
        if let Some(usage) = subcommand_usage(cmd) {
            println!("{}", usage);
            return 0;
        }
    }
    match cmd {
        "update" => run_realplan_inherit(&root, &["update".to_string()]),
        "chart" => crate::capture::cmd_cli_chart(Some(&root.to_string_lossy())),
        "report" => match run_realplan_capture(&root, &["report".to_string()]) {
            Ok(t) => match serde_json::from_str::<Value>(&t) {
                Ok(rep) => {
                    print_report_text(&rep);
                    0
                }
                Err(e) => {
                    eprintln!("ERROR: report JSON 解析失败：{}", e);
                    1
                }
            },
            Err(e) => {
                eprintln!("ERROR: {}", e);
                1
            }
        },
        "diff" => {
            let (_, _, _) = parse_args(rest, &[], &["json-only"]);
            let args = vec!["diff".to_string()];
            match run_realplan_capture(&root, &args) {
                Ok(t) => {
                    print!("{}", t);
                    0
                }
                Err(e) => {
                    eprintln!("ERROR: {}", e);
                    1
                }
            }
        }
        "send-email" => {
            let (vals, _, _) = parse_args(rest, &["to"], &[]);
            let to = vals.get("to").cloned().unwrap_or_else(load_recipient);
            if to.is_empty() {
                eprintln!("收件人未配置：请设置环境变量 REAL_PLAN_RECIPIENT，或写入 /etc/real-api-pricing/recipient。");
                return 2;
            }
            let report: Value = match run_realplan_capture(&root, &["report".to_string()])
                .ok()
                .and_then(|t| serde_json::from_str(&t).ok())
            {
                Some(v) => v,
                None => {
                    eprintln!("ERROR: 无法读取 realplan report");
                    return 1;
                }
            };
            let diff: Value = run_realplan_capture(&root, &["diff".to_string()])
                .ok()
                .and_then(|t| serde_json::from_str(&t).ok())
                .unwrap_or(Value::Null);
            let (text, html) = build_simple_email(&report, &diff);
            let date = get_str(&report, "date");
            let subject = if get_bool(&diff, "alert") && !get_bool(&diff, "baseline") {
                format!("大模型性价比前沿变动通知 ({})", date)
            } else {
                format!("大模型性价比前沿简报 ({})", date)
            };
            if send_mail(&to, &subject, &text, &html) { 0 } else { 1 }
        }
        "cron-run" => {
            let (vals, bools, _) = parse_args(rest, &["to"], &["force"]);
            let rc = cmd_cron_run(&root, vals.get("to").map(|s| s.as_str()), bools.contains("force"));
            rc
        }
        "add-plan" => {
            let (vals, bools, _) = parse_args(
                rest,
                &[
                    "plan-id", "plan-name", "price-usd", "model", "monthly-yi", "allowance-usd",
                    "cached-price", "input-price", "output-price", "channel", "source-zh",
                    "source-en", "note-zh", "note-en", "plan-name-en",
                ],
                &["no-deploy"],
            );
            let required = ["plan-id", "plan-name", "price-usd", "model", "source-zh", "note-zh"];
            for r in required {
                if !vals.contains_key(r) {
                    eprintln!("ERROR: add-plan 缺少必填参数 --{}", r);
                    return 2;
                }
            }
            let mut subargs: Vec<String> = vec!["add-sub".to_string()];
            for key in [
                "plan-id", "plan-name", "price-usd", "model", "monthly-yi", "allowance-usd",
                "cached-price", "input-price", "output-price", "channel", "source-zh",
                "source-en", "note-zh", "note-en", "plan-name-en",
            ] {
                if let Some(v) = vals.get(key) {
                    subargs.push(format!("--{}={}", key, v));
                }
            }
            if bools.contains("no-deploy") {
                subargs.push("--no-deploy".to_string());
            }
            run_realplan_inherit(&root, &subargs)
        }
        "add-score" => {
            let (vals, bools, _) = parse_args(
                rest,
                &["model", "slug", "date", "round"],
                &["deploy", "dry-run"],
            );
            let Some(model) = vals.get("model") else {
                eprintln!("ERROR: add-score 缺少 --model");
                return 2;
            };
            let round_no = vals
                .get("round")
                .and_then(|s| s.parse::<i32>().ok())
                .unwrap_or(1);
            crate::aa::cmd_add_score(
                repo_global,
                model,
                vals.get("slug").map(|s| s.as_str()),
                vals.get("date").map(|s| s.as_str()),
                round_no,
                bools.contains("deploy"),
                bools.contains("dry-run"),
            )
        }
        "sync-aa" => {
            let (vals, bools, _) = parse_args(rest, &["date"], &["skip-fetch", "deploy"]);
            let mut subargs = vec!["sync-aa".to_string()];
            if let Some(d) = vals.get("date") {
                subargs.push(format!("--date={}", d));
            }
            if bools.contains("skip-fetch") {
                subargs.push("--skip-fetch".to_string());
            }
            if bools.contains("deploy") {
                subargs.push("--deploy".to_string());
            }
            run_realplan_inherit(&root, &subargs)
        }
        "clone-subscriptions" => {
            let (vals, _, _) = parse_args(
                rest,
                &["anchor-model", "target-model", "target-name", "anchor-name", "price-file", "ratio"],
                &[],
            );
            let mut subargs = vec!["clone-sub".to_string()];
            for (k, v) in vals.iter() {
                subargs.push(format!("--{}={}", k, v));
            }
            run_realplan_inherit(&root, &subargs)
        }
        "query" => {
            let (_, _, pos) = parse_args(rest, &[], &[]);
            if pos.is_empty() {
                eprintln!("usage: real-api-pricing-cli query <model>");
                return 2;
            }
            run_realplan_inherit(&root, &["query".to_string(), pos[0].clone()])
        }
        other => {
            eprintln!("未知子命令：{}", other);
            2
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn help_guard_covers_side_effect_commands() {
        assert!(wants_help(&["--help".to_string()]));
        assert!(wants_help(&["-h".to_string()]));
        assert!(!wants_help(&["--to".to_string(), "a@b.c".to_string()]));
        for cmd in [
            "send-email",
            "update",
            "chart",
            "cron-run",
            "add-plan",
            "add-score",
            "sync-aa",
            "clone-subscriptions",
        ] {
            assert!(
                subcommand_usage(cmd).is_some(),
                "missing --help guard usage for {}",
                cmd
            );
        }
        assert_eq!(
            subcommand_usage("send-email"),
            Some("usage: real-api-pricing-cli send-email [--to <address>]")
        );
    }
}
