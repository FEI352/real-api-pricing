import type { Lock } from "./domain";

export type Lang = "en" | "zh";
export type View = "pareto" | "price" | "allowance" | "table" | "method";
export interface Point {
  id: string;
  plan_id: string;
  plan: string;
  /** International plan name for merged CN/global tiers, e.g. "Kimi Allegretto". */
  plan_en?: string | null;
  /** Domestic list price shown alongside the international USD fee, e.g. "¥199". */
  local_price?: string | null;
  model: string;
  model_display: string;
  vendor: string;
  channel: string;
  label: string;
  billing: string;
  confidence: string;
  /** Retired model: the site leaves these points unselected by default; the model panel can tick them back. */
  deprecated?: boolean;
  /** 默认视图不显示（弃用模型或倒推/情景行），由 config/hidden-by-default.json 驱动。 */
  hiddenByDefault?: boolean;
  price_usd: number | null;
  original_price: number | null;
  currency: string;
  monthly_yi: number | null;
  monthly_tokens: number | null;
  real_usd_per_mtok: number;
  /** Bundled model that draws no quota: real price is $0 with no token denominator. */
  unmetered?: boolean;
  /** ISO date when a promotional unmetered period ends, if any. */
  promo_until?: string | null;
  list_blended_usd_per_mtok: number | null;
  /** Quota basis: which workload the capacity assumes — "standard" | "anthropic" | "lowCache" | "measured". */
  workload?: string;
  /** Plan generation tag for legacy plans, e.g. "v2" on GLM existing-customer tiers. */
  plan_gen?: string;
  /** Date the quota data was sampled / the official source date, shown in the detail panel. */
  data_date?: string | null;
  /** Provenance of data_date: "sample" | "official" | "derived". */
  data_date_kind?: string | null;
  /** Anchor point a "derived" data_date is inherited from. */
  data_date_from?: string | null;
  /** Official metered API list prices per MTok in the vendor's own currency. */
  list_price?: { cached: number; input: number; output: number; currency: string } | null;
  source: string;
  note: string;
  decision_note: string;
  /** Verified quota-window summary, e.g. "5h $20 · 7d $30 · 1m $120". */
  quota_window?: string | null;
  quota_window_en?: string | null;
  /** English translations of the Chinese source/note fields (data/i18n). */
  source_en?: string;
  note_en?: string;
  decision_note_en?: string;
  evidence: { label: string; url: string }[];
}
export interface SpeedEndpoint {
  provider: string;
  slug?: string | null;
  p50_tps: number;
  p75_tps?: number | null;
  p90_tps?: number | null;
  p50_latency_ms: number;
  requests?: number | null;
}
export interface SpeedDetail {
  source:
    | "openrouter"
    | "aa_archive"
    | "antigravity_measured"
    | "reference_fallback"
    | string;
  match_kind?: "slug" | "model" | string;
  collected_at?: string | null;
  or_id?: string | null;
  or_url?: string | null;
  or_provider?: string | null;
  p50_tps?: number | null;
  p50_latency_ms?: number | null;
  tokens_per_task?: number | null;
  tokens_source?: string | null;
  reasoning_tokens?: number | null;
  answer_tokens?: number | null;
  generation_s?: number | null;
  task_time_s?: number | null;
  archive?: string | null;
  tps?: number | null;
  /** Console telemetry (maintainer measured) or community-estimate speed fields. */
  ttft_s?: number | null;
  evidence?: string | null;
  screenshot?: string | null;
  timed_requests?: number | null;
  requests?: number | null;
  tokens?: number | null;
  tokens_label?: string | null;
  cost_usd?: number | null;
  cache_hit_rate_pct?: number | null;
  share_pct?: number | null;
  tps_range?: number[] | null;
  ttft_basis?: string | null;
  community_evidence?: string | null;
  baseline_openrouter?: {
    p50_tps?: number | null;
    p50_latency_ms?: number | null;
    task_time_s?: number | null;
    or_provider?: string | null;
  } | null;
  endpoints?: SpeedEndpoint[];
}
export interface Configuration {
  configuration_id: string;
  board: string;
  model: string;
  variant: string;
  score: number;
  score_is_estimated?: boolean | null;
  score_is_self_reported?: boolean | null;
  agent_harness: string | null;
  reasoning_effort: string | null;
  service_mode: string | null;
  score_low: number | null;
  score_high: number | null;
  source: string;
  source_en?: string;
  archive?: string;
  checked_at?: string;
  /** The board's own label for this configuration (raw_record.variantLabel). */
  board_label?: string;
  /** The archived record's note in zh and en (i18n-resolved, website-only). */
  record_note_zh?: string;
  record_note_en?: string;
  /** Local URL of the copied score archive under /data/evidence/. */
  archive_url?: string;
  mean_cost_usd_per_task?: number | null;
  median_cost_per_task_usd?: number | null;
  median_cost_usd_per_task?: number | null;
  benchmark_list_price?: number | null;
  response_time_seconds?: number | null;
  output_speed_tps?: number | null;
  speed_source?: string | null;
  speed_detail?: SpeedDetail | null;
}
export interface Mapping extends Omit<Configuration, "model"> {
  point_id: string;
  mapping_kind: string;
  mapping_confidence: string;
  mapping_note: string;
  quota_effort_matched: boolean | null;
}
export interface SiteData {
  version: number;
  generatedAt: string;
  points: Point[];
  configurations: Configuration[];
  mappings: Mapping[];
  boards: Record<
    string,
    { name: string; metric: string; url: string; snapshot: string }
  >;
  conventions: {
    usdPerCny: number;
    monthWeeks: number;
    exchangeRate: {
      date: string;
      source: string;
      labelEn: string;
      labelZh: string;
    };
    standardTokenMix: { cache: number; input: number; output: number };
    lowCacheTokenMix: { cache: number; input: number; output: number };
    anthropicTokenMix: { cache: number; cacheWrite: number; output: number };
  };
}
export type FilterKey =
  | "vendors"
  | "channels"
  | "plans"
  | "billing"
  | "confidence"
  | "harness"
  | "effort"
  | "modes"
  | "scoreState";
export interface State {
  /** Hide plans superseded by a newer generation (plan_gen v1/v2). Data stays, view filters. */
  hideOld: boolean;
  /** Show hidden reference rows: deprecated models, derived rows and local hardware references. Default false. */
  showHidden: boolean;
  feeBand: string;
  lang: Lang;
  view: View;
  board: string;
  selected: string[] | null;
  /** Independent model/plan selection for 3D Terrain view; null = default (>= Qwen3.8 27B max AA). */
  selected3d: string[] | null;
  vendors: string[];
  channels: string[];
  plans: string[];
  billing: string[];
  confidence: string[];
  harness: string[];
  effort: string[];
  modes: string[];
  /** Score presence filter: "scored" = only rows with a score on the current board. Empty = show all. */
  scoreState: string[];
  configuration: "all" | "summary";
  frontier: boolean;
  labels: "frontier" | "all" | "none";
  /** Chart search query: live-marks every matching point. */
  find: string;
  /** Locked scope from the suggestions: one point, one model across plans, or
      one plan across models; overrides the live match set. */
  lock: Lock | null;
  query: string;
  sort: string;
  direction: "asc" | "desc";
  /** Custom X/Y range filters for the capability chart; blank means no bound. */
  xMin: string;
  xMax: string;
  yMin: string;
  yMax: string;
  /** Custom monthly-fee window (USD/month); subscriptions only, blank = off. */
  feeMin: string;
  feeMax: string;
  /** Capability-chart X axis: real price per MTok, subscription-adjusted cost per AA task, task completion time, or 3D capability terrain. */
  xMode: "price" | "cost" | "time" | "terrain3d";
  /** In time mode, swap X and Y axes so Y is task time and X is intelligence score. */
  axisSwap?: boolean;
}
export interface Row {
  key: string;
  point: Point;
  mapping: Mapping | null;
  score: number | null;
  /** Capability-chart X value for the current xMode (null = not plottable on X). */
  x: number | null;
}
export interface Group {
  key: string;
  /** Real price used for dominance and display; 0 for unmetered points. */
  price: number;
  /** Position on the log axis; unmetered groups sit on a dedicated "$0" slot. */
  plotPrice: number;
  score: number;
  rows: Row[];
}
