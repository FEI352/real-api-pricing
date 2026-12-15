"""Lossless benchmark records and explicit reference mappings; never infer quota effort."""
import ast
import hashlib
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RESEARCH = ROOT / "data" / "research"
_raw_cache = {}

def get_raw_record_with_archive(archive_name, slug, name, model):
    target_archives = [archive_name]
    if archive_name != "scores-aa-round5-2026-09-30.json":
        target_archives.append("scores-aa-round5-2026-09-30.json")

    for arch in target_archives:
        if arch not in _raw_cache:
            path = RESEARCH / arch
            if path.exists():
                data = json.loads(path.read_text(encoding="utf-8"))
                raw = data.get("rawRecords", {}).get("aa_intelligence_index", [])
                _raw_cache[arch] = {
                    "by_slug": {r.get("slug"): r for r in raw if "slug" in r},
                    "by_name": {r.get("name"): r for r in raw if "name" in r},
                }
            else:
                _raw_cache[arch] = {"by_slug": {}, "by_name": {}}
        c = _raw_cache[arch]
        res = c["by_slug"].get(slug) or c["by_name"].get(name)
        if res:
            return res, arch
        if slug:
            norm_slug = slug.replace("-preview", "").replace("-0420", "").replace("-0202", "")
            res = c["by_slug"].get(norm_slug)
            if res:
                return res, arch
        if model:
            norm_m = model.replace("-preview", "").replace(".5", "-5").replace(".", "-")
            res = c["by_slug"].get(norm_m)
            if res:
                return res, arch
    return None, None


def get_raw_record(archive_name, slug, name, model):
    res, _ = get_raw_record_with_archive(archive_name, slug, name, model)
    return res

TIME_FALLBACKS = {
    "gemini-3-8-flash-medium": 18.0,
    "gemini-3-8-flash-low": 12.0,
    "gpt-6-luna-medium": 12.6,
    "gpt-6-sol-medium": 18.2,
    "deepseek-v4-flash-0420-high": 12.55,
    "deepseek-v4-flash-0420": 12.55,
    "deepseek-v4-flash-0420-non-reasoning": 8.0,
    "longcat-2-0": 55.29,
}

# AA 从 2026-11-05 起不再发布 medianEndToEndResponseTimeSeconds / medianOutputTokensPerSecond
# （最后一份带这两个字段的快照是 scores-aa-round6-2026-11-04.json）。空档由 OpenRouter 的
# 模型页统计补上：每页内嵌按 provider 分组的 p50_latency(ms) 与 p50_throughput(tok/s)，
# 换算成端到端任务用时只需要一个输出长度常数 L —— 见 scripts/or_tasktime.py。
_OR_TASKTIME_CACHE = {}


def or_tasktime():
    """Latest OpenRouter task-time map, keyed by project model id. Cached by file mtime."""
    files = sorted(RESEARCH.glob("or-tasktime-*.json"))
    if not files:
        return {}
    path = files[-1]
    stamp = path.stat().st_mtime
    if _OR_TASKTIME_CACHE.get("path") != path:
        _OR_TASKTIME_CACHE.clear()
        _OR_TASKTIME_CACHE["path"] = path
        _OR_TASKTIME_CACHE["stamp"] = None
    if _OR_TASKTIME_CACHE.get("stamp") != stamp:
        try:
            _OR_TASKTIME_CACHE["data"] = json.loads(path.read_text(encoding="utf-8"))
        except Exception:
            _OR_TASKTIME_CACHE["data"] = {}
        _OR_TASKTIME_CACHE["stamp"] = stamp
    return _OR_TASKTIME_CACHE.get("data", {})


# danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
# 维护者控制台大样本实测（按点位覆盖 TPS / 首字 / 任务用时）。
# 证据：data/research/opencode-opendesign-speed-measured-2026-12-15.json
# （rows = 控制台实测；communityEstimate = 带明确标注的社区区间估算）。
# 只覆盖点位 / mapping 的展示速度字段；共享的 benchmark configuration 保持不变，
# 因此 verify_benchmark_configs 的 configurations == expected 校验不受影响。
MEASURED_SPEED_FILE = "opencode-opendesign-speed-measured-2026-12-15.json"
_MEASURED_SPEED_CACHE = {}


def measured_speed_overrides():
    """point_id -> measured/estimate speed override; cached by file mtime."""
    path = RESEARCH / MEASURED_SPEED_FILE
    if not path.exists():
        return {}
    stamp = path.stat().st_mtime
    if _MEASURED_SPEED_CACHE.get("stamp") != stamp:
        data = json.loads(path.read_text(encoding="utf-8"))
        out = {}
        for row in data.get("rows", []):
            if row.get("kind") == "measured" and row.get("pointId"):
                out[row["pointId"]] = {
                    "kind": "measured",
                    "tps": float(row["tps"]),
                    "ttft_seconds": float(row["ttftSeconds"]),
                    "timed_requests": row.get("timedRequests"),
                    "requests": row.get("requests"),
                    "tokens": row.get("tokens"),
                    "tokens_label": row.get("tokensLabel"),
                    "cost_usd": row.get("costUsd"),
                    "cache_hit_rate_pct": row.get("cacheHitRatePct"),
                    "share_pct": row.get("sharePct"),
                    "measured_at": data.get("collectedAt"),
                    "evidence": f"data/research/{MEASURED_SPEED_FILE}",
                    "screenshot": data.get("screenshot"),
                }
        est = data.get("communityEstimate")
        if isinstance(est, dict) and est.get("pointId"):
            out[est["pointId"]] = {
                "kind": "community_estimate",
                "tps": float(est["tps"]),
                "ttft_seconds": float(est["ttftSeconds"]),
                "tps_range": est.get("tpsRange"),
                "ttft_basis": est.get("ttftBasis"),
                "measured_at": data.get("collectedAt"),
                "evidence": f"data/research/{MEASURED_SPEED_FILE}",
                "community_evidence": est.get("evidence"),
                "screenshot": est.get("screenshot"),
            }
        _MEASURED_SPEED_CACHE.clear()
        _MEASURED_SPEED_CACHE["stamp"] = stamp
        _MEASURED_SPEED_CACHE["data"] = out
    return _MEASURED_SPEED_CACHE["data"]


# AA 自家 harness（agentHarness=Artificial Analysis）跑的 TB4 与 tbench.ai 官方榜分开计分：
# 同一套题、不同 agent 配置，两边分数不可互换（实测对拍中位差 ~2.6 分，Grok 4.7 差 11.8）。
AA_TB4_BOARD = "aa_terminal_bench_4"
AGENT_BOARDS = {"arena_code", "arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "terminal_bench_4", AA_TB4_BOARD, "deepswe_1_1"}
OPEN_DESIGN_MODELS = {
    "GPT-6 Astra": "gpt-6-astra",
    "DeepSeek V4.1 Flash": "deepseek-v4.1-flash",
    "Claude Fable 5.1": "claude-fable-5.1",
    "GPT-5.6 Sol": "gpt-5.6-sol",
    "Hunyuan H4 Preview": "hy4-preview",
    "DeepSeek V4 Pro": "deepseek-v4-pro",
    "Grok 4.6": "grok-4.6",
    "Qwen 3.8-Max": "qwen3.8-max",
    "DeepSeek V4 Flash": "deepseek-v4-flash",
    "GLM-5.3 Flash": "glm-5.3-flash",
    "Gemini 3.8 Flash": "gemini-3.8-flash",
    "Muse Spark 1.3": "muse-spark-1.3",
    "Kimi K3": "kimi-k3",
}
# 渠道变体别名：OpenCode Go / GOAT 的 "Muse Spark *Contributor*" 行是同一模型的贡献者渠道命名
# （用户 2026-09-30 裁定：contributor 即贡献者渠道，模型相同），引用基础模型行的榜单分数。
# 用户 2026-09-30 拍板：全榜启用（con 就是本体，同分理直气壮；单榜限制等于帮小厂商藏分）。
SERVED_MODEL_ALIASES = {
    "muse-spark-1.3-contributor": "muse-spark-1.3",
    "muse-spark-1.2-contributor": "muse-spark-1.2",
    # 2026-11-06：OpenDesign 的 Eco 是同一组权重（自建推理、速度更慢），能力分与 V4.1 Flash 相同，
    # 单位价格更低，因此别名到本体，让它在同一张榜上参与前沿比较。
    "deepseek-v4.1-flash-eco": "deepseek-v4.1-flash",
}
ALIAS_BOARDS = {"aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code", "arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1"}


def alias_for(served_model, board):
    """该榜启用的渠道别名；未启用的榜按原名精确匹配。"""
    return SERVED_MODEL_ALIASES.get(served_model) if board in ALIAS_BOARDS else None


EFFORT = re.compile(r"(?<![a-z0-9])(xhigh|high|medium|low|max|none|thinking)(?![a-z0-9])", re.I)

# 我们自己的 RSC 抽取器（extract_all.py，只在 gitignore 的 _build/ 下，未入库）把一个
# Python dict repr 拼进了 round4 的三条 variantLabel；AA 站上的原文到 " (max)" 就结束。
# 归档证据只追加不改写，所以在解析层剥掉，并把 dict 里的参数取出来当结构化字段用——
# 裸剥会丢掉 effort（Opencode - GLM-5.3 的 max 只存在于这段 dict 里）。
PARAMS = re.compile(r"\s*\((\{.*\})\)\s*$")


def normalise_label(label: str) -> tuple[str, dict]:
    match = PARAMS.search(label)
    if not match:
        return label, {}
    try:
        params = ast.literal_eval(match.group(1))
    except (ValueError, SyntaxError):
        return label, {}
    return (label[:match.start()], params) if isinstance(params, dict) else (label, {})


def routed_board(record):
    return (AA_TB4_BOARD if record["boardId"] == "terminal_bench_4"
            and record.get("secondary", {}).get("agentHarness") == "Artificial Analysis" else record["boardId"])


def configuration(record, archive):
    secondary = record.get("secondary", {})
    label, params = normalise_label(record["variantLabel"])
    board = routed_board(record)
    estimated = secondary.get("intelligenceIndexIsEstimated", record.get("scoreIsEstimated"))
    self_reported = bool(secondary.get("selfReported"))
    model = record.get("model") or (OPEN_DESIGN_MODELS.get(label) if board.startswith("open_design_arena") else None)
    identity = [board, model, label, record.get("checkedAt"), archive]
    cid = board + ":" + hashlib.sha256(json.dumps(identity).encode()).hexdigest()[:16]
    effort = EFFORT.search(label)
    declared = params.get("reasoning_effort")
    harness = secondary.get("agentHarness")
    if harness is None and "codex-harness" in label.lower():
        harness = "Codex"
    if harness is None and record["boardId"] == "open_design_arena":
        harness = "OpenDesign"
    minus, plus = secondary.get("ciMinus"), secondary.get("ciPlus")
    inp = secondary.get("price1mInputTokens") if secondary.get("price1mInputTokens") is not None else record.get("price1mInputTokens")
    out_p = secondary.get("price1mOutputTokens") if secondary.get("price1mOutputTokens") is not None else record.get("price1mOutputTokens")
    cache = secondary.get("cacheHitPrice") if secondary.get("cacheHitPrice") is not None else record.get("cacheHitPrice")
    if inp is not None and out_p is not None:
        cached = cache if cache is not None else inp * 0.1
        benchmark_list_price = round(0.97 * cached + 0.025 * inp + 0.005 * out_p, 6)
    else:
        benchmark_list_price = None
    raw_item, raw_arch = get_raw_record_with_archive(archive, secondary.get("slug"), record.get("variantLabel"), model)
    resp_time = None
    tps = None
    speed_source = None
    speed_detail = None
    if raw_item:
        rt = raw_item.get("medianEndToEndResponseTimeSeconds") or raw_item.get("intelligenceIndexTimePerTask")
        if isinstance(rt, (int, float)):
            resp_time = round(float(rt), 2)
        sp = raw_item.get("medianOutputTokensPerSecond") or raw_item.get("outputSpeed")
        if isinstance(sp, (int, float)):
            tps = round(float(sp), 1)
        if resp_time is not None or tps is not None:
            speed_source = "aa_archive"
            speed_detail = {
                "source": "aa_archive",
                "archive": raw_arch or archive,
                "tps": tps,
                "task_time_s": resp_time,
            }
    if resp_time is None and secondary.get("slug") in TIME_FALLBACKS:
        resp_time = TIME_FALLBACKS[secondary["slug"]]
        if speed_source is None:
            speed_source = "reference_fallback"
            speed_detail = {
                "source": "reference_fallback",
                "tps": tps,
                "task_time_s": resp_time,
            }

    # AA 自 2026-11-05 停更 medianEndToEndResponseTimeSeconds，但旧快照仍在
    # get_raw_record 的归档链里（round5-2026-09-30 兜底），命中就会返回过期数字。
    # 因此只要 OpenRouter 侧有这个模型的当前映射，就以它为准 ——
    # 它自带 AA 的每任务 token 数与 OpenRouter 的当前吞吐，是唯一「今天还成立」的口径。
    from_or = False
    or_map = or_tasktime()
    slug_hit = (or_map.get("byModelSlug", {}) or {}).get(f"{model}::{secondary.get('slug')}")
    or_row = slug_hit or (or_map.get("byModel", {}) or {}).get(model)
    if isinstance(or_row, dict) and isinstance(or_row.get("task_time_s"), (int, float)):
        resp_time = round(float(or_row["task_time_s"]), 2)
        if isinstance(or_row.get("p50_throughput_tps"), (int, float)):
            tps = round(float(or_row["p50_throughput_tps"]), 1)
        from_or = True
        speed_source = "openrouter"
        speed_detail = {
            "source": "openrouter",
            "match_kind": "slug" if slug_hit else "model",
            "collected_at": or_row.get("collected_at") or or_map.get("collectedAt"),
            "or_id": or_row.get("or_id"),
            "or_url": or_row.get("or_url") or (f"https://openrouter.ai/{or_row['or_id']}" if or_row.get("or_id") else None),
            "or_provider": or_row.get("or_provider") or or_row.get("provider"),
            "p50_tps": tps,
            "p50_latency_ms": or_row.get("p50_latency_ms"),
            "tokens_per_task": or_row.get("tokens_per_task"),
            "tokens_source": or_row.get("tokens_source"),
            "reasoning_tokens": or_row.get("reasoning_tokens"),
            "answer_tokens": or_row.get("answer_tokens"),
            "generation_s": or_row.get("generation_s"),
            "task_time_s": resp_time,
            "endpoints": (or_row.get("or_endpoints") or [])[:12],
        }

    # 用户 2026-10-18 裁决：Antigravity 环境实测 Gemini 3.8 约为 OpenRouter 测速的两倍，
    # 暂不抓 OpenRouter 数据，统一修正为 200.0 tok/s，用时按比例折算
    if model == "gemini-3.8-flash" and not from_or:
        old_tps = tps or 145.4
        tps = 200.0
        if resp_time is not None:
            resp_time = round(resp_time * (old_tps / 200.0), 2)
        speed_source = "antigravity_measured"
        speed_detail = {
            "source": "antigravity_measured",
            "tps": tps,
            "task_time_s": resp_time,
        }

    return dict(
        configuration_id=cid, board=board, model=model,
        variant=label + (" [AA estimate]" if estimated else "") + (" [vendor self-report]" if self_reported else ""),
        score_is_estimated=estimated, score_is_self_reported=self_reported,
        agent_harness=harness, reasoning_effort=str(declared).lower() if declared else (effort.group(1).lower() if effort else None),
        service_mode={"cursor cli - composer 2.5 fast": "fast", "cursor cli - composer 2.5": "standard"}.get(label.lower())
                     if record["model"] == "composer-2.5" else None,
        score=record["score"], score_low=record["score"] - minus if minus is not None else None,
        score_high=record["score"] + plus if plus is not None else None,
        # AA intelligence rows store the task cost as costPerTaskUsd; coding-agent rows use meanCostUsdPerTask.
        mean_cost_usd_per_task=secondary.get(
            "meanCostUsdPerTask", secondary.get("cost", secondary.get("costPerTaskUsd"))
        ),
        median_cost_usd_per_task=secondary.get("medianCostPerTaskUsd"),
        benchmark_list_price=benchmark_list_price,
        response_time_seconds=resp_time,
        output_speed_tps=tps,
        speed_source=speed_source,
        speed_detail=speed_detail,
        source=record.get("source"), checked_at=record.get("checkedAt"), archive=archive,
        raw_record=record,
    )


def candidates(row, configurations, board):
    served = alias_for(row["served_model"], board) or row["served_model"]
    records = [c for c in configurations if c["board"] == board and c["model"] == served]
    if row["served_model"] == "composer-2.5":
        mode = "fast" if row["plan_id"].endswith("_composer_fast") else "standard"
        records = [c for c in records if c["service_mode"] == mode]
    return records


def mapping(record, aliased_from=None):
    agent = record["board"] in AGENT_BOARDS
    note = ("Exact served-model reference only; product harness and quota-measurement effort are unverified. "
            "Not a benchmark measurement of this subscription or API channel." if agent else
            "Exact served-model reference; quota-measurement effort is unverified.")
    if aliased_from and aliased_from != record["model"]:
        note = (f"Served-model alias: {aliased_from} is the same model as {record['model']} "
                f"(user decision 2026-09-30); reference inherited. ") + note
    return dict(
        mapping_kind="agent_configuration_reference" if agent else "model_configuration_reference",
        mapping_confidence="low" if agent else "medium",
        mapping_note=note + (" Vendor self-reported score, not an official leaderboard run." if record.get("score_is_self_reported") else ""),
        quota_effort_matched=None,
    )


def score_fields(record, aliased_from=None):
    keys = ("configuration_id", "variant", "score", "score_is_estimated", "score_is_self_reported", "agent_harness", "reasoning_effort", "service_mode",
            "score_low", "score_high", "mean_cost_usd_per_task", "median_cost_usd_per_task", "benchmark_list_price",
            "response_time_seconds", "output_speed_tps", "source")
    fields = {k: record[k] if record else None for k in keys}
    fields.update(mapping(record, aliased_from) if record else {k: None for k in
                  ("mapping_kind", "mapping_confidence", "mapping_note", "quota_effort_matched")})
    return fields
