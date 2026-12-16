package aa

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	rscPushRe      = regexp.MustCompile(`self\.__next_f\.push\(\[1,"(([^"\\]|\\.)*)"\]\)`)
	currentIndexRe = regexp.MustCompile(`"intelligenceIndex"\s*:\s*([0-9.]+)`)
	releaseNameRe  = regexp.MustCompile(`"releaseName":"([^"]+)"`)
	selectedVarRe  = regexp.MustCompile(`"selected":\{"label":"([^"]+)"`)
	candObjRe      = regexp.MustCompile(`\{"[^"]*name":`)
	variantRe      = regexp.MustCompile(`\(([^,)]+)`)
	releaseCutRe   = regexp.MustCompile(`\s*\(.*$`)
	costTotalRe    = regexp.MustCompile(`"intelligenceIndexCostPerTask":\{"cost":\{"total":([0-9.]+)`)
	slugPairRe     = regexp.MustCompile(`-([0-9]+)-([0-9]+)`)
	vPairRe        = regexp.MustCompile(`v([0-9]+)-([0-9]+)`)
)

// detailFetch is a package-level seam for tests (production uses HTTPSGet).
var detailFetch = HTTPSGet

// rscJoin mirrors aa_recover_deprecated.rsc_join.
func rscJoin(html string) string {
	matches := rscPushRe.FindAllStringSubmatch(html, -1)
	var b strings.Builder
	for _, m := range matches {
		raw := m[1]
		var decoded string
		if err := json.Unmarshal([]byte(`"`+raw+`"`), &decoded); err == nil {
			b.WriteString(decoded)
		} else {
			b.WriteString(raw)
		}
	}
	return b.String()
}

func parseFloatStr(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func extractMeta(html, slug string) (float64, string, string, bool) {
	joined := rscJoin(html)
	var score float64
	haveScore := false
	idx := strings.Index(joined, `"currentModel":`)
	if idx != -1 {
		rest := joined[idx+len(`"currentModel":`):]
		if len(rest) > 2500 {
			rest = rest[:2500]
		}
		if m := currentIndexRe.FindStringSubmatch(rest); m != nil {
			score = parseFloatStr(m[1])
			haveScore = true
		}
	}
	relName := ""
	if m := releaseNameRe.FindStringSubmatch(joined); m != nil {
		relName = m[1]
	}
	varLabel := ""
	if m := selectedVarRe.FindStringSubmatch(joined); m != nil {
		varLabel = m[1]
	}
	if !haveScore {
		var candidates []map[string]any
		for _, loc := range candObjRe.FindAllStringIndex(joined, -1) {
			dec := json.NewDecoder(strings.NewReader(joined[loc[0]:]))
			var obj map[string]any
			if err := dec.Decode(&obj); err != nil || obj == nil {
				continue
			}
			if v, ok := asFloat(obj["intelligenceIndex"]); ok && obj["intelligenceIndex"] != nil {
				_ = v
				candidates = append(candidates, obj)
			}
		}
		if len(candidates) > 0 {
			effort := ""
			for _, ef := range []string{"non-reasoning", "xhigh", "high", "medium", "low", "max"} {
				if strings.HasSuffix(slug, "-"+ef) {
					effort = ef
					break
				}
			}
			var matched map[string]any
			if effort != "" {
				for _, c := range candidates {
					cname := strings.ToLower(str(c["name"]))
					if strings.Contains(cname, "("+effort) {
						matched = c
						break
					}
				}
			} else {
				for _, c := range candidates {
					cname := strings.ToLower(str(c["name"]))
					if strings.Contains(cname, "(max") || strings.Contains(cname, "default") {
						matched = c
						break
					}
				}
				if matched == nil {
					var noParen []map[string]any
					for _, c := range candidates {
						if !strings.Contains(str(c["name"]), "(") {
							noParen = append(noParen, c)
						}
					}
					if len(noParen) == 1 {
						matched = noParen[0]
					}
				}
				if matched == nil && len(candidates) == 1 {
					matched = candidates[0]
				}
			}
			if matched != nil {
				score = mustFloat(matched["intelligenceIndex"])
				haveScore = true
				cname := str(matched["name"])
				if m := variantRe.FindStringSubmatch(cname); m != nil {
					varLabel = strings.ToLower(strings.TrimSpace(m[1]))
					relName = strings.TrimSpace(releaseCutRe.ReplaceAllString(cname, ""))
				} else {
					relName = cname
				}
			}
		}
	}
	return score, relName, varLabel, haveScore
}

func mustFloat(v any) float64 {
	f, _ := asFloat(v)
	return f
}

func extractCostAndPrices(html, slug string) map[string]any {
	joined := rscJoin(html)
	out := map[string]any{}
	var windows []string
	if slug != "" {
		re := regexp.MustCompile(`"slug":"` + regexp.QuoteMeta(slug) + `"`)
		for _, loc := range re.FindAllStringIndex(joined, -1) {
			start := loc[0] - 50
			if start < 0 {
				start = 0
			}
			end := loc[0] + 3500
			if end > len(joined) {
				end = len(joined)
			}
			win := joined[start:end]
			if strings.Contains(win, "intelligenceIndexCostPerTask") || strings.Contains(win, "price1mInputTokens") {
				windows = append(windows, win)
			}
		}
	}
	if idx := strings.Index(joined, `"currentModel":`); idx != -1 {
		end := idx + 3500
		if end > len(joined) {
			end = len(joined)
		}
		windows = append(windows, joined[idx:end])
	}
	for _, win := range windows {
		if _, ok := out["costPerTaskUsd"]; !ok {
			if m := costTotalRe.FindStringSubmatch(win); m != nil {
				out["costPerTaskUsd"] = round4(parseFloatStr(m[1]))
			}
		}
		for _, k := range []string{"price1mInputTokens", "price1mOutputTokens", "cacheHitPrice"} {
			if _, ok := out[k]; ok {
				continue
			}
			re := regexp.MustCompile(`"` + k + `":([0-9.]+)`)
			if m := re.FindStringSubmatch(win); m != nil {
				out[k] = parseFloatStr(m[1])
			}
		}
		_, hasCost := out["costPerTaskUsd"]
		_, hasIn := out["price1mInputTokens"]
		_, hasOut := out["price1mOutputTokens"]
		if hasCost && hasIn && hasOut {
			break
		}
	}
	return out
}

// slugToModelID is the fallback mapping used only when neither prior scores
// nor config/aa-slug-map.json knows a recovered slug.
func slugToModelID(slug string) string {
	base := slug
	nonReasoning := false
	if strings.HasSuffix(base, "-non-reasoning") {
		base = strings.TrimSuffix(base, "-non-reasoning")
		nonReasoning = true
	}
	normalized := vPairRe.ReplaceAllString(base, "v$1.$2")
	normalized = slugPairRe.ReplaceAllString(normalized, "-$1.$2")
	if nonReasoning {
		// Non-reasoning is an effort variant of the same model, never part of
		// the project model id.
		return normalized
	}
	return normalized
}

type recoveredRecord struct {
	slug    string
	score   float64
	release string
	variant string
	cpMeta  map[string]any
}

// RecoveryResult reports what the deprecated-model recovery step did.
type RecoveryResult struct {
	Vanished  []string `json:"-"`
	Recovered []string `json:"-"`
	Dead      []string `json:"-"`
	Failed    []string `json:"-"`
	Added     int      `json:"added"`
	Skipped   string   `json:"skipped,omitempty"`
}

func boolOrPresent(m map[string]any, key string) any {
	if v, ok := m[key]; ok {
		return v
	}
	return false
}

func copyMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func titleSlug(slug string) string {
	words := strings.Fields(strings.ReplaceAll(slug, "-", " "))
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

func pythonListString(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = "'" + strings.ReplaceAll(s, "'", "\\'") + "'"
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func recoveredTB(pRaw map[string]any) (float64, string, bool) {
	if scores := asMap(pRaw["scores"]); scores != nil {
		if v, ok := scores["terminalbench-4-1"]; ok && v != nil {
			if f, okf := asFloat(v); okf {
				return f, "4.1", true
			}
		}
	}
	if v, ok := pRaw["terminalBench40"]; ok && v != nil {
		if f, okf := asFloat(v); okf {
			return f, "4.0", true
		}
	}
	if scores := asMap(pRaw["scores"]); scores != nil {
		if v, ok := scores["terminalbench-4-0"]; ok && v != nil {
			if f, okf := asFloat(v); okf {
				return f, "4.0", true
			}
		}
	}
	return 0, "", false
}

// RecoverDeprecated probes model detail pages for slugs that vanished from the
// leaderboard payload and restores deprecated models with detail-page scores.
func RecoverDeprecated(snap, prior *Snapshot, dryRun bool) (RecoveryResult, error) {
	res := RecoveryResult{}
	if snap == nil || prior == nil {
		return res, errors.New("snapshot and prior are required")
	}
	nowSlugs := snap.ModelSlugs()
	oldSlugs := prior.ModelSlugs()
	for slug := range oldSlugs {
		if !nowSlugs[slug] {
			res.Vanished = append(res.Vanished, slug)
		}
	}
	sort.Strings(res.Vanished)
	if len(res.Vanished) == 0 {
		return res, nil
	}
	if dryRun {
		res.Skipped = "dry-run"
		return res, nil
	}

	type probeResult struct {
		slug   string
		rec    *recoveredRecord
		dead   bool
		failed bool
	}
	results := make([]probeResult, len(res.Vanished))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, slug := range res.Vanished {
		wg.Add(1)
		go func(i int, slug string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			body, status, err := detailFetch(fmt.Sprintf(ModelURLFmt, slug), 45*time.Second, 2)
			if err != nil {
				results[i] = probeResult{slug: slug, failed: true}
				return
			}
			if status != http.StatusOK {
				results[i] = probeResult{slug: slug, dead: true}
				return
			}
			score, release, variant, ok := extractMeta(string(body), slug)
			if !ok {
				results[i] = probeResult{slug: slug, dead: true}
				return
			}
			results[i] = probeResult{rec: &recoveredRecord{
				slug: slug, score: round4(score), release: release, variant: variant,
				cpMeta: extractCostAndPrices(string(body), slug),
			}}
		}(i, slug)
	}
	wg.Wait()
	for _, r := range results {
		switch {
		case r.failed:
			res.Failed = append(res.Failed, r.slug)
		case r.dead:
			res.Dead = append(res.Dead, r.slug)
		case r.rec != nil:
			res.Recovered = append(res.Recovered, r.rec.slug)
		}
	}
	if len(res.Failed) > 0 && len(res.Recovered) == 0 {
		return res, fmt.Errorf("all %d deprecated detail probes failed (network/AA structure)", len(res.Failed))
	}
	if len(res.Recovered) == 0 {
		return res, nil
	}

	raw := snap.RawRows("aa_intelligence_index")
	existingKeys := map[string]bool{}
	for _, s := range snap.Scores {
		slug := str(s.Secondary["slug"])
		if slug == "" {
			slug = s.Model
		}
		existingKeys[s.BoardID+"::"+slug] = true
	}
	rawSlugs := map[string]bool{}
	for _, r := range raw {
		if slug := str(r["slug"]); slug != "" {
			rawSlugs[slug] = true
		}
	}
	priorInt := map[string]*Score{}
	priorTB4 := map[string]*Score{}
	for i := range prior.Scores {
		s := &prior.Scores[i]
		slug := str(s.Secondary["slug"])
		if slug == "" {
			continue
		}
		switch s.BoardID {
		case "aa_intelligence_index":
			if _, ok := priorInt[slug]; !ok {
				priorInt[slug] = s
			}
		case "aa_terminal_bench_4":
			if _, ok := priorTB4[slug]; !ok {
				priorTB4[slug] = s
			}
		}
	}
	priorRaw := map[string]map[string]any{}
	for _, r := range prior.RawRows("aa_intelligence_index") {
		if slug := str(r["slug"]); slug != "" {
			if _, ok := priorRaw[slug]; !ok {
				priorRaw[slug] = r
			}
		}
	}

	checkedAt := snap.CollectedAt
	if checkedAt == "" {
		checkedAt = time.Now().Format("2006-01-02")
	}
	added := 0
	var recoveredSlugs []string
	for _, pr := range results {
		rec := pr.rec
		if rec == nil {
			continue
		}
		slug := rec.slug
		if existingKeys["aa_intelligence_index::"+slug] {
			continue
		}
		pInt := priorInt[slug]
		pRaw := priorRaw[slug]
		if pRaw == nil {
			pRaw = map[string]any{}
		}
		modelID := ""
		if pInt != nil {
			modelID = pInt.Model
		}
		if modelID == "" {
			modelID = slugToModelID(slug)
		}
		label := firstNonEmpty(str(pRaw["shortName"]), str(pRaw["name"]))
		if label == "" && pInt != nil {
			label = pInt.VariantLabel
		}
		if label == "" {
			if rec.release != "" && rec.variant != "" {
				label = fmt.Sprintf("%s (%s)", rec.release, rec.variant)
			} else {
				label = titleSlug(slug)
			}
		}
		sec := map[string]any{
			"slug":                         slug,
			"shortName":                    label,
			"intelligenceIndexIsEstimated": boolOrPresent(pRaw, "intelligenceIndexIsEstimated"),
			"recoveredFrom":                fmt.Sprintf(ModelURLFmt, slug),
			"recoveryNote":                 "AA /leaderboards/models 不再收录（多为 deprecated），但详情页仍保留 Intelligence 分数；由 aa_recover_deprecated.py 补回。",
		}
		for _, k := range []string{"effort", "costPerTaskUsd", "price1mInputTokens", "price1mOutputTokens", "cacheHitPrice", "terminalBench40"} {
			if rec.cpMeta[k] != nil {
				sec[k] = rec.cpMeta[k]
			} else if pInt != nil {
				if v, ok := pInt.Secondary[k]; ok && v != nil {
					sec[k] = v
				}
			}
		}
		snap.Scores = append(snap.Scores, Score{
			BoardID: "aa_intelligence_index", Model: modelID, VariantLabel: label,
			Score: rec.score, Source: fmt.Sprintf(ModelURLFmt, slug), CheckedAt: checkedAt, Secondary: sec,
		})
		existingKeys["aa_intelligence_index::"+slug] = true

		tbVal, tbVer, tbOK := recoveredTB(pRaw)
		if !rawSlugs[slug] {
			rawEntry := map[string]any{
				"slug":                         slug,
				"name":                         firstNonEmpty(str(pRaw["name"]), label),
				"shortName":                    label,
				"intelligenceIndex":            rec.score,
				"intelligenceIndexIsEstimated": boolOrPresent(pRaw, "intelligenceIndexIsEstimated"),
				"recovered":                    true,
			}
			for _, k := range []string{"terminalBench40", "intelligenceIndexCostPerTask", "price1mInputTokens", "price1mOutputTokens", "cacheHitPrice"} {
				if k == "intelligenceIndexCostPerTask" && rec.cpMeta["costPerTaskUsd"] != nil {
					rawEntry[k] = rec.cpMeta["costPerTaskUsd"]
				} else if rec.cpMeta[k] != nil {
					rawEntry[k] = rec.cpMeta[k]
				} else if pRaw[k] != nil {
					rawEntry[k] = pRaw[k]
				}
			}
			if tbOK && tbVer == "4.1" {
				rawEntry["scores"] = map[string]any{"terminalbench-4-1": tbVal}
			}
			raw = append(raw, rawEntry)
			rawSlugs[slug] = true
		}
		if pTB4 := priorTB4[slug]; pTB4 != nil && tbOK && !existingKeys["aa_terminal_bench_4::"+slug] {
			secTB4 := copyMap(pTB4.Secondary)
			secTB4["terminalBench40Fraction"] = tbVal
			secTB4["terminalBenchVersion"] = tbVer
			snap.Scores = append(snap.Scores, Score{
				Model: modelID, BoardID: "aa_terminal_bench_4",
				VariantLabel: "Artificial Analysis - " + label,
				Score:        round4(tbVal * 100), Secondary: secTB4,
				Source: fmt.Sprintf(ModelURLFmt, slug), CheckedAt: checkedAt,
				Note: fmt.Sprintf("AA 自家 harness 独立实测的 Terminal-Bench %s（fraction×100）；由 aa_recover_deprecated.py 沿用上期载荷补回。", tbVerOrUnknown(tbVer)),
			})
			existingKeys["aa_terminal_bench_4::"+slug] = true
		}
		added++
		recoveredSlugs = append(recoveredSlugs, slug)
	}
	if added > 0 {
		snap.RawRecords["aa_intelligence_index"] = raw
		if snap.Extraction == nil {
			snap.Extraction = map[string]any{}
		}
		counts := asMap(snap.Extraction["counts"])
		if counts == nil {
			counts = map[string]any{}
		}
		counts["recoveredDeprecated"] = added
		snap.Extraction["counts"] = counts
		snap.Extraction["recoveryNote"] = fmt.Sprintf("aa_recover_deprecated.py 补回 %d 个 deprecated 模型（AA API 榜已剔除但详情页仍有分）：%s", added, pythonListString(recoveredSlugs))
	}
	res.Added = added
	res.Recovered = recoveredSlugs
	// Keep dead/failed counts meaningful without exposing raw failure noise.
	res.Dead = append([]string{}, res.Dead...)
	res.Failed = append([]string{}, res.Failed...)
	return res, nil
}
