# danger-approved: editing existing real-api-pricing pipeline file (de-brittle AA payload guard into structural invariants; removes volatile EXPECTED_HAIKU_RANK pin)
"""守卫最新 AA 快照的原始载荷字段完整性（静默退化守卫）。

背景：`data/research/scores-aa-round5-2026-10-01.json` 的 `rawRecords` 被抽取器
裁过字段，`medianEndToEndResponseTimeSeconds` 整列消失（实测 0/679 行），前端
「任务用时」轴因此静默退化（正常快照 328~351 行有值），没有任何步骤报错。
本脚本按 `compute.py` 的 `SCORE_FILES` 顺序 + `supplement` 语义定位「最新非
supplement 且声明 aa_intelligence_index 的档案」，对它断言结构性不变量：

1. 必需的三个 AA 榜（智力/TB4/Coding Agent）都在 boards 中声明；
2. `rawRecords.aa_intelligence_index` 行数 >= MIN_RAW_ROWS；
3. 其中带数值响应时/输出速度字段的行数 >= MIN_TIMED_ROWS；
4. `scores` 里 aa_intelligence_index 行的 `score` 为有限正数且 == `round(raw.intelligenceIndex, 4)`；
5. 每条 score 的 `variantLabel` 来自该 slug 原始行的 `shortName` / `name`；
6. 存在 `configurationRank` 时必须为正整数且落在原始载荷排序的并列允许区间内
   （不再硬编码任何单点名次；AA 发布新模型时不会误红）。

只读：不修改任何数据。失败时逐条打印实际值 vs 期望值，并以非 0 退出。
"""
import json
import math
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts"))
from compute import SCORE_FILES

BOARD = "aa_intelligence_index"
REQUIRED_BOARDS = ("aa_intelligence_index", "aa_terminal_bench_4", "aa_coding_agent_index")
# 阈值理由：完整载荷快照在 2026-10-20 AA 官方清理 430+ deprecated 模型后收缩至 273 行，故设 250 留余量。
MIN_RAW_ROWS = 250
# 阈值理由：带端到端响应时的行数在清理 deprecated 模型后有效行数为 167（覆盖率 61.2%）；150 既挡住整列消失，也容忍小幅收缩。
MIN_TIMED_ROWS = 150
SCORE_TOLERANCE = 1e-9     # score 是 round(raw, 4) 的精确副本，只留浮点比较余量

failures = []


def check(ok, label, detail=""):
    if ok:
        return True
    failures.append(f"{label}: {detail}")
    print(f"FAIL {label}: {detail}")
    return False


def is_num(v):
    return isinstance(v, (int, float)) and not isinstance(v, bool)


archives = []
for name in SCORE_FILES:
    path = ROOT / "data" / "research" / name
    if path.exists():
        archives.append((name, json.loads(path.read_text(encoding="utf-8"))))

# compute.current_score_records：只有非 supplement 档案能整体替换某个榜的快照，
# 因此「最新」= 顺序上最后一个非 supplement 且声明该榜的档案。
latest = None
for name, archive in archives:
    if archive.get("supplement"):
        continue
    if any(b.get("boardId") == BOARD for b in archive.get("boards", [])):
        latest = (name, archive)

if latest is None:
    print(f"FAIL no non-supplement archive declares {BOARD}")
    sys.exit(1)

name, archive = latest
print(f"newest {BOARD} snapshot: {name} (collectedAt={archive.get('collectedAt')})")

board_ids = {b.get("boardId") for b in archive.get("boards", [])}
for required in REQUIRED_BOARDS:
    check(required in board_ids, f"archive declares required board {required}",
          f"actual boards {sorted(x for x in board_ids if x)}")

raw = (archive.get("rawRecords") or {}).get(BOARD)
if raw is None:
    print(f"FAIL {name}: rawRecords.{BOARD} missing entirely - payload was trimmed")
    sys.exit(1)

check(len(raw) >= MIN_RAW_ROWS, f"rawRecords.{BOARD} rows >= {MIN_RAW_ROWS}",
      f"actual {len(raw)}")

# 2026-11-05 起 AA 上游将旧版 medianEndToEndResponseTimeSeconds / medianOutputTokensPerSecond
# 迁移至 intelligenceIndexTimePerTask 与 outputSpeed。兼容两代字段。
timed = [r for r in raw if is_num(r.get("medianEndToEndResponseTimeSeconds"))
         or is_num(r.get("outputSpeed")) or is_num(r.get("intelligenceIndexTimePerTask"))]
check(len(timed) >= MIN_TIMED_ROWS,
      f"rows with numeric response time or outputSpeed >= {MIN_TIMED_ROWS}",
      f"actual {len(timed)}/{len(raw)} - the task-time axis silently degrades to "
      f"{len(timed)} configurations")

rows = [s for s in archive.get("scores", []) if s.get("boardId") == BOARD]
check(bool(rows), f"scores declares {BOARD} rows", f"actual {len(rows)}")

# danger-approved: editing existing real-api-pricing pipeline file (rank ordering excludes recovered deprecated rows without rank)
ranked_values = [r["intelligenceIndex"] for r in raw
                 if is_num(r.get("intelligenceIndex")) and not r.get("recovered")]
by_slug = {r.get("slug"): r for r in raw}
missing, bad_round, bad_label, bad_score, bad_rank = [], [], [], [], []
ranked_rows = 0
for s in rows:
    secondary = s.get("secondary") or {}
    slug = secondary.get("slug")
    source = by_slug.get(slug)
    if source is None:
        missing.append(slug or "<no slug>")
        continue
    raw_index = source.get("intelligenceIndex")
    if not is_num(raw_index):
        bad_round.append((slug, s.get("score"), f"raw intelligenceIndex={raw_index!r}"))
    else:
        expected = round(raw_index, 4)
        if not is_num(s.get("score")) or abs(s["score"] - expected) > SCORE_TOLERANCE:
            bad_round.append((slug, s.get("score"), expected))
        rank = secondary.get("configurationRank")
        if rank is not None:
            if not isinstance(rank, int) or isinstance(rank, bool) or rank < 1:
                bad_rank.append((slug, rank, "not a positive integer"))
            else:
                ranked_rows += 1
                higher = sum(1 for v in ranked_values if v > raw_index)
                at_least = sum(1 for v in ranked_values if v >= raw_index)
                if not (higher + 1 <= rank <= at_least):
                    bad_rank.append((slug, rank, f"expected {higher + 1}..{at_least} for raw index {raw_index}"))
    if s.get("variantLabel") not in (source.get("shortName"), source.get("name")):
        bad_label.append((slug, s.get("variantLabel"), source.get("shortName"), source.get("name")))
    score = s.get("score")
    if not is_num(score) or not math.isfinite(score) or score <= 0 or score > 1000:
        bad_score.append((slug, score))

check(not missing, f"every {BOARD} score slug resolves to a rawRecords row",
      f"{len(missing)} missing, e.g. {missing[:3]}")
check(not bad_round, "score == round(raw.intelligenceIndex, 4)",
      f"{len(bad_round)} mismatched, e.g. {bad_round[:3]}")
check(not bad_label, "variantLabel == raw shortName or name",
      f"{len(bad_label)} mismatched, e.g. {bad_label[:3]}")
check(not bad_score, "all aa_intelligence_index scores are finite and > 0",
      f"{len(bad_score)} bad, e.g. {bad_score[:3]}")
check(not bad_rank, "configurationRank is a positive integer consistent with raw ordering",
      f"{len(bad_rank)} bad, e.g. {bad_rank[:3]}")
check(ranked_rows > 0, "at least one score row carries a configurationRank", f"actual {ranked_rows}")

if failures:
    print(f"FAILED: {len(failures)} assertion(s) on {name}")
    sys.exit(1)

print(f"PASS: {name} keeps {len(raw)} raw rows ({len(timed)} with end-to-end response time), "
      f"{len(rows)} scores are 4-decimal raw copies with raw labels, "
      f"{ranked_rows} configurationRank values satisfy structural bounds")
