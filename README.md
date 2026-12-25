**English** | [中文](README.zh.md)

# Real API Pricing

**[Live dashboard → https://real-plan.fja.su/](https://real-plan.fja.su/)** — English / 中文 · no sign-up · open data, open methodology.

AI coding plans sell a monthly subscription, not a per-token price. This project converts every plan into a real USD-per-million-token price — **monthly fee ÷ usable monthly tokens** — and plots it against three independent capability boards.

Snapshot <!-- stat:snapshot -->2026-12-25<!-- /stat --> · <!-- stat:points_total -->563<!-- /stat --> plan × model points · 3 leaderboards.

![Real price vs. Singularity Index Pareto frontier](charts/en/pareto/pareto-singularity-index.svg)

## At a glance

| Metric | Value |
|---|---:|
| Plan × model points | <!-- stat:points_total -->563<!-- /stat --> |
| Subscriptions with a monthly allowance | <!-- stat:points_allowance -->524<!-- /stat --> |
| Permanent unmetered (≈$0) | <!-- stat:points_unmetered -->1<!-- /stat --> |
| Metered APIs at list price | <!-- stat:points_metered -->38<!-- /stat --> |
| Archived benchmark configurations | <!-- stat:configs_total -->245<!-- /stat --> |
| Explicit plan ↔ configuration mappings | <!-- stat:refs_total -->1638<!-- /stat --> |
| Active leaderboards | 3 |

- **Real price, not sticker price.** A price floor at saturated use; every token — input, output, cache reads and writes — counts.
- **Measured when possible, converted when needed.** Dashboard back-calculations, controlled saturation runs, usage logs and official token tables come first; dollar pools use one documented comparison workload.
- **Quota windows.** `5h / 7d / 1m` caps on shared pools are shown per point and are never added to the monthly allowance.
- **Cost per task.** The site's real price × Artificial Analysis's benchmark cost per task ÷ benchmark list price. **Cost per task & speed are temporarily sourced from Artificial Analysis.**
- **Task time and 3D terrain.** p50 latency + output tokens ÷ p50 throughput, plus an interactive 3D model × plan × score surface in the dashboard.
- **Every layer is traceable.** Confidence, data date, source, decision note and dated evidence are attached to every adopted row; hidden reference rows remain in the export.

## Why Singularity Index is the primary board

The three active boards are deliberately ordered: **Singularity Index (ECI-weighted) first, Artificial Analysis Intelligence Index second, Agent Arena third.**

- **Singularity Index (primary).** Derived from the ECI latent-variable scale with IRT-style joint estimation of model capability and benchmark difficulty/discrimination. Benchmark weights are balanced by category and organization instead of arbitrary fixed weights; saturated benchmarks automatically lose discriminating weight; versions and cohorts are equated onto one capability scale. See the [Singularity Index methodology](https://singularityindex.xyz/#method).
- **Artificial Analysis Intelligence Index (secondary).** Retained because AA has the widest model coverage and remains the temporary source of cost-per-task and speed data — no better dataset exists yet. Its fixed index weights are arbitrary and carry known bias, and version bumps break score comparability, so it is not the primary capability ranking. **Cost per task & speed temporarily sourced from Artificial Analysis.**
- **Agent Arena (third).** Overall performance ranking on real agent tasks; kept as an agentic-workflow check alongside the two capability indices.

## How to read the charts

- Each point is one plan × the model it serves. X is real USD per million tokens on a log scale, cheaper to the right. Y is the selected leaderboard's score.
- Filled squares are subscriptions; hollow diamonds are metered APIs at list price. Both compete on the same frontier.
- The black line is the Pareto frontier of the current selection: no point is both cheaper and higher-scoring.
- Prices assume the whole allowance is used. Use half of it and your real price doubles.
- Static charts use each model's highest archived configuration. The interactive dashboard switches between all archived configurations, harnesses and reasoning efforts.
- Singularity Index scores use each model's highest available reasoning-effort tier (`none < minimal < low < medium < high < xhigh < max < persistent`) from the site's `data/efforts.json` profiles; models without an explicit profile fall back to the unspecified-effort Reported SI, recorded as effort `standard`. Highest-effort profiles publish no bootstrap interval — the Reported-SI 90% range is retained per row (`reportedSiLo`–`reportedSiHi`) for audit but is not shown as the interval of the highest-effort score. AA intervals and estimate/self-report labels are preserved on hover.

## Query from the terminal

### TypeScript CLI — `rap`

Queries the live dataset and automatically falls back to a validated cache or bundled snapshot when offline. Requires Node.js 22.12+.

```sh
npm --prefix cli ci
npm --prefix cli run build
node cli/dist/main.js price --company Anthropic
node cli/dist/main.js allowance --company Anthropic --fee-band 0-30
node cli/dist/main.js query --board singularity_index --frontier --format json
```

Models, companies, channels and plans are separate columns; JSON and CSV exports, evidence, configuration details and comparisons are available. See the [CLI README](cli/README.md) and the [command reference](docs/cli-command-reference.md). Coding agents can load the [Real Model Price skill](.agents/skills/real-model-price/SKILL.md).

### Go engine and Rust helpers — `realplan` / `realplan-rs`

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan
./bin/realplan query claude-opus-5.5
./bin/realplan update   # compute → charts → web build → atomic deploy → 22 guards
```

`realplan` (Go) is the compute, chart, publish, check and deploy engine. `realplan-rs` (Rust) supplies guards and maintenance commands: `visibility-matrix`, `verify-hidden-defaults`, `verify-deploy-assets`, `chart-fingerprint`, `readme-stats`, `add-score`, `capture-chart` and more. The whole repository runs without Python — Go, Rust and Node only. Build steps are in [BUILD.md](BUILD.md).

## Methodology

- **Monthly allowance.** Tokens per month at saturated use. A month is four weeks unless the vendor defines its own monthly pool (Kimi's is 5× the weekly pool; Droid's month is 2× its weekly allowance). Input, output and cache tokens all count.
- **Quota windows.** Per-model `5h`, `7d` and `1m` caps sit on top of a shared monthly pool. They are displayed next to each point for planning; the monthly allowance stays the pool total and windows are never summed.
- **Measured first.** The strongest evidence is a direct measurement: tokens used against the change in a dashboard quota percentage, local usage logs, controlled saturation runs, or an official absolute-token table. Samples with a token breakdown are converted to list worth and then to the channel's workload tier; raw totals without a breakdown keep their totals and are flagged as not workload-normalized.
- **Converted when necessary.** Dollar or credit pools and metered API prices use one comparison workload: 97% cache reads, 2.5% fresh input, 0.5% output. Anthropic models price the fresh-input share at the 5-minute cache-write rate; Google and StepFun use a low-cache variant (85% / 14.5% / 0.5%). This is a convention, not a claim about anyone's real usage.
- **Off-peak pricing** (GLM, DeepSeek, MiMo) appears as separate scenario points, never averaged.
- **Confidence.** High means a dashboard back-calculation, controlled test or official table; medium means an official multiplier on a strong anchor or multiple consistent sources; low means a single report or cross-plan assumption. Derived values are never presented as measurements.
- **One plan, several models.** Every served model gets its own point; those allowances are alternatives and do not add up.
- **Cost per task.** `real_usd_per_mtok × AA cost_per_task ÷ benchmark_list_price`. For Singularity Index rows, cost-per-task and speed fields are temporarily reused from the newest matching AA Intelligence configuration for the same model; no fabricated values. When a list price is missing, the documented median-task-token fallback applies.
- **Scores** come from each leaderboard and are never mixed across boards. Missing stays missing.
- **Permanent unmetered.** A model a plan does not meter is drawn at ≈$0 on a dedicated slot at the right edge. Currently <!-- stat:points_unmetered -->1<!-- /stat --> such point: SWE-2 in Devin Desktop and CLI on Devin Pro, a permanent Teams/Pro/Max benefit confirmed by Cognition.

Every adopted value, its evidence and the reason for the choice: [DECISIONS.md](DECISIONS.md), [CONVENTIONS.md](CONVENTIONS.md) and the `decision_note` column of [adopted.csv](data/adopted.csv).

## Leaderboards

Three active boards, each with its own snapshot, metric and source — never merged or rescaled.

| Board | Metric | Snapshot | Links |
|---|---|---|---|
| Singularity Index (ECI-weighted) | Singularity Index | 2026-12-18 | [SVG](charts/en/pareto/pareto-singularity-index.svg) · [PNG](charts/en/pareto/pareto-singularity-index.png) · [中文](charts/zh/pareto/帕累托_奇点指数榜.svg) |
| Artificial Analysis Intelligence Index v5.1 | Intelligence Index | 2026-12-19 | [SVG](charts/en/pareto/pareto-aa-intelligence.svg) · [PNG](charts/en/pareto/pareto-aa-intelligence.png) · [中文](charts/zh/pareto/帕累托_AA智力榜.svg) |
| Agent Arena · Overall | Net Improvement % | 2026-11-12 | [SVG](charts/en/pareto/pareto-agent-arena.svg) · [PNG](charts/en/pareto/pareto-agent-arena.png) · [中文](charts/zh/pareto/帕累托_AgentArena榜.svg) |

- **Singularity Index (ECI-weighted)** — primary capability board from [singularityindex.xyz](https://singularityindex.xyz/#models). ECI-derived IRT-style index: benchmark difficulty and discrimination are fitted jointly with capability, weights are balanced by category/organization, saturated tests lose discriminating weight, and versions/cohorts share one scale. Ranked models require at least 5 benchmark fits. Scores default to each model's highest reasoning-effort tier; the Reported SI, its 90% bootstrap interval and the upstream `best` tier are retained per row for audit. Exact official-id → project-model mappings live in `config/singularity-slug-map.json`; cost per task and speed are temporarily reused from AA Intelligence.
- **Artificial Analysis Intelligence Index v5.1** — secondary capability board retained for the broadest model coverage and as the temporary cost-per-task / speed source. Scores are not comparable across index versions; fixed weights are arbitrary and biased.
- **Agent Arena · Overall** — ranking and net improvement across real agent tasks, retained as an agentic-workflow check.

[All charts — SVG / PNG, both languages](charts/README.md) · [All-configuration interactive HTML](charts/zh/pareto/帕累托交互图.html) (download and open locally; Plotly needs network access).

## Real price and monthly allowance overview

### Real price

All <!-- stat:points_priced -->562<!-- /stat --> priced subscription and API points on one $/MTok scale.

[SVG](charts/en/overview/real-price-overview.svg) · [PNG](charts/en/overview/real-price-overview.png) · [Table](charts/en/overview/real-price-overview-table.txt) · [中文 SVG](charts/zh/overview/单价总览.svg) · [中文 PNG](charts/zh/overview/单价总览.png) · [中文表](charts/zh/overview/单价总览表.txt)

![Real price overview](charts/en/overview/real-price-overview.svg)

### Monthly allowance

The <!-- stat:points_allowance -->524<!-- /stat --> subscription points with a monthly allowance, split into three bands by monthly fee in USD. Each band is ranked on its own. The undivided and hybrid-scale charts are in the [chart index](charts/README.md).

**$0–30** · [SVG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.svg) · [PNG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.png) · [Table](charts/en/overview/monthly-allowance-overview-fee-0-30-usd-table.txt) · [中文 SVG](charts/zh/overview/额度总览_月费0-30美元.svg) · [中文 PNG](charts/zh/overview/额度总览_月费0-30美元.png) · [中文表](charts/zh/overview/额度总览表_月费0-30美元.txt)

![Monthly allowance $0–30](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.svg)

**$30–100** · [SVG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.svg) · [PNG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.png) · [Table](charts/en/overview/monthly-allowance-overview-fee-30-100-usd-table.txt) · [中文 SVG](charts/zh/overview/额度总览_月费30-100美元.svg) · [中文 PNG](charts/zh/overview/额度总览_月费30-100美元.png) · [中文表](charts/zh/overview/额度总览表_月费30-100美元.txt)

**$100–300** · [SVG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.svg) · [PNG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.png) · [Table](charts/en/overview/monthly-allowance-overview-fee-100-300-usd-table.txt) · [中文 SVG](charts/zh/overview/额度总览_月费100-300美元.svg) · [中文 PNG](charts/zh/overview/额度总览_月费100-300美元.png) · [中文表](charts/zh/overview/额度总览表_月费100-300美元.txt)

[All plans](charts/en/overview/monthly-allowance-overview.svg) · [Hybrid scale](charts/en/overview/monthly-allowance-overview-hybrid-scale.svg) · [中文全量](charts/zh/overview/额度总览.svg) · [中文混合比例](charts/zh/overview/额度总览_混合比例.svg)

Chinese charts count tokens in 亿 (100 million): 77.37 亿 = 7.737 billion.

## Data

| Points | Count |
|---|---:|
| All plan × model points | <!-- stat:points_total -->563<!-- /stat --> |
| Subscriptions with a monthly allowance | <!-- stat:points_allowance -->524<!-- /stat --> |
| Permanent unmetered (≈$0) | <!-- stat:points_unmetered -->1<!-- /stat --> |
| Metered APIs at list price | <!-- stat:points_metered -->38<!-- /stat --> |

| Leaderboard | Scored points |
|---|---:|
| Singularity Index | <!-- stat:scored_singularity_index -->528<!-- /stat --> |
| AA Intelligence | <!-- stat:scored_aa_intelligence_index -->263<!-- /stat --> |
| Agent Arena | <!-- stat:scored_arena_agent_mode -->327<!-- /stat --> |

Largest plan families: Command Code GOAT (<!-- stat:plans_command_code_goat -->70<!-- /stat --> points), MiMo Token Plan (<!-- stat:plans_mimo_token -->32<!-- /stat -->), OpenCode Go (<!-- stat:plans_opencode_go -->31<!-- /stat -->), Droid Max (<!-- stat:plans_droid_max -->30<!-- /stat -->), Ollama (<!-- stat:plans_ollama -->22<!-- /stat -->) and Step Plan (<!-- stat:plans_step_plan -->33<!-- /stat -->).

**Downloads:** [adopted values (CSV)](data/adopted.csv) · [computed points (CSV)](derived/points.csv) / [JSON](derived/points.json) · [data notes](data/README.md) · [dated evidence](data/research/) · [conventions](data/conventions.json) · [Singularity Index raw snapshot](data/research/singularity-index-2026-12-18.json) · [model id map](config/singularity-slug-map.json)

**Every benchmark configuration**, not just the highest per model: the [configuration archive](derived/benchmark-configurations.json) ([CSV](derived/benchmark-configurations.csv)) keeps all <!-- stat:configs_total -->245<!-- /stat --> records with original labels, harness, effort, score intervals and task costs. The [plan-to-configuration mappings](derived/benchmark-points.json) ([CSV](derived/benchmark-points.csv)) hold <!-- stat:refs_total -->1638<!-- /stat --> explicit references. Unknown harnesses, efforts and intervals stay empty instead of being guessed.

## Known limitations

- Real prices are lower bounds. They assume the full allowance is used.
- Benchmark scores are references for a harness × model × effort configuration, not measurements of each subscription channel.
- **Singularity Index rows reuse AA cost-per-task and speed values temporarily; there is no independent Singularity Index cost/speed dataset yet.** AA cost/speed is taken from the newest matching AA Intelligence configuration for the same model.
- AA Intelligence Index fixed weights are arbitrary/biased and version bumps break comparability; it is retained for coverage and cost/speed fallback, not as the primary capability ranking.
- Score intervals are kept and shown, but do not change frontier membership. Confidence labels are qualitative, not error bars.
- Source task costs are stored separately and are not the cost of the same task on a subscription.
- Tokenizer differences and caching behavior between vendors are not corrected.
- Quota windows describe current per-model caps; they can change without notice and do not alter the shared monthly pool total.
- Promotional ≈$0 points and vendor terms have to be re-checked when conditions change.

## Reproduce, contribute, license

- **Daily automation.** `realplan sync-singularity --deploy` (alias `sync-eci`) runs daily at 09:30 Asia/Singapore via systemd timer `rap-sync-singularity.timer`: it fetches `data/index.json` + `api/v1/rankings.json` + `data/efforts.json`, selects each model's highest reasoning-effort tier, maps official ids via `config/singularity-slug-map.json`, reuses AA cost/speed fields, updates `manifest.json` and `conventions.json`, then rebuilds and redeploys. AA sync runs at 09:00 Asia/Singapore.
- Rebuild everything: `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan && ./bin/realplan update` (Go 1.24 + Node 22; Rust helpers optional. See [BUILD.md](BUILD.md)). Rules and conversions: [CONVENTIONS.md](CONVENTIONS.md). Why each value was chosen: [DECISIONS.md](DECISIONS.md).
- Have a usage measurement of your own (tokens used vs. quota percentage)? [Open a data issue](https://github.com/FEI352/real-api-pricing/issues/new?template=contribute-data.md).
- Original software is [MIT](LICENSE). Data references include [Awesome Coding Plan](https://github.com/mahonzhan/awesome-coding-plan) (CC BY 4.0), [Singularity Index](https://singularityindex.xyz/) (ECI-derived index data) and the Caijing article 《Token经济，中国账本》. Attribution, changes and third-party terms: [SOURCES.md](SOURCES.md). Redaction scope of this public edition: [PUBLICATION.md](PUBLICATION.md).
