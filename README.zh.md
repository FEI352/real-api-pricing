[English](README.md) | **中文**

# 真实 API 定价

**[在线交互看板 → https://real-plan.fja.su/](https://real-plan.fja.su/)** — 中英双语 · 无需注册 · 数据与方法全部公开。

AI 编程订阅卖的是月费，不是每 token 单价。本项目把每个套餐折算成真实的每百万 token 美元单价——**订阅月费 ÷ 每月实际可用 token**——再与三个独立能力榜单对照。

快照 <!-- stat:snapshot -->2026-12-19<!-- /stat --> · <!-- stat:points_total -->516<!-- /stat --> 个「套餐 × 模型」点 · 3 个榜单。

![真实单价 × Singularity Index 帕累托前沿](charts/zh/pareto/帕累托_奇点指数榜.svg)

## 一眼看懂

| 指标 | 数值 |
|---|---:|
| 全部「套餐 × 模型」点 | <!-- stat:points_total -->516<!-- /stat --> |
| 有月额度的订阅点 | <!-- stat:points_allowance -->480<!-- /stat --> |
| 永久不计额度（≈$0） | <!-- stat:points_unmetered -->1<!-- /stat --> |
| 按量 API（标价） | <!-- stat:points_metered -->35<!-- /stat --> |
| 存档评测配置 | <!-- stat:configs_total -->225<!-- /stat --> |
| 套餐 ↔ 配置显式映射 | <!-- stat:refs_total -->1424<!-- /stat --> |
| 在用榜单 | 3 |

- **真实单价，不是标价。** 这是饱和使用下的价格下限；输入、输出、缓存读写全部计入。
- **能实测就实测，需要换算才换算。** 面板反推、受控打满、用量日志和官方 token 表优先；美元 / credits 池统一按一套公开口径折算。
- **配额窗口。** 共享池上的 `5h / 7d / 1m` 上限逐点展示，不与月额度相加。
- **每任务成本。** 本站真实单价 × Artificial Analysis 每任务成本 ÷ 基准标价。**每任务成本与速度暂用 Artificial Analysis 数据。**
- **任务用时与 3D 地形。** p50 延迟 + 输出 token ÷ p50 吞吐；看板还提供「模型 × 套餐 × 分数」的交互式 3D 曲面。
- **每一层都可追溯。** 每个采用值都带置信度、数据日期、来源、取舍理由和分日期证据；默认隐藏的参考行仍保留在导出数据里。

## 为什么以 Singularity Index 为主榜

三个在用榜单的顺序是有意安排的：**Singularity Index（ECI 加权）第一、Artificial Analysis Intelligence Index 第二、Agent Arena 第三。**

- **Singularity Index（主榜）。** 基于 ECI 潜变量尺度，以 IRT 式联合估计模型能力与基准难度/区分度。基准权重按类别与机构平衡，而不是人为固定；饱和基准自动失去区分权重；不同版本与批次被等值到同一能力尺度。详见 [Singularity Index 方法](https://singularityindex.xyz/#method)。
- **Artificial Analysis Intelligence Index（辅榜）。** 保留它是因为 AA 的模型覆盖最广，并且每任务成本与速度数据目前仍只能暂沿用 AA——暂时没有更好的数据源。但 AA 的固定指数权重具有任意性与偏向性，版本更替还会破坏可比性，因此不作为主能力排名。**每任务成本与速度暂用 Artificial Analysis 数据。**
- **Agent Arena（第三）。** 真实 Agent 任务上的总体表现与净提升，作为能力指数之外的 Agent 工作流校验。

## 怎么看图

- 每个点是一个「套餐 × 实际服务的模型」。横轴是真实单价（美元/百万 token，对数刻度，越往右越便宜）；纵轴是所选榜单的分数。
- 实心方块是订阅，空心菱形是按量 API 标价；两者在同一个前沿上比较。
- 黑线是当前筛选下的帕累托前沿：线上的每个点，都找不到另一个比它更便宜、分数又更高的点。
- 单价按用满额度计算；只用一半，真实单价就翻倍。
- 静态图取每个模型存档里的最高配置；交互看板可切换全部存档配置、harness 与推理强度。
- Singularity Index 分数取每个模型在该站 `data/efforts.json` 中可用的最高推理强度档（`none < minimal < low < medium < high < xhigh < max < persistent`）；没有显式档位的模型回退到未指定强度的 Reported SI，记录为 `standard`。最高档没有公布 bootstrap 区间——Reported SI 的 90% 区间逐行保留（`reportedSiLo`–`reportedSiHi`）供审计，不冒充最高档分数的区间。AA 的区间、估计值与厂商自报标记均在悬停详情中保留。

## 命令行查询

### TypeScript CLI — `rap`

默认查询网站最新数据，离线时自动回退到已校验缓存或内置快照。需要 Node.js 22.12+。

```sh
npm --prefix cli ci
npm --prefix cli run build
node cli/dist/main.js price --company Anthropic
node cli/dist/main.js allowance --company Anthropic --fee-band 0-30
node cli/dist/main.js query --board singularity_index --frontier --format json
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
- **每任务成本**：`real_usd_per_mtok × AA cost_per_task ÷ benchmark_list_price`。Singularity Index 行的每任务成本与速度逐模型暂沿用最新匹配的 AA 智力配置，不编造新数；缺少基准标价时使用已记录的每任务 token 中位数回退。
- **分数**直接取自各榜单，不同榜单不混用，缺分不补分。
- **永久不计额度**：官方明示不占额度的模型画在右端专用刻度上，≈$0。目前有 <!-- stat:points_unmetered -->1<!-- /stat --> 个这样的点：Devin Pro 的 SWE-2，限 Devin Desktop 与 CLI，Cognition 已确认是 Teams、Pro、Max 的永久权益。

每个采用值的证据和取舍理由见 [DECISIONS.md](DECISIONS.md)、[CONVENTIONS.md](CONVENTIONS.md) 以及 [adopted.csv](data/adopted.csv) 的 `decision_note` 列。

## 榜单

三个在用榜单，各自使用自己的快照、指标与来源，绝不混用或整体缩放。

| 榜单 | 指标 | 快照 | 链接 |
|---|---|---|---|
| Singularity Index（ECI 加权） | Singularity Index | 2026-12-18 | [SVG](charts/zh/pareto/帕累托_奇点指数榜.svg) · [PNG](charts/zh/pareto/帕累托_奇点指数榜.png) · [English](charts/en/pareto/pareto-singularity-index.svg) |
| Artificial Analysis Intelligence Index v5.1 | Intelligence Index | 2026-12-19 | [SVG](charts/zh/pareto/帕累托_AA智力榜.svg) · [PNG](charts/zh/pareto/帕累托_AA智力榜.png) · [English](charts/en/pareto/pareto-aa-intelligence.svg) |
| Agent Arena · Overall | Net Improvement % | 2026-11-12 | [SVG](charts/zh/pareto/帕累托_AgentArena榜.svg) · [PNG](charts/zh/pareto/帕累托_AgentArena榜.png) · [English](charts/en/pareto/pareto-agent-arena.svg) |

- **Singularity Index（ECI 加权）** — 来自 [singularityindex.xyz](https://singularityindex.xyz/#models) 的主能力榜。ECI 派生的 IRT 式指数：基准难度与区分度和能力联合拟合，权重按类别/机构平衡，饱和测试自动失去区分权重，不同版本与批次等值到同一尺度。入榜模型至少需要 5 个基准拟合结果。分数默认取每个模型的最高推理强度档；Reported SI、其 90% bootstrap 区间与上游 `best` 档逐行保留供审计。官方模型 id → 项目模型 id 的精确映射见 `config/singularity-slug-map.json`；每任务成本与速度暂沿用 AA 智力配置。
- **Artificial Analysis Intelligence Index v5.1** — 次要能力榜，仅用于最广的模型覆盖，并暂作每任务成本 / 速度来源。不同版本的分数不可比，固定权重具有任意性与偏向性。
- **Agent Arena · Overall** — 真实 Agent 任务上的排名与净提升，保留作 Agent 工作流校验。

[全部图表 — 中英文、SVG / PNG](charts/README.md) · [全配置交互 HTML](charts/zh/pareto/帕累托交互图.html)（下载后本地打开，Plotly 需要联网）。

## 全部套餐的单价与月额度

### 真实单价

全部 <!-- stat:points_priced -->515<!-- /stat --> 个有价格的订阅和 API 点，放在同一把 $/MTok 尺子上。

[SVG](charts/zh/overview/单价总览.svg) · [PNG](charts/zh/overview/单价总览.png) · [数据表](charts/zh/overview/单价总览表.txt) · [English SVG](charts/en/overview/real-price-overview.svg) · [English PNG](charts/en/overview/real-price-overview.png) · [English table](charts/en/overview/real-price-overview-table.txt)

![真实单价总览](charts/zh/overview/单价总览.svg)

### 月额度

<!-- stat:points_allowance -->480<!-- /stat --> 个有月额度的订阅点，按美元月费分三档，各档单独排序。不分档与混合比例的全量图见[图表目录](charts/README.md)。

**$0–30** · [SVG](charts/zh/overview/额度总览_月费0-30美元.svg) · [PNG](charts/zh/overview/额度总览_月费0-30美元.png) · [数据表](charts/zh/overview/额度总览表_月费0-30美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-0-30-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-0-30-usd-table.txt)

![月额度 $0–30](charts/zh/overview/额度总览_月费0-30美元.svg)

**$30–100** · [SVG](charts/zh/overview/额度总览_月费30-100美元.svg) · [PNG](charts/zh/overview/额度总览_月费30-100美元.png) · [数据表](charts/zh/overview/额度总览表_月费30-100美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-30-100-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-30-100-usd-table.txt)

**$100–300** · [SVG](charts/zh/overview/额度总览_月费100-300美元.svg) · [PNG](charts/zh/overview/额度总览_月费100-300美元.png) · [数据表](charts/zh/overview/额度总览表_月费100-300美元.txt) · [English SVG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.svg) · [English PNG](charts/en/overview/monthly-allowance-overview-fee-100-300-usd.png) · [English table](charts/en/overview/monthly-allowance-overview-fee-100-300-usd-table.txt)

[全量](charts/zh/overview/额度总览.svg) · [混合比例](charts/zh/overview/额度总览_混合比例.svg) · [English all](charts/en/overview/monthly-allowance-overview.svg) · [English hybrid](charts/en/overview/monthly-allowance-overview-hybrid-scale.svg)

中文图的额度以「亿」为单位，英文图以 billion 为单位（77.37 亿 = 7.737 billion）。

## 数据

| 点 | 数量 |
|---|---:|
| 全部「套餐 × 模型」点 | <!-- stat:points_total -->516<!-- /stat --> |
| 有月额度的订阅 | <!-- stat:points_allowance -->480<!-- /stat --> |
| 永久不计额度（≈$0） | <!-- stat:points_unmetered -->1<!-- /stat --> |
| 按量 API（标价） | <!-- stat:points_metered -->35<!-- /stat --> |

| 榜单 | 有分点 |
|---|---:|
| Singularity Index | <!-- stat:scored_singularity_index -->467<!-- /stat --> |
| AA 智力榜 | <!-- stat:scored_aa_intelligence_index -->225<!-- /stat --> |
| Agent Arena | <!-- stat:scored_arena_agent_mode -->318<!-- /stat --> |

点数最多的几个套餐家族：Command Code GOAT <!-- stat:plans_command_code_goat -->69<!-- /stat --> 个、MiMo Token Plan <!-- stat:plans_mimo_token -->32<!-- /stat --> 个、OpenCode Go <!-- stat:plans_opencode_go -->30<!-- /stat --> 个、Droid Max <!-- stat:plans_droid_max -->28<!-- /stat --> 个、Ollama <!-- stat:plans_ollama -->22<!-- /stat --> 个、Step Plan <!-- stat:plans_step_plan -->20<!-- /stat --> 个。

**下载：** [采用值 CSV](data/adopted.csv) · [计算结果 CSV](derived/points.csv) / [JSON](derived/points.json) · [数据说明](data/README.md) · [分日期原始证据](data/research/) · [口径文件](data/conventions.json) · [Singularity Index 原始快照](data/research/singularity-index-2026-12-18.json) · [模型映射](config/singularity-slug-map.json)

**全部评测配置**（不只每个模型的最高分）：[评测配置存档](derived/benchmark-configurations.json)（[CSV](derived/benchmark-configurations.csv)）完整保留 <!-- stat:configs_total -->225<!-- /stat --> 条记录，含原始标签、harness、effort、分数区间和任务成本。[套餐与配置的映射](derived/benchmark-points.json)（[CSV](derived/benchmark-points.csv)）有 <!-- stat:refs_total -->1424<!-- /stat --> 条明确对应。不知道的 harness、effort 和区间一律留空，不猜。

## 已知局限

- 真实单价是下限，前提是额度全部用完。
- 榜单分数是某组 harness × 模型 × effort 的参考值，不是对每个订阅渠道的实测。
- **Singularity Index 行暂时沿用 AA 的每任务成本与速度数据；目前没有独立的 Singularity Index 成本/速度数据集。** AA 成本/速度取自同模型最新匹配的 AA 智力配置。
- AA 智力榜的固定权重具有任意性与偏向性，版本更替还会破坏可比性；它仅用于模型覆盖与成本/速度回退，不是主能力榜。
- 分数区间已保留并展示，但暂不改变前沿成员；置信度是定性标签，不是误差范围。
- 来源里的任务成本单独保留，不等于在订阅里跑同一任务的成本。
- 不同厂商分词器与缓存行为的差异没有校正。
- 配额窗口描述当前每模型上限，厂商可随时调整，且不改变共享月池总量。
- ≈$0 促销点与厂商条款发生变化时，需要重新核对。

## 复现、贡献与致谢

- **每日自动同步。** `realplan sync-singularity --deploy`（别名 `sync-eci`）每日 09:30（Asia/Singapore）由 systemd timer `rap-sync-singularity.timer` 触发：抓取 `data/index.json`、`api/v1/rankings.json` 与 `data/efforts.json`，按最高推理强度档选分、按 `config/singularity-slug-map.json` 映射官方模型 id，暂沿用 AA 成本/速度字段，更新 `manifest.json` / `conventions.json` 并重建部署；AA 同步在 09:00（Asia/Singapore）。
- 从头重建：`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/realplan ./cmd/realplan && ./bin/realplan update`（Go 1.24 + Node 22，Rust 辅助工具可选；详见 [BUILD.md](BUILD.md)）。口径与换算规则：[CONVENTIONS.md](CONVENTIONS.md)。每个值为什么这么取：[DECISIONS.md](DECISIONS.md)。
- 手上有自己的用量实测（用了多少 token、额度走了百分之几）？欢迎[提交数据 Issue](https://github.com/FEI352/real-api-pricing/issues/new?template=contribute-data.md)。
- 原创代码采用 [MIT](LICENSE)。数据参考 [Awesome Coding Plan](https://github.com/mahonzhan/awesome-coding-plan)（CC BY 4.0）、[Singularity Index](https://singularityindex.xyz/)（ECI 派生指数数据）及《财经》的《Token经济，中国账本》。署名、改动和第三方许可见 [SOURCES.md](SOURCES.md)，公开版的脱敏范围见 [PUBLICATION.md](PUBLICATION.md)。
