use std::fs;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Command, Output, Stdio};
use std::thread;
use std::time::{Duration, Instant};

use serde_json::Value;
use sha2::{Digest, Sha256};

pub fn find_root(flag: Option<&str>) -> PathBuf {
    if let Some(p) = flag {
        return fs::canonicalize(p).unwrap_or_else(|_| PathBuf::from(p));
    }
    if let Ok(p) = std::env::var("REALPLAN_ROOT") {
        if !p.trim().is_empty() {
            return PathBuf::from(p);
        }
    }
    let cwd = std::env::current_dir().unwrap_or_else(|_| PathBuf::from("."));
    let mut cur: Option<&Path> = Some(cwd.as_path());
    while let Some(dir) = cur {
        if dir.join("data/research/manifest.json").is_file()
            || dir.join("data/adopted.csv").is_file()
            || dir.join("web/public/data/site.json").is_file()
            || dir.join("go.mod").is_file()
        {
            return dir.to_path_buf();
        }
        cur = dir.parent();
    }
    cwd
}

pub fn read_text(path: &Path) -> std::io::Result<String> {
    let b = fs::read(path)?;
    Ok(String::from_utf8_lossy(&b).to_string())
}

pub fn read_json(path: &Path) -> Result<Value, String> {
    let text = fs::read_to_string(path).map_err(|e| format!("{}: {}", path.display(), e))?;
    serde_json::from_str(&text).map_err(|e| format!("{}: {}", path.display(), e))
}

pub fn read_json_or_empty(path: &Path) -> Value {
    read_json(path).unwrap_or(Value::Object(Default::default()))
}

pub fn write_atomic(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    let parent = path.parent().unwrap_or_else(|| Path::new("."));
    let file_name = path
        .file_name()
        .map(|s| s.to_string_lossy().to_string())
        .unwrap_or_else(|| "tmp".to_string());
    let tmp = parent.join(format!(
        ".{}.tmp-{}-{}",
        file_name,
        std::process::id(),
        chrono::Utc::now().timestamp_nanos_opt().unwrap_or(0)
    ));
    {
        let mut f = fs::File::create(&tmp)?;
        f.write_all(bytes)?;
        f.sync_all().ok();
    }
    fs::rename(&tmp, path).or_else(|_| {
        let _ = fs::remove_file(&tmp);
        fs::write(path, bytes)
    })
}

pub fn sha256_file(path: &Path) -> std::io::Result<String> {
    let mut file = fs::File::open(path)?;
    let mut hasher = Sha256::new();
    std::io::copy(&mut file, &mut hasher)?;
    Ok(hex(&hasher.finalize()))
}

pub fn sha256_bytes(bytes: &[u8]) -> String {
    let mut hasher = Sha256::new();
    hasher.update(bytes);
    hex(&hasher.finalize())
}

fn hex(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push_str(&format!("{:02x}", b));
    }
    s
}

pub fn pretty_json(v: &Value) -> String {
    let mut s = serde_json::to_string_pretty(v).unwrap_or_else(|_| "null".to_string());
    s.push('\n');
    s
}

/// Python-style round(x, ndigits) with banker's rounding for exact halves.
pub fn py_round(x: f64, n: i32) -> f64 {
    if !x.is_finite() {
        return x;
    }
    let scale = 10f64.powi(n);
    let v = x * scale;
    let f = v.floor();
    let diff = v - f;
    let eps = 1e-9;
    let rounded = if (diff - 0.5).abs() < eps {
        if (f as i64) % 2 == 0 {
            f
        } else {
            f + 1.0
        }
    } else {
        v.round()
    };
    rounded / scale
}

pub fn val_str(v: Option<&Value>) -> String {
    match v {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Number(n)) => n.to_string(),
        Some(Value::Bool(b)) => b.to_string(),
        Some(Value::Null) | None => String::new(),
        Some(other) => other.to_string(),
    }
}

pub fn val_f64(v: Option<&Value>) -> Option<f64> {
    match v {
        Some(Value::Number(n)) => n.as_f64(),
        Some(Value::String(s)) => s.trim().parse::<f64>().ok(),
        _ => None,
    }
}

pub fn get_str(v: &Value, key: &str) -> String {
    v.get(key).map(|x| val_str(Some(x))).unwrap_or_default()
}

pub fn get_f64(v: &Value, key: &str) -> Option<f64> {
    val_f64(v.get(key))
}

pub fn get_bool(v: &Value, key: &str) -> bool {
    v.get(key).and_then(|x| x.as_bool()).unwrap_or(false)
}

pub fn truthy(v: Option<&Value>) -> bool {
    match v {
        None | Some(Value::Null) => false,
        Some(Value::Bool(b)) => *b,
        Some(Value::Number(n)) => n.as_f64().map(|f| f != 0.0).unwrap_or(false),
        Some(Value::String(s)) => !s.is_empty(),
        Some(Value::Array(a)) => !a.is_empty(),
        Some(Value::Object(o)) => !o.is_empty(),
    }
}

pub fn html_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 16);
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&#x27;"),
            _ => out.push(c),
        }
    }
    out
}

pub fn python_repr_list(items: &[String]) -> String {
    let inner: Vec<String> = items.iter().map(|s| format!("'{}'", s.replace('\'', "\\'"))).collect();
    format!("[{}]", inner.join(", "))
}

/// Locate the Go realplan binary (env override, /usr/local/bin, repo bin).
pub fn realplan_bin(root: &Path) -> String {
    if let Ok(p) = std::env::var("REALPLAN_BIN") {
        if !p.trim().is_empty() {
            return p;
        }
    }
    let candidates = [
        PathBuf::from("/usr/local/bin/realplan"),
        root.join("bin/realplan"),
    ];
    for c in candidates.iter() {
        if c.exists() {
            return c.to_string_lossy().to_string();
        }
    }
    "realplan".to_string()
}

pub fn inherit_status(program: &str, args: &[String], cwd: Option<&Path>) -> i32 {
    let mut cmd = Command::new(program);
    cmd.args(args);
    if let Some(d) = cwd {
        cmd.current_dir(d);
    }
    match cmd.status() {
        Ok(st) => st.code().unwrap_or(1),
        Err(e) => {
            eprintln!("ERROR: failed to run {}: {}", program, e);
            1
        }
    }
}

pub fn inherit_capture(program: &str, args: &[String], cwd: Option<&Path>, stdin_data: Option<&str>) -> Result<Output, String> {
    let mut cmd = Command::new(program);
    cmd.args(args);
    if let Some(d) = cwd {
        cmd.current_dir(d);
    }
    if stdin_data.is_some() {
        cmd.stdin(Stdio::piped());
    }
    cmd.stdout(Stdio::piped()).stderr(Stdio::piped());
    let mut child = cmd.spawn().map_err(|e| format!("failed to run {}: {}", program, e))?;
    if let Some(data) = stdin_data {
        if let Some(mut stdin) = child.stdin.take() {
            stdin.write_all(data.as_bytes()).map_err(|e| e.to_string())?;
        }
    }
    child.wait_with_output().map_err(|e| e.to_string())
}

pub struct TimeoutOutput {
    pub timed_out: bool,
    pub output: Output,
}

/// Run a command with a timeout; kills the child on expiry.
pub fn run_timeout(program: &str, args: &[String], cwd: Option<&Path>, timeout: Duration) -> Result<TimeoutOutput, String> {
    let mut cmd = Command::new(program);
    cmd.args(args);
    if let Some(d) = cwd {
        cmd.current_dir(d);
    }
    cmd.stdout(Stdio::piped()).stderr(Stdio::piped());
    let mut child = cmd.spawn().map_err(|e| format!("failed to run {}: {}", program, e))?;
    // Drain pipes concurrently so large outputs (e.g. git status) cannot deadlock.
    let mut child_stdout = child.stdout.take().ok_or_else(|| "no stdout".to_string())?;
    let mut child_stderr = child.stderr.take().ok_or_else(|| "no stderr".to_string())?;
    let out_thread = thread::spawn(move || {
        let mut buf = Vec::new();
        let _ = child_stdout.read_to_end(&mut buf);
        buf
    });
    let err_thread = thread::spawn(move || {
        let mut buf = Vec::new();
        let _ = child_stderr.read_to_end(&mut buf);
        buf
    });
    let start = Instant::now();
    loop {
        match child.try_wait() {
            Ok(Some(status)) => {
                let stdout = out_thread.join().unwrap_or_default();
                let stderr = err_thread.join().unwrap_or_default();
                return Ok(TimeoutOutput {
                    timed_out: false,
                    output: Output { status, stdout, stderr },
                });
            }
            Ok(None) => {
                if start.elapsed() >= timeout {
                    let _ = child.kill();
                    let status = child.wait().map_err(|e| e.to_string())?;
                    let stdout = out_thread.join().unwrap_or_default();
                    let stderr = err_thread.join().unwrap_or_default();
                    return Ok(TimeoutOutput {
                        timed_out: true,
                        output: Output { status, stdout, stderr },
                    });
                }
                thread::sleep(Duration::from_millis(25));
            }
            Err(e) => return Err(e.to_string()),
        }
    }
}

/// Minimal fnmatch supporting *, ? and [...] character classes.
pub fn fnmatch(name: &str, pattern: &str) -> bool {
    fnmatch_bytes(name.as_bytes(), pattern.as_bytes())
}

fn fnmatch_bytes(name: &[u8], pat: &[u8]) -> bool {
    fn rec(n: &[u8], p: &[u8]) -> bool {
        if p.is_empty() {
            return n.is_empty();
        }
        match p[0] {
            b'*' => {
                let mut i = 0;
                while i <= n.len() {
                    if rec(&n[i..], &p[1..]) {
                        return true;
                    }
                    i += 1;
                }
                false
            }
            b'?' => !n.is_empty() && rec(&n[1..], &p[1..]),
            b'[' => {
                if n.is_empty() {
                    return false;
                }
                let mut i = 1;
                let negate = i < p.len() && (p[i] == b'!' || p[i] == b'^');
                if negate {
                    i += 1;
                }
                let mut matched = false;
                let mut first = true;
                while i < p.len() && (p[i] != b']' || first) {
                    first = false;
                    if i + 2 < p.len() && p[i + 1] == b'-' && p[i + 2] != b']' {
                        if p[i] <= n[0] && n[0] <= p[i + 2] {
                            matched = true;
                        }
                        i += 3;
                    } else {
                        if p[i] == n[0] {
                            matched = true;
                        }
                        i += 1;
                    }
                }
                if i >= p.len() {
                    // unbalanced '[' is literal
                    n[0] == b'[' && rec(&n[1..], &p[1..])
                } else if matched != negate {
                    rec(&n[1..], &p[i + 1..])
                } else {
                    false
                }
            }
            c => !n.is_empty() && n[0] == c && rec(&n[1..], &p[1..]),
        }
    }
    rec(name, pat)
}

pub fn http_client(timeout_secs: u64, user_agent: &str) -> Result<reqwest::blocking::Client, String> {
    reqwest::blocking::Client::builder()
        .timeout(Duration::from_secs(timeout_secs))
        .user_agent(user_agent)
        .build()
        .map_err(|e| e.to_string())
}
