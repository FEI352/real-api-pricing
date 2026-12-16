"""Verify selected AA records against the separately preserved public raw payload."""
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from compute import SCORE_FILES, current_score_records

archives = [(name, json.loads((ROOT / "data/research" / name).read_text(encoding="utf-8")))
            for name in SCORE_FILES]
raw_archives = {name: archive for name, archive in archives if "rawRecords" in archive}
count = 0
for name, row in current_score_records(archives):
    if name not in raw_archives:
        continue
    # 只交叉核对"声明自己是 AA 公开榜镜像"的行。本地机型实测档（hyperqwen 的
    # 三条 RTX 5090 / RTX PRO 6000 / 24GB 行）用 AA 形状的自建载荷记录本机
    # 跑分，source 指上游仓库，标签与价格都是自述，不适用 AA 榜的镜像校验。
    if not row["source"].startswith("https://artificialanalysis.ai/"):
        continue
    secondary = row["secondary"]
    raw = raw_archives[name]["rawRecords"]["aa_intelligence_index" if row["boardId"] == "aa_terminal_bench_4" else row["boardId"]]
    if row["boardId"] == "aa_terminal_bench_4":
        source = next(r for r in raw if r["slug"] == secondary["slug"])
        # danger-approved: editing existing real-api-pricing pipeline file (AA v5.0.2 TB4.1 cross-check)
        sc = source.get("scores") or {}
        tb_val = sc.get("terminalbench-4-1")
        if tb_val is None:
            tb_val = source.get("terminalBench40")
        if tb_val is None:
            tb_val = sc.get("terminalbench-4-0")
        expected = tb_val * 100
        assert secondary["agentHarness"] == "Artificial Analysis"
        assert row["variantLabel"] == "Artificial Analysis - " + (source.get("shortName") or source["name"])
    elif row["boardId"] == "aa_intelligence_index":
        source = next(r for r in raw if r["slug"] == secondary["slug"])
        expected = source["intelligenceIndex"]
        # 2026-11-04：部分模型（mistral-large-4）的 AA 载荷不携带该标记位，
        # 缺失即视为未声明，用 .get() 兜底而不是让守卫 KeyError 崩掉。
        assert secondary["intelligenceIndexIsEstimated"] == source.get("intelligenceIndexIsEstimated")
        assert row["variantLabel"] == (source.get("shortName") or source["name"])
    else:
        source = next(r for r in raw if r["id"] == secondary["hostConfigId"])
        expected = source["indexScore"] * 100
        assert secondary["agentHarness"] == source["agentName"]
        assert row["variantLabel"] == source["displayLabel"]
    assert abs(row["score"] - expected) <= 0.000051, (row, expected)
    assert row["checkedAt"] == raw_archives[name]["collectedAt"]
    assert row["source"].startswith("https://artificialanalysis.ai/")
    count += 1
assert count, "No current AA raw snapshot checked"
print(f"PASS: {count} AA configurations match raw scores, variants, harnesses and estimate flags")
