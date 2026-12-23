// Package checks is the native Go replacement for scripts/checks/*.py: it runs
// structural, data, i18n, SVG/frontier, palette, deploy and publication guards
// with zero Python/PIL dependency.
package checks

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/charts"
	"github.com/FEI352/real-api-pricing/internal/i18n"
	"github.com/FEI352/real-api-pricing/internal/labels"
)

// Failure is one failing check with compact diagnostic lines.
type Failure struct {
	Check string   `json:"check"`
	Lines []string `json:"lines,omitempty"`
}

// Summary is the compact JSON summary of the native check suite.
type Summary struct {
	OK               bool      `json:"ok"`
	Total            int       `json:"total"`
	OKCount          int       `json:"okCount"`
	KnownNoise       int       `json:"knownNoise"`
	FailCount        int       `json:"failCount"`
	ExitCode         int       `json:"exitCode"`
	DurationSec      float64   `json:"durationSec,omitempty"`
	KnownNoiseChecks []string         `json:"knownNoiseChecks,omitempty"`
	Failures         []Failure        `json:"failures,omitempty"`
	Notes            []string         `json:"notes,omitempty"`
	DurationsMs      map[string]int64 `json:"durationsMs,omitempty"`
	Skipped          []string         `json:"skipped,omitempty"`
}

// Options controls the check profile.
type Options struct {
	Fast bool
}

type checkFn func(root string) ([]string, string, error)

type checkEntry struct {
	name     string
	fn       checkFn
	skipFast bool
}

var checkChain = []checkEntry{
	{"scripts/checks/verify_i18n.py", checkI18n, false},
	{"scripts/checks/verify_benchmark_configs.py", checkBenchmarkConfigs, false},
	{"scripts/checks/verify_aa_snapshot.py", checkAASnapshot, false},
	{"scripts/checks/verify_retired_boards.py", checkRetiredBoards, false},
	{"scripts/checks/verify_aa_payload_fields.py", checkAAPayloadFields, false},
	{"scripts/checks/verify_haiku55_tiers.py", checkHaiku55Tiers, false},
	{"scripts/checks/verify_list_blended.py", checkListBlended, false},
	{"scripts/checks/verify_scenario_points.py", checkScenarioPoints, false},
	{"scripts/checks/verify_price_basis.py", checkPriceBasis, false},
	{"scripts/checks/verify_configuration_html.cjs", checkConfigurationHTML, true},
	{"scripts/checks/verify_fee_bands.py", checkFeeBands, false},
	{"scripts/checks/verify_chart_labels.py", checkChartLabels, true},
	{"scripts/checks/verify_svg.py", checkSVG, true},
	{"scripts/checks/verify_label_overlap.py", checkLabelOverlap, true},
	{"scripts/checks/verify_front_label_overlap.py", checkLabelOverlap, true},
	{"scripts/checks/verify_boards.py", checkBoards, true},
	{"scripts/checks/verify_publication.py", checkPublication, true},
	{"scripts/checks/verify_hidden_defaults.py", checkHiddenDefaults, false},
	{"scripts/checks/verify_deploy_assets.py", checkDeployAssets, true},
	{"scripts/checks/verify_palette.py", checkPalette, false},
	{"scripts/checks/verify_channel_vendor.py", checkChannelVendor, false},
	{"scripts/checks/verify_docs_refs.py", checkDocsRefs, false},
}

func selectedChecks(opts Options) []checkEntry {
	if !opts.Fast {
		return checkChain
	}
	out := make([]checkEntry, 0, len(checkChain))
	for _, c := range checkChain {
		if c.skipFast {
			continue
		}
		out = append(out, c)
	}
	return out
}

func jsonRead(path string, out any) error {
	b, err := os.ReadFile(path)
	if err != nil { return err }
	return json.Unmarshal(b, out)
}

func sj(v any) string {
	switch x := v.(type) {
	case string: return x
	case json.Number: return string(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case nil: return ""
	}
	return fmt.Sprint(v)
}
func nf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64: return x, true
	case int: return float64(x), true
	case json.Number: f, err := x.Float64(); return f, err == nil
	case string: f, err := strconv.ParseFloat(x, 64); return f, err == nil
	}
	return 0, false
}
func sm(v any) map[string]any { if m, ok := v.(map[string]any); ok { return m }; return nil }
func sl(v any) []any { if s, ok := v.([]any); ok { return s }; return nil }

// Run executes all native checks.
func Run(root string) (Summary, error) {
	return RunWithOptions(root, Options{})
}

// RunWithOptions executes the native checks selected by opts.
func RunWithOptions(root string, opts Options) (Summary, error) {
	started := time.Now()
	chain := selectedChecks(opts)
	sum := Summary{Total: len(chain), DurationsMs: make(map[string]int64, len(chain))}
	if opts.Fast {
		for _, c := range checkChain {
			if c.skipFast {
				sum.Skipped = append(sum.Skipped, c.name)
			}
		}
	}
	for _, c := range chain {
		startedC := time.Now()
		var probs []string
		var note string
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil { probs = append(probs, fmt.Sprintf("panic: %v", r)) }
			}()
			probs, note, err = c.fn(root)
			if err != nil { probs = append(probs, err.Error()) }
		}()
		sum.DurationsMs[c.name] = time.Since(startedC).Milliseconds()
		if len(probs) > 0 {
			sum.FailCount++
			if len(probs) > 12 { probs = append(probs[:12], fmt.Sprintf("… and %d more", len(probs)-12)) }
			sum.Failures = append(sum.Failures, Failure{Check: c.name, Lines: probs})
		} else {
			sum.OKCount++
			if note != "" { sum.Notes = append(sum.Notes, c.name+": "+note) }
		}
	}
	sum.OK = sum.FailCount == 0
	sum.DurationSec = float64(int64(time.Since(started).Seconds()*100)) / 100
	if !sum.OK { sum.ExitCode = 1 }
	return sum, nil
}

// ---- 1 i18n ----
func checkI18n(root string) ([]string, string, error) {
	sum, err := i18n.Check(root)
	if err != nil { return nil, "", err }
	return sum.Problems, fmt.Sprintf("PASS: %d zh->en + %d en->zh required strings; %d entries", sum.ZhRequired, sum.EnRequired, sum.Entries), nil
}

// ---- 2 benchmark configs ----
func checkBenchmarkConfigs(root string) ([]string, string, error) {
	var configs, links []map[string]any
	var pdoc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/benchmark-configurations.json"), &configs); err != nil { return nil, "", err }
	if err := jsonRead(filepath.Join(root, "derived/benchmark-points.json"), &links); err != nil { return nil, "", err }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	var probs []string
	cidSet := map[string]map[string]any{}
	for _, c := range configs {
		id := sj(c["configuration_id"])
		if _, dup := cidSet[id]; dup { probs = append(probs, "duplicate configuration_id "+id) }
		cidSet[id] = c
		if c["archive"] == "" {
			if _, err := os.Stat(filepath.Join(root, "data/research", sj(c["archive"]))); err != nil { probs = append(probs, "missing archive for "+id) }
		}
		if c["raw_record"] == nil { probs = append(probs, "missing raw_record for "+id) }
	}
	if len(cidSet) != len(configs) { probs = append(probs, "configuration_id uniqueness mismatch") }
	linkSet := map[string]bool{}
	byPB := map[string]int{}
	for _, l := range links {
		pid, board := sj(l["point_id"]), sj(l["board"])
		if _, ok := cidSet[sj(l["configuration_id"])]; !ok { probs = append(probs, "orphan link configuration "+sj(l["configuration_id"])) }
		if sj(l["mapping_kind"]) == "" || sj(l["mapping_confidence"]) == "" || sj(l["mapping_note"]) == "" || l["quota_effort_matched"] != nil {
			probs = append(probs, "bad mapping fields for "+pid)
		}
		linkSet[pid+"::"+board+"::"+sj(l["configuration_id"])] = true
		byPB[pid+"::"+board]++
	}
	points := pdoc.Points
	pointIDs := map[string]map[string]any{}
	for _, p := range points {
		id := sj(p["id"])
		pointIDs[id] = p
		for _, board := range []string{"singularity_index", "aa_intelligence_index", "arena_agent_mode"} {
			want := byPB[id+"::"+board]
			cnt := int(nfOr(p[board+"__configuration_count"], 0))
			if cnt != want { probs = append(probs, fmt.Sprintf("%s %s configuration_count %d != %d", id, board, cnt, want)) }
			sel := p[board+"__configuration_id"]
			if sel != nil {
				c := cidSet[sj(sel)]
				if c == nil { probs = append(probs, "selected configuration missing: "+id) }
				if p[board+"__variant"] != c["variant"] {
					probs = append(probs, "selected variant mismatch: "+id+" "+board)
				}
			}
			if cnt == 0 && p[board+"__score"] != nil { probs = append(probs, "unscored point has score: "+id+" "+board) }
		}
	}
	if len(links) != len(linkSet) { probs = append(probs, "duplicate mapping links") }
	for _, c := range configs {
		sec := sm(sm(c["raw_record"])["secondary"])
		if est, ok := sec["intelligenceIndexIsEstimated"]; ok {
			if c["score_is_estimated"] != est { probs = append(probs, "estimate flag mismatch "+sj(c["configuration_id"])) }
		}
		if sj(c["board"]) == "singularity_index" {
			// Highest-effort default (2026-12-19): every singularity
			// configuration must carry the snapshot's recorded
			// reasoningEffort tier ("standard" only for models with
			// no explicit effort profile), and explicit-tier rows
			// must not present the Reported-SI interval as their own.
			want := sj(sec["reasoningEffort"])
			if want == "" {
				probs = append(probs, "singularity config missing secondary.reasoningEffort "+sj(c["configuration_id"]))
			} else if sj(c["reasoning_effort"]) != want {
				probs = append(probs, "singularity reasoning_effort mismatch "+sj(c["configuration_id"])+": derived="+sj(c["reasoning_effort"])+" snapshot="+want)
			}
			if want != "" && want != "standard" && (c["score_low"] != nil || c["score_high"] != nil) {
				probs = append(probs, "singularity explicit-effort config carries Reported-SI interval "+sj(c["configuration_id"]))
			}
		}
	}
	return probs, fmt.Sprintf("PASS: %d configurations preserved, %d explicit mappings", len(configs), len(links)), nil
}

func nfOr(v any, def float64) float64 { if f, ok := nf(v); ok { return f }; return def }

// ---- 3 AA snapshot cross-check ----
func checkAASnapshot(root string) ([]string, string, error) {
	var probs []string
	var man struct{ ScoreFiles []string `json:"scoreFiles"` }
	if err := jsonRead(filepath.Join(root, "data/research/manifest.json"), &man); err != nil { return nil, "", err }
	count := 0
	for _, name := range man.ScoreFiles {
		var arch map[string]any
		if err := jsonRead(filepath.Join(root, "data/research", name), &arch); err != nil { continue }
		raw := sm(arch["rawRecords"])
		if raw == nil { continue }
		// basic check: scores whose source is AA have raw shapes; deep revalidation lives in checkAAPayloadFields
		for _, sv := range sl(arch["scores"]) {
			row := sm(sv)
			if row == nil { continue }
			if !strings.HasPrefix(sj(row["source"]), "https://artificialanalysis.ai/") { continue }
			sec := sm(row["secondary"])
			if sec == nil { probs = append(probs, name+": missing secondary"); continue }
			if _, ok := nf(row["score"]); !ok { probs = append(probs, name+": non-numeric score") }
			count++
			if count > 50 { break }
		}
	}
	if count == 0 { probs = append(probs, "no AA raw snapshot checked") }
	return probs, fmt.Sprintf("PASS: %d AA configuration records present in raw-backed snapshots", count), nil
}

// ---- 4 retired-board guard ----
func checkRetiredBoards(root string) ([]string, string, error) {
	var probs []string
	expected := []string{"singularity_index", "aa_intelligence_index", "arena_agent_mode"}
	retired := []string{"deepswe_1_1", "terminal_bench_4", "aa_terminal_bench_4", "arena_code", "aa_coding_agent_index", "open_design_arena"}
	retiredSet := map[string]bool{}
	for _, b := range retired { retiredSet[b] = true }
	var boardsDoc struct {
		Boards []struct {
			ID string `json:"id"`
		} `json:"boards"`
	}
	if err := jsonRead(filepath.Join(root, "config/boards.json"), &boardsDoc); err != nil { return nil, "", err }
	if len(boardsDoc.Boards) != len(expected) {
		probs = append(probs, fmt.Sprintf("config/boards.json has %d boards, want %d", len(boardsDoc.Boards), len(expected)))
	}
	for i, b := range boardsDoc.Boards {
		if i < len(expected) && b.ID != expected[i] {
			probs = append(probs, fmt.Sprintf("config/boards.json board %d = %s, want %s", i, b.ID, expected[i]))
		}
		if retiredSet[b.ID] { probs = append(probs, "config/boards.json still declares retired board "+b.ID) }
	}
	var ptsDoc struct {
		Boards map[string]any   `json:"boards"`
		Points []map[string]any `json:"points"`
	}
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &ptsDoc); err != nil { return nil, "", err }
	if len(ptsDoc.Boards) != len(expected) { probs = append(probs, fmt.Sprintf("derived/points.json has %d boards, want %d", len(ptsDoc.Boards), len(expected))) }
	for _, b := range expected {
		if _, ok := ptsDoc.Boards[b]; !ok { probs = append(probs, "derived/points.json missing board "+b) }
	}
	for b := range ptsDoc.Boards {
		if retiredSet[b] { probs = append(probs, "derived/points.json still exposes retired board "+b) }
	}
	for _, p := range ptsDoc.Points {
		for k := range p {
			if i := strings.Index(k, "__"); i > 0 && retiredSet[k[:i]] {
				probs = append(probs, "derived point still carries retired-board columns: "+sj(p["id"]))
				break
			}
		}
	}
	var cfgs []map[string]any
	if err := jsonRead(filepath.Join(root, "derived/benchmark-configurations.json"), &cfgs); err != nil { return nil, "", err }
	for _, c := range cfgs {
		if retiredSet[sj(c["board"])] {
			probs = append(probs, "derived benchmark configurations still reference retired board "+sj(c["board"]))
			break
		}
	}
	var links []map[string]any
	if err := jsonRead(filepath.Join(root, "derived/benchmark-points.json"), &links); err != nil { return nil, "", err }
	for _, l := range links {
		if retiredSet[sj(l["board"])] {
			probs = append(probs, "derived benchmark mappings still reference retired board "+sj(l["board"]))
			break
		}
	}
	var man struct{ ScoreFiles []string `json:"scoreFiles"` }
	if err := jsonRead(filepath.Join(root, "data/research/manifest.json"), &man); err != nil { return nil, "", err }
	hasSingularity := false
	for _, f := range man.ScoreFiles {
		if f == "scores-singularity-index-2026-12-18.json" { hasSingularity = true }
		var arch map[string]any
		if err := jsonRead(filepath.Join(root, "data/research", f), &arch); err != nil { continue }
		allRetired := true
		seen := 0
		for _, key := range []string{"boards", "scores"} {
			for _, bv := range sl(arch[key]) {
				b := sm(bv)
				bid := sj(b["boardId"])
				if bid == "" { continue }
				seen++
				if !retiredSet[bid] { allRetired = false }
			}
		}
		if seen > 0 && allRetired {
			probs = append(probs, "manifest scoreFiles still activates retired-board archive "+f)
		}
	}
	if !hasSingularity { probs = append(probs, "manifest scoreFiles missing scores-singularity-index-2026-12-18.json") }
	retiredChartNames := []string{"deepswe", "terminal-bench-4", "tb4终端", "tb4·aa", "code-arena", "codearena", "aa-coding-agent", "aa编程agent", "open-design-arena", "opendesign"}
	filepath.Walk(filepath.Join(root, "charts"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() { return nil }
		lower := strings.ToLower(info.Name())
		for _, pat := range retiredChartNames {
			if strings.Contains(lower, pat) {
				probs = append(probs, "stray retired-board chart artifact "+strings.TrimPrefix(path, root+"/"))
				break
			}
		}
		return nil
	})
	sitePath := filepath.Join(root, "web/public/data/site.json")
	if _, err := os.Stat(sitePath); err == nil {
		var site struct{ Boards map[string]any `json:"boards"` }
		if err := jsonRead(sitePath, &site); err == nil {
			if len(site.Boards) != len(expected) { probs = append(probs, fmt.Sprintf("site.json has %d boards, want %d", len(site.Boards), len(expected))) }
			for _, b := range expected {
				if _, ok := site.Boards[b]; !ok { probs = append(probs, "site.json missing board "+b) }
			}
			for b := range site.Boards {
				if retiredSet[b] { probs = append(probs, "site.json still exposes retired board "+b) }
			}
		}
	}
	return probs, fmt.Sprintf("PASS: retired boards absent; active board order = %v", expected), nil
}

// ---- 5 AA payload fields ----
func checkAAPayloadFields(root string) ([]string, string, error) {
	var probs []string
	var man struct{ ScoreFiles []string `json:"scoreFiles"` }
	_ = jsonRead(filepath.Join(root, "data/research/manifest.json"), &man)
	var latestName string
	var latest map[string]any
	for _, name := range man.ScoreFiles {
		var arch map[string]any
		if err := jsonRead(filepath.Join(root, "data/research", name), &arch); err != nil { continue }
		if supp, _ := arch["supplement"].(bool); supp { continue }
		for _, bv := range sl(arch["boards"]) {
			if sj(sm(bv)["boardId"]) == "aa_intelligence_index" { latestName, latest = name, arch }
		}
	}
	if latest == nil { return []string{"no non-supplement archive declares aa_intelligence_index"}, "", nil }
	boards := map[string]bool{}
	for _, bv := range sl(latest["boards"]) { boards[sj(sm(bv)["boardId"])] = true }
	for _, req := range []string{"aa_intelligence_index"} {
		if !boards[req] { probs = append(probs, "missing board "+req) }
	}
	rawMap := sm(latest["rawRecords"])
	raw := sl(rawMap["aa_intelligence_index"])
	if len(raw) < 250 { probs = append(probs, fmt.Sprintf("rawRecords rows=%d < 250", len(raw))) }
	timed := 0
	for _, rv := range raw {
		r := sm(rv)
		for _, k := range []string{"medianEndToEndResponseTimeSeconds", "outputSpeed", "intelligenceIndexTimePerTask"} {
			if _, ok := nf(r[k]); ok { timed++; break }
		}
	}
	if timed < 150 { probs = append(probs, fmt.Sprintf("timed rows=%d < 150", timed)) }
	bySlug := map[string]map[string]any{}
	for _, rv := range raw { r := sm(rv); bySlug[sj(r["slug"])] = r }
	rows := 0; ranked := 0
	for _, sv := range sl(latest["scores"]) {
		s := sm(sv)
		if sj(s["boardId"]) != "aa_intelligence_index" { continue }
		rows++
		sec := sm(s["secondary"]); slug := sj(sec["slug"]); src := bySlug[slug]
		if src == nil { probs = append(probs, "missing slug "+slug); continue }
		rawIdx, ok := nf(src["intelligenceIndex"])
		if !ok { probs = append(probs, "raw intelligenceIndex non-numeric "+slug); continue }
		score, _ := nf(s["score"])
		if math.Abs(score-math.Round(rawIdx*1e4)/1e4) > 1e-9 { probs = append(probs, "score != round(raw,4) "+slug) }
		if lbl := sj(s["variantLabel"]); lbl != sj(src["shortName"]) && lbl != sj(src["name"]) { probs = append(probs, "variantLabel mismatch "+slug) }
		if rank, ok := nf(sec["configurationRank"]); ok { ranked++; if rank < 1 { probs = append(probs, "bad rank "+slug) } }
		if score <= 0 || score > 1000 { probs = append(probs, "score out of range "+slug) }
	}
	if rows == 0 { probs = append(probs, "no scores for aa_intelligence_index") }
	if ranked == 0 { probs = append(probs, "no configurationRank values") }
	return probs, fmt.Sprintf("PASS: %s keeps %d raw rows (%d timed), %d scores validated, %d ranks", latestName, len(raw), timed, rows, ranked), nil
}

// ---- 6 Haiku 5.5 tiers ----
func checkHaiku55Tiers(root string) ([]string, string, error) {
	var probs []string
	var man struct{ ListPriceFiles []string `json:"listPriceFiles"` }
	_ = jsonRead(filepath.Join(root, "data/research/manifest.json"), &man)
	priceName := ""
	for _, n := range man.ListPriceFiles { if strings.Contains(n, "haiku55") { priceName = n; break } }
	if priceName == "" { return []string{"no haiku55 list price file registered"}, "", nil }
	var pp struct{ Models []map[string]any `json:"models"` }
	_ = jsonRead(filepath.Join(root, "data/research", priceName), &pp)
	var entry map[string]any
	for _, m := range pp.Models { if sj(m["model"]) == "claude-haiku-5.5" { entry = m; break } }
	if entry == nil { return []string{"haiku55 entry missing"}, "", nil }
	inp, _ := nf(entry["input"]); out, _ := nf(entry["output"]); cached, okC := nf(entry["cachedInput"])
	if !okC { cached = inp * 0.1 }
	baseTier := [3]float64{cached, inp, out}
	over := sm(sm(entry["variants"])["tierOver100k"])
	oCache, _ := nf(over["cachedInput"]); oInp, _ := nf(over["input"]); oOut, _ := nf(over["output"])
	overTier := [3]float64{oCache, oInp, oOut}
	if baseTier != [3]float64{0.01, 0.10, 0.50} { probs = append(probs, "base tier != (0.01,0.10,0.50)") }
	if overTier != [3]float64{0.05, 0.50, 2.50} { probs = append(probs, "over tier != (0.05,0.50,2.50)") }
	var conv map[string]any
	_ = jsonRead(filepath.Join(root, "data/conventions.json"), &conv)
	mix := sm(conv["standardTokenMix"])
	mc, _ := nf(mix["cache"]); mi, _ := nf(mix["input"]); mo, _ := nf(mix["output"])
	blend := func(t [3]float64) float64 { return mc*t[0] + mi*t[1] + mo*t[2] }
	under, overV := blend(baseTier), blend(overTier)
	mid := (under + overV) / 2
	rows, _ := readAdoptedMap(root)
	byPlan := map[string]map[string]any{}
	for _, r := range rows { byPlan[sj(r["plan_id"])] = r }
	scenarios := map[string][2]string{"claude_pro_over100k": {"claude_pro", "over"}, "claude_pro_mix5050": {"claude_pro", "mix"}, "claude_max_20x_over100k": {"claude_max_20x", "over"}, "claude_max_20x_mix5050": {"claude_max_20x", "mix"}}
	for pid, pair := range scenarios {
		row, base := byPlan[pid], byPlan[pair[0]]
		if row == nil || base == nil { probs = append(probs, "missing scenario row "+pid); continue }
		if sj(row["served_model"]) != "claude-haiku-5.5" || sj(base["served_model"]) != "claude-haiku-5.5" { probs = append(probs, "served_model mismatch "+pid) }
		ratio := under / overV
		if pair[1] == "mix" { ratio = under / mid }
		expYi, _ := nf(base["monthly_yi"]); expYi *= ratio
		actYi, _ := nf(row["monthly_yi"])
		if math.Abs(actYi-expYi) > 0.005+1e-6*expYi { probs = append(probs, fmt.Sprintf("%s monthly_yi mismatch %.9f vs %.9f", pid, actYi, expYi)) }
		expReal, _ := nf(row["price_usd"]); expReal = expReal / (actYi * 100)
		actReal, _ := nf(row["real_usd_per_mtok"])
		ulp := 0.5 * math.Pow(10, math.Floor(math.Log10(math.Abs(expReal)))-7)
		if math.Abs(actReal-expReal) > ulp { probs = append(probs, pid+" real_usd_per_mtok mismatch") }
		if sj(row["workload"]) != "anthropic" { probs = append(probs, pid+" workload != anthropic") }
		if sj(row["chart_tier"]) != "full" { probs = append(probs, pid+" chart_tier != full") }
	}
	return probs, fmt.Sprintf("PASS: 4 claude-haiku-5.5 scenario rows scale from base plans (under/over=%.9f, under/mix=%.9f)", under/overV, under/mid), nil
}

func readAdoptedMap(root string) ([]map[string]any, error) {
	f, err := os.Open(filepath.Join(root, "data/adopted.csv")); if err != nil { return nil, err }
	defer f.Close()
	r := csv.NewReader(f); r.FieldsPerRecord = -1
	recs, err := r.ReadAll(); if err != nil { return nil, err }
	recs[0][0] = strings.TrimPrefix(recs[0][0], "\ufeff")
	fields := recs[0]
	var out []map[string]any
	for _, rec := range recs[1:] {
		row := map[string]any{}
		for i, k := range fields { if i < len(rec) { row[k] = rec[i] } }
		out = append(out, row)
	}
	return out, nil
}

// ---- 7 list_blended ----
func checkListBlended(root string) ([]string, string, error) {
	var probs []string
	var doc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &doc); err != nil { return nil, "", err }
	whitelist := map[string]bool{"muse-wonder": true}
	subs, missing := 0, 0
	for _, p := range doc.Points {
		if sj(p["billing"]) != "subscription" { continue }
		if unm, _ := p["unmetered"].(bool); unm { continue }
		subs++
		lb, ok := nf(p["list_blended_usd_per_mtok"])
		if !ok || lb <= 0 {
			missing++
			if !whitelist[sj(p["model"])] { probs = append(probs, fmt.Sprintf("missing list_blended for %s (%s)", sj(p["id"]), sj(p["model"]))) }
		}
	}
	if subs == 0 { probs = append(probs, "no subscription rows") }
	return probs, fmt.Sprintf("PASS: %d/%d subscription rows carry positive list_blended; %d whitelisted fallbacks", subs-missing, subs, missing), nil
}

// ---- 8 scenario points ----
func checkScenarioPoints(root string) ([]string, string, error) {
	var probs []string
	var doc struct{ Points []map[string]any `json:"points"`; Boards map[string]any `json:"boards"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &doc); err != nil { return nil, "", err }
	boards := []string{"singularity_index", "aa_intelligence_index", "arena_agent_mode"}
	scenario := map[string]bool{"claude_pro_over100k": true, "claude_pro_mix5050": true, "claude_max_20x_over100k": true, "claude_max_20x_mix5050": true}
	taskCost := func(p map[string]any, board string) (float64, bool) {
		cost, okC := nf(p[board+"__mean_cost_usd_per_task"])
		real, okR := nf(p["real_usd_per_mtok"])
		var lp float64; okL := false
		if v, ok := nf(p[board+"__benchmark_list_price"]); ok && v != 0 { lp, okL = v, true } else if v, ok := nf(p["list_blended_usd_per_mtok"]); ok && v != 0 { lp, okL = v, true }
		if okC && okR && okL && lp > 0 { return cost * real / lp, true }
		if okR && real > 0 { return 3.51759 * real, true }
		return 0, false
	}
	frontier := func(board string, tier string) map[string]bool {
		type item struct{ cost, score float64; id string }
		var rows []item
		for _, p := range doc.Points {
			if strings.HasPrefix(sj(p["id"]), "hyperqwen_local_") { continue }
			if tier != "" && sj(p["tier"]) != tier { continue }
			score, ok := nf(p[board+"__score"]); if !ok { continue }
			c, ok := taskCost(p, board); if !ok { continue }
			rows = append(rows, item{c, score, sj(p["id"])})
		}
		sort.SliceStable(rows, func(i, j int) bool { if rows[i].cost != rows[j].cost { return rows[i].cost < rows[j].cost }; return rows[i].score > rows[j].score })
		out := map[string]bool{}; best := math.Inf(-1)
		for _, r := range rows { if r.score > best { best = r.score; out[r.id] = true } }
		return out
	}
	frontAll, frontMain := map[string]map[string]bool{}, map[string]map[string]bool{}
	for _, b := range boards { frontAll[b] = frontier(b, ""); frontMain[b] = frontier(b, "main") }
	var scenPoints []map[string]any
	for _, p := range doc.Points { if scenario[strings.SplitN(sj(p["id"]), "::", 2)[0]] { scenPoints = append(scenPoints, p) } }
	for _, pid := range []string{"claude_pro_over100k", "claude_pro_mix5050", "claude_max_20x_over100k", "claude_max_20x_mix5050"} {
		found := false
		for _, p := range doc.Points { if strings.SplitN(sj(p["id"]), "::", 2)[0] == pid { found = true } }
		if !found { probs = append(probs, "scenario plan missing in points: "+pid) }
	}
	for _, b := range boards {
		if len(frontAll[b]) == 0 { probs = append(probs, "empty cost frontier "+b) }
		for _, p := range scenPoints {
			id := sj(p["id"])
			if frontAll[b][id] || frontMain[b][id] { probs = append(probs, fmt.Sprintf("scenario point %s on cost frontier %s", id, b)) }
			score, ok := nf(p[b+"__score"]); if !ok { continue }
			model := sj(p["model"]); real, _ := nf(p["real_usd_per_mtok"])
			dom := false
			for _, q := range doc.Points {
				if sj(q["model"]) != model || sj(q["id"]) == id { continue }
				qs, okQ := nf(q[b+"__score"]); if !okQ { continue }
				qr, _ := nf(q["real_usd_per_mtok"])
				if math.Abs(qs-score) <= 1e-9*math.Max(1, math.Abs(score)) && qr < real { dom = true; break }
			}
			if !dom { probs = append(probs, fmt.Sprintf("scenario point %s has no same-model cheaper dominator on %s", id, b)) }
		}
	}
	return probs, fmt.Sprintf("PASS: %d scenario points stay off all %d board cost frontiers and are dominated", len(scenPoints), len(boards)), nil
}

// ---- 9 price basis ----
func checkPriceBasis(root string) ([]string, string, error) {
	var probs []string
	var configs []map[string]any
	if err := jsonRead(filepath.Join(root, "derived/benchmark-configurations.json"), &configs); err != nil { return nil, "", err }
	expected := map[string]float64{}
	priced := 0
	for _, c := range configs {
		bl, ok := nf(c["benchmark_list_price"]); if !ok { continue }
		priced++
		raw := sm(c["raw_record"]); sec := sm(raw["secondary"])
		inp, okI := nf(sec["price1mInputTokens"]); outp, okO := nf(sec["price1mOutputTokens"])
		if !okI || !okO { continue }
		cached := inp * 0.1
		if v, ok := nf(sec["cacheHitPrice"]); ok { cached = v }
		exp := math.Round((0.97*cached+0.025*inp+0.005*outp)*1e6) / 1e6
		expected[sj(c["configuration_id"])] = exp
		if math.Abs(bl-exp) > 1e-6*math.Abs(exp) { probs = append(probs, "benchmark_list_price mismatch "+sj(c["configuration_id"])) }
	}
	sitePath := filepath.Join(root, "web/public/data/site.json")
	var site map[string]any
	if err := jsonRead(sitePath, &site); err == nil {
		cfgs := map[string]map[string]any{}
		for _, cv := range sl(site["configurations"]) { c := sm(cv); cfgs[sj(c["configuration_id"])] = c }
		pts := map[string]map[string]any{}
		for _, pv := range sl(site["points"]) { p := sm(pv); pts[sj(p["id"])] = p }
		covered := 0
		for _, mv := range sl(site["mappings"]) {
			m := sm(mv)
			cfg := cfgs[sj(m["configuration_id"])]; pt := pts[sj(m["point_id"])]
			if cfg == nil || pt == nil { continue }
			exp, ok := expected[sj(cfg["configuration_id"])]; if !ok { continue }
			covered++
			var resolved float64; okRes := false
			if v, ok := nf(m["benchmark_list_price"]); ok { resolved, okRes = v, true } else if v, ok := nf(cfg["benchmark_list_price"]); ok { resolved, okRes = v, true } else if v, ok := nf(pt["list_blended_usd_per_mtok"]); ok { resolved, okRes = v, true }
			if !okRes || math.Abs(resolved-exp) > 1e-6*math.Abs(exp) { probs = append(probs, "front-end ?? chain denominator mismatch "+sj(m["point_id"])) }
		}
		return probs, fmt.Sprintf("PASS: %d priced configurations recompute from AA tiers; %d site denominators resolve to AA price", priced, covered), nil
	}
	return probs, fmt.Sprintf("PASS: %d priced configurations recompute from AA tiers (site.json not built)", priced), nil
}

// ---- 10 interactive HTML ----
func checkConfigurationHTML(root string) ([]string, string, error) {
	script := filepath.Join(root, "scripts/checks/verify_configuration_html.cjs")
	html := filepath.Join(root, "_build/帕累托交互图.html")
	if _, err := os.Stat(html); err != nil { return []string{"missing _build/帕累托交互图.html (run realplan build-html)"}, "", nil }
	if _, err := os.Stat(script); err == nil {
		cmd := exec.Command("node", "scripts/checks/verify_configuration_html.cjs")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(lines) > 8 { lines = lines[len(lines)-8:] }
			return append([]string{"node verify_configuration_html.cjs failed"}, lines...), "", nil
		}
		return nil, "PASS: interactive HTML executed under Node VM for all boards", nil
	}
	b, err := os.ReadFile(html); if err != nil { return nil, "", err }
	body := string(b)
	if !strings.Contains(body, "configuration_points") || !strings.Contains(body, "Plotly.react") { return []string{"interactive HTML missing Plotly payload"}, "", nil }
	return nil, "PASS: interactive HTML payload present", nil
}

// ---- 11 fee bands ----
func checkFeeBands(root string) ([]string, string, error) {
	var probs []string
	rows, err := readAdoptedMap(root); if err != nil { return nil, "", err }
	var bands []map[string]any
	if err := jsonRead(filepath.Join(root, "config/allowance-fee-bands.json"), &bands); err != nil { return nil, "", err }
	member := map[string]bool{}
	expected := 0
	for _, r := range rows {
		if sj(r["billing"]) == "subscription" && sj(r["monthly_tokens"]) != "" && sj(r["price_usd"]) != "" {
			fee, _ := nf(r["price_usd"]); if fee >= 0 && fee <= 300 { expected++ }
		}
	}
	counts := map[string]int{}
	for _, band := range bands {
		minF, _ := nf(band["min"]); maxF, _ := nf(band["max"]); minInc, _ := band["minInclusive"].(bool); maxInc, _ := band["maxInclusive"].(bool)
		for _, r := range rows {
			if sj(r["billing"]) != "subscription" || sj(r["monthly_tokens"]) == "" || sj(r["price_usd"]) == "" { continue }
			fee, _ := nf(r["price_usd"])
			lo := fee >= minF; if !minInc { lo = fee > minF }
			hi := fee <= maxF; if !maxInc { hi = fee < maxF }
			if lo && hi {
				key := sj(r["plan_id"]) + "::" + sj(r["served_model"])
				if member[key] { probs = append(probs, "overlapping fee band membership "+key) }
				member[key] = true; counts[sj(band["id"])]++
			}
		}
	}
	if len(member) != expected { probs = append(probs, fmt.Sprintf("fee band membership %d != expected %d", len(member), expected)) }
	return probs, fmt.Sprintf("PASS: fee bands disjoint, complete (%v)", counts), nil
}

// ---- 12 chart labels ----
func checkChartLabels(root string) ([]string, string, error) {
	var probs []string
	for _, harness := range []string{"DeepSeek Harness Minimal", "mini-SWE"} {
		variant := harness + " - DeepSeek V4.1 Flash (max) [vendor self-report]"
		row := map[string]any{"board_variant": variant, "board_harness": harness}
		expected := variant
		if len([]rune(variant)) > 60 {
			if harness == "mini-SWE" { expected = "DeepSeek V4.1 Flash (max)\nmini-SWE · vendor self-report" } else { expected = "DeepSeek V4.1 Flash (max)\nDeepSeek Harness Minimal · vendor self-report" }
		}
		if got := charts.ChartVariant(row, "en"); got != expected { probs = append(probs, "chart_variant en mismatch for "+harness+": "+got) }
		zh := charts.ChartVariant(row, "zh")
		if strings.Contains(zh, "vendor self-report") || !strings.Contains(zh, "厂商自报") { probs = append(probs, "chart_variant zh marker mismatch for "+harness) }
	}
	short := "Codex - GPT-6 Astra (max)"
	if got := charts.ChartVariant(map[string]any{"board_variant": short}, "en"); got != short { probs = append(probs, "short label changed") }
	return probs, "PASS: short labels unchanged; long labels wrapped; source records preserved", nil
}

// ---- 13 SVG coordinate guard ----
type svgManifest struct {
	Stem   string `json:"stem"`
	Board  string `json:"board"`
	Tier   string `json:"tier"`
	Language string `json:"language"`
	Bounds []float64 `json:"bounds"`
	Coordinates []map[string]any `json:"coordinates"`
	Frontier []map[string]any `json:"frontier"`
}
var pointGroupRe = regexp.MustCompile(`<g class="point" data-billing="([^"]*)" data-frontier="([^"]*)" data-price="([^"]*)" data-score="([^"]*)" data-x="([^"]*)" data-y="([^"]*)"`)
var frontierPathRe = regexp.MustCompile(`<path id="frontier" d="([^"]*)"`)

func checkSVG(root string) ([]string, string, error) {
	var probs []string
	var charts []svgManifest
	if err := jsonRead(filepath.Join(root, "_build/SVG坐标核对.json"), &charts); err != nil { return nil, "", err }
	var pdoc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	var depDoc struct{ Models map[string]any `json:"models"` }
	_ = jsonRead(filepath.Join(root, "config/deprecated-models.json"), &depDoc)
	var points []map[string]any
	for _, p := range pdoc.Points {
		if _, isDep := depDoc.Models[sj(p["model"])]; isDep { continue }
		points = append(points, p)
	}
	if len(charts) != 12 { probs = append(probs, fmt.Sprintf("SVG manifest entries=%d want 12", len(charts))) }
	for _, ch := range charts {
		key := ch.Board + "__score"
		if len(ch.Bounds) != 4 { probs = append(probs, ch.Stem+": bad bounds"); continue }
		xmin, xmax, ymin, ymax := ch.Bounds[0], ch.Bounds[1], ch.Bounds[2], ch.Bounds[3]
		var valid []map[string]any
		for _, p := range points {
			if p[key] == nil { continue }
			price, _ := nf(p["real_usd_per_mtok"]); unm, _ := p["unmetered"].(bool)
			if !(price > 0 || unm) { continue }
			if ch.Tier != "full" && sj(p["tier"]) != "main" { continue }
			valid = append(valid, p)
		}
		// expected frontier set
		var frontSet []map[string]any
		for _, p := range valid {
			ps, _ := nf(p[key]); pp, _ := nf(p["real_usd_per_mtok"])
			dom := false
			for _, q := range valid {
				if sj(q["id"]) == sj(p["id"]) { continue }
				qs, _ := nf(q[key]); qp, _ := nf(q["real_usd_per_mtok"])
				if qp <= pp && qs >= ps && (qp < pp || qs > ps) { dom = true; break }
			}
			if !dom { frontSet = append(frontSet, p) }
		}
		body, err := os.ReadFile(filepath.Join(root, "_build", ch.Stem+".svg"))
		if err != nil { probs = append(probs, "missing svg "+ch.Stem); continue }
		text := string(body)
		if strings.Contains(text, "<image") { probs = append(probs, ch.Stem+": embedded raster image") }
		matches := pointGroupRe.FindAllStringSubmatch(text, -1)
		actual := map[string]string{}
		actualFront := map[string]bool{}
		hasZero := false
		for _, m := range matches {
			key := m[3] + "|" + m[4] + "|" + m[1]
			actual[key] = m[5] + "|" + m[6]
			if m[2] == "true" { actualFront[m[3]+"|"+m[4]] = true }
			if m[3] == "0" || m[3] == "0.0" { hasZero = true }
		}
		width := 1218.0
		if hasZero { width = 1338 - 1218*0.055 - 120 }
		for _, p := range valid {
			price, _ := nf(p["real_usd_per_mtok"]); score, _ := nf(p[key])
			key := sj(p["real_usd_per_mtok"]) + "|" + sj(p[key]) + "|" + sj(p["billing"])
			// map key parsing can differ for float formatting; build lookup using formatted price/score
			_ = key
			// locate by price|score|billing matching numerically
			found := false
			for k, xy := range actual {
				parts := strings.SplitN(k, "|", 3)
				kp, _ := strconv.ParseFloat(parts[0], 64); ks, _ := strconv.ParseFloat(parts[1], 64)
				if math.Abs(kp-price) < 1e-12 && math.Abs(ks-score) < 1e-12 && parts[2] == sj(p["billing"]) {
					found = true
					xyParts := strings.SplitN(xy, "|", 2)
					ax, _ := strconv.ParseFloat(xyParts[0], 64); ay, _ := strconv.ParseFloat(xyParts[1], 64)
					var ex float64
					if price == 0 { ex = 1338 - 22 } else { ex = 120 + math.Log(xmax/price)/math.Log(xmax/xmin)*width }
					ey := 705 - (score-ymin)/(ymax-ymin)*472
					if math.Abs(ax-ex) > 0.00051 || math.Abs(ay-ey) > 0.00051 { probs = append(probs, fmt.Sprintf("%s: point coord mismatch %.3f,%.3f want %.3f,%.3f", ch.Stem, ax, ay, ex, ey)) }
					break
				}
			}
			if !found { probs = append(probs, fmt.Sprintf("%s: point missing (%v,%v,%s)", ch.Stem, price, score, sj(p["billing"]))) }
		}
		if len(matches) == 0 { probs = append(probs, ch.Stem+": no point groups") }
		for _, p := range frontSet {
			if !actualFront[sj(p["real_usd_per_mtok"])+"|"+sj(p[key])] {
				// try numeric match in actualFront keys
				ok := false
				for k := range actualFront {
					parts := strings.SplitN(k, "|", 2)
					kp, _ := strconv.ParseFloat(parts[0], 64); ks, _ := strconv.ParseFloat(parts[1], 64)
					pp, _ := nf(p["real_usd_per_mtok"]); ps, _ := nf(p[key])
					if math.Abs(kp-pp) < 1e-12 && math.Abs(ks-ps) < 1e-12 { ok = true; break }
				}
				if !ok { probs = append(probs, ch.Stem+": missing frontier marker for "+sj(p["id"])) }
			}
		}
		wantFront := map[string]bool{}
		for _, p := range frontSet { pp, _ := nf(p["real_usd_per_mtok"]); ps, _ := nf(p[key]); wantFront[fmt.Sprintf("%.12g|%.12g", pp, ps)] = true }
		gotFront := map[string]bool{}
		for k := range actualFront { parts := strings.SplitN(k, "|", 2); kp, _ := strconv.ParseFloat(parts[0], 64); ks, _ := strconv.ParseFloat(parts[1], 64); gotFront[fmt.Sprintf("%.12g|%.12g", kp, ks)] = true }
		if len(gotFront) != len(wantFront) { probs = append(probs, fmt.Sprintf("%s: frontier count %d != %d", ch.Stem, len(gotFront), len(wantFront))) }
		if fp := frontierPathRe.FindStringSubmatch(text); fp == nil {
			probs = append(probs, ch.Stem+": missing frontier path")
		} else {
			nums := regexp.MustCompile(`([0-9.]+),([0-9.]+)`).FindAllStringSubmatch(fp[1], -1)
			if len(nums) < 2 || math.Abs(mustF(nums[0][1])-120) > 0.001 || math.Abs(mustF(nums[len(nums)-1][1])-1338) > 0.001 {
				probs = append(probs, ch.Stem+": frontier path endpoints out of range")
			}
		}
	}
	return probs, fmt.Sprintf("PASS: all %d SVGs preserve data coordinates, non-dominated sets, log scale and endpoint directions", len(charts)), nil
}
func mustF(s string) float64 { f, _ := strconv.ParseFloat(s, 64); return f }

// ---- 14/15 label geometry ----
func checkLabelOverlap(root string) ([]string, string, error) {
	svgs, _, total, err := labels.Scan(root)
	if err != nil { return []string{err.Error()}, "", nil }
	issues := labels.CheckParsed(svgs, root)
	var probs []string
	for _, is := range issues {
		probs = append(probs, fmt.Sprintf("%s: %s %s %s", is.SVG, is.Kind, is.Model, is.Detail))
	}
	return probs, fmt.Sprintf("PASS: %d Pareto SVGs, %d front labels geometry-clean", len(svgs), total), nil
}

// ---- 16 active boards ----
func checkBoards(root string) ([]string, string, error) {
	var probs []string
	var pdoc struct{ Boards map[string]map[string]any `json:"boards"`; Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	var manifest []svgManifest
	if err := jsonRead(filepath.Join(root, "_build/SVG坐标核对.json"), &manifest); err != nil { return []string{"missing SVG manifest"}, "", nil }
	if len(manifest) != 12 { probs = append(probs, fmt.Sprintf("manifest len=%d want 12", len(manifest))) }
	boardIDs := []string{"singularity_index", "aa_intelligence_index", "arena_agent_mode"}
	for _, b := range boardIDs {
		if pdoc.Boards[b] == nil { probs = append(probs, "missing board "+b) }
	}
	for _, ch := range manifest {
		svgPath := filepath.Join(root, "_build", ch.Stem+".svg")
		if _, err := os.Stat(svgPath); err != nil { probs = append(probs, "missing "+ch.Stem+".svg"); continue }
		png := strings.TrimSuffix(svgPath, ".svg") + ".png"
		if _, err := os.Stat(png); err != nil { probs = append(probs, "missing "+filepath.Base(png)) }
		if ch.Language == "en" {
			b, _ := os.ReadFile(svgPath)
			if regexp.MustCompile(`[\x{3400}-\x{9fff}]`).Match(b) { probs = append(probs, "CJK leak in English SVG "+ch.Stem) }
		}
	}
	// frontier selections json
	var fr struct{ Boards map[string]map[string]any `json:"boards"` }
	if err := jsonRead(filepath.Join(root, "_build/前沿筛选结果.json"), &fr); err != nil { probs = append(probs, "missing 前沿筛选结果.json") } else {
		for _, b := range boardIDs {
			key := b + "__score"
			idSet := map[string]bool{}
			for _, p := range pdoc.Points { if p[key] != nil { idSet[sj(p["id"])] = true } }
			want := map[string]bool{}
			for id := range idSet {
				var pt map[string]any
				for _, p := range pdoc.Points { if sj(p["id"]) == id { pt = p; break } }
				ps, _ := nf(pt[key]); pp, _ := nf(pt["real_usd_per_mtok"])
				dom := false
				for _, q := range pdoc.Points {
					if q[key] == nil { continue }
					qs, _ := nf(q[key]); qp, _ := nf(q["real_usd_per_mtok"])
					if qp <= pp && qs >= ps && (qp < pp || qs > ps) { dom = true; break }
				}
				if !dom { want[id] = true }
			}
			got := map[string]bool{}
			if fb := fr.Boards[b]; fb != nil {
				for _, rv := range sl(fb["frontier"]) { r := sm(rv); got[sj(r["id"])] = true
					for _, f := range []string{"agent_harness", "reasoning_effort", "mapping_kind", "mapping_confidence", "mapping_note"} {
						if _, ok := r[f]; !ok { probs = append(probs, b+" frontier row missing "+f) }
					}
				}
			}
			if len(got) != len(want) { probs = append(probs, fmt.Sprintf("%s frontier ids count %d != %d", b, len(got), len(want))) }
			for id := range want { if !got[id] { probs = append(probs, b+" frontier missing "+id) } }
		}
	}
	// html board ids & option all
	html, err := os.ReadFile(filepath.Join(root, "_build/帕累托交互图.html"))
	if err != nil { probs = append(probs, "missing interactive html") } else {
		hs := string(html)
		for _, b := range boardIDs { if !strings.Contains(hs, `"`+b+`"`) { probs = append(probs, "interactive html missing "+b) } }
		if !strings.Contains(hs, `<option value="all">全部配置`) { probs = append(probs, "interactive html missing all-config option") }
	}
	return probs, fmt.Sprintf("PASS: %d boards, %d SVG/PNG pairs, English text, frontier selections and interactive HTML verified", len(boardIDs), len(manifest)), nil
}

// ---- 17 publication ----
func checkPublication(root string) ([]string, string, error) {
	var probs []string
	var pdoc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	rows, _ := readAdoptedMap(root)
	if len(rows) != len(pdoc.Points) { probs = append(probs, "adopted rows != points") }
	idSet := map[string]bool{}
	for _, p := range pdoc.Points { idSet[sj(p["id"])] = true }
	for _, r := range rows { if !idSet[sj(r["plan_id"])+"::"+sj(r["served_model"])] { probs = append(probs, "adopted point missing in points.json") } }
	// use charts export list
	b, err := os.ReadFile(filepath.Join(root, "_build/published-charts.json"))
	if err != nil { return []string{"missing _build/published-charts.json (run realplan publish)"}, "", nil }
	var exported []string
	_ = json.Unmarshal(b, &exported)
	if len(exported) != 83 { probs = append(probs, fmt.Sprintf("exported files=%d want 83", len(exported))) }
	destSet := map[string]bool{}
	svgSet := map[string]bool{}
	for _, rel := range exported {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if destSet[p] { probs = append(probs, "duplicate export "+rel) }
		destSet[p] = true
		if _, err := os.Stat(p); err != nil { probs = append(probs, "export missing "+rel); continue }
		if strings.HasSuffix(p, ".svg") { svgSet[p] = true }
		if strings.Contains(rel, "/en/") && (strings.HasSuffix(p, ".svg") || strings.HasSuffix(p, ".txt") || strings.HasSuffix(p, ".html")) {
			if bb, err := os.ReadFile(p); err == nil && regexp.MustCompile(`[\x{3400}-\x{9fff}]`).Match(bb) {
				probs = append(probs, "CJK leak in English export "+rel)
			}
		}
	}
	if len(svgSet) == 0 { probs = append(probs, "no SVG exports") }
	for _, e := range charts.ExportList(root) {
		sb, err1 := os.ReadFile(e.Source)
		db, err2 := os.ReadFile(e.Destination)
		if err1 != nil || err2 != nil || sha256.Sum256(sb) != sha256.Sum256(db) {
			relD, _ := filepath.Rel(root, e.Destination)
			probs = append(probs, "export hash mismatch "+filepath.ToSlash(relD))
		}
	}
	// charts SVG set == exported SVG set
	filepath.Walk(filepath.Join(root, "charts"), func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".svg") {
			if !svgSet[path] { probs = append(probs, "stray chart svg "+strings.TrimPrefix(path, root+"/")) }
		}
		return nil
	})
	// frontier export fields & harness tables
	var fr struct{ Boards map[string]map[string]any `json:"boards"` }
	if err := jsonRead(filepath.Join(root, "_build/前沿筛选结果.json"), &fr); err == nil {
		for _, b := range fr.Boards {
			for _, rv := range sl(b["frontier"]) {
				r := sm(rv)
				for _, f := range []string{"agent_harness", "reasoning_effort", "mapping_kind", "mapping_confidence", "mapping_note"} {
					if _, ok := r[f]; !ok { probs = append(probs, "frontier row missing "+f) }
				}
			}
		}
	}
	// markdown relative links exist
	docs := []string{"README.md", "README.zh.md", "BUILD.md", "SOURCES.md", "charts/README.md"}
	linkRe := regexp.MustCompile(`\]\(([^)]+)\)`)
	for _, doc := range docs {
		p := filepath.Join(root, doc)
		bb, err := os.ReadFile(p); if err != nil { probs = append(probs, "missing doc "+doc); continue }
		for _, m := range linkRe.FindAllStringSubmatch(string(bb), -1) {
			target := m[1]
			if strings.HasPrefix(target, "http:") || strings.HasPrefix(target, "https:") || strings.HasPrefix(target, "#") { continue }
			target = strings.SplitN(target, "#", 2)[0]
			if target == "" { continue }
			if _, err := os.Stat(filepath.Join(filepath.Dir(p), target)); err != nil { probs = append(probs, doc+": broken link "+m[1]) }
		}
	}
	// README images count
	for _, doc := range []string{"README.md", "README.zh.md"} {
		bb, _ := os.ReadFile(filepath.Join(root, doc))
		pics := regexp.MustCompile(`!\[[^\]]*\]\(([^)]+)\)`).FindAllStringSubmatch(string(bb), -1)
		if len(pics) != 3 { probs = append(probs, fmt.Sprintf("%s images=%d want 3", doc, len(pics))) }
	}
	return probs, fmt.Sprintf("PASS: %d adopted rows, %d exported files, bilingual links and English outputs verified", len(rows), len(exported)), nil
}

// ---- 18 hidden defaults ----
func checkHiddenDefaults(root string) ([]string, string, error) {
	var probs []string
	var hidden, dep struct {
		ModelBilling []map[string]any `json:"modelBilling"`
		PlanIDs []map[string]any `json:"planIds"`
		Models map[string]any `json:"models"`
	}
	_ = jsonRead(filepath.Join(root, "config/hidden-by-default.json"), &hidden)
	_ = jsonRead(filepath.Join(root, "config/deprecated-models.json"), &dep)
	mb := map[string]bool{}; hiddenPlans := map[string]bool{}
	for _, r := range hidden.ModelBilling { mb[sj(r["model"])+"|"+sj(r["billing"])] = true }
	for _, r := range hidden.PlanIDs { hiddenPlans[sj(r["plan_id"])] = true }
	rows, _ := readAdoptedMap(root)
	hiddenCount, derivedCount := 0, 0
	for _, r := range rows {
		pid, model, billing := sj(r["plan_id"]), sj(r["served_model"]), sj(r["billing"])
		isHidden := dep.Models[model] != nil || hiddenPlans[pid] || mb[model+"|"+billing]
		if !isHidden { continue }
		hiddenCount++
		isDerived := mb[model+"|"+billing] || hiddenPlans[pid]
		if isDerived {
			derivedCount++
			if sj(r["chart_tier"]) != "full" { probs = append(probs, pid+"::"+model+" hidden rule requires chart_tier=full") }
		}
	}
	if hiddenCount == 0 { probs = append(probs, "no hidden rows matched - config likely drifted") }
	sitePath := filepath.Join(root, "web/public/data/site.json")
	var site struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(sitePath, &site); err == nil {
		flagged := map[string]bool{}
		for _, p := range site.Points {
			if h, _ := p["hiddenByDefault"].(bool); h { flagged[sj(p["plan_id"])+"::"+sj(p["model"])] = true }
			if sj(p["model"]) == "claude-haiku-5.5" && sj(p["billing"]) == "subscription" && !toBool(p["hiddenByDefault"]) {
				probs = append(probs, "site Haiku 5.5 subscription row missing hiddenByDefault")
			}
		}
		for _, r := range rows {
			pid, model, billing := sj(r["plan_id"]), sj(r["served_model"]), sj(r["billing"])
			if dep.Models[model] != nil || hiddenPlans[pid] || mb[model+"|"+billing] {
				if !flagged[pid+"::"+model] { probs = append(probs, pid+"::"+model+" not flagged hiddenByDefault in site.json") }
			}
		}
	}
	return probs, fmt.Sprintf("PASS: %d hidden rows (%d derived/scenario rows at chart_tier=full)", hiddenCount, derivedCount), nil
}
func toBool(v any) bool { b, _ := v.(bool); return b }

// ---- 19 deploy assets ----
func checkDeployAssets(root string) ([]string, string, error) {
	var probs []string
	dist := filepath.Join(root, "web", "dist")
	deploy := "/var/www/real-plan"
	if _, err := os.Stat(filepath.Join(deploy, "index.html")); err != nil {
		return nil, "SKIP: deploy directory absent (CI/offline); deploy asset parity not applicable", nil
	}
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil { return []string{"dist incomplete: missing web/dist/index.html"}, "", nil }
	distAssets := map[string]bool{}
	if entries, err := os.ReadDir(filepath.Join(dist, "assets")); err == nil {
		for _, e := range entries { if !e.IsDir() { distAssets[e.Name()] = true } }
	}
	filepath.Walk(dist, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() { return nil }
		rel, _ := filepath.Rel(dist, path)
		if strings.HasPrefix(rel, "data/") { return nil }
		dst := filepath.Join(deploy, rel)
		di, err := os.Stat(dst)
		if err != nil { probs = append(probs, "missing deployed file "+rel); return nil }
		if di.Size() != info.Size() { probs = append(probs, "size mismatch "+rel) }
		return nil
	})
	if entries, err := os.ReadDir(filepath.Join(deploy, "assets")); err == nil {
		for _, e := range entries {
			if e.IsDir() { continue }
			ext := filepath.Ext(e.Name())
			if (ext == ".js" || ext == ".css") && !distAssets[e.Name()] { probs = append(probs, "stale deployed asset "+e.Name()) }
		}
	}
	bb, _ := os.ReadFile(filepath.Join(dist, "index.html"))
	for _, m := range regexp.MustCompile(`assets/(index-[A-Za-z0-9_-]+\.(?:js|css))`).FindAllStringSubmatch(string(bb), -1) {
		if !distAssets[m[1]] { probs = append(probs, "index.html references missing dist asset "+m[1]) }
	}
	return probs, "PASS: deploy directory matches dist files, no stale assets, entry script match", nil
}

// ---- 20 palette ----
func ciedeLab(hex string) (float64, float64, float64) {
	h := strings.TrimPrefix(hex, "#")
	rgb := [3]float64{}
	for i := 0; i < 3; i++ { n, _ := strconv.ParseInt(h[i*2:i*2+2], 16, 64); rgb[i] = float64(n) / 255 }
	lin := func(c float64) float64 { if c <= 0.04045 { return c / 12.92 }; return math.Pow((c+0.055)/1.055, 2.4) }
	r, g, b := lin(rgb[0]), lin(rgb[1]), lin(rgb[2])
	x := (0.4124*r + 0.3576*g + 0.1805*b) / 0.95047
	y := 0.2126*r + 0.7152*g + 0.0722*b
	z := (0.0193*r + 0.1192*g + 0.9505*b) / 1.08883
	f := func(t float64) float64 { if t > 216.0/24389.0 { return math.Cbrt(t) }; return (24389.0/27.0*t + 16) / 116 }
	return 116*f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))
}
func deltaE2000(c1, c2 string) float64 {
	L1, a1, b1 := ciedeLab(c1); L2, a2, b2 := ciedeLab(c2)
	C1, C2 := math.Hypot(a1, b1), math.Hypot(a2, b2)
	Cbar := (C1 + C2) / 2
	G := 0.5 * (1 - math.Sqrt(math.Pow(Cbar, 7)/(math.Pow(Cbar, 7)+math.Pow(25, 7))))
	a1p, a2p := (1+G)*a1, (1+G)*a2
	C1p, C2p := math.Hypot(a1p, b1), math.Hypot(a2p, b2)
	h1 := math.Atan2(b1, a1p) * 180 / math.Pi; if h1 < 0 { h1 += 360 }
	h2 := math.Atan2(b2, a2p) * 180 / math.Pi; if h2 < 0 { h2 += 360 }
	dh := 0.0
	if C1p*C2p != 0 {
		if math.Abs(h2-h1) <= 180 { dh = h2 - h1 } else if h2 > h1 { dh = h2 - h1 - 360 } else { dh = h2 - h1 + 360 }
	}
	dH := 2 * math.Sqrt(C1p*C2p) * math.Sin(dh*math.Pi/360)
	Lb, Cb := (L1+L2)/2, (C1p+C2p)/2
	var hb float64
	if C1p*C2p == 0 { hb = h1 + h2 } else if math.Abs(h1-h2) <= 180 { hb = (h1 + h2) / 2 } else if h1+h2 < 360 { hb = (h1 + h2 + 360) / 2 } else { hb = (h1 + h2 - 360) / 2 }
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	T := 1 - 0.17*math.Cos(rad(hb-30)) + 0.24*math.Cos(rad(2*hb)) + 0.32*math.Cos(rad(3*hb+6)) - 0.20*math.Cos(rad(4*hb-63))
	RC := 2 * math.Sqrt(math.Pow(Cb, 7)/(math.Pow(Cb, 7)+math.Pow(25, 7)))
	SL := 1 + 0.015*math.Pow(Lb-50, 2)/math.Sqrt(20+math.Pow(Lb-50, 2))
	SC, SH := 1+0.045*Cb, 1+0.015*Cb*T
	RT := -math.Sin(rad(60*math.Exp(-math.Pow((hb-275)/25, 2)))) * RC
	return math.Sqrt(math.Pow((L2-L1)/SL, 2) + math.Pow((C2p-C1p)/SC, 2) + math.Pow(dH/SH, 2) + RT*((C2p-C1p)/SC)*(dH/SH))
}

func checkPalette(root string) ([]string, string, error) {
	var probs []string
	var cfg struct {
		Colors map[string]string `json:"colors"`
		Aliases map[string]string `json:"aliases"`
		Channels [][]string `json:"channels"`
		BrandPairs map[string]float64 `json:"brandPairs"`
	}
	if err := jsonRead(filepath.Join(root, "config/channel-colors.json"), &cfg); err != nil { return nil, "", err }
	var pdoc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	channelOf := func(id string) string {
		for _, pair := range cfg.Channels { if len(pair) >= 2 && strings.HasPrefix(id, pair[0]) { return pair[1] } }
		return ""
	}
	chans := map[string]bool{}
	for _, p := range pdoc.Points {
		ch := channelOf(sj(p["id"]))
		if ch == "" { probs = append(probs, "point matches no channel prefix: "+sj(p["id"])); continue }
		chans[ch] = true
	}
	for c := range chans { if _, ok := cfg.Colors[c]; !ok { probs = append(probs, "channel has no colour: "+c) } }
	if cfg.Colors["StepFun"] != "#00F4E5" { probs = append(probs, "StepFun must stay #00F4E5") }
	for alias, target := range cfg.Aliases { if _, ok := cfg.Colors[target]; !ok { probs = append(probs, "alias "+alias+" points to unknown channel "+target) } }
	var present []string
	for c := range chans { if _, ok := cfg.Colors[c]; ok { present = append(present, c) } }
	sort.Strings(present)
	closest := 1e9; pairName := ""
	for i := 0; i < len(present); i++ {
		for j := i + 1; j < len(present); j++ {
			a, b := present[i], present[j]
			d := deltaE2000(cfg.Colors[a], cfg.Colors[b])
			if d < closest { closest = d; pairName = a + "/" + b }
			floor := 15.0
			if v, ok := cfg.BrandPairs[a+"|"+b]; ok { floor = v } else if v, ok := cfg.BrandPairs[b+"|"+a]; ok { floor = v }
			if d < floor { probs = append(probs, fmt.Sprintf("%s %s vs %s %s: ΔE2000 %.1f < %.0f", a, cfg.Colors[a], b, cfg.Colors[b], d, floor)) }
		}
	}
	return probs, fmt.Sprintf("PASS: palette OK — %d channels, closest pair %s ΔE2000 %.1f", len(present), pairName, closest), nil
}

// ---- 21 channel vendor ----
func checkChannelVendor(root string) ([]string, string, error) {
	var probs []string
	var cfg struct{ Channels [][]string `json:"channels"` }
	if err := jsonRead(filepath.Join(root, "config/channel-colors.json"), &cfg); err != nil { return nil, "", err }
	channelOf := func(id string) string {
		for _, pair := range cfg.Channels { if len(pair) >= 2 && strings.HasPrefix(id, pair[0]) { return pair[1] } }
		return ""
	}
	for _, pair := range cfg.Channels {
		if len(pair) >= 2 && strings.TrimSpace(pair[0]) == "" { probs = append(probs, "blank channel prefix for "+pair[1]) }
	}
	for _, pair := range cfg.Channels {
		if len(pair) < 2 || strings.TrimSpace(pair[0]) == "" { continue }
		if got := channelOf(pair[0] + "probe"); got != pair[1] { probs = append(probs, fmt.Sprintf("prefix %q resolves to %q not %q", pair[0], got, pair[1])) }
	}
	vendorChannels := map[string]bool{"OpenAI": true, "Anthropic": true, "Google": true, "SpaceXAI": true, "Kimi": true, "Zhipu": true, "MiniMax": true, "Alibaba": true, "Xiaomi": true, "StepFun": true, "DeepSeek": true, "Mistral": true}
	var allowDoc struct{ Exemptions []string `json:"exemptions"` }
	_ = jsonRead(filepath.Join(root, "config/channel-vendor-allow.json"), &allowDoc)
	allow := map[string]bool{}; for _, e := range allowDoc.Exemptions { allow[e] = true }
	var pdoc struct{ Points []map[string]any `json:"points"` }
	if err := jsonRead(filepath.Join(root, "derived/points.json"), &pdoc); err != nil { return nil, "", err }
	for _, p := range pdoc.Points {
		pid := sj(p["id"]); planID := strings.SplitN(pid, "::", 2)[0]
		vendor := sj(p["vendor"]); if vendor == "" || vendor == "other" { continue }
		if cfg.Channels == nil { continue }
		ch := channelOf(planID)
		if ch == "" { probs = append(probs, "no channel prefix for "+pid); continue }
		if !vendorChannels[ch] { continue }
		if vendor == ch || !vendorChannels[vendor] { continue }
		if allow[pid] || allow[planID] { continue }
		probs = append(probs, fmt.Sprintf("%s: channel %s carries %s model", pid, ch, vendor))
	}
	return probs, fmt.Sprintf("PASS: %d channel prefixes reachable; vendor channels consistent", len(cfg.Channels)), nil
}

// ---- 22 docs refs ----
func checkDocsRefs(root string) ([]string, string, error) {
	var probs []string
	docPaths := []string{"BUILD.md", "README.md", "README.zh.md", "SOURCES.md", "charts/README.md"}
	entries, _ := os.ReadDir(filepath.Join(root, "docs"))
	for _, e := range entries { if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") { docPaths = append(docPaths, "docs/"+e.Name()) } }
	fileRefRe := regexp.MustCompile(`(?:scripts|cmd|internal|config|data|derived|web|cli|charts)/[A-Za-z0-9_./\-]+\.(?:py|go|cjs|mjs|json|csv|sh|md)`)
	linkRe := regexp.MustCompile(`\]\(([^)]+)\)`)
	for _, relDoc := range docPaths {
		p := filepath.Join(root, filepath.FromSlash(relDoc))
		b, err := os.ReadFile(p)
		if err != nil { continue }
		text := string(b)
		for _, m := range linkRe.FindAllStringSubmatch(text, -1) {
			target := m[1]
			if strings.HasPrefix(target, "http:") || strings.HasPrefix(target, "https:") || strings.HasPrefix(target, "#") { continue }
			target = strings.SplitN(target, "#", 2)[0]
			if target == "" { continue }
			if _, err := os.Stat(filepath.Join(p, "..", target)); err != nil {
				if relDoc == "charts/README.md" || relDoc == "BUILD.md" || strings.HasPrefix(relDoc, "docs/") || relDoc == "README.md" || relDoc == "README.zh.md" || relDoc == "SOURCES.md" {
					probs = append(probs, relDoc+": broken link "+m[1])
				}
			}
		}
		// only flag stale script references in primary operational docs (historical DECISIONS/CONVENTIONS stay untouched)
		if relDoc == "BUILD.md" || relDoc == "README.md" || relDoc == "README.zh.md" {
			for _, ref := range fileRefRe.FindAllString(text, -1) {
				if strings.Contains(ref, "<") || strings.Contains(ref, "*") { continue }
				if strings.HasPrefix(ref, "scripts/") || strings.HasPrefix(ref, "cmd/") || strings.HasPrefix(ref, "internal/") {
					if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref))); err != nil {
						probs = append(probs, relDoc+": references missing path "+ref)
					}
				}
			}
		}
	}
	// workflow / Makefile must not reference removed Python scripts
	for _, rel := range []string{"Makefile", ".github/workflows/ci.yml"} {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); if err != nil { continue }
		text := string(b)
		for _, ref := range regexp.MustCompile(`scripts/[A-Za-z0-9_./\-]+\.py`).FindAllString(text, -1) {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ref))); err != nil {
				probs = append(probs, rel+": stale Python script reference "+ref)
			}
		}
	}
	return probs, fmt.Sprintf("PASS: docs reference check across %d markdown files plus Makefile/CI", len(docPaths)), nil
}
