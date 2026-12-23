# Reproducing the data, charts and website

Use **Go 1.24+** and **Node.js 22.12+** (CI uses Node 22; the root deployment
dependency requires Node.js 22). Install Node dependencies with `npm ci`
(repository root) and `npm --prefix web ci` (website). No Python runtime or
matplotlib is required: the entire data/compute/chart/check pipeline is native
Go (`cmd/realplan`, `internal/*`) plus Node (`sharp` via
`scripts/render_svg.cjs` and the Vite website).

For Chinese chart text, install Microsoft YaHei or Noto Sans CJK SC. The Go
SVG charts embed a deterministic font stack; interactive HTML loads Plotly
from its CDN.

Run from the repository root:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan
./bin/realplan update [--no-charts] [--fast-checks]
```

`realplan update` runs the complete atomic pipeline:

1. `build-adopted` — validates `data/subscriptions.json` and regenerates
   `data/adopted.csv` (UTF-8 BOM + CRLF; never edit the CSV by hand).
2. `compute` — joins adopted rows × score snapshots (`data/research/manifest.json`)
   × list prices × task-time/speed data into `derived/points.json`,
   `derived/benchmark-configurations.json`, `derived/benchmark-points.json`
   (plus CSV variants and `derived/list-price-divergence.json`).
3. `plot` — pure Go SVG generation for all 12 Pareto charts and every
   quota/price overview + per-board frontier chart/table, writes
   `_build/SVG坐标核对.json` and `_build/render-manifest.json`, and builds the
   interactive Plotly HTML `_build/帕累托交互图.html`.
4. `node scripts/render_svg.cjs` — converts every generated SVG to PNG with
   `sharp`.
5. `publish` — copies the full-data charts with bilingual filenames and writes
   `charts/README.md` + `_build/published-charts.json`.
6. Web build — `npm run build` under `web/` (it already runs `npm run data`,
   verified against `data/adopted.csv`).
7. Atomic deploy — mirrors `web/dist/` into `/var/www/real-plan` via a staging
   directory + rename swap (no stale hashed assets).
8. `check` — runs all 22 native guards and prints one compact JSON summary.

`realplan update` takes an exclusive lock at `/tmp/realplan-update.lock` and
emits JSON stage events (`stage`/`event`/`duration_ms`/`durationMs`/`ok`) on
stderr. Flags: `--no-charts` skips chart plot/render/publish and implies fast
checks; `--fast-checks` runs the 14 data/config checks and skips chart/HTML guards
plus `verify_deploy_assets.py`; `--max-duration D` bounds total pipeline time
(cancels child process groups and aborts before atomic deploy on expiry, exiting
non-zero without marking `ok:true`). `sync-singularity --deploy` also accepts
`--no-charts`, `--max-duration` and `--skip-deploy-if-unchanged` (content-hash
gated). Batch subscription/model upserts go through a single atomic write and at
most one pipeline run via:

```sh
./bin/realplan upsert-models --file batch.json [--dry-run] [--no-deploy] [--no-charts] [--max-duration 5m]
```

`batch.json` is a JSON array of `plan_id`, `plan_name`, `price_usd`, `model`,
`monthly_yi` (or `allowance_usd`), `source_zh`/`source_en`, `note_zh`/`note_en`,
plus optional `plan_name_en`, `confidence`, `full_tier`, `inherit_date`,
`cached_price`, `input_price`, `output_price`, `channel`. All rows are preflighted
before any file write; unchanged rows (by content hash) skip disk writes and
deploy entirely.

Step-by-step equivalents:

```sh
./bin/realplan build-adopted
./bin/realplan compute
./bin/realplan plot
node scripts/render_svg.cjs
./bin/realplan publish
npm --prefix web run build
./bin/realplan check
```

Other engine commands:

```sh
./bin/realplan sync-singularity [--date YYYY-MM-DD] [--skip-fetch] [--dry-run] [--deploy] [--force]
./bin/realplan sync-aa [--date YYYY-MM-DD] [--skip-fetch] [--dry-run] [--deploy] [--force]
./bin/realplan fix-labels [--check]
./bin/realplan refresh-tasktime [--model ID] [--refresh-cache]
./bin/realplan probe <model> [--aa-slug SLUG] [--openrouter-slug SLUG]
./bin/realplan i18n-sync [--apply-json FILE]
./bin/realplan add-sub --plan-id ID --plan-name NAME --price-usd N --model MODEL \
  --monthly-yi N --source-zh TEXT --source-en TEXT --note-zh TEXT --note-en TEXT
./bin/realplan clone-sub --anchor-model M --target-model M [--ratio 1.0]
./bin/realplan query <model> [--limit N]
./bin/realplan diff
./bin/realplan report
go test ./...
```

The native check chain (implemented in `internal/checks`) covers the former
Python guards: i18n, benchmark configurations, AA snapshot/payload fields,
retired-board guard, Haiku 5.5 tiers, list blended prices, scenario points, price basis,
interactive HTML (executed under Node), fee bands, chart label wrapping, SVG
coordinates/frontiers, front-label geometry, three-board coverage, publication
hashes, hidden defaults, deploy asset parity, channel palette (CIEDE2000),
channel/vendor consistency and documentation references.

CI (`.github/workflows/ci.yml`) runs on Ubuntu with **Go 1.24 + Node 22 + Rust**:

- rebuilds `adopted.csv`/derived data and fails if committed `data/`, `derived/`
  or text-comparable `charts/` outputs differ (PNGs are rendered only to feed
  guards; deterministic Pareto SVGs are compared);
- runs `./bin/realplan check` (all 22 guards);
- runs `cargo test` / `cargo build --release` on the `rust/` helper crate;
- runs the website tests/build and the CLI tests/package check.

Optional non-pipeline helpers remain available through the Rust crate under
`rust/` (binary `/usr/local/bin/realplan-rs`, static-pie musl build via
`cargo build --release --target x86_64-unknown-linux-musl`): `add-score`,
`capture-chart`, `verify-hidden-defaults`, `verify-deploy-assets`,
`visibility-matrix`, `chart-fingerprint`, `check-gate1`,
`readme-stats`, `source-health`, `upstream-check`, `upstream-weekly-review`,
`aa-fetch-parse`, `aa-build-snapshot`, `assemble-logos`, `viz-extract`,
`viz-render`, `viz-variants`, `viz-hd`, and the legacy `cli` compatibility
wrapper. The host `real_plan_audit` plugin calls `realplan-rs
verify-hidden-defaults` / `verify-deploy-assets`; `real_plan_add_score` and
`real_plan_capture_chart` call `realplan-rs add-score` / `capture-chart`.
There are no `.py` files left in the repository; Rust helpers are not invoked
by the Go engine itself.

## Go engine layout

- `cmd/realplan/main.go` — CLI entrypoint.
- `internal/adopted` — `data/subscriptions.json` schema + `data/adopted.csv` writer.
- `internal/compute` — benchmark configurations, list prices, derived outputs.
- `internal/tasktime` — AA model-page tokens × OpenRouter p50 throughput/latency.
- `internal/probe` — live AA/OpenRouter vs local/deployed reconciliation.
- `internal/i18n` — bilingual registry sync and URL/filename/number guards.
- `internal/subs` — add-sub / clone-sub CRUD with channel/vendor preflight.
- `internal/charts` — pure Go SVG Pareto/quota charts, interactive HTML, publish.
- `internal/checks` — 22 native checks (zero Python/PIL dependency).
- `internal/pipeline` — `realplan update` orchestration + atomic deploy.
- `internal/report` — `realplan report` / `realplan diff` (frontier-state JSON).
- `internal/aa`, `internal/labels`, `internal/manifest`, `internal/query` —
  AA sync/recovery, label collision solver, manifest registry and compact query.
- `rust/` — `realplan-rs` helper CLI (guards, add-score, capture-chart,
  audits, external compatibility commands).

## Layout

- `data/subscriptions.json`: canonical adopted rows (one per `plan_id::served_model`) with `data_date`, `data_date_kind`, `data_date_from`, `chart_tier`, `confidence`, `source`, `note` and `plan_name_en`. `data/adopted.csv` is generated from it.
- `data/models.json`: model display names, vendor prefixes, OpenDesign mappings, served-model aliases, time fallbacks, OpenCode Go / Command Code GOAT fallback price rows.
- `config/boards.json`: canonical board order and display metadata.
- `data/research/`: append-only evidence and dated leaderboard snapshots; `manifest.json` is the data-driven `scoreFiles` / `listPriceFiles` registry.
- `data/conventions.json`: shared calculation conventions and exchange rate.
- `config/channel-colors.json`: single channel palette + id-prefix → channel map.
- `config/allowance-fee-bands.json`: shared monthly-fee band boundaries.
- `config/hidden-by-default.json` and `config/deprecated-models.json`: default-view exclusions.
- `derived/`: price/score summary pairs, lossless benchmark configurations and explicit plan/configuration reference mappings.
- `data/i18n/adopted.en.json`: English translations; run `./bin/realplan i18n-sync --apply-json <file>` or `./bin/realplan i18n-sync` to resync missing entries.
- `charts/`: public bilingual charts and tables; start with `charts/README.md`.
- `_build/`: ignored intermediate renders, interactive HTML and audit reports.
- `web/`: the interactive site (Vite/React); see `web/README.md`.
- `cli/`: the TypeScript query CLI with automatic offline fallback; see `cli/README.md`.

Older `data/subscription-quotas*.json`, `data/extra_subscriptions.json` and claim
archives are historical evidence, not current build inputs. License and
attribution boundaries: `SOURCES.md`. Local `_backup/` and caches are ignored
and are not publication assets.
