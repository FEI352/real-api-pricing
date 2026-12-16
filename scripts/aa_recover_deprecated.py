#!/usr/bin/env python3
"""aa_recover_deprecated.py

AA 的 /leaderboards/models 只收录「有公开 API 的模型」，会把 deprecated 模型剔除；
但模型详情页 /models/<slug> 仍然保留 Intelligence 分数。

后果（2026-10-22 血证）：muse-spark-1.3 被判「下线」→ 退出帕累托前沿 → 释放包络
→ 两个模型被误报为「新进前沿」→ 发出错误的变更邮件。

本脚本在快照构建之后跑：对比 prior 与新版快照的 slug 集合，对「上一版有、这一版没有」
的模型逐个探测详情页；200 则从详情页 RSC 载荷取回 Intelligence 分数，作为 supplement
写进新快照的 scores，并在 rawRecords 里补一条最小记录。

用法：
    python scripts/aa_recover_deprecated.py \
        --snapshot data/research/scores-aa-round6-2026-10-22.json \
        --prior data/research/scores-aa-round6-2026-10-21.json \
        [--dry-run] [--quiet]

退出码：0 正常（无论补回几条）/ 1 快照不可读 / 2 网络全失败（需人工介入）
"""
from __future__ import annotations

import argparse
import json
import re
import sys
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MODEL_URL = "https://artificialanalysis.ai/models/{slug}"
UA = ("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 "
      "(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
RSC_RE = re.compile(r'self\.__next_f\.push\(\[1,"((?:[^"\\]|\\.)*)"\]\)')
INDEX_RE = re.compile(r'"intelligenceIndex"\s*:\s*([0-9.]+)')


def fetch(url: str, timeout: int = 45) -> tuple[int, str]:
    req = urllib.request.Request(url, headers={"User-Agent": UA})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status, r.read().decode("utf-8", errors="replace")
    except urllib.error.HTTPError as e:
        return e.code, ""
    except Exception as e:  # noqa: BLE001
        print(f"  ! fetch failed {url}: {e}", file=sys.stderr)
        return 0, ""


def rsc_join(html: str) -> str:
    chunks = RSC_RE.findall(html)
    out = []
    for c in chunks:
        try:
            out.append(c.encode().decode("unicode_escape"))
        except Exception:  # noqa: BLE001
            out.append(c)
    return "".join(out)


RELEASE_RE = re.compile(r'"releaseName":"([^"]+)"')
VARIANT_RE = re.compile(r'"selected":\{"label":"([^"]+)"')



def extract_cost_and_prices(html: str, slug: str = "") -> dict:
    """从 AA 模型详情页 RSC 载荷精准提取 costPerTaskUsd 与三段官方价（避免 deprecated 恢复后退化到 MEDIAN 兜底）。"""
    joined = rsc_join(html)
    out = {}
    search_wins = []
    if slug:
        for m in re.finditer(rf'"slug":"{re.escape(slug)}"', joined):
            win = joined[max(0, m.start() - 50):m.start() + 3500]
            if "intelligenceIndexCostPerTask" in win or "price1mInputTokens" in win:
                search_wins.append(win)
    idx = joined.find('"currentModel":')
    if idx != -1:
        search_wins.append(joined[idx:idx + 3500])
    for win in search_wins:
        if "costPerTaskUsd" not in out:
            m_c = re.search(r'"intelligenceIndexCostPerTask":\{"cost":\{"total":([0-9.]+)', win)
            if m_c:
                out["costPerTaskUsd"] = round(float(m_c.group(1)), 4)
        for k in ("price1mInputTokens", "price1mOutputTokens", "cacheHitPrice"):
            if k not in out:
                m_p = re.search(rf'"{k}":([0-9.]+)', win)
                if m_p:
                    out[k] = float(m_p.group(1))
        if "costPerTaskUsd" in out and "price1mInputTokens" in out and "price1mOutputTokens" in out:
            break
    return out


def extract_meta(html: str, slug: str = "") -> tuple[float | None, str | None, str | None]:
    """返回 (分数, releaseName, 当前 variant label)。"""
    joined = rsc_join(html)
    # 必须从 currentModel 严格提取目标模型的 intelligenceIndex，严禁盲目正则抓取页面全局榜单
    score = None
    idx = joined.find('"currentModel":')
    if idx != -1:
        sub = joined[idx + len('"currentModel":'):idx + 2500]
        m_score = re.search(r'"intelligenceIndex"\s*:\s*([0-9.]+)', sub)
        if m_score:
            score = float(m_score.group(1))
    rel = RELEASE_RE.search(joined)
    var = VARIANT_RE.search(joined)
    rel_name = rel.group(1) if rel else None
    var_label = var.group(1) if var else None

    if score is None:
        # 兼容 AA 2026-11-15 重构：从模型对象数组中按 slug 或 suffix/effort 精准匹配
        candidates = []
        for m in re.finditer(r'\{"[^"]*name":', joined):
            try:
                obj, _ = json.JSONDecoder().raw_decode(joined[m.start():])
            except Exception:
                continue
            if isinstance(obj, dict) and "intelligenceIndex" in obj and obj.get("intelligenceIndex") is not None:
                candidates.append(obj)

        if candidates:
            effort = None
            # danger-approved: editing existing real-api-pricing pipeline file (fix -non-reasoning recovery match)
            for ef in ["non-reasoning", "xhigh", "high", "medium", "low", "max"]:
                if slug.endswith(f"-{ef}"):
                    effort = ef
                    break

            matched_obj = None
            if effort:
                for c in candidates:
                    cname = c.get("name", "").lower()
                    if f"({effort}" in cname:
                        matched_obj = c
                        break
            else:
                for c in candidates:
                    cname = c.get("name", "").lower()
                    if "(max" in cname or "default" in cname:
                        matched_obj = c
                        break
                if not matched_obj:
                    no_paren = [c for c in candidates if "(" not in c.get("name", "")]
                    if len(no_paren) == 1:
                        matched_obj = no_paren[0]
                if not matched_obj and len(candidates) == 1:
                    matched_obj = candidates[0]

            if matched_obj:
                score = float(matched_obj["intelligenceIndex"])
                cname = matched_obj.get("name", "")
                m_var = re.search(r"\(([^,)]+)", cname)
                if m_var:
                    var_label = m_var.group(1).strip().lower()
                    rel_name = re.sub(r"\s*\(.*$", "", cname).strip()
                else:
                    rel_name = cname

    return score, rel_name, var_label


def model_slugs(archive: dict) -> set[str]:
    raw = (archive.get("rawRecords") or {}).get("aa_intelligence_index") or []
    out = set()
    for r in raw:
        s = r.get("slug")
        if s:
            out.add(s)
    for sc in archive.get("scores") or []:
        s = (sc.get("secondary") or {}).get("slug")
        if s:
            out.add(s)
    return out


def slug_to_model_id(slug: str) -> str:
    """muse-spark-1-3 → muse-spark-1.3（项目 id 用点号）。

    🔴 只替换**最后一组** `-<数字>-<数字>`（版本号段），不能全局替换：
    全局 `re.sub(r"-(?=\\d)", ".")` 会把 muse-spark-1-3 变成 muse-spark.1.3，
    匹配不上任何套餐点，补回的分数等于白补（2026-10-22 实测踩中）。
    """
    m = re.match(r"^(.*?)-(\d+)-(\d+)(.*)$", slug)
    if m:
        return f"{m.group(1)}-{m.group(2)}.{m.group(3)}{m.group(4)}"
    return slug


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__,
                                 formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--snapshot", required=True, help="刚构建的新快照路径")
    ap.add_argument("--prior", required=True, help="被替换的上一版快照路径")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--quiet", action="store_true")
    args = ap.parse_args()

    snap_p = Path(args.snapshot)
    if not snap_p.is_file() and (ROOT / "data" / "research" / args.snapshot).is_file():
        snap_p = ROOT / "data" / "research" / args.snapshot
    prior_p = Path(args.prior)
    if not prior_p.is_file() and (ROOT / "data" / "research" / args.prior).is_file():
        prior_p = ROOT / "data" / "research" / args.prior
    if not snap_p.is_file():
        print(f"ERROR: 读不到新快照 {snap_p}", file=sys.stderr)
        return 1
    if not prior_p.is_file():
        print(f"WARN: 读不到 prior {prior_p}，跳过恢复", file=sys.stderr)
        return 0

    snap = json.loads(snap_p.read_text(encoding="utf-8"))
    prior = json.loads(prior_p.read_text(encoding="utf-8"))

    now_slugs = model_slugs(snap)
    old_slugs = model_slugs(prior)
    vanished = sorted(old_slugs - now_slugs)

    if not vanished:
        if not args.quiet:
            print("recover: prior 与新版 slug 集合一致，无需恢复", file=sys.stderr)
        return 0

    print(f"recover: 上一版有、本版消失的 slug {len(vanished)} 个：", file=sys.stderr)
    for s in vanished:
        print(f"  - {s}", file=sys.stderr)

    recovered, dead, failed = [], [], []
    for slug in vanished:
        status, html = fetch(MODEL_URL.format(slug=slug))
        if status == 0:
            failed.append(slug)
            continue
        if status != 200:
            dead.append((slug, status))
            print(f"  × {slug}: HTTP {status} → 判定真下线", file=sys.stderr)
            continue
        score, release, variant = extract_meta(html, slug=slug)
        if score is None:
            dead.append((slug, "200-but-no-index"))
            print(f"  ? {slug}: 详情页 200 但解不出 intelligenceIndex", file=sys.stderr)
            continue
        cp_meta = extract_cost_and_prices(html, slug=slug)
        recovered.append((slug, round(score, 4), release, variant, cp_meta))
        label = f"{release} ({variant})" if release and variant else slug
        print(f"  ✓ {slug}: HTTP 200, Intelligence = {score}  [{label}]", file=sys.stderr)

    if failed and not recovered:
        print("ERROR: 全部探测失败，网络或 AA 结构可能变化，需人工介入", file=sys.stderr)
        return 2

    if not recovered:
        print("recover: 消失的模型均确认下线或无分，无需补录", file=sys.stderr)
        return 0

    if args.dry_run:
        print(f"[dry-run] 将补回 {len(recovered)} 条：{[r[0] for r in recovered]}",
              file=sys.stderr)
        return 0

    # 写入新快照：scores + rawRecords
    snap.setdefault("scores", [])
    raw = (snap.setdefault("rawRecords", {})
               .setdefault("aa_intelligence_index", []))
    # 按 (board, slug) 去重（多 effort 变体共用同一个 model，不能按 (board, model) 误杀）。
    existing_keys = {
        (s.get("boardId"), (s.get("secondary") or {}).get("slug") or s.get("model"))
        for s in snap["scores"]
    }
    raw_slugs = {r.get("slug") for r in raw if r.get("slug")}

    prior_int_by_slug = {
        (s.get("secondary") or {}).get("slug"): s
        for s in (prior.get("scores") or [])
        if s.get("boardId") == "aa_intelligence_index" and (s.get("secondary") or {}).get("slug")
    }
    prior_tb4_by_slug = {
        (s.get("secondary") or {}).get("slug"): s
        for s in (prior.get("scores") or [])
        if s.get("boardId") == "aa_terminal_bench_4" and (s.get("secondary") or {}).get("slug")
    }
    prior_raw_by_slug = {
        r.get("slug"): r
        for r in ((prior.get("rawRecords") or {}).get("aa_intelligence_index") or [])
        if r.get("slug")
    }
    checked_at = snap.get("collectedAt") or __import__("datetime").datetime.now().strftime("%Y-%m-%d")

    added = 0
    for slug, score, release, variant, cp_meta in recovered:
        p_int = prior_int_by_slug.get(slug)
        p_raw = prior_raw_by_slug.get(slug) or {}
        model_id = (p_int.get("model") if p_int else None) or slug_to_model_id(slug)
        if ("aa_intelligence_index", slug) in existing_keys:
            continue
        p_sec = (p_int.get("secondary") or {}) if p_int else {}
        label = (
            p_raw.get("shortName")
            or p_raw.get("name")
            or (p_int.get("variantLabel") if p_int else None)
            or (f"{release} ({variant})" if release and variant else slug.replace("-", " ").title())
        )
        sec = {
            "slug": slug,
            "shortName": label,
            "intelligenceIndexIsEstimated": p_raw.get("intelligenceIndexIsEstimated", False),
            "recoveredFrom": MODEL_URL.format(slug=slug),
            "recoveryNote": (
                "AA /leaderboards/models 不再收录（多为 deprecated），"
                "但详情页仍保留 Intelligence 分数；由 aa_recover_deprecated.py 补回。"
            ),
        }
        for k in ("effort", "costPerTaskUsd", "price1mInputTokens", "price1mOutputTokens", "cacheHitPrice", "terminalBench40"):
            if cp_meta.get(k) is not None:
                sec[k] = cp_meta[k]
            elif p_sec.get(k) is not None:
                sec[k] = p_sec[k]
        snap["scores"].append({
            "boardId": "aa_intelligence_index",
            "model": model_id,
            "variantLabel": label,
            "score": score,
            "source": MODEL_URL.format(slug=slug),
            "checkedAt": checked_at,
            "secondary": sec,
        })
        existing_keys.add(("aa_intelligence_index", slug))
        # danger-approved: editing existing real-api-pricing pipeline file (AA v5.0.2 TB4.1 recovery)
        p_scores = p_raw.get("scores") or {}
        tb4_val, tb4_ver = p_scores.get("terminalbench-4-1"), "4.1"
        if tb4_val is None:
            tb4_val, tb4_ver = p_raw.get("terminalBench40"), "4.0"
        if tb4_val is None:
            tb4_val, tb4_ver = p_scores.get("terminalbench-4-0"), "4.0"
        if slug not in raw_slugs:
            raw_entry = {
                "slug": slug,
                "name": p_raw.get("name") or label,
                "shortName": label,
                "intelligenceIndex": score,
                "intelligenceIndexIsEstimated": p_raw.get("intelligenceIndexIsEstimated", False),
                "recovered": True,
            }
            for k in ("terminalBench40", "intelligenceIndexCostPerTask", "price1mInputTokens", "price1mOutputTokens", "cacheHitPrice"):
                if k == "intelligenceIndexCostPerTask" and cp_meta.get("costPerTaskUsd") is not None:
                    raw_entry[k] = cp_meta["costPerTaskUsd"]
                elif cp_meta.get(k) is not None:
                    raw_entry[k] = cp_meta[k]
                elif p_raw.get(k) is not None:
                    raw_entry[k] = p_raw[k]
            if tb4_ver == "4.1" and tb4_val is not None:
                raw_entry["scores"] = {"terminalbench-4-1": tb4_val}
            raw.append(raw_entry)
            raw_slugs.add(slug)
        p_tb4 = prior_tb4_by_slug.get(slug)
        if p_tb4 and tb4_val is not None and ("aa_terminal_bench_4", slug) not in existing_keys:
            sec_tb4 = dict(p_tb4.get("secondary") or {})
            sec_tb4["terminalBench40Fraction"] = tb4_val
            sec_tb4["terminalBenchVersion"] = tb4_ver
            snap["scores"].append({
                "model": model_id,
                "boardId": "aa_terminal_bench_4",
                "variantLabel": "Artificial Analysis - " + label,
                "score": round(tb4_val * 100, 4),
                "secondary": sec_tb4,
                "source": MODEL_URL.format(slug=slug),
                "checkedAt": checked_at,
                "note": f"AA 自家 harness 独立实测的 Terminal-Bench {tb4_ver or '4.x'}（fraction×100）；由 aa_recover_deprecated.py 沿用上期载荷补回。",
            })
            existing_keys.add(("aa_terminal_bench_4", slug))
        added += 1

    if added:
        meta = snap.setdefault("extraction", {})
        counts = meta.setdefault("counts", {})
        counts["recoveredDeprecated"] = added
        meta["recoveryNote"] = (
            f"aa_recover_deprecated.py 补回 {added} 个 deprecated 模型"
            f"（AA API 榜已剔除但详情页仍有分）：{[r[0] for r in recovered]}"
        )
        snap_p.write_text(json.dumps(snap, ensure_ascii=False, indent=2), encoding="utf-8")

    print(f"recover: 已补回 {added} 条到 {snap_p.name}", file=sys.stderr)
    if dead:
        print(f"recover: 确认下线 {len(dead)} 个：{dead}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
