[English](README.md) | **中文**

# 真实 API 定价

**[在线交互看板 → https://real-plan.fja.su/](https://real-plan.fja.su/)** — 中英双语 · 无需注册 · 数据与方法全部公开。

AI 编程订阅卖的是月费，不是每 token 单价。本项目把每个套餐折算成真实的每百万 token 美元单价——**订阅月费 ÷ 每月实际可用 token**——再与七个独立榜单对照。

快照 <!-- stat:snapshot -->2026-12-18<!-- /stat --> · <!-- stat:points_total -->493<!-- /stat --> 个「套餐 × 模型」点 · 7 个榜单。

![真实单价 × AA 智力榜帕累托前沿](charts/zh/pareto/帕累托_AA智力榜.svg)

## 一眼看懂

| 指标 | 数值 |
|---|---:|
| 全部「套餐 × 模型」点 | <!-- stat:points_total -->493<!-- /stat --> |
| 有月额度的订阅点 | <!-- stat:points_allowance -->458<!-- /stat --> |
| 永久不计额度（≈$0） | <!-- stat:points_unmetered -->1<!-- /stat --> |
| 按量 API（标价） | <!-- stat:points_metered -->34<!-- /stat --> |
| 存档评测配置 | <!-- stat:configs_total -->508<!-- /stat --> |
| 套餐 ↔ 配置显式映射 | <!-- stat:refs_total -->3492<!-- /stat --> |
| 在用榜单 | 7 |

- **真实单价，不是标价。** 这是饱和使用下的价格下限；输入、输出、缓存读写全部计入。
- **能实测就实测，需要换算才换算。** 面板反推、受控打满、用量日志和官方 token 表优先；美元 / credits 池统一按一套公开口径折算。
- **配额窗口。** 共享池上的 `5h / 7d / 1m` 上限逐点展示（如 OpenCode Go、Command Code GOAT、OpenKodo），不与月额度相加。
- **每任务成本。** 本站真实单价 × Artificial Analysis 每任务成本 ÷ 基准标价，折算成该套餐真正跑一个任务的开销，而不是 AA 原生 API 价格。
- **任务用时与 3D 地形。** p50 延迟 + 输出 token ÷ p50 吞吐；看板还提供「模型 × 套餐 × 分数」的交互式 3D 曲面。
- **每一层都可追溯。** 每个采用值都带置信度、数据日期、来源、取舍理由和分日期证据；默认隐藏的参考行仍保留在导出数据里。

## 怎么看图

- 每个点是一个「套餐 × 实际服务的模型」。横轴是真实单价（美元/百万 token，对数刻度，越往右越便宜）；纵轴是所选榜单的分数。
- 实心方块是订阅，空心菱形是按量 API 标价；两者在同一个前沿上比较。
- 黑线是当前筛选下的帕累托前沿：线上的每个点，都找不到另一个比它更便宜、分数又更高的点。
- 单价按用满额度计算；只用一半，真实单价就翻倍。
- 静态图取每个模型存档里的最高配置；交互看板可切换全部存档配置、harness 与推理强度。
- harness、推理强度、服务模式、分数区间以及 `[AA estimate]` / `[self-reported]` 标记均保留在数据与悬停详情里。

## 命令行查询

### TypeScript CLI — `rap`

默认查询网站最新数据，离线时自动回退到已校验缓存或内置快照。需要 Node.js 22.12+。

```sh
npm --prefix cli ci
npm --prefix cli run build
node cli/dist/main.js price --company Anthropic
node cli/dist/main.js allowance --company Anthropic --fee-band 0-30
node cli/dist/main.js query --board aa_intelligence_index --frontier --format json
```

模型、开发公司、访问渠道和套餐分列展示；支持 JSON/CSV 导出、证据、评测配置详情与对比。安装见 [CLI README](cli/README.md)，输出示例见[命令参考](docs/cli-command-reference.md)。编码 Agent 可加载 [Real Model Price skill](.agents/skills/real-model-price/SKILL.md)。

### Go 引擎与 Rust 辅助工具 — `realplan` / `realplan-rs`

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan
./bin/realplan query claude-opus-5.5
./bin/realplan update   # 计算 → 图表 → 前端构建 → 原子部署 → 22 项守卫
```

`realplan`（Go）是计算、图表、发布、检查与部署引擎；`realplan-rs`（Rust）提供守卫与维护命令：`visibility-matrix`、`verify-hidden-defaults`、`verify-deploy-assets`、`chart-fingerprint`、`readme-stats`、`add-score`、`capture-chart` 等。全仓库零 Python 运行时，只依赖 Go、Rust 与 Node。构建步骤见 [BUILD.md](BUILD.md)。

## 口径

- **月额度**：饱和使用下每月可用的 token。默认一个月按四周算；厂商另设月池的按厂商口径（Kimi 月池是周池的 5 倍；Droid 月额度是周额度的 2 倍）。输入、输出、缓存 token 全部计入。
- **配额窗口**：同一共享月池上的每模型 `5h` / `7d` / `1m` 上限。它们用于规划，逐点展示，但不与月额度相加；月额度仍是池子总量。
- **能实测就用实测**：最好的证据是直接测量，包括面板额度百分比变化对应掉的 token、本地用量日志、受控跑满，以及官方绝对 token 表。带 token 分项的样本先按公开标价折成美元价值、再按渠道负载档换算；缺分项的 raw 合计保持原值并标注「未折算」。
- **只能换算时统一口径**：美元额度、credits 额度和按量 API 标价统一按一套标准负载折算：缓存读取 97%、普通输入 2.5%、输出 0.5%。Anthropic 模型的普通输入份额按 5 分钟缓存写价计；Google 与 StepFun 用低缓存档（85% / 14.5% / 0.5%）。这是为了横向可比，不代表任何人的真实用法。
- **闲时优惠**（GLM、DeepSeek、MiMo）单独画成情景点，不取平均。
- **置信度**：high 是面板反推、受控实测或官方表；medium 是官方倍率乘一个强锚点，或多个独立来源一致；low 是单一口述或跨套餐假设。推算值不会当作实测展示。
- **一个套餐多个模型**：每个实际服务的模型各占一个点，这些额度是替代关系，不能相加。
- **每任务成本**：`real_usd_per_mtok × AA cost_per_task ÷ benchmark_list_price`。缺少基准标价时使用已记录的每任务 token 中位数回退；AA 原生 API 成本绝不冒充订阅任务成本。
- **分数**直接取自各榜单，不同榜单不混用，缺分不补分。
- **永久不计额度**：官方明示不占额度的模型画在右端专用刻度上，≈$0。目前有 <!-- stat:points_unmetered -->1<!-- /stat --> 个这样的点：Devin Pro 的 SWE-2，限 Devin Desktop 与 CLI，Cognition 已确认是 Teams、Pro、Max 的永久权益。

每个采用值的证据和取舍理由见 [DECISIONS.md](DECISIONS.md)、[CONVENTIONS.md](CONVENTIONS.md) 以及 [adopted.csv](data/adopted.csv) 的 `decision_note` 列。

## 榜单

七个在用榜单，各自使用自己的快照、指标与来源，绝不混用或整体缩放。

| 榜单 | 指标 | 快照 | 链接 |
|---|---|---|---|
| Artificial Analysis Intelligence Index v5.0.2 | Intelligence Index | 2026-12-18 | [SVG](charts/zh/pareto/帕累托_AA智力榜.svg) · [PNG](charts/zh/pareto/帕累托_AA智力榜.png) · [English](charts/en/pareto/pareto-aa-intelligence.svg) |
| Artificial Analysis Coding Agent Index v2.1 | Coding Agent Index | 2026-12-18 | [SVG](charts/zh/pareto/帕累托_AA编程Agent榜.svg) · [PNG](charts/zh/pareto/帕累托_AA编程Agent榜.png) · [English](charts/en/pareto/pareto-aa-coding-agent.svg) |
| Code Arena \| WebDev Overall | Arena Score | 2026-10-19 | [SVG](charts/zh/pareto/帕累托_CodeArena榜.svg) · [PNG](charts/zh/pareto/帕累托_CodeArena榜.png) · [English](charts/en/pareto/pareto-code-arena.svg) |
| Agent Arena · Overall | Net Improvement % | 2026-11-12 | [SVG](charts/zh/pareto/帕累托_AgentArena榜.svg) · [PNG](charts/zh/pareto/帕累托_AgentArena榜.png) · [English](charts/en/pareto/pareto-agent-arena.svg) |
| OpenDesign Arena · Quality ranking | Average task score | 2026-10-01 | [SVG](charts/zh/pareto/帕累托_OpenDesign设计榜.svg) · [PNG](charts/zh/pareto/帕累托_OpenDesign设计榜.png) · [English](charts/en/pareto/pareto-open-design-arena.svg) |
| Terminal-Bench 4.0（官方） | Resolution Rate % | 2026-10-06 | [SVG](charts/zh/pareto/帕累托_TB4终端榜.svg) · [PNG](charts/zh/pareto/帕累托_TB4终端榜.png) · [English](charts/en/pareto/pareto-terminal-bench-4.svg) |
| Terminal-Bench 4.1（AA） | Resolution Rate % | 2026-12-18 | [SVG](charts/zh/pareto/帕累托_TB4·AA榜.svg) · [PNG](charts/zh/pareto/帕累托_TB4·AA榜.png) · [English](charts/en/pareto/pareto-aa-terminal-bench-4.svg) |

- **AA Intelligence v5.0.2** — Artificial Analysis Intelligence Index。新旧版本分数不能直接比：换版后分数变低不代表模型变差。标 `[AA estimate]` 的是 AA 自己的估计值。
- **AA Coding Agent v2.1** — 每个分数对应一组测过的 harness × 模型 × effort。effort 调高不改变每 token 单价，但可能让每个任务多用 token。
- **Code Arena** — WebDev Overall 的 Arena Score，衡量做网页应用，不代表通用编程能力。
- **Agent Arena** — Overall 排名与净改进分，覆盖 Agent 任务。
- **OpenDesign Arena** — 0–100 任务平均分（需求完成度 30 + 设计质量 70），不用混入成本与速度的推荐分。存档的 <!-- stat:configs_mapped_open_design_arena -->16<!-- /stat --> 个配置全部对上了采用点。
- **Terminal-Bench 4.0（官方）** — Stanford、Harbor 和 Laude Institute 维护的 66 题官方榜（快照 2026-10-06），<!-- stat:configs_terminal_bench_4 -->38<!-- /stat --> 个公开配置全部收录。官方榜未收录模型的厂商自报分单独补充并标 `[self-reported]`。
- **Terminal-Bench 4.1（AA）** — Artificial Analysis 用自家 harness 在 66 题 Terminal-Bench 家族上的独立实测。与官方榜不能混用：同配置差距可能很大，因此两榜分开计分。

[全部图表 — 中英文、SVG / PNG](charts/README.md) · [全配置交互 HTML](charts/zh/pareto/帕累托交互图.html)（下载后本地打开，Plotly 需要联网）。

## 全部套餐的单价与月额度

### 真实单价

全部 <!-- stat:points_priced -->492<!-- /stat --> 个有价格的订阅和 API 点，放在同一把 $/MTok 尺子上。

[SVG](charts/zh/overview/单价总览.svg) · [PNG](charts/zh/overview/单价总览.png) · [数据表](charts/zh/overview/单价总览表.txt) · [English SVG](charts/en/overview/real-price-overview.svg) · [English PNG](charts/en/overview/real-price-overview.png) · [English table](charts/en/overview/real-price-overview-table.txt)

![真实单价总览](charts/zh/overview/单价总览.svg)

### 月额度

<!-- stat:points_allowance -->458<!-- /stat --> 个有月额度的订阅点，按美元月费分三档，各档单独排序。不分档与混合比例的全量图见[图表目录](charts/README.md)。

**$0–30** · [SVG](charts/zh/overview/额度总览_月费0-30美元.svg) · [PNG](charts/zh/overview/额度总览_月费0-30美元.png) · [数据表](charts/zh/overview/额度总览表_月费0-30美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-0-30-usd-table.txt)

![月额度 $0–30](charts/zh/overview/额度总览_月费0-30美元.svg)

**$30–100** · [SVG](charts/zh/overview/额度总览_月费30-100美元.svg) · [PNG](charts/zh/overview/额度总览_月费30-100美元.png) · [数据表](charts/zh/overview/额度总览表_月费30-100美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-30-100-usd-table.txt)

**$100–300** · [SVG](charts/zh/overview/额度总览_月费100-300美元.svg) · [PNG](charts/zh/overview/额度总览_月费100-300美元.png) · [数据表](charts/zh/overview/额度总览表_月费100-300美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-100-300-usd-table.txt)

[全量](charts/zh/overview/额度总览.svg) · [混合比例](charts/zh/overview/额度总览_混合比例.svg) · [English all](charts/en/overview/monthly-allowance-overview.svg) · [English hybrid](charts/en/overview/monthly-allowance-overview-hybrid-scale.svg)

中文图的额度以「亿」为单位，英文图以 billion 为单位（77.37 亿 = 7.737 billion）。

## 数据

| 点 | 数量 |
|---|---:|
| 全部「套餐 × 模型」点 | <!-- stat:points_total -->493<!-- /stat --> |
| 有月额度的订阅 | <!-- stat:points_allowance -->458<!-- /stat --> |
| 永久不计额度（≈$0） | <!-- stat:points_unmetered -->1<!-- /stat --> |
| 按量 API（标价） | <!-- stat:points_metered -->34<!-- /stat --> |

| 榜单 | 有分点 |
|---|---:|
| AA 智力榜 | <!-- stat:scored_aa_intelligence_index -->316<!-- /stat --> |
| AA 编程 Agent 榜 | <!-- stat:scored_aa_coding_agent_index -->219<!-- /stat --> |
| Code Arena | <!-- stat:scored_arena_code -->328<!-- /stat --> |
| Agent Arena | <!-- stat:scored_arena_agent_mode -->308<!-- /stat --> |
| OpenDesign 设计榜 | <!-- stat:scored_open_design_arena -->111<!-- /stat --> |
| Terminal-Bench 4.0（官方） | <!-- stat:scored_terminal_bench_4 -->187<!-- /stat --> |
| Terminal-Bench 4.1（AA） | <!-- stat:scored_aa_terminal_bench_4 -->316<!-- /stat --> |

点数最多的几个套餐家族：Command Code GOAT <!-- stat:plans_command_code_goat -->67<!-- /stat --> 个、MiMo Token Plan <!-- stat:plans_mimo_token -->32<!-- /stat --> 个、OpenCode Go <!-- stat:plans_opencode_go -->30<!-- /stat --> 个、Droid Max <!-- stat:plans_droid_max -->28<!-- /stat --> 个、Ollama <!-- stat:plans_ollama -->22<!-- /stat --> 个、Step Plan <!-- stat:plans_step_plan -->20<!-- /stat --> 个。

**下载：** [采用值 CSV](data/adopted.csv) · [计算结果 CSV](derived/points.csv) / [JSON](derived/points.json) · [数据说明](data/README.md) · [分日期原始证据](data/research/) · [口径文件](data/conventions.json)

**全部评测配置**（不只每个模型的最高分）：[评测配置存档](derived/benchmark-configurations.json)（[CSV](derived/benchmark-configurations.csv)）完整保留 <!-- stat:configs_total -->508<!-- /stat --> 条记录，含原始标签、harness、effort、分数区间和任务成本。[套餐与配置的映射](derived/benchmark-points.json)（[CSV](derived/benchmark-points.csv)）有 <!-- stat:refs_total -->3492<!-- /stat --> 条明确对应。不知道的 harness、effort 和区间一律留空，不猜。

## 已知局限

- 真实单价是下限，前提是额度全部用完。
- 榜单分数是某组 harness × 模型 × effort 的参考值，不是对每个订阅渠道的实测；额度样本用的 harness 和 effort 是否与之一致，尚未核实。
- 分数区间已保留并展示，但暂不改变前沿成员；置信度是定性标签，不是误差范围。
- 来源里的任务成本单独保留，不等于在订阅里跑同一任务的成本。
- 不同厂商分词器与缓存行为的差异没有校正。
- 配额窗口描述当前每模型上限，厂商可随时调整，且不改变共享月池总量。
- ≈$0 促销点与厂商条款发生变化时，需要重新核对。

## 复现、贡献与致谢

- 从头重建：`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan && ./bin/realplan update`（Go 1.24 + Node 22，Rust 辅助工具可选；详见 [BUILD.md](BUILD.md)）。口径与换算规则：[CONVENTIONS.md](CONVENTIONS.md)。每个值为什么这么取：[DECISIONS.md](DECISIONS.md)。
- 手上有自己的用量实测（用了多少 token、额度走了百分之几）？欢迎[提交数据 Issue](https://github.com/FEI352/real-api-pricing/issues/new?template=contribute-data.md)。
- 原创代码采用 [MIT](LICENSE)。数据参考 [Awesome Coding Plan](https://github.com/mahonzhan/awesome-coding-plan)（CC BY 4.0）及《财经》的《Token经济，中国账本》。署名、改动和第三方许可见 [SOURCES.md](SOURCES.md)，公开版的脱敏范围见 [PUBLICATION.md](PUBLICATION.md)。
