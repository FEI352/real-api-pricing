# -*- coding: utf-8 -*-
"""adopted.csv × 榜单分数 × 官方标价 → derived/points.csv + points.json。

每个点 = (套餐, 实际服务模型)。x = 真实单价 $/MTok；y = 该模型在各榜单的分数（同模型多个 effort 变体取最高分）。
d = 真实单价 / 标价混合单价（标价按项目统一标准负载折算），只作注释，不进图。
"""
from __future__ import annotations

import csv
import json
from pathlib import Path
# danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
from benchmark_configs import configuration, candidates, routed_board, score_fields, alias_for, measured_speed_overrides
from build_adopted import OPENCODE_GO_MODELS, COMMAND_CODE_GOAT_MODELS

ROOT = Path(__file__).resolve().parent.parent
DATA, RESEARCH, OUT = ROOT / "data", ROOT / "data" / "research", ROOT / "derived"
CONVENTIONS = json.loads((DATA / "conventions.json").read_text(encoding="utf-8"))
STANDARD_MIX = CONVENTIONS["standardTokenMix"]
# terminal_bench_4 只收 tbench.ai 官方 harness 行（含厂商自报附录行）；
# AA 自家 harness 的 TB4 运行拆到 aa_terminal_bench_4（benchmark_configs.configuration 路由）。
BOARDS = ("aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code", "arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1")
# danger-approved: editing existing real-api-pricing pipeline file (manifest-driven SCORE_FILES/LIST_PRICE_FILES registry)
_FALLBACK_SCORE_FILES = (
    "scores-2026-09.json",
    "scores-code-arena-round1-2026-09-06.json",
    "scores-aa-coding-agent-round1-2026-09-06.json",
    "scores-aa-round3-2026-09-09.json",
    "scores-aa-intelligence-2026-09-12.json",
    "scores-aa-round4-2026-09-22.json",
    "scores-open-design-round1-2026-09-09.json",
    "scores-terminal-bench4-round1-2026-09-10.json",
    "scores-terminal-bench4-round2-selfreport-2026-09-12.json",
    "scores-deepswe-1.1-2026-09-12.json",
    "scores-deepswe-selfreport-2026-09-12.json",
    "scores-stepfun-step5-round1-2026-09-21.json",
    "scores-grok47-round1-2026-09-22.json",
    "scores-mimo-v26-grok47-round1-2026-09-22.json",
    "scores-deepswe-mimo-v26-grok47-selfreport-2026-09-22.json",
    "scores-opus55-selfreport-2026-09-23.json",
    "scores-new-models-round1-2026-09-23.json",
    "scores-gpt6sol-round1-2026-09-24.json",
    "scores-gpt6luna-round1-2026-09-26.json",
    "scores-aa-round5-2026-10-01.json",
    "scores-aa-round6-2026-10-08.json",
    "scores-aa-round6-2026-10-09.json",
    "scores-aa-round6-2026-10-10.json",
    "scores-aa-round6-2026-10-11.json",
    "scores-aa-round6-2026-10-12.json",
    "scores-aa-round6-2026-10-13.json",
    "scores-aa-round6-2026-10-14.json",
    "scores-aa-round6-2026-10-15.json",
    "scores-aa-round6-2026-10-20.json",
    "scores-aa-round6-2026-10-21.json",
    "scores-aa-round6-2026-10-22.json",
    "scores-aa-round6-2026-10-23.json",
    # 2026-10-20 的 AA supplement（claude-haiku-5.5 五档 + deepseek-v4.1-flash）必须排在
    # 后续全量快照之前：compute.current_score_records() 按「位置在最新全量快照之前则作废」
    # 判定 supplement 是否仍生效，排在末尾会被重放成 12 条 (board,model,variant) 重复行。
    "scores-aa-round6-supplement-2026-10-20.json",
    "scores-aa-round6-2026-10-25.json",
    "scores-aa-round6-2026-10-26.json",
    "scores-gemini-4-argon-round1-2026-10-01.json",
    "scores-deepseek-v41-flash-round1-2026-10-19.json",
    "scores-minimax-m31-round1-2026-10-20.json",
    "scores-kimi-k31-pro-round1-2026-10-27.json",
    "scores-aa-round6-2026-10-28.json",
    "scores-aa-round6-2026-10-29.json",
    "scores-aa-round6-2026-10-30.json",
    "scores-aa-round6-2026-10-31.json",
    "scores-aa-round6-2026-11-01.json",
    "scores-aa-round6-2026-11-02.json",
    "scores-aa-round6-2026-11-03.json",
    "scores-aa-round6-2026-11-04.json",
    "scores-aa-round6-2026-11-05.json",
    "scores-aa-round6-2026-11-06.json",
    "scores-aa-round6-2026-11-07.json",
    "scores-aa-round6-2026-11-08.json",
    "scores-aa-round6-2026-11-09.json",
    "scores-aa-round6-2026-11-11.json",
    "scores-aa-round6-2026-11-12.json",
    "scores-aa-round6-2026-11-13.json",
    "scores-aa-round6-2026-11-14.json",
    "scores-aa-round6-2026-11-15.json",
    "scores-aa-round6-2026-11-16.json",
    "scores-aa-round6-2026-11-17.json",
    "scores-aa-round6-2026-11-18.json",
    "scores-gemini-4-neon-round1-2026-11-19.json",
    "scores-aa-round6-2026-11-19.json",
    "scores-gemini-4-carbon-round1-2026-10-29.json",
    "scores-mistral-large-4-round1-2026-11-04.json",
    "scores-gemini-4-hydrogen-round1-2026-11-13.json",
    "scores-claude-fable-52-round1-2026-11-13.json",
    "scores-aa-round6-2026-11-20.json",
    "scores-aa-round7-2026-12-03.json",
    "scores-aa-round7-2026-12-04.json",
    "scores-aa-round7-2026-12-05.json",
    "scores-aa-round7-2026-12-06.json",
    "scores-aa-round7-2026-12-07.json",
    "scores-aa-round7-2026-12-08.json",
    "scores-aa-round7-2026-12-10.json",
    "scores-aa-round7-2026-12-11.json",
    "scores-aa-round7-2026-12-12.json",
    "scores-gpt63-astra-round1-2026-12-14.json",
    "scores-aa-round7-2026-12-15.json",  # danger-approved: editing existing real-api-pricing pipeline file
    # danger-approved: editing existing real-api-pricing pipeline file (AA v5.0.2 2026-12-16 snapshot: DeepSeek 1214)
    "scores-aa-round7-2026-12-16.json",
    "scores-terminal-bench4-round3-2026-10-01.json",
    "scores-terminal-bench4-selfreport-carry-2026-10-01.json",
    "scores-code-arena-round2-2026-10-01.json",
    "scores-agent-arena-round2-2026-10-01.json",
    "scores-open-design-round2-2026-10-01.json",
    "scores-hyperqwen-local-2026-10-02.json",
    "scores-terminal-bench4-round4-2026-10-20.json",
    "scores-terminal-bench4-selfreport-carry-2026-10-20.json",
    "scores-code-arena-round3-2026-10-20.json",
    "scores-agent-arena-round3-2026-10-20.json",
    "scores-agent-arena-round4-2026-11-13.json",
    "scores-deepswe-selfreport-1017-2026-10-20.json",
    "scores-qwen4-max-round1-2026-11-19.json",
    "scores-hy4-round1-2026-11-19.json",
    "scores-muse-wonder-round1-2026-11-19.json",
)
# danger-approved: editing existing real-api-pricing pipeline file (manifest-driven SCORE_FILES/LIST_PRICE_FILES registry)
_FALLBACK_LIST_PRICE_FILES = (
    "list-prices-2026-09.json",
    "list-prices-deepseek-v41-round1-2026-09-09.json",
    "list-prices-deepseek-v41-round2-2026-09-10.json",
    "list-prices-stepfun-round1-2026-09-10.json",
    "list-prices-stepfun-round2-2026-09-21.json",
    "list-prices-mimo-v26-grok47-round1-2026-09-22.json",
    "list-prices-claude-sonnet55-round1-2026-09-30.json",
    "list-prices-claude-sonnet55-round2-2026-10-09.json",
    "list-prices-claude-haiku55-round1-2026-10-08.json",
    "list-prices-gemini-4-argon-round1-2026-10-01.json",
    "list-prices-subscription-gaps-round1-2026-10-08.json",
    "list-prices-minimax-m31-round1-2026-10-19.json",
    "list-prices-kimi-k31-round1-2026-10-27.json",
    "list-prices-gpt-61-terra-round1-2026-10-28.json",
    "list-prices-gemini-4-carbon-round1-2026-10-29.json",
    "list-prices-mistral-large-4-round1-2026-11-04.json",
    "list-prices-deepseek-v41-eco-round1-2026-11-06.json",
    "list-prices-gemini-4-hydrogen-round1-2026-11-13.json",
    "list-prices-claude-fable-52-round1-2026-11-13.json",
    "list-prices-gpt-62-round1-2026-11-18.json",
    "list-prices-gemini-4-neon-round1-2026-11-19.json",
    "list-prices-qwen4-hy4-round1-2026-11-19.json",
    "list-prices-dec2026-round1-2026-12-03.json",
    "list-prices-glm54-minimax-m4-round1-2026-12-05.json",
    "list-prices-gpt-63-round1-2026-12-14.json",
)


# danger-approved: editing existing real-api-pricing pipeline file (manifest-driven SCORE_FILES/LIST_PRICE_FILES registry)
def _load_research_manifest():
    """Load data/research/manifest.json (data-driven registry) with fallback.

    Adding a new AA snapshot or list-price file must never require editing this
    file again: `realplan sync-aa` updates the manifest and compute.py reads it.
    Falls back to the legacy tuples above when the manifest is missing/invalid.
    """
    path = RESEARCH / "manifest.json"
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return None, None
    if not isinstance(data, dict):
        return None, None
    scores = data.get("scoreFiles")
    prices = data.get("listPriceFiles")
    if not isinstance(scores, list) or not scores or not all(isinstance(x, str) for x in scores):
        scores = None
    if not isinstance(prices, list) or not prices or not all(isinstance(x, str) for x in prices):
        prices = None
    return scores, prices


_MANIFEST_SCORE_FILES, _MANIFEST_LIST_PRICE_FILES = _load_research_manifest()
SCORE_FILES = tuple(_MANIFEST_SCORE_FILES or _FALLBACK_SCORE_FILES)
LIST_PRICE_FILES = tuple(_MANIFEST_LIST_PRICE_FILES or _FALLBACK_LIST_PRICE_FILES)


def score_archives():
    return [json.loads((RESEARCH / name).read_text(encoding="utf-8"))
            for name in SCORE_FILES if (RESEARCH / name).exists()]

DISPLAY = {
    "minimax-m3.1-flash-preview": "MiniMax M3.1 Flash Preview",
    "gpt-5.6-sol": "GPT 5.6 Sol", "gpt-5.6-terra": "GPT 5.6 Terra", "gpt-5.6-luna": "GPT 5.6 Luna", "gpt-5.5": "GPT 5.5", "gpt-6-astra": "GPT-6 Astra", "gpt-6-sol": "GPT-6 Sol", "gpt-6-luna": "GPT-6 Luna", "gpt-6.1-sol": "GPT-6.1 Sol", "gpt-6.1-terra": "GPT-6.1 Terra", "gpt-6.2-astra": "GPT-6.2 Astra", "gpt-6.2-sol": "GPT-6.2 Sol", "gpt-6.3-astra": "GPT-6.3 Astra",
    "claude-opus-5": "Claude Opus 5", "claude-opus-5.5": "Claude Opus 5.5", "claude-fable-5": "Claude Fable 5", "claude-fable-5.1": "Claude Fable 5.1", "claude-fable-5.2": "Claude Fable 5.2", "claude-sonnet-5": "Claude Sonnet 5", "claude-opus-4.8": "Claude Opus 4.8", "claude-sonnet-5.5": "Claude Sonnet 5.5", "claude-haiku-5.5": "Claude Haiku 5.5",
    "grok-4.6": "Grok 4.6", "grok-4.7": "Grok 4.7", "grok-4.5": "Grok 4.5", "kimi-k3": "Kimi K3", "kimi-k3.1-pro": "Kimi K3.1 Pro", "kimi-k3.1-pro-highspeed": "Kimi K3.1 Pro HighSpeed", "kimi-k2.7-code": "Kimi K2.7 Code", "kimi-k2.6": "Kimi K2.6", "kimi-k2.5": "Kimi K2.5",
    "glm-5.3": "GLM 5.3", "glm-5.4": "GLM 5.4", "glm-5.3-flash": "GLM 5.3 Flash", "glm-5.3-flashx": "GLM 5.3 FlashX", "glm-5.2": "GLM 5.2", "glm-5.1": "GLM 5.1", "glm-5": "GLM 5",
    "minimax-m3": "MiniMax M3", "minimax-m2.7": "MiniMax M2.7", "minimax-m2.5": "MiniMax M2.5",
    "qwen3.8-max": "Qwen3.8 Max", "qwen3.8-flash": "Qwen3.8 Flash", "qwen3.8-omni-flash": "Qwen3.8 Omni Flash", "qwen3.7-max": "Qwen3.7 Max",
    "qwen3.7-plus": "Qwen3.7 Plus", "qwen3.7-flash": "Qwen3.7 Flash", "qwen3.6-plus": "Qwen3.6 Plus", "qwen3.6-max-preview": "Qwen3.6 Max Preview",
    "deepseek-v4.1-flash": "DeepSeek V4.1 Flash", "deepseek-v4.1-flash-eco": "DeepSeek V4.1 Flash Eco", "deepseek-v4.1-flash-fast": "DeepSeek V4.1 Flash Fast", "deepseek-v4-flash": "DeepSeek V4 Flash", "deepseek-v4-flash-fast": "DeepSeek V4 Flash Fast", "deepseek-v4-pro": "DeepSeek V4 Pro",
    "deepseek-v4-flash-vision-exp": "DeepSeek V4 Flash Vision Exp",
    "gemini-3.1-pro": "Gemini 3.1 Pro", "gemini-3.6-flash": "Gemini 3.6 Flash", "gemini-3.7-flash": "Gemini 3.7 Flash", "gemini-3.8-flash": "Gemini 3.8 Flash", "gemini-4-argon": "Gemini 4 Argon", "gemini-4-carbon": "Gemini 4 Carbon", "gemini-4-hydrogen": "Gemini 4 Hydrogen", "gemini-4-neon": "Gemini 4 Neon",
    "mimo-v2.5": "MiMo V2.5", "mimo-v2.5-pro": "MiMo V2.5 Pro", "mimo-v2.6-pro": "MiMo V2.6 Pro", "mimo-v2.6-flash": "MiMo V2.6 Flash",
    "mimo-v2.6-pro-ultraspeed": "MiMo V2.6 Pro UltraSpeed", "longcat-2.0": "LongCat 2.0", "longcat-2.5": "LongCat 2.5",
    "muse-spark-1.3": "Muse Spark 1.3", "muse-spark-1.3-contributor": "Muse Spark 1.3 Contributor",
    "muse-spark-1.2": "Muse Spark 1.2", "muse-spark-1.2-contributor": "Muse Spark 1.2 Contributor",
    "glm-5.2-fast": "GLM 5.2 Fast", "inkling": "Inkling", "inkling-small": "Inkling Small", "mistral-medium-3.5": "Mistral Medium 3.5", "mistral-large-4": "Mistral Large 4",
    "kimi-k2.7-code-highspeed": "Kimi K2.7 Code HighSpeed", "nemotron-3-ultra": "Nemotron 3 Ultra",
    "qwen3.8-27b": "Qwen3.8 27B", "qwen3.8-max-0902": "Qwen3.8 Max 0902",
    "qwen3.8-27b-dflash-5090": "Qwen3.8 27B (5090 DFlash)", "qwen3.8-27b-hyperqwen-3090": "Qwen3.8 27B (3090 HyperQwen)", "qwen3.8-27b-rtx-pro-6000": "Qwen3.8 27B (RTX Pro 6000)",
    "step-3.5-flash": "Step 3.5 Flash", "step-3.7-flash": "Step 3.7 Flash", "step-5-preview": "Step 5 Preview", "step-5": "Step 5", "jev": "Jev",
    "hy3": "Hy3", "hy4": "Hy4", "hy4-preview": "Hy4 Preview", "hy4-flash": "Hy4 Flash", "qwen4-max": "Qwen4 Max", "minimax-m3.1-flash": "MiniMax M3.1 Flash", "minimax-m4": "MiniMax M4", "muse-wonder": "Muse Wonder", "omen-alpha": "Omen Alpha", "composer-2.5": "Composer 2.5",
    "swe-2": "SWE-2",
}
VENDOR = {
    "gpt": "OpenAI", "claude": "Anthropic", "grok": "SpaceXAI", "kimi": "Kimi", "glm": "Zhipu", "minimax": "MiniMax",
    "qwen": "Alibaba", "deepseek": "DeepSeek", "gemini": "Google", "mimo": "Xiaomi", "hy": "Tencent", "composer": "Cursor",
    "longcat": "Meituan", "muse": "Muse", "omen": "OpenCode", "step": "StepFun", "swe": "Cognition",
    "mistral": "Mistral",
}


def vendor_of(model: str) -> str:
    return next((v for k, v in VENDOR.items() if model.startswith(k)), "other")


def load_scores() -> list[dict]:
    """Keep all configurations in each board's selected snapshot, never mix versions.

    注意：不要在这里展开 *-contributor 别名。别名映射由
    benchmark_configs.alias_for() + candidates() 在「点 → 配置」查找时完成，
    在这里复制 record 会制造幽灵配置、顶翻 verify_benchmark_configs 的
    `len(configs) == len(expected)` 守卫（2026-10-22 实测多出 10 条）。
    """
    archives = [(name, json.loads((RESEARCH / name).read_text(encoding="utf-8")))
                for name in SCORE_FILES]
    return [configuration(record, name) for name, record in current_score_records(archives)]


def current_score_records(archives):
    # Files are explicitly ordered oldest to newest. A complete new board snapshot
    # replaces that board as a whole, including models removed from its coverage.
    # Archives flagged "supplement" only append rows (e.g. vendor self-reports) to the
    # current snapshot and never replace it. A supplement with baseSnapshot applies only
    # while that snapshot is current; one without applies to whichever snapshot was current
    # at its position, so a later full snapshot of the (routed) board supersedes it.
    latest, position = {}, {}
    for index, (name, archive) in enumerate(archives):
        if not archive.get("supplement"):
            for b in archive["boards"]:
                if b["boardId"] in BOARDS:
                    latest[b["boardId"]], position[b["boardId"]] = name, index

    def current(index, name, archive, record):
        if not archive.get("supplement"):
            return latest.get(record["boardId"]) == name
        if "baseSnapshot" in archive:
            return archive["baseSnapshot"] == latest.get(record["boardId"])
        return position.get(routed_board(record), -1) < index

    return [(name, record) for index, (name, archive) in enumerate(archives)
            for record in archive["scores"] if current(index, name, archive, record)]


def load_list_prices(scores: list[dict] | None = None) -> dict[str, dict]:
    out = {}
    for name in LIST_PRICE_FILES:
        for m in json.loads((RESEARCH / name).read_text(encoding="utf-8"))["models"]:
            cached = m["cachedInput"] if m["cachedInput"] is not None else m["input"] * 0.1
            rate = CONVENTIONS["usdPerCny"] if m["currency"] == "CNY" else 1
            # 档内 tokenMix 覆盖：仅按量价已建档但实测/指定负载偏离标准档的模型使用
            # （如 minimax-m3.1-flash-preview 按指示固定 96% 缓存）；缺省走 STANDARD_MIX。
            mix = m.get("tokenMix") or STANDARD_MIX
            out[m["model"]] = dict(
                cached=cached, input=m["input"], output=m["output"], currency=m["currency"],
                blended_usd=(mix["cache"] * cached + mix["input"] * m["input"] + mix["output"] * m["output"]) / rate,
            )
    if scores:
        for s in scores:
            # curated AA 行的键是 boardId（个别历史 supplement 行写 board）；两者兼容。
            # 兜底只在模型尚无 list-prices 档时生效（m not in out）：建档优先，兜底补缺。
            if (s.get("boardId") or s.get("board")) == "aa_intelligence_index":
                m = s["model"]
                raw = s.get("raw_record", {})
                sec = raw.get("secondary", {})
                inp = sec.get("price1mInputTokens") or raw.get("price1mInputTokens")
                out_p = sec.get("price1mOutputTokens") or raw.get("price1mOutputTokens")
                cache = sec.get("cacheHitPrice") or raw.get("cacheHitPrice")
                if inp is not None and out_p is not None and m not in out:
                    cached = cache if cache is not None else inp * 0.1
                    blended = STANDARD_MIX["cache"] * cached + STANDARD_MIX["input"] * inp + STANDARD_MIX["output"] * out_p
                    out[m] = dict(cached=cached, input=inp, output=out_p, currency="USD", blended_usd=blended)

    for m, usage, c_read, inp, out_p, *rest in OPENCODE_GO_MODELS:
        if m not in out:
            blended = STANDARD_MIX["cache"] * c_read + STANDARD_MIX["input"] * inp + STANDARD_MIX["output"] * out_p
            out[m] = dict(cached=c_read, input=inp, output=out_p, currency="USD", blended_usd=blended)

    for m, allowance, c_read, inp, out_p, *rest in COMMAND_CODE_GOAT_MODELS:
        if m not in out:
            blended = STANDARD_MIX["cache"] * c_read + STANDARD_MIX["input"] * inp + STANDARD_MIX["output"] * out_p
            out[m] = dict(cached=c_read, input=inp, output=out_p, currency="USD", blended_usd=blended)

    for alias, target in [("muse-spark-1.3-contributor", "muse-spark-1.3"), ("muse-spark-1.2-contributor", "muse-spark-1.2")]:
        if target in out and alias not in out:
            out[alias] = out[target]

    return out


# 配置级 AA 标价 vs 项目档价的**分歧报告**阈值（2026-10-08 修正为 informational）：
# 比值在 [0.5, 2.0] 内视为一致（consistent）；超出只标 data_quality_suspect，提示人工
# 核实项目档价，**绝不改分母**——换分母会篡改 token 数（见 audit_price_divergence）。
# 实测分歧：muse-spark-1.3/1.2-contributor 36.7x、hy3 3.4x、mimo-v2.5-pro 0.08x、
# gemini-3.6-flash 1.66x（后者落在区间内）。
PRICE_DIVERGENCE_MIN = 0.5
PRICE_DIVERGENCE_MAX = 2.0


def audit_price_divergence(scores: list[dict], curated: dict[str, dict]) -> list[dict]:
    """配置级 AA 标价 vs 项目档价的**分歧报告**（informational，不改任何数据）。

    2026-10-08 裁定修正（推翻 task-20 的「超阈值回退」）：前端的每任务成本是
    `cost × real ÷ list`（web/src/domain.ts:212-217），其中 `cost ÷ list` 是「该 AA
    任务消耗的 token 数」——AA 的 cost 是用它自己那行的三段价算出来的，所以 `list`
    必须是 `benchmark_list_price`（AA 价）。把分母换成项目档价等于篡改 token 数：
    MiMo V2.5 Pro 实测被低估 12.5×（0.0361 → 0.00289），并因此挤进成本前沿。

    因此本函数只做报告：比值超 [PRICE_DIVERGENCE_MIN, PRICE_DIVERGENCE_MAX] 的配置标
    `data_quality_suspect`——那说明**项目档价可能是错的**（来源/版本/时效问题，例如
    mimo-v2.5-pro 的 0.234 反推约 $5.4/$10.9 每 M，像是别的变体或陈旧价），走人工核实，
    绝不改分母。没有项目档价的标 `no_curated_baseline`（保留 AA 价）。
    """
    audit = []
    for s in scores:
        price = s.get("benchmark_list_price")
        if price is None:
            continue
        model = s.get("model")
        baseline = curated.get(model)
        base = baseline["blended_usd"] if baseline else None
        entry = dict(
            configuration_id=s["configuration_id"], board=s["board"], model=model,
            variant=s["variant"], benchmark_list_price=price,
            curated_list_blended=round(base, 6) if base else None,
            ratio=None, status="consistent",
        )
        if not base or base <= 0:
            entry["status"] = "no_curated_baseline"
        else:
            ratio = price / base
            entry["ratio"] = round(ratio, 4)
            if not (PRICE_DIVERGENCE_MIN <= ratio <= PRICE_DIVERGENCE_MAX):
                entry["status"] = "data_quality_suspect"
        audit.append(entry)
    return audit


# danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
def _with_measured_speed(fields, option, override):
    """Apply a point-level console-measured speed override without mutating shared configurations."""
    if not override or option is None:
        return fields
    detail = option.get("speed_detail") or {}
    tokens = detail.get("tokens_per_task")
    tps = round(float(override["tps"]), 1)
    ttft = float(override["ttft_seconds"])
    out = dict(fields)
    out["output_speed_tps"] = tps
    generation = tokens / tps if isinstance(tokens, (int, float)) else None
    task_time = round(ttft + generation, 2) if generation is not None else None
    if task_time is not None:
        out["response_time_seconds"] = task_time
    kind = override.get("kind", "measured")
    source = "maintainer_measured" if kind == "measured" else "community_estimate"
    out["speed_source"] = source
    speed_detail = {
        "source": source,
        "collected_at": override.get("measured_at"),
        "evidence": override.get("evidence"),
        "screenshot": override.get("screenshot"),
        "p50_tps": tps,
        "p50_latency_ms": round(ttft * 1000, 1),
        "ttft_s": ttft,
        "tokens_per_task": tokens,
        "tokens_source": detail.get("tokens_source"),
        "reasoning_tokens": detail.get("reasoning_tokens"),
        "answer_tokens": detail.get("answer_tokens"),
        "generation_s": round(generation, 2) if generation is not None else None,
        "task_time_s": task_time,
        "timed_requests": override.get("timed_requests"),
        "requests": override.get("requests"),
        "tokens": override.get("tokens"),
        "tokens_label": override.get("tokens_label"),
        "cost_usd": override.get("cost_usd"),
        "cache_hit_rate_pct": override.get("cache_hit_rate_pct"),
        "share_pct": override.get("share_pct"),
        "baseline_openrouter": {
            "p50_tps": detail.get("p50_tps"),
            "p50_latency_ms": detail.get("p50_latency_ms"),
            "task_time_s": detail.get("task_time_s"),
            "or_provider": detail.get("or_provider"),
        } if detail else None,
    }
    if kind != "measured":
        speed_detail["tps_range"] = override.get("tps_range")
        speed_detail["ttft_basis"] = override.get("ttft_basis")
        speed_detail["community_evidence"] = override.get("community_evidence")
    out["speed_detail"] = speed_detail
    return out


def main() -> None:
    scores = load_scores()
    list_prices = load_list_prices(scores)
    # 项目维护的档价（不含 AA 兜底），只用于配置级 AA 价的分歧判定。
    curated_prices = load_list_prices()
    price_audit = audit_price_divergence(scores, curated_prices)
    boards_meta = {b["boardId"]: b for archive in score_archives() if not archive.get("supplement") for b in archive["boards"]}
    # supplement 档案可以声明新榜（如 aa_terminal_bench_4）的元数据；已存在榜仍以快照档为准。
    for archive in score_archives():
        if archive.get("supplement"):
            for b in archive["boards"]:
                boards_meta.setdefault(b["boardId"], b)

    # danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
    points, configuration_points = [], []
    cross_model: list[dict] = []
    speed_overrides = measured_speed_overrides()
    with (DATA / "adopted.csv").open(encoding="utf-8-sig") as f:
        for r in csv.DictReader(f):
            model = r["served_model"]
            real = float(r["real_usd_per_mtok"])
            lp = list_prices.get(model)
            lb = lp["blended_usd"] if lp else None
            plan_en = r.get("plan_name_en") or None
            gen = r.get("plan_gen") or ""
            gen_tag = f" ({gen})" if gen else ""
            p = dict(
                id=f"{r['plan_id']}::{model}", plan=r["plan_name"], plan_en=plan_en, billing=r["billing"], model=model,
                model_display=DISPLAY.get(model, model) + gen_tag, plan_gen=gen, vendor=vendor_of(model),
                local_price=f"¥{r['price']}" if plan_en and r["currency"] == "CNY" else None,
                label=r["plan_name"] if r["billing"] == "metered" else f"{DISPLAY.get(model, model)}{gen_tag} · {r['plan_name']}",
                workload=r.get("workload") or "",
                list_price={k: lp[k] for k in ("cached", "input", "output", "currency")} if lp else None,
                price_usd=float(r["price_usd"]) if r["price_usd"] else None,
                monthly_yi=float(r["monthly_yi"]) if r["monthly_yi"] else None,
                real_usd_per_mtok=real, list_blended_usd_per_mtok=round(lb, 4) if lb else None,
                d=round(real / lb, 4) if lb else None, confidence=r["confidence"], tier=r["chart_tier"], source=r["source"], note=r["decision_note"],
                unmetered=r.get("unmetered") == "true", promo_until=r.get("promo_until") or None,
                data_date=r.get("data_date") or None, data_date_kind=r.get("data_date_kind") or None,
                data_date_from=r.get("data_date_from") or None,
            )
            # danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
            override = speed_overrides.get(p["id"])
            for b in BOARDS:
                # 渠道别名按榜启用（见 benchmark_configs.ALIAS_BOARDS）；未启用榜 alias 为 None。
                alias = alias_for(model, b)
                options = candidates(r, scores, b)
                # Explicit optional summary projection; full configuration rows are also published.
                selected = max(options, key=lambda s: s["score"], default=None)
                p[f"{b}__selection"] = "highest_archived_reference" if selected else None
                p[f"{b}__configuration_count"] = len(options)
                selected_fields = _with_measured_speed(score_fields(selected, model), selected, override)
                for field, value in selected_fields.items():
                    if field in ("speed_source", "speed_detail"):
                        continue  # point summary keeps its existing flat schema; mappings carry the override detail
                    p[f"{b}__{field}"] = value
                # 跨模型价差报告（informational）：点的 model 与选中配置的 model 不同时，
                # 配置的 AA 价来自另一个模型的价目（如 muse-spark-1.3 的 $1.25/$4.25 vs
                # *-contributor 的 $0.10/$0.20）。**不改分母**——前端的 `cost ÷ list` 是
                # AA 任务的 token 数，换分母即篡改（见 audit_price_divergence 的修正说明）。
                # 比值超界只标 data_quality_suspect，提示人工核实两侧价目。
                if selected is not None and selected.get("model") != model:
                    bench = p.get(f"{b}__benchmark_list_price")
                    if isinstance(bench, (int, float)) and bench > 0 and lb and lb > 0:
                        ratio = bench / lb
                        cross_model.append(dict(
                            point=p["id"], board=b, point_model=model,
                            configuration_model=selected.get("model"),
                            benchmark_list_price=bench, point_list_blended=round(lb, 6),
                            ratio=round(ratio, 4),
                            status=("data_quality_suspect"
                                    if not (PRICE_DIVERGENCE_MIN <= ratio <= PRICE_DIVERGENCE_MAX)
                                    else "consistent"),
                        ))
                for option in options:
                    # danger-approved: editing existing real-api-pricing pipeline file (maintainer telemetry speed override)
                    option_fields = _with_measured_speed(score_fields(option, model), option, override)
                    configuration_points.append(dict(point_id=p["id"], board=b, **option_fields))
            points.append(p)

    OUT.mkdir(exist_ok=True)
    (OUT / "benchmark-configurations.json").write_text(json.dumps(scores, ensure_ascii=False, indent=2), encoding="utf-8")
    (OUT / "benchmark-points.json").write_text(json.dumps(configuration_points, ensure_ascii=False, indent=2), encoding="utf-8")
    for name, records in (("benchmark-configurations", scores), ("benchmark-points", configuration_points)):
        with (OUT / (name + ".csv")).open("w", encoding="utf-8-sig", newline="") as f:
            fields = [k for k in records[0] if k not in ("raw_record", "speed_detail")]
            writer = csv.DictWriter(f, fieldnames=fields, extrasaction="ignore")
            writer.writeheader()
            writer.writerows(records)
    with (OUT / "points.csv").open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(points[0].keys()))
        w.writeheader()
        w.writerows(points)
    (OUT / "points.json").write_text(json.dumps(dict(
        generatedAt=CONVENTIONS["updatedAt"], mix={k: round(v, 4) for k, v in STANDARD_MIX.items() if isinstance(v, (int, float))},
        boards={b: dict(name=boards_meta[b]["name"].replace("🏆 ", ""), metric=boards_meta[b]["metric"], url=boards_meta[b]["url"], snapshot=boards_meta[b]["snapshotDate"]) for b in BOARDS},
        points=points,
    ), ensure_ascii=False, indent=1), encoding="utf-8")

    reverted_ids = {a["configuration_id"] for a in price_audit if a["status"] == "reverted"}
    affected: dict[str, list[str]] = {}
    for p in points:
        for b in BOARDS:
            cid = p.get(f"{b}__configuration_id")
            if cid in reverted_ids:
                affected.setdefault(cid, []).append(f"{p['id']} [{b}]")
    for entry in price_audit:
        entry["affected_point_board_cells"] = len(affected.get(entry["configuration_id"], []))
    divergence_counts = {status: sum(1 for a in price_audit if a["status"] == status)
                         for status in ("consistent", "data_quality_suspect", "no_curated_baseline")}
    divergence_counts["cross_model_suspect"] = sum(
        1 for c in cross_model if c["status"] == "data_quality_suspect")
    (OUT / "list-price-divergence.json").write_text(json.dumps(dict(
        generatedAt=CONVENTIONS["updatedAt"],
        rule=dict(
            min=PRICE_DIVERGENCE_MIN, max=PRICE_DIVERGENCE_MAX,
            description=("informational（2026-10-08 修正）：前端每任务成本 = cost × real ÷ list，"
                         "cost ÷ list 是 AA 任务的 token 数，list 必须是 AA 价（benchmark_list_price），"
                         "换分母即篡改 token 数。比值在 [min, max] 内标 consistent；超界标 "
                         "data_quality_suspect（提示**项目档价可能错**，人工核实，不改数据）；"
                         "无项目档价标 no_curated_baseline（保留 AA 价）。"),
        ),
        counts=divergence_counts,
        suspect_models=sorted({a["model"] for a in price_audit if a["status"] == "data_quality_suspect"}),
        cross_model_cells=cross_model,
        configurations=price_audit,
    ), ensure_ascii=False, indent=1), encoding="utf-8")

    unscored = {b: sorted({p["label"] for p in points if p[f"{b}__score"] is None}) for b in BOARDS}
    print(f"{len(points)} points -> {OUT}")
    print(f"  price divergence (informational): {divergence_counts}, suspect models: "
          f"{sorted({a['model'] for a in price_audit if a['status'] == 'data_quality_suspect'})}")
    print(f"  cross-model cells: {len(cross_model)} checked, "
          f"{divergence_counts['cross_model_suspect']} flagged data_quality_suspect (report only)")
    for b in BOARDS:
        print(f"  {b}: {sum(p[f'{b}__score'] is not None for p in points)} scored, unscored: {unscored[b]}")


if __name__ == "__main__":
    main()
