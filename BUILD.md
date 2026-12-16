# Reproducing the charts

Use Python 3.10+ and Node.js 22.12+ (CI uses 22; the root deployment dependency requires Node.js 22). Install dependencies with `python -m pip install -r requirements.txt`, `npm ci` (repository root) and `npm --prefix web ci` (website).
For Chinese chart text, install Microsoft YaHei or Noto Sans CJK SC. Font substitution can change the layout on other systems. Interactive HTML loads Plotly from its CDN.

Run from the repository root, in order:

```sh
python scripts/build_adopted.py
python scripts/compute.py
python scripts/checks/verify_i18n.py
python scripts/readme_stats.py
python scripts/checks/verify_benchmark_configs.py
python scripts/checks/verify_aa_snapshot.py
python scripts/checks/verify_deepswe.py
python scripts/checks/verify_aa_payload_fields.py
python scripts/checks/verify_haiku55_tiers.py
python scripts/checks/verify_list_blended.py
python scripts/checks/verify_scenario_points.py
python scripts/checks/verify_price_basis.py
python scripts/plot_svg.py
node scripts/render_svg.cjs
python scripts/build_html.py
node scripts/checks/verify_configuration_html.cjs
python scripts/plot_quotas.py
python scripts/checks/verify_fee_bands.py
python scripts/checks/verify_chart_labels.py
python scripts/publish_charts.py
python scripts/checks/verify_svg.py
python scripts/checks/verify_label_overlap.py
python scripts/checks/verify_front_label_overlap.py
python scripts/checks/verify_four_boards.py
python scripts/checks/verify_publication.py
python scripts/checks/verify_hidden_defaults.py
python scripts/checks/verify_deploy_assets.py
python scripts/checks/verify_palette.py
python scripts/checks/verify_channel_vendor.py
python scripts/checks/verify_docs_refs.py
```

To run the whole chain in one pass, use `python scripts/checks/run_all.py` (the repository `.venv` interpreter). It executes the checks above in the same order, prints `OK / KNOWN-NOISE / FAIL` for each of them and exits non-zero only on a real failure. The single tolerated noise is `verify_label_overlap.py` on a machine without Microsoft YaHei, where glyph metrics are not comparable; it is reported as `KNOWN-NOISE` with the reason (and the run stays green), while every other check keeps failing the run. Running the checks one by one is still the reference when diagnosing a single step.

CI (`.github/workflows/ci.yml`) checks the committed outputs against a fresh run:

- It runs the pipeline above on Ubuntu for every PR and every push to `main`, then fails if the committed `data/`, `derived/` or text-comparable `charts/` outputs (tables, interactive HTML, hand-written Pareto SVGs) differ from a fresh run.
- `python scripts/readme_stats.py --check` fails on stale README statistics; it now also covers `data/README.md`.
- On pull requests the data job runs `python scripts/checks/verify_snapshot_date.py --base FETCH_HEAD`, which fails when `data/adopted.csv` changed without `conventions.json` `updatedAt` advancing past the base branch — or being equal to today's date when the base is already today.
- `verify_aa_payload_fields.py` fails when the newest AA snapshot (per `compute.py` `SCORE_FILES` order and `supplement` semantics) has a trimmed `rawRecords` payload — a shrunken row count or a collapsed `medianEndToEndResponseTimeSeconds` coverage silently flattens the task-time axis, as in the 2026-10-01 round-5 snapshot — or when a score stops being its raw row's own 4-decimal value/label, or the `claude-haiku-5-5` `configurationRank` moves.
- `verify_haiku55_tiers.py` fails when the Claude Haiku 5.5 scenario rows in `data/adopted.csv` drift from the `list-prices` tier ratios (≤100k : >100k : 50/50 mix = 1 : 5 : 3) or when `real_usd_per_mtok` no longer equals `price_usd / (monthly_yi * 100)` to 8 significant digits; it is the guard against subscription rows whose tier price never got a `list-prices` entry.
- `verify_list_blended.py` fails when a subscription row in `derived/points.json` has no positive `list_blended_usd_per_mtok` and its model is not on the explicit no-API-tier whitelist — that `None` is exactly what makes the front end fall back to `MEDIAN_AA_TASK_MTOK (3.51759) × real_usd_per_mtok`, collapsing effort tiers onto one x (the 2026-10-08 GPT-6 Luna false frontier). Whitelist entries marked `pending` (an AA raw price exists but no `list-prices` tier was built yet) print a WARN and should be deleted once the tier lands.
- `verify_scenario_points.py` fails when a scenario point — a row that shares its model, board score and configuration with a main row and only differs by price tier, such as the four Claude Haiku 5.5 `>100k` / `50/50` rows added on 2026-10-08 — lands on any of the 8 board cost frontiers, or when it stops being dominated on a scored board by a same-model, same-score, cheaper point. The frontier math follows `scripts/cli.py` (`cost × real ÷ (benchmark_list_price or list_blended)`, falling back to `3.51759 × real`) with `hyperqwen_local_*` excluded, and is evaluated both over all points and over `tier=main`. Failures name the scenario point, the board, the tier scope and the dominator (or its absence: a tier price registered backwards), and the guard cross-checks the explicit `SCENARIO_PLAN_IDS` list against `data/adopted.csv` and `derived/points.json` — **a new scenario point must be registered there**, otherwise only the scenario-shaped WARN fallback would catch it.
- `verify_price_basis.py` guards the denominator of the front-end cost axis (`cost × real ÷ list`, where `cost ÷ list` is the token count of the AA task): every `benchmark_list_price` must equal the blend of its AA row's three-tier price under the project standard mix (0.97 / 0.025 / 0.005), and the front-end `??` chain (`mapping.benchmark_list_price ?? configuration.benchmark_list_price ?? point.list_blended_usd_per_mtok`) must resolve to that AA price on every mapping. This is what makes "the denominator was swapped for the curated tier" fail loudly instead of shipping — the 2026-10-08 MiMo V2.5 Pro false-cheap frontier understated its cost by 12.5×. Configurations whose AA price diverges from the curated tier by more than [0.5, 2.0]× are printed as INFO pointing at `derived/list-price-divergence.json`: there the **curated tier** is the suspect one and needs manual verification, never a denominator change.
- PNGs and matplotlib SVGs depend on the rendering machine's fonts, so CI rebuilds them only to feed the checks; render and commit them locally.
- To judge "stale artifact vs real change" after a rebuild, run `.venv/bin/python scripts/chart_fingerprint.py --compare data/research/chart-fingerprint-2026-10-08.json` (exit 0 = byte-identical, exit 1 = added/removed/changed listed) instead of diffing files by eye; PNGs are byte-stable across re-renders on one machine, so add `--ignore '*.png'` only when comparing across machines with different fonts.
- `verify_label_overlap.py` measures real glyph boxes and therefore needs the chart fonts (Microsoft YaHei / Noto Sans CJK SC); it prints a SKIP line and passes under `CHART_FONT_FALLBACK=1`.
- `verify_front_label_overlap.py` is the font-independent counterpart: it reads the committed Pareto SVGs, reconstructs each `front-label` bounding box from its `text` coordinates and `plot_svg.text_width()` (width factor 0.92), and fails on any >8x5px overlap or a box within 30px of the canvas edge. It caught four real collisions the glyph-based check could not report locally.
- A second job runs the website's `npm test` and `npm run build`.

On Windows, set `PYTHONIOENCODING=utf-8` if the console cannot print Chinese filenames. `plot_static.py` is a compatibility entry point for `plot_svg.py`.

## CLI only

The CLI can build independently from the committed adopted and derived data.
It needs Node.js 22.12+ and its own dependencies, without Python, root npm
dependencies, website dependencies or a running website. From the repository
root:

```sh
npm --prefix cli ci
npm --prefix cli run typecheck
npm --prefix cli test
node cli/dist/main.js price --company Anthropic --limit 3
node cli/dist/main.js allowance --company Anthropic --fee-band 0-30
```

`npm test` builds the executable and `cli/data/site.json` before testing data
validation, online loading and cache fallback, website query parity and CLI
behavior. `npm --prefix cli run build`
is sufficient when only the executable and snapshot are needed. The website
and CLI share `scripts/lib/build-site-data.mjs`; both verify adopted values
against `data/adopted.csv` without changing their numeric precision.

To prepare a local installation package, run `npm pack` from `cli/`; this
typechecks and rebuilds before including the executable, snapshot, README
and LICENSE. Install the resulting tarball with
`npm install -g /absolute/path/to/real-api-pricing-0.1.0.tgz`.
After the maintainer publishes the package, install it with
`npm install -g real-api-pricing`. Queries check the website dataset by default
and automatically fall back to validated cache or the bundled snapshot.
`--data <site.json>` reads only that local file. Usage and output contracts are in
[cli/README.md](cli/README.md) and [docs/cli-design.md](docs/cli-design.md).

## Go engine (`realplan`)

The Go 1.24 engine (`cmd/realplan/`) owns AA sync, deterministic chart-label
layout, compact queries and the check summary. It uses only the standard library:

```bash
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan
./bin/realplan sync-aa --skip-fetch --dry-run
./bin/realplan fix-labels --check
./bin/realplan query deepseek-v4.1-flash
./bin/realplan check
```

- `realplan sync-aa [--date YYYY-MM-DD] [--skip-fetch] [--dry-run] [--deploy]`
  fetches both AA pages natively, discovers the latest `scores-aa-round*.json`
  prior by date (no hardcoded date/round), parses RSC payloads, maps slugs via
  `config/aa-slug-map.json`, builds the snapshot, recovers deprecated models,
  updates `data/conventions.json` `updatedAt` and `data/research/manifest.json`,
  refreshes `scripts/or_tasktime.py`, runs `fix-labels`, and with `--deploy`
  triggers the full build/deploy/check chain. stdout is one compact JSON
  summary (<1.5 KB).
- `realplan fix-labels [--check]` reads the rendered SVGs and applies the exact
  `scripts/checks/verify_front_label_overlap.py` geometry (8×5px threshold, 0.92
  width factor, 30px canvas margin) to write deterministic full-tier offsets
  into `config/label-offsets.json`; `scripts/plot_svg.py` loads these overrides
  on top of its built-in defaults.
- `realplan check` runs `scripts/checks/run_all.py` and prints only the compact
  OK / KNOWN-NOISE / FAIL counts plus failing lines.
- `realplan query <model>` prints a compact JSON query (≤1900 bytes) against
  `derived/points.json` and `/var/www/real-plan/data/site.json`.
- `data/research/manifest.json` is the data-driven `SCORE_FILES` /
  `LIST_PRICE_FILES` registry read by `scripts/compute.py` (legacy tuples remain
  as fallback); `config/aa-slug-map.json` replaces the old hardcoded slug flags.
  `config/label-offsets.json` stores the solved layout offsets.
- `Makefile` shortcuts: `make build-go`, `make test-go`, `make sync-aa ARGS=...`,
  `make check`, `make web`, `make deploy`.

## Layout

- `data/research/`: append-only evidence and dated leaderboard snapshots. Historical claims may disagree with current adoption decisions.
- `data/raw/`: aggregate usage evidence, retained for traceability.
- `data/conventions.json`: shared calculation conventions and exchange rate.
- `config/channel-colors.json`: the single channel palette for the website and every Python chart; its `channels` array is also the single id-prefix → channel map.
- `config/allowance-fee-bands.json`: monthly-fee band boundaries shared by the website and the Python overview charts.
- `scripts/build_adopted.py`: adopted values, confidence and rationale; generates `data/adopted.csv`.
- `derived/`: price/score summary pairs, lossless benchmark configurations and explicit plan/configuration reference mappings. Run `compute.py` to regenerate all derived JSON/CSV files.
- `data/i18n/`: English translations of the Chinese adoption `source`/`decision_note` text shown on the website. Whenever a `source` or `decision_note` changes, run `python scripts/checks/verify_i18n.py --sync` and fill in the English.
- `charts/`: public bilingual charts and tables; start with `charts/README.md`. English and Chinese filenames live in `en/` and `zh/`, grouped into `pareto/`, `overview/` and `frontier/`.
- `_build/`: ignored intermediate renders, interactive HTML and audit reports. `publish_charts.py` exports full-data Pareto charts and all overview/frontier figures to `charts/`. Selected-data renders are never published.
- `scripts/checks/`: coordinate, frontier and language checks.
- `web/`: the interactive site (Vite/React); see [web/README.md](web/README.md).
- `cli/`: the TypeScript query CLI with automatic offline fallback; see [cli/README.md](cli/README.md).
- `scripts/lib/build-site-data.mjs`: snapshot adapter shared by the website and CLI.

Older `data/subscription-quotas*.json`, `data/subscriptions.json` and claim archives are historical evidence, not current build inputs. The build uses the adoption script and dated research scores. Local `_backup/` and caches are ignored by Git and are not publication assets.

## Publication status

License and attribution boundaries: [SOURCES.md](SOURCES.md). Redaction scope and local-backup policy: [PUBLICATION.md](PUBLICATION.md).
