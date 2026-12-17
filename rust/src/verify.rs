use std::collections::HashSet;
use std::fs;
use std::path::Path;

use regex::Regex;
use serde_json::Value;
use walkdir::WalkDir;

use crate::util::{get_bool, get_str, read_json_or_empty};

pub struct HiddenOutcome {
    pub problems: Vec<String>,
    pub hidden_count: usize,
    pub derived_count: usize,
    pub site_present: bool,
}

pub struct DeployOutcome {
    pub problems: Vec<String>,
}

fn field<'a>(record: &'a csv::StringRecord, headers: &csv::StringRecord, name: &str) -> &'a str {
    headers
        .iter()
        .position(|h| h == name)
        .and_then(|i| record.get(i))
        .unwrap_or("")
}

pub fn verify_hidden_defaults(root: &Path) -> HiddenOutcome {
    let adopted_path = root.join("data/adopted.csv");
    let site_path = root.join("web/public/data/site.json");

    let hidden_cfg = read_json_or_empty(&root.join("config/hidden-by-default.json"));
    let dep_cfg = read_json_or_empty(&root.join("config/deprecated-models.json"));

    let mut model_billing: HashSet<(String, String)> = HashSet::new();
    if let Some(arr) = hidden_cfg.get("modelBilling").and_then(|v| v.as_array()) {
        for r in arr {
            let model = get_str(r, "model");
            let billing = if r.get("billing").is_some() {
                get_str(r, "billing")
            } else {
                "subscription".to_string()
            };
            model_billing.insert((model, billing));
        }
    }
    let mut hidden_plan_ids: HashSet<String> = HashSet::new();
    if let Some(arr) = hidden_cfg.get("planIds").and_then(|v| v.as_array()) {
        for r in arr {
            let pid = get_str(r, "plan_id");
            if !pid.is_empty() {
                hidden_plan_ids.insert(pid);
            }
        }
    }
    let mut deprecated_models: HashSet<String> = HashSet::new();
    if let Some(obj) = dep_cfg.get("models").and_then(|v| v.as_object()) {
        for (k, _) in obj.iter() {
            deprecated_models.insert(k.clone());
        }
    }

    let mut problems: Vec<String> = Vec::new();
    let text = fs::read_to_string(&adopted_path)
        .map(|s| s.trim_start_matches('\u{feff}').to_string())
        .unwrap_or_default();
    let mut reader = csv::ReaderBuilder::new()
        .has_headers(true)
        .flexible(true)
        .from_reader(text.as_bytes());
    let headers = reader.headers().cloned().unwrap_or_default();

    let mut hidden_rows: Vec<(String, String, String, String)> = Vec::new();
    for rec in reader.records().flatten() {
        let plan_id = field(&rec, &headers, "plan_id").to_string();
        let served_model = field(&rec, &headers, "served_model").to_string();
        let billing = if headers.iter().any(|h| h == "billing") {
            field(&rec, &headers, "billing").to_string()
        } else {
            "subscription".to_string()
        };
        let chart_tier = field(&rec, &headers, "chart_tier").to_string();
        let should_hide = deprecated_models.contains(&served_model)
            || hidden_plan_ids.contains(&plan_id)
            || model_billing.contains(&(served_model.clone(), billing.clone()));
        if should_hide {
            hidden_rows.push((plan_id, served_model, billing, chart_tier));
        }
    }

    if hidden_rows.is_empty() {
        problems.push(
            "没有命中任何应隐藏的行——配置或模型名八成写错了，让守卫空转比误报更糟".to_string(),
        );
    }

    let mut derived_count = 0usize;
    for (plan_id, served_model, billing, chart_tier) in hidden_rows.iter() {
        let is_derived = model_billing.contains(&(served_model.clone(), billing.clone()))
            || hidden_plan_ids.contains(plan_id);
        if is_derived {
            derived_count += 1;
            if chart_tier != "full" {
                problems.push(format!(
                    "{}::{} 命中默认隐藏规则，但 chart_tier='{}'（应为 full）",
                    plan_id, served_model, chart_tier
                ));
            }
        }
    }

    let site_present = site_path.is_file();
    if site_present {
        let site = read_json_or_empty(&site_path);
        let points = site
            .get("points")
            .and_then(|v| v.as_array())
            .cloned()
            .unwrap_or_default();
        let mut flagged: HashSet<(String, String)> = HashSet::new();
        for p in points.iter() {
            if get_bool(p, "hiddenByDefault") {
                flagged.insert((get_str(p, "plan_id"), get_str(p, "model")));
            }
        }
        for (plan_id, served_model, _, _) in hidden_rows.iter() {
            let key = (plan_id.clone(), served_model.clone());
            if !flagged.contains(&key) {
                problems.push(format!(
                    "{}::{} 数据侧应隐藏，但 site.json 未标 hiddenByDefault（前端不会过滤）",
                    key.0, key.1
                ));
            }
        }
        let stray = points
            .iter()
            .filter(|p| {
                get_str(p, "model") == "claude-haiku-5.5"
                    && get_str(p, "billing") == "subscription"
                    && !get_bool(p, "hiddenByDefault")
            })
            .count();
        if stray > 0 {
            problems.push(format!(
                "site.json 里仍有 {} 条 Haiku 5.5 订阅行未标 hiddenByDefault",
                stray
            ));
        }
    }

    HiddenOutcome {
        problems,
        hidden_count: hidden_rows.len(),
        derived_count,
        site_present,
    }
}

pub fn print_hidden_outcome(out: &HiddenOutcome) -> i32 {
    if !out.problems.is_empty() {
        println!("FAIL: {} 项默认视图准入问题", out.problems.len());
        for p in &out.problems {
            println!("  - {}", p);
        }
        return 1;
    }
    println!(
        "PASS: {} 条应隐藏行（其中 {} 条倒推/情景行已降 full 档）{}",
        out.hidden_count,
        out.derived_count,
        if out.site_present {
            "，且 site.json 标记一致"
        } else {
            "（site.json 未生成，仅校验数据侧）"
        }
    );
    0
}

pub fn verify_deploy_assets(root: &Path, dist: &Path, deploy: &Path) -> DeployOutcome {
    let mut problems: Vec<String> = Vec::new();
    if !dist.join("index.html").is_file() {
        problems.push(format!(
            "dist 不完整：缺 {}（先跑 npm run build）",
            dist.join("index.html").display()
        ));
    }
    if !deploy.join("index.html").is_file() {
        problems.push(format!(
            "部署目录不完整：缺 {}",
            deploy.join("index.html").display()
        ));
    }

    if problems.is_empty() {
        let mut sources: Vec<_> = WalkDir::new(dist)
            .into_iter()
            .flatten()
            .filter(|e| e.file_type().is_file())
            .map(|e| e.path().to_path_buf())
            .collect();
        sources.sort();
        for src in sources {
            if src.extension().map(|e| e == "map").unwrap_or(false) {
                continue;
            }
            let rel = match src.strip_prefix(dist) {
                Ok(r) => r,
                Err(_) => continue,
            };
            let rel_str = rel.to_string_lossy().replace('\\', "/");
            if rel_str.split('/').next() == Some("data") {
                continue;
            }
            let dst = deploy.join(rel);
            if !dst.is_file() {
                problems.push(format!("线上缺文件：{}", rel_str));
            } else {
                let s_size = fs::metadata(&src).map(|m| m.len()).unwrap_or(0);
                let d_size = fs::metadata(&dst).map(|m| m.len()).unwrap_or(0);
                if s_size != d_size {
                    problems.push(format!(
                        "文件大小不一致：{}（dist {} vs 线上 {}）",
                        rel_str, s_size, d_size
                    ));
                }
            }
        }

        let dist_assets: HashSet<String> = fs::read_dir(dist.join("assets"))
            .map(|rd| {
                rd.flatten()
                    .filter(|e| e.path().is_file())
                    .map(|e| e.file_name().to_string_lossy().to_string())
                    .collect()
            })
            .unwrap_or_default();
        if let Ok(rd) = fs::read_dir(deploy.join("assets")) {
            let mut stale: Vec<String> = rd
                .flatten()
                .filter(|e| e.path().is_file())
                .filter(|e| {
                    let name = e.file_name().to_string_lossy().to_string();
                    let ext = e.path().extension().map(|x| x.to_string_lossy().to_string()).unwrap_or_default();
                    !dist_assets.contains(&name) && (ext == "js" || ext == "css")
                })
                .map(|e| e.file_name().to_string_lossy().to_string())
                .collect();
            stale.sort();
            for name in stale {
                problems.push(format!("线上残留旧资产：assets/{}", name));
            }
        }

        let html = fs::read_to_string(dist.join("index.html")).unwrap_or_default();
        let re = Regex::new(r"assets/(index-[A-Za-z0-9_-]+\.(?:js|css))").unwrap();
        for cap in re.captures_iter(&html) {
            let r = &cap[1];
            if !dist_assets.contains(r) {
                problems.push(format!("index.html 引用的 {} 不在 dist/assets 中", r));
            }
        }
    }

    DeployOutcome { problems }
}

pub fn print_deploy_outcome(out: &DeployOutcome) -> i32 {
    if !out.problems.is_empty() {
        println!("FAIL: {} 项部署不一致", out.problems.len());
        for p in out.problems.iter().take(12) {
            println!("  - {}", p);
        }
        if out.problems.len() > 12 {
            println!("  …另有 {} 项", out.problems.len() - 12);
        }
        return 1;
    }
    println!("PASS: 线上目录与 dist 逐文件一致，无旧资产残留，入口脚本匹配");
    0
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;
    use tempfile::tempdir;

    fn write(p: &Path, s: &str) {
        if let Some(parent) = p.parent() {
            fs::create_dir_all(parent).unwrap();
        }
        fs::write(p, s).unwrap();
    }

    fn base_hidden_fixture(root: &Path) {
        write(
            &root.join("config/hidden-by-default.json"),
            r#"{"modelBilling":[{"model":"m-derived","billing":"subscription"}],"planIds":[{"plan_id":"plan_hidden"}]}"#,
        );
        write(
            &root.join("config/deprecated-models.json"),
            r#"{"models":{"m-deprecated":{}}}"#,
        );
        write(
            &root.join("data/adopted.csv"),
            "\u{feff}plan_id,served_model,billing,chart_tier\n\
             plan_a,m-normal,subscription,main\n\
             plan_b,m-derived,subscription,full\n\
             plan_hidden,m-x,subscription,full\n\
             plan_c,m-deprecated,subscription,main\n",
        );
        write(
            &root.join("web/public/data/site.json"),
            r#"{"points":[
                {"plan_id":"plan_b","model":"m-derived","hiddenByDefault":true},
                {"plan_id":"plan_hidden","model":"m-x","hiddenByDefault":true},
                {"plan_id":"plan_c","model":"m-deprecated","hiddenByDefault":true}
            ]}"#,
        );
    }

    #[test]
    fn hidden_defaults_passes_on_valid_fixture() {
        let dir = tempdir().unwrap();
        let root = dir.path();
        base_hidden_fixture(root);
        let out = verify_hidden_defaults(root);
        assert!(out.problems.is_empty(), "problems: {:?}", out.problems);
        assert_eq!(out.hidden_count, 3);
        assert_eq!(out.derived_count, 2);
        assert_eq!(print_hidden_outcome(&out), 0);
    }

    #[test]
    fn hidden_defaults_fails_when_chart_tier_not_full_and_site_unflagged() {
        let dir = tempdir().unwrap();
        let root = dir.path();
        write(
            &root.join("config/hidden-by-default.json"),
            r#"{"modelBilling":[{"model":"m-derived","billing":"subscription"}],"planIds":[]}"#,
        );
        write(&root.join("config/deprecated-models.json"), r#"{"models":{}}"#);
        write(
            &root.join("data/adopted.csv"),
            "plan_id,served_model,billing,chart_tier\nplan_b,m-derived,subscription,main\n",
        );
        write(
            &root.join("web/public/data/site.json"),
            r#"{"points":[{"plan_id":"plan_b","model":"m-derived","hiddenByDefault":false}]}"#,
        );
        let out = verify_hidden_defaults(root);
        assert_eq!(out.problems.len(), 2, "problems: {:?}", out.problems);
        assert!(out.problems.iter().any(|p| p.contains("chart_tier='main'")));
        assert!(out.problems.iter().any(|p| p.contains("未标 hiddenByDefault")));
        assert_eq!(print_hidden_outcome(&out), 1);
    }

    #[test]
    fn hidden_defaults_works_without_site_json() {
        let dir = tempdir().unwrap();
        let root = dir.path();
        write(
            &root.join("config/hidden-by-default.json"),
            r#"{"modelBilling":[],"planIds":[{"plan_id":"plan_hidden"}]}"#,
        );
        write(&root.join("config/deprecated-models.json"), r#"{"models":{}}"#);
        write(
            &root.join("data/adopted.csv"),
            "plan_id,served_model,billing,chart_tier\nplan_hidden,m-x,subscription,full\n",
        );
        let out = verify_hidden_defaults(root);
        assert!(out.problems.is_empty(), "problems: {:?}", out.problems);
        assert!(!out.site_present);
        assert_eq!(print_hidden_outcome(&out), 0);
    }

    fn base_deploy_fixture(root: &Path) {
        let dist = root.join("web/dist");
        write(
            &dist.join("index.html"),
            r#"<html><script src="/assets/index-abc123.js"></script><link href="/assets/index-abc123.css"></html>"#,
        );
        write(&dist.join("assets/index-abc123.js"), "console.log(1);");
        write(&dist.join("assets/index-abc123.css"), "body{}");
        write(&dist.join("data/site.json"), r#"{"x":1}"#);
        let deploy = root.join("deploy");
        for rel in ["index.html", "assets/index-abc123.js", "assets/index-abc123.css"] {
            let src = fs::read(dist.join(rel)).unwrap();
            fs::create_dir_all(deploy.join(rel).parent().unwrap()).unwrap();
            fs::write(deploy.join(rel), src).unwrap();
        }
    }

    #[test]
    fn deploy_assets_passes_on_matching_tree() {
        let dir = tempdir().unwrap();
        let root = dir.path();
        base_deploy_fixture(root);
        let out = verify_deploy_assets(root, &root.join("web/dist"), &root.join("deploy"));
        assert!(out.problems.is_empty(), "problems: {:?}", out.problems);
        assert_eq!(print_deploy_outcome(&out), 0);
    }

    #[test]
    fn deploy_assets_detects_missing_size_stale_and_entry() {
        let dir = tempdir().unwrap();
        let root = dir.path();
        base_deploy_fixture(root);
        let deploy = root.join("deploy");
        // stale old hashed asset
        write(&deploy.join("assets/index-old999.js"), "old");
        // size mismatch
        fs::write(deploy.join("assets/index-abc123.css"), "body{color:red}").unwrap();
        // missing file
        fs::remove_file(deploy.join("assets/index-abc123.js")).unwrap();
        // bad entry reference in dist index
        write(
            &root.join("web/dist/index.html"),
            r#"<script src="/assets/index-missing1.js"></script>"#,
        );
        let out = verify_deploy_assets(root, &root.join("web/dist"), &deploy);
        assert!(out.problems.iter().any(|p| p.contains("线上残留旧资产：assets/index-old999.js")));
        assert!(out.problems.iter().any(|p| p.contains("文件大小不一致：assets/index-abc123.css")));
        assert!(out.problems.iter().any(|p| p.contains("线上缺文件：assets/index-abc123.js")));
        assert!(out.problems.iter().any(|p| p.contains("index-missing1.js 不在 dist/assets 中")));
        assert_eq!(print_deploy_outcome(&out), 1);
    }
}
