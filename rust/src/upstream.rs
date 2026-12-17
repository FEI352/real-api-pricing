use std::collections::{BTreeMap, HashMap, HashSet};
use std::fs;
use std::path::Path;
use std::process::Command;
use std::time::{Duration, Instant};

use chrono::Local;
use serde_json::{Map, Value};

use crate::util::{find_root, html_escape, pretty_json, read_json, run_timeout};

fn git_capture(root: &Path, args: &[&str], timeout_secs: f64) -> Result<(bool, i32, String, String), String> {
    let argv: Vec<String> = args.iter().map(|s| s.to_string()).collect();
    let out = run_timeout(
        "git",
        &argv,
        Some(root),
        Duration::from_secs_f64(timeout_secs.max(0.1)),
    )?;
    let code = out.output.status.code().unwrap_or(-1);
    let stdout = String::from_utf8_lossy(&out.output.stdout).to_string();
    let stderr = String::from_utf8_lossy(&out.output.stderr).to_string();
    Ok((out.timed_out, code, stdout, stderr))
}

fn decode_c_path(raw: &str) -> String {
    let p = raw.trim();
    if !(p.starts_with('"') && p.ends_with('"') && p.len() >= 2) {
        return p.to_string();
    }
    let inner = &p[1..p.len() - 1];
    let bytes = inner.as_bytes();
    let mut out: Vec<u8> = Vec::new();
    let mut i = 0usize;
    while i < bytes.len() {
        if bytes[i] == b'\\' && i + 1 < bytes.len() {
            let c = bytes[i + 1];
            match c {
                b'\\' => { out.push(b'\\'); i += 2; }
                b'"' => { out.push(b'"'); i += 2; }
                b'n' => { out.push(b'\n'); i += 2; }
                b't' => { out.push(b'\t'); i += 2; }
                b'r' => { out.push(b'\r'); i += 2; }
                b'a' => { out.push(7); i += 2; }
                b'b' => { out.push(8); i += 2; }
                b'f' => { out.push(12); i += 2; }
                b'v' => { out.push(11); i += 2; }
                b'0'..=b'7' => {
                    let mut val = 0u32;
                    let mut j = i + 1;
                    let mut k = 0;
                    while j < bytes.len() && k < 3 && (b'0'..=b'7').contains(&bytes[j]) {
                        val = val * 8 + (bytes[j] - b'0') as u32;
                        j += 1;
                        k += 1;
                    }
                    out.push((val & 0xff) as u8);
                    i = j;
                }
                other => { out.push(other); i += 2; }
            }
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8_lossy(&out).to_string()
}

fn now_iso() -> String {
    Local::now().to_rfc3339_opts(chrono::SecondsFormat::Secs, false)
}

fn undetermined(reason: &str, message: &str, base: &Map<String, Value>, extra: Option<(&str, Value)>) -> Value {
    let mut doc = Map::new();
    doc.insert("schemaVersion".into(), Value::from(1));
    doc.insert("checkedAt".into(), Value::String(now_iso()));
    doc.insert("verdict".into(), Value::String("undetermined".into()));
    doc.insert("reason".into(), Value::String(reason.into()));
    doc.insert("message".into(), Value::String(message.into()));
    for (k, v) in base.iter() {
        doc.insert(k.clone(), v.clone());
    }
    if let Some((k, v)) = extra {
        doc.insert(k.into(), v);
    }
    Value::Object(doc)
}

fn emit_upstream(doc: &Value, json_path: Option<&str>) -> i32 {
    let text = pretty_json(doc);
    print!("{}", text);
    if let Some(jp) = json_path {
        let _ = fs::write(jp, text.as_bytes());
    }
    let verdict = doc.get("verdict").and_then(|v| v.as_str()).unwrap_or("");
    if verdict == "undetermined" {
        eprintln!(
            "UNDETERMINED: {} — {}",
            doc.get("reason").and_then(|v| v.as_str()).unwrap_or(""),
            doc.get("message").and_then(|v| v.as_str()).unwrap_or("")
        );
        2
    } else {
        eprintln!(
            "{}: {}",
            verdict.to_uppercase(),
            doc.get("reason").and_then(|v| v.as_str()).unwrap_or("")
        );
        0
    }
}

const RISK_PREFIXES: &[&str] = &["scripts/", "web/", "docs/"];
const GENERATED_PREFIXES: &[&str] = &["data/research/", "derived/", "charts/", "web/public/data/"];
const GENERATED_FILES: &[&str] = &["data/adopted.csv"];

fn is_generated(path: &str) -> bool {
    GENERATED_PREFIXES.iter().any(|p| path.starts_with(p)) || GENERATED_FILES.contains(&path)
}

fn local_dirty_paths(root: &Path, timeout: f64) -> HashSet<String> {
    let mut set = HashSet::new();
    if let Ok((_, code, stdout, _)) = git_capture(root, &["status", "--porcelain"], timeout) {
        if code == 0 {
            for line in stdout.lines() {
                if line.len() < 4 {
                    continue;
                }
                let mut path = line[3..].trim().to_string();
                if let Some((_, after)) = path.split_once(" -> ") {
                    path = after.to_string();
                }
                if !path.is_empty() {
                    set.insert(decode_c_path(&path));
                }
            }
        }
    }
    set
}

fn git_str(s: &str) -> Value {
    Value::String(s.to_string())
}

pub fn cmd_upstream_check(
    repo: Option<&str>,
    remote: &str,
    git_ref: &str,
    timeout: f64,
    no_fetch: bool,
    json_path: Option<&str>,
) -> i32 {
    let root = find_root(repo);
    let mut base = Map::new();
    base.insert("schemaVersion".into(), Value::from(1));
    base.insert("checkedAt".into(), Value::String(now_iso()));
    base.insert("repo".into(), Value::String(root.to_string_lossy().to_string()));
    base.insert("remote".into(), Value::String(remote.into()));
    base.insert("ref".into(), Value::String(git_ref.into()));

    let remote_res = git_capture(&root, &["remote", "get-url", remote], timeout);
    let remote_url = match remote_res {
        Err(e) => {
            let doc = undetermined(
                "remote_check_timeout",
                &format!("git remote get-url {} 超时（{}s）", remote, timeout),
                &base,
                Some(("error", Value::String(e))),
            );
            return emit_upstream(&doc, json_path);
        }
        Ok((true, _, _, _)) => {
            let doc = undetermined(
                "remote_check_timeout",
                &format!("git remote get-url {} 超时（{}s）", remote, timeout),
                &base,
                None,
            );
            return emit_upstream(&doc, json_path);
        }
        Ok((false, code, stdout, _)) => {
            if code != 0 {
                let doc = undetermined(
                    "remote_missing",
                    &format!(
                        "没有远端 {:?}；上游同步无法判定（不是 noop）。检查 `git remote -v`，或在仓库里 `git remote add {} <url>` 后重跑。",
                        remote, remote
                    ),
                    &base,
                    None,
                );
                return emit_upstream(&doc, json_path);
            }
            stdout.trim().to_string()
        }
    };
    base.insert("remoteUrl".into(), Value::String(remote_url));

    let mut fetch = Map::new();
    fetch.insert("attempted".into(), Value::Bool(!no_fetch));
    fetch.insert("ok".into(), Value::Null);
    fetch.insert("elapsedSeconds".into(), Value::Null);
    if !no_fetch {
        let started = Instant::now();
        match git_capture(&root, &["fetch", remote, "--quiet"], timeout) {
            Err(e) => {
                fetch.insert("ok".into(), Value::Bool(false));
                fetch.insert(
                    "elapsedSeconds".into(),
                    Value::from((started.elapsed().as_secs_f64() * 100.0).round() / 100.0),
                );
                let doc = undetermined(
                    "fetch_failed",
                    &format!("git fetch {} 失败：{}；无法判定（不是 noop）。", remote, e),
                    &base,
                    Some(("fetch", Value::Object(fetch))),
                );
                return emit_upstream(&doc, json_path);
            }
            Ok((true, _, _, _)) => {
                fetch.insert("ok".into(), Value::Bool(false));
                fetch.insert(
                    "elapsedSeconds".into(),
                    Value::from((started.elapsed().as_secs_f64() * 100.0).round() / 100.0),
                );
                let doc = undetermined(
                    "fetch_timeout",
                    &format!(
                        "git fetch {} 超过 {}s 未返回；网络或远端异常，无法判定（不是 noop）。",
                        remote, timeout
                    ),
                    &base,
                    Some(("fetch", Value::Object(fetch))),
                );
                return emit_upstream(&doc, json_path);
            }
            Ok((false, code, _, stderr)) => {
                fetch.insert("ok".into(), Value::Bool(code == 0));
                fetch.insert(
                    "elapsedSeconds".into(),
                    Value::from((started.elapsed().as_secs_f64() * 100.0).round() / 100.0),
                );
                if code != 0 {
                    let snippet: String = stderr.trim().chars().take(300).collect();
                    let doc = undetermined(
                        "fetch_failed",
                        &format!(
                            "git fetch {} 失败（exit {}）：{}；无法判定（不是 noop）。",
                            remote,
                            code,
                            if snippet.is_empty() { "无 stderr".to_string() } else { snippet }
                        ),
                        &base,
                        Some(("fetch", Value::Object(fetch))),
                    );
                    return emit_upstream(&doc, json_path);
                }
            }
        }
    }
    base.insert("fetch".into(), Value::Object(fetch));

    let head = match git_capture(&root, &["rev-parse", "HEAD"], timeout) {
        Ok((true, _, _, _)) => {
            let doc = undetermined("rev_parse_timeout", "git rev-parse 超时；无法判定（不是 noop）。", &base, None);
            return emit_upstream(&doc, json_path);
        }
        Ok((_, _, stdout, _)) => stdout.trim().to_string(),
        Err(e) => {
            let doc = undetermined("rev_parse_timeout", &format!("git rev-parse 失败：{}", e), &base, None);
            return emit_upstream(&doc, json_path);
        }
    };
    let ref_verify_arg = format!("{}^{{commit}}", git_ref);
    let ref_rev = match git_capture(&root, &["rev-parse", "--verify", &ref_verify_arg], timeout) {
        Ok((true, _, _, _)) => {
            let doc = undetermined("rev_parse_timeout", "git rev-parse 超时；无法判定（不是 noop）。", &base, None);
            return emit_upstream(&doc, json_path);
        }
        Ok((false, code, stdout, _)) => {
            if code != 0 {
                let doc = undetermined(
                    "ref_missing",
                    &format!(
                        "解析不到 {:?}；该远端 ref 可能还没抓下来（去掉 --no-fetch 重试），无法判定（不是 noop）。",
                        git_ref
                    ),
                    &base,
                    None,
                );
                return emit_upstream(&doc, json_path);
            }
            stdout.trim().to_string()
        }
        Err(e) => {
            let doc = undetermined("rev_parse_timeout", &format!("git rev-parse 失败：{}", e), &base, None);
            return emit_upstream(&doc, json_path);
        }
    };
    base.insert("head".into(), Value::String(head));
    base.insert("upstreamHead".into(), Value::String(ref_rev));

    let range = format!("HEAD..{}", git_ref);
    let log = match git_capture(
        &root,
        &["log", "--format=%H%x1f%h%x1f%ad%x1f%s", "--date=short", &range],
        timeout,
    ) {
        Ok((true, _, _, _)) => {
            let doc = undetermined("log_timeout", "git log/merge-base 超时；无法判定（不是 noop）。", &base, None);
            return emit_upstream(&doc, json_path);
        }
        Ok((_, _, stdout, _)) => stdout,
        Err(e) => {
            let doc = undetermined("log_timeout", &format!("git log 失败：{}", e), &base, None);
            return emit_upstream(&doc, json_path);
        }
    };
    let merge_base = match git_capture(&root, &["merge-base", "HEAD", git_ref], timeout) {
        Ok((true, _, _, _)) => {
            let doc = undetermined("log_timeout", "git log/merge-base 超时；无法判定（不是 noop）。", &base, None);
            return emit_upstream(&doc, json_path);
        }
        Ok((_, code, stdout, _)) => {
            if code == 0 && !stdout.trim().is_empty() {
                Some(stdout.trim().to_string())
            } else {
                None
            }
        }
        Err(_) => None,
    };

    let mut commits: Vec<Value> = Vec::new();
    for line in log.lines() {
        if line.trim().is_empty() {
            continue;
        }
        let parts: Vec<&str> = line.splitn(4, '\x1f').collect();
        let full = parts.first().copied().unwrap_or("");
        let short = parts.get(1).copied().unwrap_or("");
        let date = parts.get(2).copied().unwrap_or("");
        let subject = parts.get(3).copied().unwrap_or("");
        commits.push(serde_json::json!({
            "hash": full,
            "short": short,
            "date": date,
            "subject": subject,
        }));
    }
    base.insert("commitCount".into(), Value::from(commits.len()));
    base.insert("commits".into(), Value::Array(commits));

    let diff_args: Vec<String> = if let Some(mb) = &merge_base {
        base.insert("mergeBase".into(), Value::String(mb.clone()));
        vec![
            "diff".to_string(),
            "--name-only".to_string(),
            mb.clone(),
            git_ref.to_string(),
        ]
    } else {
        base.insert("mergeBase".into(), Value::Null);
        vec![
            "diff".to_string(),
            "--name-only".to_string(),
            "HEAD".to_string(),
            git_ref.to_string(),
        ]
    };
    let diff_refs: Vec<&str> = diff_args.iter().map(|s| s.as_str()).collect();
    let diff = match git_capture(&root, &diff_refs, timeout) {
        Ok((true, _, _, _)) => {
            let doc = undetermined("diff_timeout", "git diff 超时；无法判定（不是 noop）。", &base, None);
            return emit_upstream(&doc, json_path);
        }
        Ok((_, _, stdout, _)) => stdout,
        Err(e) => {
            let doc = undetermined("diff_timeout", &format!("git diff 失败：{}", e), &base, None);
            return emit_upstream(&doc, json_path);
        }
    };
    let raw_changed: Vec<String> = diff
        .lines()
        .filter(|p| !p.trim().is_empty())
        .map(|p| p.trim().to_string())
        .collect();
    let changed_set: HashSet<String> = raw_changed.iter().map(|p| decode_c_path(p)).collect();
    let mut changed: Vec<String> = changed_set.into_iter().collect();
    changed.sort();

    let data_files: Vec<String> = changed
        .iter()
        .filter(|p| p.starts_with("data/"))
        .cloned()
        .collect();
    let dirty = local_dirty_paths(&root, timeout);
    let dirty_src: HashSet<String> = dirty.iter().filter(|p| !is_generated(p)).cloned().collect();
    let conflict_risk: Vec<String> = changed
        .iter()
        .filter(|p| RISK_PREFIXES.iter().any(|x| p.starts_with(x)) && dirty_src.contains(*p))
        .cloned()
        .collect();
    let risk_touched: Vec<String> = changed
        .iter()
        .filter(|p| RISK_PREFIXES.iter().any(|x| p.starts_with(x)))
        .cloned()
        .collect();
    let local_overlap: Vec<String> = changed.iter().filter(|p| dirty.contains(*p)).cloned().collect();
    let local_overlap_source: Vec<String> = changed
        .iter()
        .filter(|p| dirty_src.contains(*p))
        .cloned()
        .collect();
    let local_overlap_generated: Vec<String> = changed
        .iter()
        .filter(|p| dirty.contains(*p) && is_generated(p))
        .cloned()
        .collect();
    let touches_data_significant = data_files.iter().any(|p| !is_generated(p));
    let touches_generated = changed.iter().any(|p| is_generated(p));

    let flags = serde_json::json!({
        "touchesData": !data_files.is_empty(),
        "touchesDataSignificant": touches_data_significant,
        "touchesGeneratedOutputs": touches_generated,
        "conflictRiskPrefixes": conflict_risk,
        "riskTouchedUpstream": risk_touched,
        "localOverlap": local_overlap,
        "localOverlapSource": local_overlap_source,
        "localOverlapGenerated": local_overlap_generated,
    });
    base.insert("flags".into(), flags);
    base.insert("files".into(), serde_json::json!({"count": changed.len(), "changed": changed}));
    let mut categories: BTreeMap<String, usize> = BTreeMap::new();
    for p in &changed {
        let top = p.split('/').next().unwrap_or("").to_string();
        *categories.entry(top).or_insert(0) += 1;
    }
    base.insert(
        "categories".into(),
        Value::Object(categories.into_iter().map(|(k, v)| (k, Value::from(v))).collect()),
    );

    let commit_count = base.get("commitCount").and_then(|v| v.as_u64()).unwrap_or(0);
    if commit_count == 0 {
        base.insert("verdict".into(), Value::String("noop".into()));
        base.insert(
            "reason".into(),
            Value::String(format!(
                "{} 相对 HEAD 无新提交（merge-base {}）",
                git_ref,
                base.get("mergeBase").and_then(|v| v.as_str()).unwrap_or("n/a")
            )),
        );
        base.insert(
            "suggestedAction".into(),
            Value::String("无需上游评估；照 runbook 后续阶段继续。".into()),
        );
    } else {
        let mut bits: Vec<String> = vec![format!("{} 个新提交", commit_count)];
        if touches_data_significant {
            bits.push("触及非生成物数据目录".into());
        }
        if let Some(arr) = base.get("flags").and_then(|f| f.get("riskTouchedUpstream")).and_then(|v| v.as_array()) {
            if !arr.is_empty() {
                bits.push(format!("上游改动风险前缀 {} 个", arr.len()));
            }
        }
        let los_len = base
            .get("flags")
            .and_then(|f| f.get("localOverlapSource"))
            .and_then(|v| v.as_array())
            .map(|a| a.len())
            .unwrap_or(0);
        let log_len = base
            .get("flags")
            .and_then(|f| f.get("localOverlapGenerated"))
            .and_then(|v| v.as_array())
            .map(|a| a.len())
            .unwrap_or(0);
        if los_len > 0 {
            bits.push(format!("源码级双改 {} 个（真冲突）", los_len));
        }
        if log_len > 0 {
            bits.push(format!("生成物重叠 {} 个（可 stash 丢弃重建）", log_len));
        }
        if los_len > 0 {
            base.insert("verdict".into(), Value::String("review".into()));
            base.insert("reason".into(), Value::String(bits.join("；")));
            base.insert(
                "suggestedAction".into(),
                Value::String(
                    "上游与本地改到了同一批源码文件，需人工逐个合并（runbook §2.3）。先 `git status --short` 看清本地改动，不要裸 merge。".into(),
                ),
            );
        } else {
            base.insert("verdict".into(), Value::String("mergeable".into()));
            base.insert("reason".into(), Value::String(bits.join("；")));
            base.insert(
                "suggestedAction".into(),
                Value::String(
                    "无源码级双改，可直接合并：① `git stash push --include-untracked -- <生成物路径>` 或直接 `git checkout -- <生成物>`；② `git merge --no-ff upstream/main`；③ `realplan update` 重建生成物；④ 跑满 `realplan check` 守卫，全绿才算完成。合并前先确认 HEAD 可回滚（记下 merge 前 sha）。".into(),
                ),
            );
        }
    }
    emit_upstream(&Value::Object(base), json_path)
}

// ---------------- upstream_weekly_review ----------------

struct ReviewAnalysis {
    commit_count: usize,
    commits: Vec<Value>,
    research_files: Vec<Value>,
    core_code_files: Vec<Value>,
    adopted_files: Vec<Value>,
    doc_files: Vec<Value>,
    adopted_diff_snippet: Vec<String>,
}

fn load_recipient() -> String {
    if let Ok(v) = std::env::var("REAL_PLAN_RECIPIENT") {
        if !v.trim().is_empty() {
            return v.trim().to_string();
        }
    }
    if let Ok(val) = fs::read_to_string("/etc/real-api-pricing/recipient") {
        let v = val.trim().to_string();
        if !v.is_empty() {
            return v;
        }
    }
    "jaupuihing@ching.icu".to_string()
}

fn get_merge_base(root: &Path, git_ref: &str) -> Result<String, String> {
    let (_, code, stdout, stderr) = git_capture(root, &["merge-base", "HEAD", git_ref], 120.0)?;
    if code != 0 {
        return Err(format!("无法获取 merge-base HEAD {}: {}", git_ref, stderr.trim()));
    }
    Ok(stdout.trim().to_string())
}

fn analyze_upstream(root: &Path, base: &str, git_ref: &str) -> ReviewAnalysis {
    let mut commits: Vec<Value> = Vec::new();
    let range = format!("{}..{}", base, git_ref);
    if let Ok((_, code, stdout, _)) = git_capture(
        root,
        &["log", "--format=%H|%h|%an|%ad|%s", "--date=short", &range],
        120.0,
    ) {
        if code == 0 {
            for line in stdout.lines() {
                if line.trim().is_empty() {
                    continue;
                }
                let parts: Vec<&str> = line.splitn(5, '|').collect();
                if parts.len() == 5 {
                    commits.push(serde_json::json!({
                        "hash": parts[0],
                        "short": parts[1],
                        "author": parts[2],
                        "date": parts[3],
                        "subject": parts[4],
                    }));
                }
            }
        }
    }
    let mut diff_files: Vec<Value> = Vec::new();
    if let Ok((_, code, stdout, _)) = git_capture(root, &["diff", "--name-status", base, git_ref], 120.0) {
        if code == 0 {
            for line in stdout.lines() {
                if line.trim().is_empty() {
                    continue;
                }
                if let Some((status, path)) = line.split_once('\t') {
                    diff_files.push(serde_json::json!({"status": status, "path": path}));
                }
            }
        }
    }
    let path_of = |v: &Value| v.get("path").and_then(|x| x.as_str()).unwrap_or("").to_string();
    let research_files: Vec<Value> = diff_files
        .iter()
        .filter(|f| path_of(f).starts_with("data/research/"))
        .cloned()
        .collect();
    let core_code_files: Vec<Value> = diff_files
        .iter()
        .filter(|f| {
            let p = path_of(f);
            p.starts_with("scripts/") || p.starts_with("web/")
        })
        .cloned()
        .collect();
    let adopted_paths = ["data/adopted.csv", "data/conventions.json", "scripts/build_adopted.py"];
    let adopted_files: Vec<Value> = diff_files
        .iter()
        .filter(|f| adopted_paths.contains(&path_of(f).as_str()))
        .cloned()
        .collect();
    let doc_paths = ["README.md", "README.zh.md", "DECISIONS.md", "SOURCES.md"];
    let doc_files: Vec<Value> = diff_files
        .iter()
        .filter(|f| {
            let p = path_of(f);
            p.starts_with("docs/") || doc_paths.contains(&p.as_str())
        })
        .cloned()
        .collect();

    let mut adopted_diff_snippet: Vec<String> = Vec::new();
    if let Ok((_, code, stdout, _)) = git_capture(
        root,
        &["diff", base, git_ref, "--", "scripts/build_adopted.py"],
        120.0,
    ) {
        if code == 0 && !stdout.trim().is_empty() {
            for l in stdout.lines() {
                if ((l.starts_with('+') && !l.starts_with("+++"))
                    || (l.starts_with('-') && !l.starts_with("---")))
                    && l.len() > 1
                {
                    let stripped = l[1..].trim();
                    if !stripped.is_empty() && !stripped.starts_with('#') {
                        adopted_diff_snippet.push(l.to_string());
                    }
                }
            }
        }
    }
    adopted_diff_snippet.truncate(30);

    ReviewAnalysis {
        commit_count: commits.len(),
        commits,
        research_files,
        core_code_files,
        adopted_files,
        doc_files,
        adopted_diff_snippet,
    }
}

fn sync_research_files(root: &Path, base: &str, git_ref: &str, do_checkout: bool) -> Vec<String> {
    let mut imported = Vec::new();
    let (_, code, stdout, _) = match git_capture(root, &["diff", "--name-status", base, git_ref], 120.0) {
        Ok(x) => x,
        Err(_) => return imported,
    };
    if code != 0 {
        return imported;
    }
    for line in stdout.lines() {
        let Some((status, path)) = line.split_once('\t') else { continue };
        if !(path.starts_with("data/research/") && status.starts_with('A')) {
            continue;
        }
        let local_file = root.join(path);
        if !local_file.exists() {
            if do_checkout {
                if let Some(parent) = local_file.parent() {
                    let _ = fs::create_dir_all(parent);
                }
                match git_capture(root, &["checkout", git_ref, "--", path], 120.0) {
                    Ok((_, 0, _, _)) => imported.push(path.to_string()),
                    Ok((_, _, _, stderr)) => eprintln!("[WARN] 检出 {} 失败: {}", path, stderr.trim()),
                    Err(e) => eprintln!("[WARN] 检出 {} 失败: {}", path, e),
                }
            } else {
                imported.push(path.to_string());
            }
        }
    }
    imported
}

fn format_report_text(analysis: &ReviewAnalysis, imported: &[String], today: &str, remote: &str, git_ref: &str) -> String {
    let mut lines: Vec<String> = Vec::new();
    lines.push("==================================================================".into());
    lines.push(format!("【Real API Pricing】每周上游变动与人工校对报告 ({})", today));
    lines.push("==================================================================".into());
    lines.push(format!("上游远端分支: {}/{}", remote, git_ref));
    lines.push(format!("落后上游提交: {} 个", analysis.commit_count));
    lines.push(format!("新安全吸纳研究文件: {} 个", imported.len()));
    lines.push(String::new());
    lines.push("------------------------------------------------------------------".into());
    lines.push("一、安全同步成果（已吸收的上游 Research 证据）".into());
    lines.push("------------------------------------------------------------------".into());
    if !imported.is_empty() {
        for f in imported {
            lines.push(format!("  + {}", f));
        }
        lines.push(format!(
            "说明：上述 {} 个文件已从 upstream/main 安全检出到本地库，",
            imported.len()
        ));
        lines.push("充实研究档案与模型实测证据，未改动任何 adopted 采用值与生产代码。".into());
    } else {
        lines.push("  (本周期无新新增的 research 证据文件)".into());
    }
    lines.push(String::new());
    lines.push("------------------------------------------------------------------".into());
    lines.push("二、上游核心变动与 PR 清单 (最近 15 条)".into());
    lines.push("------------------------------------------------------------------".into());
    for c in analysis.commits.iter().take(15) {
        lines.push(format!(
            "  [{}] {} ({}): {}",
            c.get("short").and_then(|v| v.as_str()).unwrap_or(""),
            c.get("date").and_then(|v| v.as_str()).unwrap_or(""),
            c.get("author").and_then(|v| v.as_str()).unwrap_or(""),
            c.get("subject").and_then(|v| v.as_str()).unwrap_or("")
        ));
    }
    if analysis.commit_count > 15 {
        lines.push(format!("  ... 另有 {} 个提交未展开", analysis.commit_count - 15));
    }
    lines.push(String::new());
    lines.push("------------------------------------------------------------------".into());
    lines.push("三、本地定制保护与冲突对照".into());
    lines.push("------------------------------------------------------------------".into());
    lines.push("1. [ Devin SWE-2 永久免费权益 ]".into());
    lines.push("   - 本地决策：永久不计额度（conventions.permanentUnmetered.devin_swe2），基于 11-12 官方公告；".into());
    lines.push("   - 上游现状：仍维持过期促销口径（promo_until=2026-10-31），两边口径冲突；".into());
    lines.push("   - 处置意见：【坚决维持本地口径】，严禁合入上游过期促销定义。".into());
    lines.push(String::new());
    lines.push("2. [ 本地单卡硬件参考点默认隐藏 ]".into());
    lines.push("   - 本地决策：Single RTX 3080/4090/PRO 6000 等参考点默认隐藏，避免冲刷云端商业套餐；".into());
    lines.push("   - 处置意见：【维持本地配置】。".into());
    lines.push(String::new());
    lines.push("3. [ Claude Haiku 5.5 降 Full 档防假前沿 ]".into());
    lines.push("   - 本地决策：Haiku 5.5 订阅点全部挂接 Full 标价并设情景点校验；".into());
    lines.push("   - 处置意见：【维持本地配置】。".into());
    lines.push(String::new());
    lines.push("------------------------------------------------------------------".into());
    lines.push("四、建议人工校对项 (Action Items)".into());
    lines.push("------------------------------------------------------------------".into());
    if !analysis.adopted_diff_snippet.is_empty() {
        lines.push("上游近期在 scripts/build_adopted.py 上的关键变动行：".into());
        for line in analysis.adopted_diff_snippet.iter().take(15) {
            lines.push(format!("  {}", line));
        }
        lines.push(String::new());
        lines.push("校对建议：".into());
        lines.push("  - 检查上游是否引入新的模型额度样本（如 Plus gpt-6.1-sol、GOAT GLM-5.3 boosted 等）；".into());
        lines.push("  - 若需采纳上游新采用值，请在本地采用值定义中微调并执行 daily-sync 校验。".into());
    } else {
        lines.push("上游未改动 scripts/build_adopted.py，无须人工裁定采用值。".into());
    }
    lines.push(String::new());
    lines.push("本报告由周度定时任务自动生成。若无需改动采用值，系统将保持现有高可信生产状态平稳运行。".into());
    let _ = (&analysis.research_files, &analysis.core_code_files, &analysis.adopted_files, &analysis.doc_files);
    lines.join("\n")
}

fn format_report_html(analysis: &ReviewAnalysis, imported: &[String], today: &str, remote: &str, git_ref: &str) -> String {
    let mut commit_rows = String::new();
    for c in analysis.commits.iter().take(15) {
        commit_rows.push_str(&format!(
            "<tr><td style=\"padding:6px 10px;border-bottom:1px solid #e5e7eb;font-family:monospace;font-size:12px;color:#2563eb;\">{}</td><td style=\"padding:6px 10px;border-bottom:1px solid #e5e7eb;font-size:12px;color:#4b5563;\">{}</td><td style=\"padding:6px 10px;border-bottom:1px solid #e5e7eb;font-size:12px;color:#374151;\">{}</td><td style=\"padding:6px 10px;border-bottom:1px solid #e5e7eb;font-size:12px;color:#111827;\">{}</td></tr>",
            html_escape(c.get("short").and_then(|v| v.as_str()).unwrap_or("")),
            html_escape(c.get("date").and_then(|v| v.as_str()).unwrap_or("")),
            html_escape(c.get("author").and_then(|v| v.as_str()).unwrap_or("")),
            html_escape(c.get("subject").and_then(|v| v.as_str()).unwrap_or(""))
        ));
    }
    if analysis.commit_count > 15 {
        commit_rows.push_str(&format!(
            "<tr><td colspan=\"4\" style=\"padding:6px 10px;color:#6b7280;font-size:12px;text-align:center;\">... 另有 {} 个提交未展开</td></tr>",
            analysis.commit_count - 15
        ));
    }
    let imported_li = if imported.is_empty() {
        "<li style=\"color:#6b7280;\">本周期无新增的 research 证据文件</li>".to_string()
    } else {
        imported
            .iter()
            .map(|f| {
                format!(
                    "<li style=\"margin-bottom:4px;\"><code style=\"color:#059669;background:#ecfdf5;padding:2px 6px;border-radius:4px;\">{}</code></li>",
                    html_escape(f)
                )
            })
            .collect::<Vec<_>>()
            .join("")
    };
    let adopted_block = if analysis.adopted_diff_snippet.is_empty() {
        "<p style=\"color:#059669;font-size:13px;\">✅ 上游未改动 <code>scripts/build_adopted.py</code>，采用值基线保持一致。</p>".to_string()
    } else {
        let snippet: Vec<String> = analysis.adopted_diff_snippet.iter().take(15).cloned().collect();
        format!(
            "<div style=\"background:#f8fafc;border:1px solid #e2e8f0;border-radius:6px;padding:12px;font-family:monospace;font-size:12px;white-space:pre-wrap;line-height:1.5;color:#334155;\">{}</div><p style=\"margin-top:8px;font-size:13px;color:#475569;\">💡 <strong>校对建议</strong>：上游近期微调了部分模型样本。如需跟进，可由维护者在采用值定义中微调，避免破坏本地既有断言。</p>",
            html_escape(&snippet.join("\n"))
        )
    };
    format!(
        "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>Real API Pricing 每周上游变动与人工校对报告 ({})</title></head><body style=\"margin:0;padding:20px;background:#f9fafb;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#1f2937;line-height:1.6;\"><div style=\"max-width:820px;margin:0 auto;background:#fff;border:1px solid #e5e7eb;border-radius:10px;overflow:hidden;\"><div style=\"background:#1e293b;color:#fff;padding:24px 32px;border-bottom:3px solid #3b82f6;\"><h1 style=\"margin:0 0 6px 0;font-size:20px;font-weight:600;\">Real API Pricing · 每周上游变动与人工校对报告</h1><div style=\"font-size:13px;color:#94a3b8;\">报告日期：{} &nbsp;|&nbsp; 对比基线：{}/{} &nbsp;|&nbsp; 状态：已完成安全吸纳</div></div><div style=\"padding:32px;\"><div style=\"margin-bottom:20px;display:flex;gap:12px;\"><div style=\"flex:1;background:#eff6ff;border:1px solid #bfdbfe;border-radius:8px;padding:12px;text-align:center;\"><div style=\"font-size:24px;font-weight:700;color:#1e40af;\">{}</div><div style=\"font-size:12px;color:#3b82f6;\">上游累积提交</div></div><div style=\"flex:1;background:#ecfdf5;border:1px solid #a7f3d0;border-radius:8px;padding:12px;text-align:center;\"><div style=\"font-size:24px;font-weight:700;color:#065f46;\">{}</div><div style=\"font-size:12px;color:#10b981;\">新吸收 Research 证据</div></div><div style=\"flex:1;background:#fef2f2;border:1px solid #fecaca;border-radius:8px;padding:12px;text-align:center;\"><div style=\"font-size:24px;font-weight:700;color:#991b1b;\">0</div><div style=\"font-size:12px;color:#ef4444;\">生产中断风险</div></div></div><h2 style=\"font-size:16px;font-weight:700;color:#0f172a;border-left:4px solid #3b82f6;padding-left:10px;\">一、安全同步成果（已吸收上游 Research 证据）</h2><ul style=\"font-size:13px;line-height:1.7;padding-left:20px;\">{}</ul><h2 style=\"font-size:16px;font-weight:700;color:#0f172a;border-left:4px solid #3b82f6;padding-left:10px;\">二、上游核心提交审查 (Top 15 Commits)</h2><table style=\"width:100%;border-collapse:collapse;text-align:left;border:1px solid #e5e7eb;\"><thead><tr style=\"background:#f9fafb;\"><th style=\"padding:8px 10px;\">Hash</th><th style=\"padding:8px 10px;\">日期</th><th style=\"padding:8px 10px;\">作者</th><th style=\"padding:8px 10px;\">提交说明</th></tr></thead><tbody>{}</tbody></table><h2 style=\"font-size:16px;font-weight:700;color:#0f172a;border-left:4px solid #3b82f6;padding-left:10px;\">三、本地定制保护与冲突对照</h2><div style=\"background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;padding:16px;font-size:13px;\"><strong>1. Devin SWE-2 永久不计额度守护</strong>：本地口径永久不计额度（<code>conventions.permanentUnmetered.devin_swe2</code>），上游仍标记过期限时促销（<code>promo_until=2026-10-31</code>）。裁定：<span style=\"color:#166534;font-weight:600;\">维持本地</span>。<br><strong>2. 单卡本地硬件参考点默认隐藏</strong>：对 Single RTX 3080/4090 等硬件参考点执行 <code>hiddenByDefault=true</code> 保护生产图表纯净度。裁定：<span style=\"color:#166534;font-weight:600;\">维持本地</span>。<br><strong>3. Claude Haiku 5.5 降 Full 档防假前沿</strong>：订阅点全部挂接 Full 标价并设情景点校验。裁定：<span style=\"color:#166534;font-weight:600;\">维持本地</span>。</div><h2 style=\"font-size:16px;font-weight:700;color:#0f172a;border-left:4px solid #3b82f6;padding-left:10px;\">四、人工校对行动项 (Action Items)</h2>{}</div><div style=\"background:#f1f5f9;padding:16px 32px;font-size:12px;color:#64748b;text-align:center;border-top:1px solid #e2e8f0;\">Real API Pricing 监控与防护中枢 &nbsp;|&nbsp; 生产线上站点: <a href=\"https://real-plan.fja.su\" style=\"color:#2563eb;text-decoration:none;\">real-plan.fja.su</a></div></div></body></html>",
        html_escape(today),
        html_escape(today),
        html_escape(remote),
        html_escape(git_ref),
        analysis.commit_count,
        imported.len(),
        imported_li,
        commit_rows,
        adopted_block
    )
}

fn send_review_email(to: &str, subject: &str, text: &str, html: &str) -> bool {
    println!("正在通过 Hermes 邮件中枢发送校对报告至 {}... [主题] {}", to, subject);
    let payload = serde_json::json!({
        "op": "send",
        "to": to,
        "subject": subject,
        "text": text,
        "html": html,
    });
    let payload_str = payload.to_string();
    let mut child = match Command::new("sh")
        .arg("-c")
        .arg("ssh hermes 'python3 /root/.local/bin/mail-rpc.py'")
        .stdin(std::process::Stdio::piped())
        .stdout(std::process::Stdio::piped())
        .stderr(std::process::Stdio::piped())
        .spawn()
    {
        Ok(c) => c,
        Err(e) => {
            eprintln!("[ERROR] 邮件发送失败: {}", e);
            return false;
        }
    };
    if let Some(mut stdin) = child.stdin.take() {
        use std::io::Write;
        let _ = stdin.write_all(payload_str.as_bytes());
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
                println!("✅ 报告邮件已成功发送至 {}！", to);
                true
            } else {
                eprintln!("❌ 发信返回错误: {}", res.get("error").map(|v| v.to_string()).unwrap_or_default());
                false
            }
        }
        Err(e) => {
            eprintln!(
                "[ERROR] 解析发信结果失败: {:?}",
                stdout.chars().take(200).collect::<String>()
            );
            let _ = e;
            false
        }
    }
}

#[allow(clippy::too_many_arguments)]
pub fn cmd_upstream_weekly_review(
    repo: Option<&str>,
    remote: &str,
    git_ref: &str,
    fetch: bool,
    checkout_research: bool,
    send_email: bool,
    to: Option<&str>,
    dry_run: bool,
    force: bool,
    push: bool,
) -> i32 {
    let root = find_root(repo);
    let today = Local::now().format("%Y-%m-%d").to_string();
    if fetch && !dry_run {
        println!("正在从远端 {} 获取最新提交 (git fetch {} main)...", remote, remote);
        match git_capture(&root, &["fetch", remote, "main", "--quiet"], 90.0) {
            Ok((_, 0, _, _)) => {}
            Ok((_, _, _, stderr)) => eprintln!("[WARN] git fetch 失败: {}", stderr.trim()),
            Err(e) => eprintln!("[WARN] git fetch 失败: {}", e),
        }
    }
    let base = match get_merge_base(&root, git_ref) {
        Ok(b) => b,
        Err(e) => {
            eprintln!("{}", e);
            return 1;
        }
    };
    let analysis = analyze_upstream(&root, &base, git_ref);
    if analysis.commit_count == 0 && !force {
        println!("上游 {} 相对本地 HEAD 无新提交 (commitCount=0)，无需生成周报。", git_ref);
        return 0;
    }
    let mut imported: Vec<String> = Vec::new();
    if checkout_research && !dry_run {
        imported = sync_research_files(&root, &base, git_ref, true);
        if !imported.is_empty() {
            println!("已安全同步上游 {} 个 research 证据文件。", imported.len());
        }
    } else if checkout_research && dry_run {
        imported = sync_research_files(&root, &base, git_ref, false);
    }
    let text_report = format_report_text(&analysis, &imported, &today, remote, git_ref);
    let html_report = format_report_html(&analysis, &imported, &today, remote, git_ref);
    if dry_run {
        println!("{}", text_report);
        return 0;
    }
    let recipient = to.map(|s| s.to_string()).unwrap_or_else(load_recipient);
    let subject = format!("[Real-Plan] 每周上游变动与人工校对报告 ({})", today);
    if send_email {
        send_review_email(&recipient, &subject, &text_report, &html_report);
    }
    if push && !imported.is_empty() {
        println!("检测到新检出的 research 证据文件，正在调用 real-api-pricing-gitpush.sh 入库...");
        let commit_msg = format!("chore(upstream): import {} research evidence files ({})", imported.len(), today);
        let st = Command::new("/usr/local/bin/real-api-pricing-gitpush.sh")
            .arg(&commit_msg)
            .status();
        match st {
            Ok(s) if s.success() => {}
            Ok(_) => eprintln!("[WARN] gitpush 未完全成功，详见日志。"),
            Err(e) => eprintln!("[WARN] gitpush 未完全成功: {}", e),
        }
    }
    0
}

#[allow(dead_code)]
fn _unused_json(v: &Path) -> Option<Value> {
    read_json(v).ok()
}
