mod aa;
mod assemble;
mod capture;
mod cli_compat;
mod fingerprint;
mod gate1;
mod import_deepswe;
mod readme_stats;
mod source_health;
mod upstream;
mod util;
mod verify;
mod visibility;
mod viz;

use std::path::Path;
use std::process::ExitCode;

use clap::{Parser, Subcommand};

#[derive(Parser)]
#[command(
    name = "realplan-rs",
    version,
    about = "Rust helper CLI for real-api-pricing (real-plan.fja.su): guards, add-score, chart capture, audits and ad-hoc tools",
    disable_help_subcommand = true
)]
struct Cli {
    /// Repository root (default: auto-detect from cwd)
    #[arg(long, global = true)]
    repo: Option<String>,
    #[command(subcommand)]
    command: Commands,
}

#[derive(Subcommand)]
enum Commands {
    /// Record an AA public leaderboard score as a supplement snapshot
    AddScore {
        #[arg(long)]
        model: String,
        #[arg(long)]
        slug: Option<String>,
        #[arg(long)]
        date: Option<String>,
        #[arg(long = "round", default_value_t = 1)]
        round_no: i32,
        #[arg(long)]
        deploy: bool,
        #[arg(long = "dry-run")]
        dry_run: bool,
    },
    /// Headless 2x HiDPI capture of real-plan.fja.su chart + hermes-share publish
    CaptureChart {
        #[arg(long, default_value = "price")]
        mode: String,
        #[arg(long)]
        name: Option<String>,
    },
    /// Guard: hidden-by-default view admission (config + site.json markers)
    VerifyHiddenDefaults,
    /// Guard: web/dist must match deployed /var/www/real-plan
    VerifyDeployAssets {
        #[arg(long)]
        dist: Option<String>,
        #[arg(long)]
        deploy: Option<String>,
    },
    /// Model x board visibility matrix
    VisibilityMatrix {
        #[arg(long)]
        model: Option<String>,
        #[arg(long = "list-models")]
        list_models: bool,
        #[arg(long = "write-docs")]
        write_docs: bool,
    },
    /// Fingerprint chart artifacts and compare against a baseline JSON
    ChartFingerprint {
        #[arg(long)]
        root: Option<String>,
        #[arg(long)]
        compare: Option<String>,
        #[arg(long)]
        write: Option<String>,
        #[arg(long)]
        ignore: Vec<String>,
        #[arg(long = "show-unchanged")]
        show_unchanged: bool,
        #[arg(long = "json")]
        json_out: bool,
        #[arg(long)]
        quiet: bool,
    },
    /// Gate 1 assertions over derived/points.json
    CheckGate1 {
        #[arg(long)]
        points: Option<String>,
        #[arg(long = "save-baseline")]
        save_baseline: Option<String>,
        #[arg(long)]
        baseline: Option<String>,
        #[arg(long = "new-models")]
        new_models: Option<String>,
        #[arg(long = "allow-no-price")]
        allow_no_price: Vec<String>,
        #[arg(long = "diff-models")]
        diff_models: Option<String>,
        #[arg(long)]
        snapshot: Option<String>,
        #[arg(long = "json")]
        json_out: Option<String>,
    },
    /// Import saved official DeepSWE v1.1 leaderboard JSON
    ImportDeepswe {
        input: String,
        #[arg(long)]
        date: String,
        #[arg(long)]
        output: String,
    },
    /// Sync <!-- stat:NAME --> markers in README files
    ReadmeStats {
        #[arg(long)]
        check: bool,
    },
    /// Pre-fetch source health check (AA pages + Anthropic pricing page)
    SourceHealth {
        #[arg(long, default_value_t = 90.0)]
        timeout: f64,
        #[arg(long = "json")]
        json_path: Option<String>,
        #[arg(long)]
        sources: Option<String>,
        #[arg(long = "url-map")]
        url_map: Vec<String>,
    },
    /// Read-only upstream sync check (git only)
    UpstreamCheck {
        #[arg(long, default_value = "upstream")]
        remote: String,
        #[arg(long = "ref", default_value = "upstream/main")]
        git_ref: String,
        #[arg(long, default_value_t = 120.0)]
        timeout: f64,
        #[arg(long = "no-fetch")]
        no_fetch: bool,
        #[arg(long = "json")]
        json_path: Option<String>,
    },
    /// Weekly upstream review report (text/HTML, optional email/push)
    UpstreamWeeklyReview {
        #[arg(long, default_value = "upstream")]
        remote: String,
        #[arg(long = "ref", default_value = "upstream/main")]
        git_ref: String,
        #[arg(long)]
        fetch: bool,
        #[arg(long = "checkout-research")]
        checkout_research: bool,
        #[arg(long = "send-email")]
        send_email: bool,
        #[arg(long)]
        to: Option<String>,
        #[arg(long = "dry-run")]
        dry_run: bool,
        #[arg(long)]
        force: bool,
        #[arg(long)]
        push: bool,
    },
    /// Decode AA models leaderboard HTML RSC payload to raw JSON array
    AaFetchParse { input: String, output: String },
    /// Build an AA snapshot archive from models payload + coding-agents HTML
    AaBuildSnapshot {
        #[arg(long = "models-json", default_value = "/tmp/aa_models_raw.json")]
        models_json: String,
        #[arg(long = "agents-html", default_value = "/tmp/aa_agents.html")]
        agents_html: String,
        #[arg(long = "collected-at", default_value = "2026-10-08")]
        collected_at: String,
        #[arg(long = "round", default_value_t = 6)]
        round_no: i32,
        #[arg(long)]
        output: Option<String>,
        #[arg(long = "prior")]
        prior: Vec<String>,
        #[arg(long = "new-slug")]
        new_slug: Vec<String>,
        #[arg(long = "new-host")]
        new_host: Vec<String>,
    },
    /// Assemble provider logo SVGs from _fetch/_src caches
    AssembleLogos {
        #[arg(long)]
        dir: Option<String>,
    },
    /// Extract per-model 4D metrics for demo viz charts
    VizExtract {
        #[arg(long = "or-file")]
        or_file: Option<String>,
    },
    /// Render demo viz charts (SVG) from _build/viz/metrics.json
    VizRender,
    /// Render 3D variant demo charts (SVG)
    VizVariants,
    /// Render HD demo charts (SVG)
    VizHd,
    /// Legacy real-api-pricing-cli compatibility wrapper
    Cli {
        #[arg(trailing_var_arg = true, allow_hyphen_values = true)]
        args: Vec<String>,
    },
}

fn main() -> ExitCode {
    let raw_args: Vec<String> = std::env::args().collect();
    let mut argv: Vec<String> = raw_args.clone();
    // When invoked via symlink named real-api-pricing-cli, route to the legacy CLI wrapper.
    if let Some(prog) = raw_args.first() {
        let base = Path::new(prog)
            .file_name()
            .map(|s| s.to_string_lossy().to_string())
            .unwrap_or_default();
        if base.contains("real-api-pricing-cli") || base == "realplan-cli" {
            argv = vec![raw_args[0].clone(), "cli".to_string()];
            argv.extend(raw_args.iter().skip(1).cloned());
        }
    }
    let cli = match Cli::try_parse_from(&argv) {
        Ok(c) => c,
        Err(e) => {
            let _ = e.print();
            return ExitCode::from(if e.use_stderr() { 2 } else { 0 });
        }
    };
    let repo = cli.repo.as_deref();
    let code = match cli.command {
        Commands::AddScore {
            model,
            slug,
            date,
            round_no,
            deploy,
            dry_run,
        } => aa::cmd_add_score(
            repo,
            &model,
            slug.as_deref(),
            date.as_deref(),
            round_no,
            deploy,
            dry_run,
        ),
        Commands::CaptureChart { mode, name } => capture::cmd_capture_chart(repo, &mode, name.as_deref()),
        Commands::VerifyHiddenDefaults => {
            let root = util::find_root(repo);
            let out = verify::verify_hidden_defaults(&root);
            verify::print_hidden_outcome(&out)
        }
        Commands::VerifyDeployAssets { dist, deploy } => {
            let root = util::find_root(repo);
            let dist_path = dist
                .map(|d| std::path::PathBuf::from(d))
                .unwrap_or_else(|| root.join("web/dist"));
            let deploy_path = deploy
                .map(|d| std::path::PathBuf::from(d))
                .unwrap_or_else(|| std::path::PathBuf::from("/var/www/real-plan"));
            let out = verify::verify_deploy_assets(&root, &dist_path, &deploy_path);
            verify::print_deploy_outcome(&out)
        }
        Commands::VisibilityMatrix {
            model,
            list_models,
            write_docs,
        } => visibility::cmd_visibility_matrix(repo, model.as_deref(), list_models, write_docs),
        Commands::ChartFingerprint {
            root,
            compare,
            write,
            ignore,
            show_unchanged,
            json_out,
            quiet,
        } => fingerprint::cmd_chart_fingerprint(
            repo,
            root.as_deref(),
            compare.as_deref(),
            write.as_deref(),
            &ignore,
            show_unchanged,
            json_out,
            quiet,
        ),
        Commands::CheckGate1 {
            points,
            save_baseline,
            baseline,
            new_models,
            allow_no_price,
            diff_models,
            snapshot,
            json_out,
        } => gate1::cmd_check_gate1(
            repo,
            points.as_deref(),
            save_baseline.as_deref(),
            baseline.as_deref(),
            new_models.as_deref(),
            &allow_no_price,
            diff_models.as_deref(),
            snapshot.as_deref(),
            json_out.as_deref(),
        ),
        Commands::ImportDeepswe { input, date, output } => {
            import_deepswe::cmd_import_deepswe(Path::new(&input), &date, Path::new(&output))
        }
        Commands::ReadmeStats { check } => readme_stats::cmd_readme_stats(repo, check),
        Commands::SourceHealth {
            timeout,
            json_path,
            sources,
            url_map,
        } => source_health::cmd_source_health(
            timeout,
            json_path.as_deref(),
            sources.as_deref(),
            &url_map,
        ),
        Commands::UpstreamCheck {
            remote,
            git_ref,
            timeout,
            no_fetch,
            json_path,
        } => upstream::cmd_upstream_check(
            repo,
            &remote,
            &git_ref,
            timeout,
            no_fetch,
            json_path.as_deref(),
        ),
        Commands::UpstreamWeeklyReview {
            remote,
            git_ref,
            fetch,
            checkout_research,
            send_email,
            to,
            dry_run,
            force,
            push,
        } => upstream::cmd_upstream_weekly_review(
            repo,
            &remote,
            &git_ref,
            fetch,
            checkout_research,
            send_email,
            to.as_deref(),
            dry_run,
            force,
            push,
        ),
        Commands::AaFetchParse { input, output } => aa::cmd_aa_fetch_parse(&input, &output),
        Commands::AaBuildSnapshot {
            models_json,
            agents_html,
            collected_at,
            round_no,
            output,
            prior,
            new_slug,
            new_host,
        } => {
            let parse_pairs = |items: &[String]| -> Vec<(String, String)> {
                items
                    .iter()
                    .filter_map(|s| s.split_once('=').map(|(a, b)| (a.to_string(), b.to_string())))
                    .collect()
            };
            aa::cmd_aa_build_snapshot(
                repo,
                &models_json,
                &agents_html,
                &collected_at,
                round_no,
                output.as_deref(),
                &prior,
                &parse_pairs(&new_slug),
                &parse_pairs(&new_host),
            )
        }
        Commands::AssembleLogos { dir } => assemble::cmd_assemble_logos(repo, dir.as_deref()),
        Commands::VizExtract { or_file } => viz::cmd_viz_extract(repo, or_file.as_deref()),
        Commands::VizRender => viz::cmd_viz_render(repo),
        Commands::VizVariants => viz::cmd_viz_variants(repo),
        Commands::VizHd => viz::cmd_viz_hd(repo),
        Commands::Cli { args } => cli_compat::run_cli(&args, repo),
    };
    ExitCode::from((code & 0xff) as u8)
}
