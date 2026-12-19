import type { State, SiteData, Row, Point, Group, FilterKey, Mapping, Configuration, Lang, SpeedDetail } from "./types";
import feeBandDefinitions from "../../config/allowance-fee-bands.json";
import { channelColors, FALLBACK_COLOR } from "./palette";
export const feeBands = feeBandDefinitions;
export function matchesFeeBand(fee: number | null, id: string): boolean {
  if (id === "all") return true;
  const band = feeBands.find((b) => b.id === id);
  return (
    fee !== null &&
    !!band &&
    (band.minInclusive ? fee >= band.min : fee > band.min) &&
    (band.maxInclusive ? fee <= band.max : fee < band.max)
  );
}
export const filterKeys: FilterKey[] = [
  "vendors",
  "channels",
  "plans",
  "billing",
  "confidence",
  "harness",
  "effort",
  "modes",
  "scoreState",
];
export const colors = channelColors;
export const defaultState = (): State => ({
  hideOld: true,
  showHidden: false,
  feeBand: "all",
  lang: "en",
  view: "pareto",
  board: "aa_intelligence_index",
  selected: null,
  selected3d: null,
  vendors: [],
  channels: [],
  plans: [],
  billing: [],
  confidence: [],
  harness: [],
  effort: [],
  modes: [],
  scoreState: [],
  configuration: "summary",
  frontier: true,
  labels: "frontier",
  find: "",
  lock: null,
  query: "",
  sort: "price",
  direction: "asc",
  xMin: "",
  xMax: "",
  yMin: "",
  yMax: "",
  feeMin: "",
  feeMax: "",
  xMode: "price",
  axisSwap: false,
});
export const color = (p: Point) => colors[p.channel] || FALLBACK_COLOR;
/** Channel colour at a given alpha, for search-hit rings. */
export function colorAlpha(p: Point, alpha: number): string {
  const hex = color(p);
  const m = /^#([0-9a-f]{6})$/i.exec(hex);
  if (!m) return hex;
  const n = parseInt(m[1], 16);
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`;
}
const matches = (items: string[], value: string | null) =>
  !items.length || items.includes(value ?? "unknown");
export function options(data: SiteData): Record<FilterKey, string[]> {
  const unique = (values: (string | null)[]) =>
    [...new Set(values.map((v) => v ?? "unknown"))].sort();
  return {
    vendors: unique(data.points.map((p) => p.vendor)),
    channels: unique(data.points.map((p) => p.channel)),
    plans: unique(data.points.map((p) => p.plan)),
    billing: unique(data.points.map((p) => p.billing)),
    confidence: unique(data.points.map((p) => p.confidence)),
    harness: unique(data.mappings.map((m) => m.agent_harness)),
    effort: unique(data.mappings.map((m) => m.reasoning_effort)),
    modes: unique(data.mappings.map((m) => m.service_mode)),
    scoreState: ["scored", "unscored"],
  };
}
/** Row-level score presence on the current board: "scored" / "unscored". */
export function scorePresence(r: { score: number | null }): string {
  return r.score === null ? "unscored" : "scored";
}
/**
 * 「旧代」套餐：同一模型下已被新一代取代的档位（Kimi v1 旧套餐、Z.ai v2 老客价）。
 * 数据仍然保留（历史与对账需要），默认视图隐藏，避免把老价位的绝对 token 量
 * 和新价位并排比较——2026-11-04 就是因此把 $14.99 的 Vibe 看成"比 Z.ai 少"。
 */
/**
 * 默认不显示的点（2026-11-07 用户裁定，2026-11-13 扩充）：
 *  - deprecated：已被新版本取代的模型（Step 3.5/3.7 等），数据保留供纵向对比；
 *  - Claude Haiku 5.5 的订阅行：额度全部由 Opus 5.5 按标价比倒推，50/50 档还预设了
 *    极低 prompt 占比的立场，属情景假设而非实测，放默认榜会顶掉真实额度；
 *  - Qwen3.8 27B 三条 Local 单卡硬件参考点：吞吐实测有意义，但不是可购买的 API 报价。
 * 需要看时用「显示隐藏参考项」开关打开。
 */
export function isHiddenByDefault(p: Point): boolean {
  // 单一口径：构建期由 config/hidden-by-default.json + config/deprecated-models.json
  // 算出 hiddenByDefault 写进 site.json，前端与守卫读同一份事实，不再各自硬编码模型名。
  if (typeof p.hiddenByDefault === "boolean") return p.hiddenByDefault;
  if (p.deprecated) return true;
  return false;
}

export function isOlderGeneration(p: Point): boolean {
  return p.plan_gen === "v1" || p.plan_gen === "v2";
}

export function visiblePoints(data: SiteData, s: State): Point[] {
  const chosen = s.selected === null ? null : new Set(s.selected);
  return data.points.filter(
    (p) =>
      (!chosen || chosen.has(p.id)) &&
      matches(s.vendors, p.vendor) &&
      matches(s.channels, p.channel) &&
      matches(s.plans, p.plan) &&
      matches(s.billing, p.billing) &&
      matches(s.confidence, p.confidence) &&
      (!s.hideOld || !isOlderGeneration(p)) &&
      (s.showHidden || !isHiddenByDefault(p)) &&
      (s.view !== "allowance" ||
        (p.billing !== "metered" && p.monthly_yi !== null)) &&
      matchesFeeFilter(p, s),
  );
}
/**
 * Decade-aligned log axis for the ranking bars, spanning every point that the
 * unfiltered view could show, so a bar's length depends only on its own value.
 */
export function barAxis(
  data: SiteData,
  view: State["view"],
): { low: number; high: number } {
  const values = data.points
    .filter(
      (p) =>
        view !== "allowance" ||
        (p.billing !== "metered" && p.monthly_yi !== null),
    )
    .map((p) => (view === "allowance" ? p.monthly_yi : p.real_usd_per_mtok))
    .filter((v): v is number => v !== null && Number.isFinite(v) && v > 0);
  if (!values.length) return { low: 1, high: 10 };
  const low = Math.floor(Math.log10(Math.min(...values))),
    high = Math.ceil(Math.log10(Math.max(...values)));
  return { low: 10 ** low, high: 10 ** Math.max(high, low + 1) };
}
/** Bar length in percent on a log axis; values with no log position get 0. */
export function barWidth(
  value: number,
  axis: { low: number; high: number },
): number {
  if (!(value > 0)) return 0;
  const f =
    (Math.log10(value) - Math.log10(axis.low)) /
    (Math.log10(axis.high) - Math.log10(axis.low));
  return 100 * Math.min(1, Math.max(0, f));
}
/** Blank or non-numeric bound = open end. */
function rangeBound(raw: string, fallback: number): number {
  const t = raw.trim();
  if (t === "") return fallback;
  const v = Number(t);
  return Number.isFinite(v) ? v : fallback;
}
/** True when any custom X/Y bound is set on the capability chart. */
export function customRangeActive(s: State): boolean {
  return Boolean(
    s.xMin.trim() || s.xMax.trim() || s.yMin.trim() || s.yMax.trim() ||
    s.feeMin.trim() || s.feeMax.trim(),
  );
}
/** True when a preset fee band or custom monthly-fee range is active. */
export function feeFilterActive(s: State): boolean {
  return s.feeBand !== "all" || Boolean(s.feeMin.trim() || s.feeMax.trim());
}
/** Monthly-fee filter shared by every view: subscription plans must fall in
 * the active custom range (feeMin/feeMax) or preset band. Metered pay-as-you-go
 * APIs carry no monthly fee, so they are excluded whenever a fee filter is on. */
export function matchesFeeFilter(p: Point, s: State): boolean {
  const custom = Boolean(s.feeMin.trim() || s.feeMax.trim());
  if (!custom && s.feeBand === "all") return true;
  if (p.billing === "metered" || p.price_usd === null) return false;
  if (custom) {
    const lo = rangeBound(s.feeMin, -Infinity),
      hi = rangeBound(s.feeMax, Infinity);
    return p.price_usd >= lo && p.price_usd <= hi;
  }
  return matchesFeeBand(p.price_usd, s.feeBand);
}
/** Custom X (real price) / Y (score) window. The score floor (yMin) applies in
 * non-pareto views too; X/Y max bounds stay pareto-only chart zoom helpers.
 * Monthly fee filtering lives in visiblePoints/matchesFeeFilter so it applies
 * consistently across charts, rankings and the full table. */
function rangeRows(rows: Row[], s: State): Row[] {
  if (s.view !== "pareto") {
    if (!s.yMin.trim()) return rows;
    const ylo = rangeBound(s.yMin, -Infinity);
    return rows.filter((r) => r.score === null || r.score >= ylo);
  }
  if (!customRangeActive(s)) return rows;
  const xlo = rangeBound(s.xMin, -Infinity),
    xhi = rangeBound(s.xMax, Infinity),
    ylo = rangeBound(s.yMin, -Infinity),
    yhi = rangeBound(s.yMax, Infinity);
  return rows.filter(
    (r) =>
      r.point.real_usd_per_mtok >= xlo &&
      r.point.real_usd_per_mtok <= xhi &&
      (r.score === null || (r.score >= ylo && r.score <= yhi)),
  );
}
/** Configuration lookup per SiteData (mapping rows may elide fields shared with the config). */
const configIndexCache = new WeakMap<SiteData, Map<string, Configuration>>();
function configIndex(data: SiteData): Map<string, Configuration> {
  let idx = configIndexCache.get(data);
  if (!idx) {
    idx = new Map(data.configurations.map((c) => [c.configuration_id, c]));
    configIndexCache.set(data, idx);
  }
  return idx;
}
/**
 * Maximum AA Intelligence Index score per model, plus the Qwen3.8 27B floor
 * used by default to exclude sub-27B/small low-AA models (e.g. Inkling Small)
 * from the 3D Terrain view.
 */
export function modelMaxAaIndex(data: SiteData): {
  floor: number;
  maxByModel: Map<string, number>;
} {
  const cfgs = configIndex(data);
  const pointModel = new Map(data.points.map((p) => [p.id, p.model]));
  const maxByModel = new Map<string, number>();
  for (const m of data.mappings) {
    const cfg = cfgs.get(m.configuration_id);
    if (cfg?.board !== "aa_intelligence_index") continue;
    const score = m.score ?? cfg.score;
    if (score === null || !Number.isFinite(score)) continue;
    const model = pointModel.get(m.point_id);
    if (!model) continue;
    const prev = maxByModel.get(model);
    if (prev === undefined || score > prev) maxByModel.set(model, score);
  }
  const floor = maxByModel.get("qwen3.8-27b") ?? 20.1069;
  return { floor, maxByModel };
}
/** Default point IDs for 3D Terrain: excludes models below Qwen3.8 27B's max AA index. */
export function default3dPointIds(data: SiteData): string[] {
  const { floor, maxByModel } = modelMaxAaIndex(data);
  return data.points
    .filter((p) => {
      if (p.deprecated) return false;
      if (p.model === "claude-haiku-5.5" && !p.id.includes("over100k")) return false;
      const maxAa = maxByModel.get(p.model);
      if (maxAa !== undefined && maxAa < floor) return false;
      return true;
    })
    .map((p) => p.id);
}
/** AA mean cost per intelligence task for a row's configuration. */
function mappingCost(m: Mapping | null, data: SiteData): number | null {
  if (!m) return null;
  if (m.mean_cost_usd_per_task !== undefined && m.mean_cost_usd_per_task !== null)
    return m.mean_cost_usd_per_task;
  const cfg = configIndex(data).get(m.configuration_id);
  if (cfg?.mean_cost_usd_per_task !== undefined && cfg.mean_cost_usd_per_task !== null)
    return cfg.mean_cost_usd_per_task;
  // Arena boards publish a P50 task cost (not a mean): use it rather than falling
  // through to the synthetic MEDIAN_AA_TASK_MTOK constant, which assumes an AA task.
  if (cfg?.median_cost_usd_per_task !== undefined && cfg.median_cost_usd_per_task !== null)
    return cfg.median_cost_usd_per_task;
  return null;
}
/**
 * Subscription-adjusted cost per AA task: the AA task cost is API-priced, so the
 * subscription's own price per MTok replaces the API list price
 * (cost × real / list_blended).
 */
const MEDIAN_AA_TASK_MTOK = 3.51759;

/**
 * Self-hosted single-GPU points (Qwen3.8-27B on RTX 5090 / RTX PRO 6000 / 24GB
 * cards) price amortised capex plus power, not a vendor API list price. Their
 * $/MTok is therefore not comparable with subscription pricing, so they are
 * excluded from the cost-per-task axis instead of being plotted on it.
 */
export const isLocalHardware = (p: Point) => p.plan_id.startsWith("hyperqwen_local_");

export function costPerTaskX(p: Point, m: Mapping | null, data: SiteData): number | null {
  if (isLocalHardware(p)) return null;
  const cost = mappingCost(m, data);
  const cfg = m ? configIndex(data).get(m.configuration_id) : null;
  const list = m?.benchmark_list_price ?? cfg?.benchmark_list_price ?? p.list_blended_usd_per_mtok;
  if (typeof cost === "number" && list !== null && list > 0) {
    return cost * (p.real_usd_per_mtok / list);
  }
  if (m && m.score !== null && p.real_usd_per_mtok > 0) {
    return MEDIAN_AA_TASK_MTOK * p.real_usd_per_mtok;
  }
  return null;
}
export function mappingTime(m: Mapping | null, data: SiteData): number | null {
  if (!m) return null;
  if (typeof m.response_time_seconds === "number") return m.response_time_seconds;
  const cfg = configIndex(data).get(m.configuration_id);
  if (typeof cfg?.response_time_seconds === "number") return cfg.response_time_seconds;
  return null;
}
export function mappingSpeed(m: Mapping | null, data: SiteData): number | null {
  if (!m) return null;
  if (typeof m.output_speed_tps === "number") return m.output_speed_tps;
  const cfg = configIndex(data).get(m.configuration_id);
  if (typeof cfg?.output_speed_tps === "number") return cfg.output_speed_tps;
  return null;
}
export function mappingSpeedDetail(m: Mapping | null, data: SiteData): SpeedDetail | null {
  if (!m) return null;
  if (m.speed_detail) return m.speed_detail;
  const cfg = configIndex(data).get(m.configuration_id);
  return cfg?.speed_detail ?? null;
}
export function mappingSpeedSource(m: Mapping | null, data: SiteData): string | null {
  if (!m) return null;
  if (m.speed_source) return m.speed_source;
  const cfg = configIndex(data).get(m.configuration_id);
  return cfg?.speed_source ?? cfg?.speed_detail?.source ?? null;
}
export function speedSourceShortLabel(
  detail: SpeedDetail | null,
  source: string | null,
  lang: Lang,
): string | null {
  const src = detail?.source ?? source;
  if (!src) return null;
  if (src === "openrouter") {
    return detail?.or_provider ? `OpenRouter · ${detail.or_provider}` : "OpenRouter";
  }
  if (src === "aa_archive") {
    return lang === "zh" ? "AA 存档" : "AA archive";
  }
  if (src === "antigravity_measured") {
    return lang === "zh" ? "Antigravity 实测" : "Antigravity measured";
  }
  if (src === "maintainer_measured") {
    return lang === "zh" ? "维护者控制台实测" : "Maintainer telemetry";
  }
  if (src === "community_estimate") {
    return lang === "zh" ? "X 社区估算" : "X community estimate";
  }
  if (src === "reference_fallback") {
    return lang === "zh" ? "参考兜底" : "Reference fallback";
  }
  return src;
}

/** Capability-chart X value for a row under the current xMode. */
export function rowX(r: Row, s: State, data: SiteData): number | null {
  if (s.xMode === "cost" || s.xMode === "terrain3d") return costPerTaskX(r.point, r.mapping, data);
  if (s.xMode === "time") return mappingTime(r.mapping, data);
  return r.point.real_usd_per_mtok;
}
export function rowsFor(data: SiteData, s: State): Row[] {
  const byPoint = new Map<string, typeof data.mappings>();
  for (const m of data.mappings)
    if (
      m.board === s.board &&
      matches(s.harness, m.agent_harness) &&
      matches(s.effort, m.reasoning_effort) &&
      matches(s.modes, m.service_mode)
    )
      byPoint.set(m.point_id, [...(byPoint.get(m.point_id) || []), m]);
  const rows = visiblePoints(data, s).flatMap((p) => {
    let mappings = byPoint.get(p.id) || [];
    if (s.configuration === "summary" && mappings.length)
      mappings = [mappings.reduce((a, b) => (a.score >= b.score ? a : b))];
    // The full table shares the chart's per-configuration score rows.
    const built =
      s.view !== "pareto" && s.view !== "table"
        ? [
            (() => {
              const m = mappings.length
                ? mappings.reduce((a, b) => (a.score >= b.score ? a : b))
                : null;
              return { key: p.id, point: p, mapping: m, score: m?.score ?? null };
            })(),
          ]
        : mappings.length
          ? mappings.map((m) => ({
              key: `${p.id}|${m.configuration_id}`,
              point: p,
              mapping: m,
              score: m.score,
            }))
          : [{ key: p.id, point: p, mapping: null, score: null }];
    return built.map((r) => ({
      ...r,
      x:
        s.xMode === "cost" || s.xMode === "terrain3d"
          ? costPerTaskX(p, r.mapping, data)
          : s.xMode === "time"
            ? mappingTime(r.mapping, data)
            : p.real_usd_per_mtok,
    }));
  });
  const aaFloor3d =
    s.view === "pareto" &&
    s.xMode === "terrain3d" &&
    s.selected3d === null &&
    s.board === "aa_intelligence_index"
      ? modelMaxAaIndex(data).floor
      : null;
  // Cost or time mode plots only rows whose X value is defined.
  const plotRows =
    s.view === "pareto" && s.xMode === "terrain3d"
      ? rows.filter(
          (r) =>
            r.x !== null &&
            mappingTime(r.mapping, data) !== null &&
            (aaFloor3d === null || (r.score !== null && r.score >= aaFloor3d)),
        )
      : s.view === "pareto" && (s.xMode === "cost" || s.xMode === "time")
        ? rows.filter((r) => r.x !== null)
        : rows;
  // Score-presence filter: "scored" keeps only rows with a score on the
  // current board (kills unscored hitchhikers in every view incl. allowance).
  const scoredRows = s.scoreState.length
    ? plotRows.filter((r) => s.scoreState.includes(scorePresence(r)))
    : plotRows;
  return rangeRows(scoredRows, s);
}
export function tableRows(rows: Row[], s: State): Row[] {
  const q = s.query.toLocaleLowerCase().trim();
  const value = (r: Row): number | string | null =>
    s.sort === "model"
      ? r.point.model_display
      : s.sort === "plan"
        ? r.point.plan
        : s.sort === "score"
          ? r.score
          : s.sort === "allowance"
            ? r.point.monthly_yi
            : s.sort === "fee"
              ? r.point.price_usd
              : r.point.real_usd_per_mtok;
  return rows
    .filter(
      (r) =>
        !q ||
        `${r.point.label} ${displayPlan(r.point.plan, s.lang)} ${r.point.channel} ${r.mapping?.variant ?? ""}`
          .toLocaleLowerCase()
          .includes(q),
    )
    .sort((a, b) => {
      const av = value(a),
        bv = value(b);
      if (av === null) return bv === null ? 0 : 1;
      if (bv === null) return -1;
      const cmp =
        typeof av === "string"
          ? av.localeCompare(String(bv))
          : Number(av) - Number(bv);
      return (
        (s.direction === "asc" ? 1 : -1) * cmp || a.key.localeCompare(b.key)
      );
    });
}
/** Unmetered ($0) groups are drawn this far to the right of the cheapest priced group. */
export const ZERO_SLOT_RATIO = 3.5;
export const isUnmetered = (p: Point) =>
  !!p.unmetered && p.real_usd_per_mtok === 0;
export function zeroSlot(prices: number[]): number {
  const priced = prices.filter((v) => v > 0);
  return (priced.length ? Math.min(...priced) : 0.001) / ZERO_SLOT_RATIO;
}
export function groups(rows: Row[], s?: State): Group[] {
  const map = new Map<string, Group>();
  const costMode = s?.xMode === "cost" || s?.xMode === "terrain3d";
  for (const r of rows) {
    // Rows built before xMode existed (tests, legacy fixtures) fall back to price.
    const x = r.x === undefined ? r.point.real_usd_per_mtok : r.x;
    if (
      r.score !== null &&
      Number.isFinite(r.score) &&
      x !== null &&
      (x > 0 || (!costMode && isUnmetered(r.point)))
    ) {
      const key = `${x}|${r.score}`;
      const g = map.get(key);
      if (g) g.rows.push(r);
      else
        map.set(key, {
          key,
          price: x,
          plotPrice: x,
          score: r.score,
          rows: [r],
        });
    }
  }
  const out = [...map.values()];
  if (s?.xMode === "price" || !s?.xMode) {
    const slot = zeroSlot(out.map((g) => g.price));
    for (const g of out) if (g.price === 0) g.plotPrice = slot;
  }
  return out;
}
export function pareto(gs: Group[]): Group[] {
  let best = -Infinity;
  const result: Group[] = [];
  for (const g of [...gs].sort(
    (a, b) => a.price - b.price || b.score - a.score,
  ))
    if (g.score > best) {
      result.push(g);
      best = g.score;
    }
  return result;
}
export function frontierPath(
  front: Group[],
  minPrice: number,
  maxPrice: number,
) {
  if (!front.length) return { x: [], y: [] };
  return {
    x: [minPrice, ...front.map((g) => g.plotPrice), maxPrice],
    y: [
      front[0].score,
      ...front.map((g) => g.score),
      front[front.length - 1].score,
    ],
  };
}
export type LockKind = "point" | "model" | "plan";
export interface Lock {
  kind: LockKind;
  value: string;
}
/** URL form "kind:value"; a point id itself contains "::", so split on the first colon only. */
export function serializeLock(l: Lock): string {
  return `${l.kind}:${l.value}`;
}
export function parseLock(raw: string): Lock | null {
  const i = raw.indexOf(":");
  if (i < 0) return null;
  const kind = raw.slice(0, i);
  const value = raw.slice(i + 1);
  if (kind !== "point" && kind !== "model" && kind !== "plan") return null;
  return value ? { kind, value } : null;
}
/** Marked hits are capped so a loose query cannot bury the chart in labels. */
export const SEARCH_MARK_CAP = 8;
/** Model name without the plan-generation tag: a model lock spans generations. */
export function modelFamilyLabel(p: Point): string {
  const tag = p.plan_gen ? ` (${p.plan_gen})` : "";
  return tag && p.model_display.endsWith(tag)
    ? p.model_display.slice(0, -tag.length)
    : p.model_display;
}
export function searchTokens(query: string): string[] {
  return query.toLocaleLowerCase().split(/\s+/).filter(Boolean);
}
export function rowMatches(r: Row, tokens: string[], lang: string): boolean {
  if (!tokens.length) return false;
  const haystack = [
    r.point.model_display,
    r.point.model,
    r.point.label,
    displayPlan(r.point.plan, lang),
    r.point.plan,
    r.point.plan_en ?? "",
    r.point.channel,
    manufacturer(r.point.vendor),
    r.mapping?.variant ?? "",
  ]
    .join(" ")
    .toLocaleLowerCase();
  // AND semantics: "kimi 199" must hit the plan name and the model together.
  return tokens.every((t) => haystack.includes(t));
}
/** Matching rows across the plotted groups, deduped by point id, in display order. */
export function searchMatches(
  gs: Group[],
  query: string,
  lang: string,
): Row[] {
  const tokens = searchTokens(query);
  const seen = new Set<string>();
  const out: Row[] = [];
  for (const g of gs)
    for (const r of g.rows)
      if (!seen.has(r.point.id) && rowMatches(r, tokens, lang)) {
        seen.add(r.point.id);
        out.push(r);
      }
  const first = tokens[0] ?? "";
  return out.sort(
    (a, b) =>
      Number(b.point.model_display.toLocaleLowerCase().startsWith(first)) -
        Number(a.point.model_display.toLocaleLowerCase().startsWith(first)) ||
      a.point.real_usd_per_mtok - b.point.real_usd_per_mtok ||
      a.point.model_display.localeCompare(b.point.model_display),
  );
}
export interface SearchHits {
  /** Group keys to annotate. */
  keys: Set<string>;
  /** Live mode: matching points before the cap. Locked: points the lock covers. */
  total: number;
  /** Resolved lock, for the chip and the status line. */
  locked: { kind: LockKind; label: string; points: number } | null;
  /** True when a lock is set but nothing it names is in the current selection. */
  lockMissing: boolean;
}
export function searchHits(
  gs: Group[],
  query: string,
  lock: Lock | null,
  lang: string,
  cap = SEARCH_MARK_CAP,
): SearchHits {
  // A lock ignores the live query and is uncapped: it marks exactly what the
  // user chose — one point, a model across plans, or a plan across models.
  if (lock) {
    const hit =
      lock.kind === "point"
        ? (r: Row) => r.point.id === lock.value
        : lock.kind === "model"
          ? (r: Row) => r.point.model === lock.value
          : (r: Row) => r.point.plan_id === lock.value;
    const keys = new Set<string>();
    const ids = new Set<string>();
    let first: Row | null = null;
    for (const g of gs)
      for (const r of g.rows)
        if (hit(r)) {
          keys.add(g.key);
          ids.add(r.point.id);
          first ??= r;
        }
    if (!first)
      return { keys: new Set(), total: 0, locked: null, lockMissing: true };
    const label =
      lock.kind === "point"
        ? `${first.point.model_display} · ${displayPlan(first.point.plan, lang)}`
        : lock.kind === "model"
          ? modelFamilyLabel(first.point)
          : displayPlan(first.point.plan, lang);
    return {
      keys,
      total: ids.size,
      locked: { kind: lock.kind, label, points: ids.size },
      lockMissing: false,
    };
  }
  const matches = searchMatches(gs, query, lang);
  const rowGroup = new Map<Row, Group>();
  for (const g of gs) for (const r of g.rows) rowGroup.set(r, g);
  const keys = new Set<string>();
  for (const r of matches) {
    if (keys.size >= cap) break;
    const g = rowGroup.get(r);
    if (g) keys.add(g.key);
  }
  return { keys, total: matches.length, locked: null, lockMissing: false };
}
export interface SearchGroupCandidate {
  kind: "model" | "plan";
  /** point.model or point.plan_id. */
  value: string;
  /** modelFamilyLabel for models; displayPlan(plan, lang) for plans. */
  label: string;
  /** Distinct points this lock would mark. */
  points: number;
  /** Lowest real price among them. */
  cheapest: number;
  /** Representative row (the cheapest one) for logos and score. */
  row: Row;
  /** Best score among the points this lock covers. */
  score: number | null;
}
export interface SearchCandidates {
  models: SearchGroupCandidate[];
  plans: SearchGroupCandidate[];
  points: Row[];
}
export function searchCandidates(
  gs: Group[],
  query: string,
  lang: string,
): SearchCandidates {
  const tokens = searchTokens(query);
  // Scoped haystacks per candidate kind: matching "cursor" must list Cursor
  // plans but not the Grok model — locking that model would mark Grok points
  // served by other channels too.
  const modelHay = (r: Row) =>
    [r.point.model_display, r.point.model, manufacturer(r.point.vendor)]
      .join(" ")
      .toLocaleLowerCase();
  const planHay = (r: Row) =>
    [
      r.point.plan,
      displayPlan(r.point.plan, lang),
      r.point.plan_en ?? "",
      r.point.channel,
    ]
      .join(" ")
      .toLocaleLowerCase();
  const allIn = (hay: string) => tokens.every((t) => hay.includes(t));
  // The haystack decides only which slugs are listed; every statistic is
  // computed over all rows a lock would cover, so the subtitle never
  // promises less than locking delivers.
  const modelRows = new Map<string, Row[]>();
  const planRows = new Map<string, Row[]>();
  const modelHit = new Set<string>();
  const planHit = new Set<string>();
  for (const g of gs)
    for (const r of g.rows) {
      modelRows.set(r.point.model, [...(modelRows.get(r.point.model) || []), r]);
      planRows.set(r.point.plan_id, [...(planRows.get(r.point.plan_id) || []), r]);
      if (tokens.length && allIn(modelHay(r))) modelHit.add(r.point.model);
      if (tokens.length && allIn(planHay(r))) planHit.add(r.point.plan_id);
    }
  const cheapestRow = (rows: Row[]) =>
    rows.reduce((a, b) =>
      a.point.real_usd_per_mtok <= b.point.real_usd_per_mtok ? a : b,
    );
  const first = tokens[0] ?? "";
  const prefixed = (label: string) =>
    Number(label.toLocaleLowerCase().startsWith(first));
  const groupCandidate = (
    kind: "model" | "plan",
    value: string,
    label: string,
    rows: Row[],
  ): SearchGroupCandidate => {
    const row = cheapestRow(rows);
    const scores = rows
      .map((r) => r.score)
      .filter((s): s is number => s !== null);
    return {
      kind,
      value,
      label,
      points: new Set(rows.map((r) => r.point.id)).size,
      cheapest: row.point.real_usd_per_mtok,
      row,
      score: scores.length ? Math.max(...scores) : null,
    };
  };
  const models: SearchGroupCandidate[] = [...modelHit]
    .map((value) => {
      const rows = modelRows.get(value)!;
      return groupCandidate(
        "model",
        value,
        modelFamilyLabel(cheapestRow(rows).point),
        rows,
      );
    })
    .sort(
      (a, b) =>
        prefixed(b.label) - prefixed(a.label) ||
        (b.score ?? -Infinity) - (a.score ?? -Infinity) ||
        a.label.localeCompare(b.label),
    );
  const plans: SearchGroupCandidate[] = [...planHit]
    .map((value) => {
      const rows = planRows.get(value)!;
      return groupCandidate(
        "plan",
        value,
        displayPlan(cheapestRow(rows).point.plan, lang),
        rows,
      );
    })
    .sort(
      (a, b) =>
        prefixed(b.label) - prefixed(a.label) ||
        (a.row.point.price_usd ?? Infinity) -
          (b.row.point.price_usd ?? Infinity) ||
        a.label.localeCompare(b.label),
    );
  return { models, plans, points: searchMatches(gs, query, lang) };
}
export function serialize(s: State): string {
  const d = defaultState();
  const p = new URLSearchParams();
  // The URL language always wins over the stored preference, so it is written
  // even when it matches the default.
  p.set("lang", s.lang);
  if (s.view !== d.view) p.set("view", s.view);
  if (s.board !== d.board) p.set("board", s.board);
  if (s.configuration !== d.configuration) p.set("config", s.configuration);
  if (s.labels !== d.labels) p.set("labels", s.labels);
  if (s.feeBand !== d.feeBand) p.set("fee", s.feeBand);
  if (s.hideOld !== d.hideOld) p.set("old", "0");
  if (s.showHidden !== d.showHidden) p.set("hidden", "1");
  if (s.xMode !== d.xMode) p.set("xmode", s.xMode);
  if (s.axisSwap) p.set("swap", "1");
  if (s.xMin || s.xMax || s.yMin || s.yMax || s.feeMin || s.feeMax)
    p.set(
      "range",
      [s.xMin, s.xMax, s.yMin, s.yMax, s.feeMin, s.feeMax]
        .map((v) => v.trim())
        .join("~"),
    );
  if (s.query) p.set("q", s.query);
  if (s.find) p.set("find", s.find);
  if (s.lock) p.set("lock", serializeLock(s.lock));
  if (s.sort !== d.sort) p.set("sort", s.sort);
  if (s.direction !== d.direction) p.set("dir", s.direction);
  if (!s.frontier) p.set("frontier", "0");
  if (s.selected !== null) {
    // An explicit empty selection serializes as a lone "sel=" so it stays
    // distinct from an absent parameter (which means "select everything").
    if (s.selected.length)
      for (const id of s.selected) p.append("sel", id);
    else p.set("sel", "");
  }
  if (s.selected3d !== null) {
    if (s.selected3d.length)
      for (const id of s.selected3d) p.append("sel3d", id);
    else p.set("sel3d", "");
  }
  for (const k of filterKeys) for (const v of s[k]) p.append(k, v);
  return "#" + p.toString();
}
export function restore(
  hash: string,
  data: SiteData,
  storedLang: string | null = null,
): { state: State; warning: boolean } {
  const state = defaultState();
  if (storedLang === "zh") state.lang = "zh";
  if (!hash || hash === "#") return { state, warning: false };
  const params = new URLSearchParams(hash.slice(1));
  if (params.get("old") === "0") state.hideOld = false;
  if (params.get("hidden") === "1") state.showHidden = true;
  const legacy = params.get("s");
  if (legacy !== null) return restoreLegacy(legacy, state, data);
  let warning = false;
  const enums: Record<string, [keyof State, string[]]> = {
    lang: ["lang", ["en", "zh"]],
    view: ["view", ["pareto", "price", "allowance", "table", "method"]],
    config: ["configuration", ["all", "summary"]],
    labels: ["labels", ["frontier", "all", "none"]],
    fee: ["feeBand", ["all", ...feeBands.map((b) => b.id)]],
    xmode: ["xMode", ["price", "cost", "time", "terrain3d"]],
    sort: ["sort", ["price", "model", "plan", "score", "allowance", "fee"]],
    dir: ["direction", ["asc", "desc"]],
  };
  for (const [key, [field, values]] of Object.entries(enums)) {
    const value = params.get(key);
    if (value === null) continue;
    if (values.includes(value)) Object.assign(state, { [field]: value });
    else warning = true;
  }
  const board = params.get("board");
  if (board !== null) {
    if (Object.hasOwn(data.boards, board)) state.board = board;
    else warning = true;
  }
  const frontier = params.get("frontier");
  if (frontier !== null) {
    if (frontier === "0") state.frontier = false;
    else if (frontier === "1") state.frontier = true;
    else warning = true;
  }
  const swap = params.get("swap");
  if (swap === "1" || swap === "true") state.axisSwap = true;
  const range = params.get("range");
  if (range !== null) {
    const parts = range.split("~");
    const clean = (v: string | undefined) => {
      const t = (v ?? "").trim();
      return t === "" || Number.isFinite(Number(t)) ? t : "";
    };
    Object.assign(state, {
      xMin: clean(parts[0]),
      xMax: clean(parts[1]),
      yMin: clean(parts[2]),
      yMax: clean(parts[3]),
      feeMin: clean(parts[4]),
      feeMax: clean(parts[5]),
    });
    if (state.feeMin.trim() || state.feeMax.trim()) state.feeBand = "all";
  }
  const query = params.get("q");
  if (query !== null) state.query = query;
  const find = params.get("find");
  if (find !== null) state.find = find;
  const lock = params.get("lock");
  if (lock !== null) {
    const parsed = parseLock(lock);
    const known =
      parsed &&
      (parsed.kind === "point"
        ? data.points.some((p) => p.id === parsed.value)
        : parsed.kind === "model"
          ? data.points.some((p) => p.model === parsed.value)
          : data.points.some((p) => p.plan_id === parsed.value));
    if (known) state.lock = parsed;
    else warning = true;
  }
  if (params.has("sel")) {
    const wanted = params.getAll("sel").filter((id) => id !== "");
    if (!wanted.length) state.selected = [];
    else {
      const ids = new Set(data.points.map((p) => p.id));
      state.selected = wanted.filter((id) => ids.has(id));
      if (state.selected.length !== wanted.length) warning = true;
    }
  }
  if (params.has("sel3d")) {
    const wanted = params.getAll("sel3d").filter((id) => id !== "");
    if (!wanted.length) state.selected3d = [];
    else {
      const ids = new Set(data.points.map((p) => p.id));
      state.selected3d = wanted.filter((id) => ids.has(id));
      if (state.selected3d.length !== wanted.length) warning = true;
    }
  }
  const opts = options(data);
  for (const k of filterKeys) {
    if (!params.has(k)) continue;
    const wanted = params.getAll(k).map(renameEntity);
    state[k] = wanted.filter((v) => opts[k].includes(v));
    if (state[k].length !== wanted.length) warning = true;
  }
  return { state, warning };
}
/** Display names that were renamed after links were shared (xAI → SpaceXAI). */
const RENAMED: Record<string, string> = { xAI: "SpaceXAI" };
const renameEntity = (v: string) => RENAMED[v] ?? v;
/** The original "#s=<json>" share format; kept so old links still resolve. */
function restoreLegacy(
  s: string,
  state: State,
  data: SiteData,
): { state: State; warning: boolean } {
  try {
    const raw = JSON.parse(s);
    if (!raw || raw.v !== 1) return { state, warning: true };
    let warning = false;
    const enums = {
      feeBand: ["all", ...feeBands.map((b) => b.id)],
      lang: ["en", "zh"],
      view: ["pareto", "price", "allowance", "method"],
      configuration: ["all", "summary"],
      labels: ["frontier", "all", "none"],
      sort: ["price", "model", "plan", "score", "allowance", "fee"],
      direction: ["asc", "desc"],
    };
    for (const [key, values] of Object.entries(enums)) {
      if (values.includes(raw[key])) Object.assign(state, { [key]: raw[key] });
      else if (raw[key] !== undefined) warning = true;
    }
    if (typeof raw.board === "string" && Object.hasOwn(data.boards, raw.board))
      state.board = raw.board;
    else if (raw.board !== undefined) warning = true;
    if (typeof raw.frontier === "boolean") state.frontier = raw.frontier;
    if (typeof raw.query === "string") state.query = raw.query;
    if (Array.isArray(raw.selected)) {
      const ids = new Set(data.points.map((p) => p.id));
      const selected: string[] = raw.selected.filter(
        (id: unknown) => typeof id === "string" && ids.has(id),
      );
      state.selected = selected;
      if (selected.length !== raw.selected.length) warning = true;
    } else if (raw.selected !== null && raw.selected !== undefined)
      warning = true;
    const opts = options(data);
    for (const k of filterKeys) {
      if (Array.isArray(raw[k])) {
        state[k] = raw[k]
          .filter((v: unknown) => typeof v === "string")
          .map(renameEntity)
          .filter((v: string) => opts[k].includes(v));
        if (state[k].length !== raw[k].length) warning = true;
      } else if (raw[k] !== undefined) warning = true;
    }
    return { state, warning };
  } catch {
    return { state, warning: true };
  }
}
export const number = (n: number | null, lang = "en", digits = 3) =>
  n === null
    ? "—"
    : new Intl.NumberFormat(lang === "zh" ? "zh-CN" : "en-US", {
        maximumFractionDigits: digits,
      }).format(n);
/**
 * Short price for charts, rankings, tables and cards: at most 5 decimals and
 * 4 significant digits ("$0.0006", "$0.1157"). The data keeps 6 significant
 * digits, so ordering and the frontier always use the exact value.
 */
export const price = (n: number | null) =>
  n === null
    ? "—"
    : n === 0
      ? "≈$0"
      : "$" +
        new Intl.NumberFormat("en-US", { maximumSignificantDigits: 4 }).format(
          Math.round(n * 1e5) / 1e5 || n,
        );
/** Full-precision price for the detail dialog ("$0.000595538"). */
export const priceExact = (n: number | null) =>
  n === null
    ? "—"
    : n === 0
      ? "≈$0"
      : "$" +
        new Intl.NumberFormat("en-US", { maximumSignificantDigits: 6 }).format(n);
export const allowance = (p: Point, lang: string) =>
  p.monthly_yi === null
    ? "—"
    : number(lang === "zh" ? p.monthly_yi : p.monthly_yi / 10, lang, 3) +
      (lang === "zh" ? " 亿" : " B");
/** Quota-basis line for the detail panel: which workload the capacity assumes. */
export function workloadLine(
  p: Point,
  conventions: SiteData["conventions"],
  lang: string,
): string {
  const zh = lang === "zh";
  const pct = (n: number) => `${+(n * 100).toFixed(2)}%`;
  if (p.workload === "lowCache") {
    const m = conventions.lowCacheTokenMix;
    return zh
      ? `低缓存负载：缓存读 ${pct(m.cache)} / 输入 ${pct(m.input)} / 输出 ${pct(m.output)}`
      : `Low-cache workload: ${pct(m.cache)} cache reads / ${pct(m.input)} input / ${pct(m.output)} output`;
  }
  if (p.workload === "anthropic") {
    const m = conventions.anthropicTokenMix;
    return zh
      ? `Anthropic 统一负载：缓存读 ${pct(m.cache)} / 缓存写 ${pct(m.cacheWrite)} / 输出 ${pct(m.output)}`
      : `Anthropic workload: ${pct(m.cache)} cache reads / ${pct(m.cacheWrite)} cache writes / ${pct(m.output)} output`;
  }
  if (p.workload === "standard") {
    const m = conventions.standardTokenMix;
    return zh
      ? `标准负载：缓存读 ${pct(m.cache)} / 输入 ${pct(m.input)} / 输出 ${pct(m.output)}`
      : `Standard workload: ${pct(m.cache)} cache reads / ${pct(m.input)} input / ${pct(m.output)} output`;
  }
  return zh
    ? "未折算：样本缺 token 分项（或为官方绝对 token 表），直接采用 raw token"
    : "Not workload-normalized: sample lacks a token breakdown (or is an official absolute token table); raw tokens used as-is";
}

/** Data-date line for the detail panel: when this quota data was sampled or published. */
export function dataDateLine(p: Point, lang: Lang): string {
  if (!p.data_date) return "";
  const zh = lang === "zh";
  const date = p.data_date.replace("~", zh ? " ~ " : " – ");
  const kind =
    p.data_date_kind === "sample"
      ? zh
        ? "实测采样"
        : "sampled"
      : p.data_date_kind === "official"
        ? zh
          ? "官方来源日期"
          : "official source date"
        : p.data_date_kind === "derived"
          ? zh
            ? `派生，沿用 ${p.data_date_from} 的数据日期`
            : `derived; uses the data date of ${p.data_date_from}`
          : null;
  return kind ? `${date} · ${kind}` : date;
}

/** Quota-window summary for the detail panel, falling back to the Chinese string when no EN text exists. */
export function quotaWindowLine(p: Point, lang: Lang): string {
  const zh = lang === "zh";
  return (zh ? p.quota_window : (p.quota_window_en ?? p.quota_window)) ?? "";
}

/** Official metered API list prices, shown next to the workload basis. */
export function listPriceLine(p: Point, lang: string): string {
  const lp = p.list_price;
  if (!lp) return "";
  const sym = lp.currency === "CNY" ? "¥" : "$";
  const f = (n: number) =>
    sym + new Intl.NumberFormat("en-US", { maximumSignificantDigits: 4 }).format(n);
  const parts = `${f(lp.cached)} / ${f(lp.input)} / ${f(lp.output)}`;
  return lang === "zh"
    ? `官方 API 标价：缓存读 / 输入 / 输出 = ${parts}（每 MTok）`
    : `Official API list (cached / in / out, per MTok): ${parts}`;
}
const METRIC_ZH: Record<string, string> = {
  "Singularity Index": "奇点指数（ECI 加权）",
  "Intelligence Index": "智力指数",
  "Resolution Rate %": "解决率 %",
  "Arena Score": "Arena 分数",
  "Net Improvement %": "净提升 %",
  "Coding Agent Index": "编程 Agent 指数",
  "Average task score": "平均任务分",
  "Pass@1 %": "Pass@1 %",
};
const EFFORT: Record<string, [string, string]> = {
  none: ["None", "无推理"],
  minimal: ["Minimal", "极低"],
  low: ["Low", "低"],
  medium: ["Medium", "中"],
  high: ["High", "高"],
  xhigh: ["Extra high", "超高"],
  max: ["Max", "最高"],
  persistent: ["Persistent", "持续推理"],
  standard: ["Reported SI", "Reported SI"],
  thinking: ["Thinking", "思考"],
};
/** Reasoning-effort level in the reader's language; unknown levels stay as published. */
export const effortLabel = (effort: string | null, lang: string) =>
  effort === null ? null : (EFFORT[effort]?.[lang === "zh" ? 1 : 0] ?? effort);
/** Leaderboard metric in the reader's language; unknown metrics stay as published. */
export const metricLabel = (metric: string, lang: string) =>
  lang === "zh" ? (METRIC_ZH[metric] ?? metric) : metric;
/** Mapping notes are published in English; Chinese shows the translation. */
const MAPPING_NOTE_ZH: Record<string, string> = {
  "Exact served-model reference; quota-measurement effort is unverified.":
    "精确对应所服务的模型；额度实测的推理强度未经验证。",
  "Exact served-model reference; quota-measurement effort is unverified. Vendor self-reported score, not an official leaderboard run.":
    "精确对应所服务的模型；额度实测的推理强度未经验证。厂商自报成绩，非官方榜单数据。",
  "Exact served-model reference only; product harness and quota-measurement effort are unverified. Not a benchmark measurement of this subscription or API channel.":
    "仅精确对应所服务的模型；产品框架和额度实测的推理强度未经验证。并非该订阅或 API 渠道的评测结果。",
  "Exact served-model reference only; product harness and quota-measurement effort are unverified. Not a benchmark measurement of this subscription or API channel. Vendor self-reported score, not an official leaderboard run.":
    "仅精确对应所服务的模型；产品框架和额度实测的推理强度未经验证。并非该订阅或 API 渠道的评测结果。厂商自报成绩，非官方榜单数据。",
};
// Fork-specific served-model alias notes carry dynamic model names, so they are
// translated by prefix rather than by exact-match lookup.
const ALIAS_NOTE = /^Served-model alias: (.+?) is the same model as (.+?) \(user decision 2026-09-30\); reference inherited\. /;
export const mappingNoteLabel = (note: string, lang: string) => {
  if (lang !== "zh") return note;
  const alias = note.match(ALIAS_NOTE);
  if (alias) {
    const rest = note.slice(alias[0].length);
    return `渠道别名：${alias[1]} 与 ${alias[2]} 为同一模型（2026-09-30 裁定）；引用继承。` +
      (MAPPING_NOTE_ZH[rest] ?? rest);
  }
  return MAPPING_NOTE_ZH[note] ?? note;
};
export const safeUrl = (url: string) =>
  /^https?:\/\//i.test(url) || url.startsWith("/data/") ? url : undefined;
/** First URL inside a source text (same match regex as build-data.mjs — the
    character class already excludes CJK and fullwidth punctuation), with
    trailing ASCII sentence punctuation trimmed so the href is clean. */
export const firstUrl = (text: string) =>
  text.match(/https?:\/\/[^\s<>"'\u3000-\u9fff\uff00-\uffef]+/)?.[0]?.replace(/[;,.]+$/, "");

export const manufacturer = (vendor: string) =>
  vendor === "Muse" ? "Meta" : vendor === "Cognition" ? "Devin" : vendor;
/** Short promo/unmetered qualifier for a $0 point, or "" for priced points. */
export function unmeteredNote(p: Point, lang: string): string {
  if (!isUnmetered(p)) return "";
  const until = p.promo_until;
  if (!until) return lang === "zh" ? "永久不计额度" : "permanent unmetered";
  return lang === "zh"
    ? `促销至 ${until}，不计额度`
    : `promo until ${until}, unmetered`;
}
/** Short badge for a vendor self-reported score. */
export function selfReportTag(lang: string): string {
  return lang === "zh" ? "厂商自报" : "self-reported";
}
/** Localize the bracketed provenance tags baked into variant names. */
export function variantLabel(variant: string, lang: string): string {
  if (lang !== "zh") return variant;
  return variant
    .replaceAll("[vendor self-report]", "[厂商自报]")
    .replaceAll("[AA estimate]", "[AA 估计值]");
}
export const isThirdParty = (p: Point) => p.channel !== manufacturer(p.vendor);
export const accessLine = (p: Point) =>
  isThirdParty(p)
    ? `${p.channel} | ${manufacturer(p.vendor)}`
    : p.channel;
export function displayPlan(plan: string, lang: string): string {
  if (plan.startsWith("GLM "))
    plan = plan.replaceAll("老客", "v2").replaceAll("新客", "v3");
  if (lang === "zh") return plan;
  const words: Record<string, string> = {
    // Same-name CN/global tiers are merged into one point priced at the
    // international USD list; English shows the international tier name.
    "Kimi 会员 199": "Kimi Allegretto",
    "Kimi 会员 99": "Kimi Moderato",
    "Kimi 会员 699": "Kimi Allegro",
    "Kimi 会员 49": "Kimi Andante (CN)",
    "Kimi 会员 ": "Kimi CN CNY ",
    阿里云百炼: "Alibaba Cloud CN",
    新客: "New",
    老客: "Existing",
    闲时: "Off-peak",
    中间值: "Midpoint",
    忙时: "Peak",
    学生版: "(Student)",
    " 日间": " (Day)",
    " 夜间0.8×": " (Night 0.8x)",
    "促销至 ": "promo until ",
    // Haiku 5.5 输入长度分档情景（2026-10-08）：整段替换，避免全角括号与「档/混合」漏到英文界面
    "（Haiku >100k 档）": " (>100k tier)",
    "（Haiku 50/50 混合档）": " (50/50 mixed tier)",
    "（标准价）": " (Standard)",
    "（年付）": " (Annual)",
    低谷: "Off-peak",
    高峰: "Peak",
    " (土耳其)": " (Turkey)",
    " (印度)": " (India)",
    土耳其: "Turkey",
    印度: "India",
    标准价: "Standard",
  };
  return Object.entries(words).reduce(
    (s, [from, to]) => s.replaceAll(from, to),
    plan,
  );
}
export function csv(rows: Row[], lang: string): string {
  const headings =
    lang === "zh"
      ? [
          "数据点ID",
          "模型",
          "渠道",
          "套餐",
          "计费",
          "月费 USD",
          "原币价格",
          "币种",
          "月 token",
          "真实单价 USD/MTok",
          "额度置信度",
          "评测配置",
          "分数",
          "AA 估计值",
          "厂商自报",
          "Harness",
          "Effort",
          "分数来源",
          "采用依据",
        ]
      : [
          "Point ID",
          "Model",
          "Channel",
          "Plan",
          "Billing",
          "Monthly fee USD",
          "Original price",
          "Currency",
          "Monthly tokens",
          "Real price USD/MTok",
          "Quota confidence",
          "Benchmark configuration",
          "Score",
          "AA estimated score",
          "Vendor self-reported",
          "Harness",
          "Effort",
          "Score source",
          "Adoption source",
        ];
  const escape = (v: unknown) => {
    let t = String(v ?? "");
    if (/^[=+\-@\t\r]/.test(t)) t = "'" + t;
    return '"' + t.replaceAll('"', '""') + '"';
  };
  return (
    "\uFEFF" +
    [
      headings,
      ...rows.map((r) => [
        r.point.id,
        r.point.model_display,
        r.point.channel,
        displayPlan(r.point.plan, lang),
        r.point.billing,
        r.point.billing === "metered" ? null : r.point.price_usd,
        r.point.original_price,
        r.point.currency,
        r.point.monthly_tokens,
        r.point.real_usd_per_mtok,
        r.point.confidence,
        r.mapping?.variant,
        r.score,
        r.mapping?.score_is_estimated,
        r.mapping?.score_is_self_reported,
        r.mapping?.agent_harness,
        r.mapping?.reasoning_effort,
        lang === "zh" ? r.mapping?.source : (r.mapping?.source_en ?? r.mapping?.source),
        lang === "zh" ? r.point.source : (r.point.source_en ?? r.point.source),
      ]),
    ]
      .map((row) => row.map(escape).join(","))
      .join("\r\n")
  );
}
