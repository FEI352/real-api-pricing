// Package tasktime ports scripts/or_tasktime.py: tokens-per-task from AA model
// pages and current p50 throughput/latency from OpenRouter model pages.
package tasktime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FEI352/real-api-pricing/internal/compute"
	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	ModelsURL = "https://openrouter.ai/api/v1/models"
	ORPage    = "https://openrouter.ai/%s"
	AAPage    = "https://artificialanalysis.ai/models/%s"
	UA        = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	Timeout   = 30 * time.Second
	Workers   = 6
)

// Options mirrors or_tasktime.py CLI flags.
type Options struct {
	Root         string
	Limit        int
	Show         bool
	Out          string
	NoLatency    bool
	NoCache      bool
	Model        string
	RefreshCache bool
}

// Result is the compact JSON summary.
type Result struct {
	OK           bool   `json:"ok"`
	Out          string `json:"out,omitempty"`
	Pairs        int    `json:"pairs"`
	Models       int    `json:"models"`
	AATokens     int    `json:"aaTokens"`
	MatchedOR    int    `json:"matchedOpenRouter"`
	NoAATokens   int    `json:"noAaTokens"`
	AA_Snapshot  string `json:"aaSnapshot,omitempty"`
}

var (
	latRe  = regexp.MustCompile(`\\?"p50_latency\\?":\s*([0-9]+(?:\.[0-9]+)?)`)
	tpRe   = regexp.MustCompile(`\\?"p50_throughput\\?":\s*([0-9]+(?:\.[0-9]+)?)`)
	provRe = regexp.MustCompile(`\\"provider_display_name\\":\\"([^"\\]+)\\"`)
	statsRe = regexp.MustCompile(`\\"stats\\":\{\\"endpoint_id\\":\\"[^"\\]*\\",\\"latency_metric\\":\\"[^"\\]*\\",\\"p50_latency\\":([0-9.]+),.*?\\"p50_throughput\\":([0-9.]+)`)
	dateRe = regexp.MustCompile(`scores-aa-round\d+-(\d{4}-\d{2}-\d{2})\.json$`)
	normRe = regexp.MustCompile(`[^a-z0-9]+`)
	uuidRe = regexp.MustCompile(`^[0-9a-f-]{36}$`)
	effortSuffixRe = regexp.MustCompile(`-(?:xhigh|high|medium|low|non-reasoning|minimal|max)$`)
	taskBlockRe = regexp.MustCompile(`"intelligenceIndexOutputTokensPerTask"\s*:\s*(\{[^}]+\})`)
	costRe = regexp.MustCompile(`"cost"\s*:\s*\{\s*"total"\s*:\s*([0-9.]+)`)
	provSpanRe = regexp.MustCompile(`"provider_display_name":"([^"]+)"`)
	epNameRe = regexp.MustCompile(`"([0-9a-f-]{36})":"([^"]+)"`)
	epStatsRe = regexp.MustCompile(`"stats":\{("endpoint_id":"([0-9a-f-]{36})","latency_metric":"[^"]*"[^}]*"p50_throughput":([0-9.]+)[^}]*)\}`)
	p50LatRe = regexp.MustCompile(`"p50_latency":([0-9.]+)`)
	p75Re = regexp.MustCompile(`"p75_throughput":([0-9.]+)`)
	p90Re = regexp.MustCompile(`"p90_throughput":([0-9.]+)`)
	reqRe = regexp.MustCompile(`"throughput_request_count":([0-9]+)`)
	reqRe2 = regexp.MustCompile(`"request_count":([0-9]+)`)
)

var orAliases = map[string]string{
	"mistral-large-4":             "mistralai/mistral-large-4-0",
	"deepseek-v4-1-flash-max":     "deepseek/deepseek-v4.1-flash-1214",
	"deepseek-v4-1-flash-1214":    "deepseek/deepseek-v4.1-flash-1214",
	"deepseek-v4-1-flash-1017":    "deepseek/deepseek-v4.1-flash-1214",
	"deepseek-v4-1-flash-1017-high": "deepseek/deepseek-v4.1-flash-1214",
	"deepseek-v4-1-flash-1017-non-reasoning": "deepseek/deepseek-v4.1-flash-1214",
}

func norm(name string) string {
	s := normRe.ReplaceAllString(strings.ToLower(name), "-")
	return strings.Trim(s, "-")
}

func get(url string) (string, error) {
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("User-Agent", UA)
		req.Header.Set("Accept", "*/*")
		client := &http.Client{Timeout: Timeout}
		resp, err := client.Do(req)
		if err == nil {
			b, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if rerr == nil && resp.StatusCode == 200 {
				return string(b), nil
			}
			if rerr != nil { last = rerr } else { last = fmt.Errorf("HTTP %d", resp.StatusCode) }
		} else {
			last = err
		}
		time.Sleep(time.Duration(attempt+1) * 1500 * time.Millisecond)
	}
	return "", fmt.Errorf("GET %s failed: %v", url, last)
}

func cacheDir(root string) string { return filepath.Join(root, "_build", "or-tasktime-cache") }
func cachePath(root, prefix, slug string) string {
	return filepath.Join(cacheDir(root), fmt.Sprintf("%s-%s.json", prefix, strings.ReplaceAll(slug, "/", "__")))
}
func readCache(root, prefix, slug string) map[string]any {
	b, err := os.ReadFile(cachePath(root, prefix, slug))
	if err != nil { return nil }
	var m map[string]any
	if json.Unmarshal(b, &m) != nil { return nil }
	return m
}
func writeCache(root, prefix, slug string, payload any) {
	_ = os.MkdirAll(cacheDir(root), 0o755)
	b, _ := json.Marshal(payload)
	_ = os.WriteFile(cachePath(root, prefix, slug), b, 0o644)
}

// LatestSnapshot loads the newest dated AA round snapshot.
func LatestSnapshot(root string) map[string]any {
	dir := filepath.Join(root, "data", "research")
	entries, _ := os.ReadDir(dir)
	best, bestPath := "", ""
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "scores-aa-round") || !strings.HasSuffix(name, ".json") { continue }
		m := dateRe.FindStringSubmatch(name)
		if m != nil && m[1] > best {
			best = m[1]
			bestPath = filepath.Join(dir, name)
		}
	}
	if bestPath == "" { return map[string]any{} }
	var doc map[string]any
	b, err := os.ReadFile(bestPath)
	if err != nil || json.Unmarshal(b, &doc) != nil { return map[string]any{} }
	return doc
}

func derivedTokens(root string) map[string]float64 {
	buckets := map[string][]float64{}
	dir := filepath.Join(root, "data", "research")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "scores-aa-") || !strings.HasSuffix(name, ".json") { continue }
		var data map[string]any
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || json.Unmarshal(b, &data) != nil { continue }
		raw, _ := data["rawRecords"].(map[string]any)
		for _, rowsAny := range raw {
			rows, ok := rowsAny.([]any); if !ok { continue }
			for _, rv := range rows {
				row, _ := rv.(map[string]any); if row == nil { continue }
				slug, _ := row["slug"].(string); if slug == "" { continue }
				rt, ok1 := numF(row["medianEndToEndResponseTimeSeconds"])
				tps, ok2 := numF(row["medianOutputTokensPerSecond"])
				if !ok2 || tps == 0 { tps, ok2 = numF(row["outputSpeed"]) }
				if ok1 && ok2 && rt > 0 && tps > 0 {
					buckets[slug] = append(buckets[slug], rt*tps)
				}
			}
		}
	}
	out := map[string]float64{}
	for slug, v := range buckets {
		if len(v) == 0 { continue }
		sort.Float64s(v)
		var med float64
		n := len(v)
		if n%2 == 1 { med = v[n/2] } else { med = (v[n/2-1] + v[n/2]) / 2 }
		out[slug] = math.Round(med*10) / 10
	}
	return out
}

func numF(v any) (float64, bool) {
	switch x := v.(type) {
	case float64: return x, true
	case int: return float64(x), true
	case json.Number:
		f, err := x.Float64(); return f, err == nil
	}
	return 0, false
}

func aaPageTokens(root, slug string, cpt *float64, modelID string) map[string]any {
	key := slug
	if cpt != nil { key = fmt.Sprintf("%s@%.4f", slug, *cpt) }
	if cached := readCache(root, "aa", key); cached != nil { return cached }
	baseSlug := effortSuffixRe.ReplaceAllString(slug, "")
	cands := []string{slug}
	if baseSlug != slug { cands = append(cands, baseSlug) }
	if uuidRe.MatchString(slug) && modelID != "" {
		mSlug := norm(modelID)
		cands = append(cands, mSlug, "tencent-"+mSlug)
	}
	seen := map[string]bool{}
	var html string
	for _, cand := range cands {
		if seen[cand] { continue }
		seen[cand] = true
		if body, err := get(fmt.Sprintf(AAPage, cand)); err == nil { html = body; break }
	}
	if html == "" { return nil }
	dec := strings.ReplaceAll(strings.ReplaceAll(html, `\"`, `"`), `\\`, `\`)
	locs := taskBlockRe.FindAllStringSubmatchIndex(dec, -1)
	type block struct { cpt *float64; obj map[string]any }
	var blocks []block
	for _, loc := range locs {
		var obj map[string]any
		if json.Unmarshal([]byte(dec[loc[2]:loc[3]]), &obj) != nil { continue }
		outVal, hasOut := numF(obj["output"])
		if !hasOut || outVal == 0 && obj["output"] == nil { 
			if _, ok := obj["output"]; !ok { continue }
		}
		start := loc[0] - 1200; if start < 0 { start = 0 }
		end := loc[1] + 400; if end > len(dec) { end = len(dec) }
		ctx := dec[start:end]
		var cptVal *float64
		costMatches := costRe.FindAllStringSubmatch(ctx, -1)
		if len(costMatches) > 0 {
			if f, err := strconv.ParseFloat(costMatches[len(costMatches)-1][1], 64); err == nil { cptVal = &f }
		}
		blocks = append(blocks, block{cptVal, obj})
	}
	if len(blocks) == 0 { return nil }
	chosen := blocks[0].obj
	if cpt != nil {
		for _, b := range blocks {
			if b.cpt != nil && math.Abs(*b.cpt-*cpt) < 0.002 { chosen = b.obj; break }
		}
	}
	outVal, _ := numF(chosen["output"])
	reasonVal, _ := numF(chosen["reasoning"])
	answerVal, _ := numF(chosen["answer"])
	record := map[string]any{
		"tokens_per_task": round1(outVal),
		"reasoning_tokens": round1(reasonVal),
		"answer_tokens": round1(answerVal),
	}
	writeCache(root, "aa", key, record)
	return record
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// ParseEndpoints parses OpenRouter model page stats.
func ParseEndpoints(text string) (latencyMs, tps float64, provider string, endpoints []map[string]any, ok bool) {
	dec := strings.ReplaceAll(strings.ReplaceAll(text, `\"`, `"`), `\\`, `\`)
	type provSpan struct { name string; pos int }
	var provSpans []provSpan
	for _, loc := range provSpanRe.FindAllStringSubmatchIndex(dec, -1) {
		provSpans = append(provSpans, provSpan{dec[loc[2]:loc[3]], loc[0]})
	}
	epNames := map[string]string{}
	for _, m := range epNameRe.FindAllStringSubmatch(dec, -1) {
		epNames[m[1]] = m[2]
	}
	for _, m := range epStatsRe.FindAllStringSubmatchIndex(dec, -1) {
		body := dec[m[2]:m[3]]
		eid := dec[m[4]:m[5]]
		tpsVal, _ := strconv.ParseFloat(dec[m[6]:m[7]], 64)
		latM := p50LatRe.FindStringSubmatch(body)
		if latM == nil { continue }
		lat, _ := strconv.ParseFloat(latM[1], 64)
		var p75, p90, reqs any
		if x := p75Re.FindStringSubmatch(body); x != nil { f, _ := strconv.ParseFloat(x[1], 64); p75 = round1(f) }
		if x := p90Re.FindStringSubmatch(body); x != nil { f, _ := strconv.ParseFloat(x[1], 64); p90 = round1(f) }
		if x := reqRe.FindStringSubmatch(body); x != nil { n, _ := strconv.Atoi(x[1]); reqs = n } else if x := reqRe2.FindStringSubmatch(body); x != nil { n, _ := strconv.Atoi(x[1]); reqs = n }
		owner := ""
		for _, ps := range provSpans {
			if ps.pos < m[0] { owner = ps.name } else { break }
		}
		slug, hasSlug := epNames[eid]
		var slugAny any
		if hasSlug { slugAny = slug }
		providerName := owner
		if providerName == "" {
			if hasSlug { providerName = slug } else { providerName = "Unknown" }
		}
		endpoints = append(endpoints, map[string]any{
			"provider": providerName,
			"slug": slugAny,
			"p50_tps": round1(tpsVal),
			"p75_tps": p75,
			"p90_tps": p90,
			"p50_latency_ms": round1(lat),
			"requests": reqs,
		})
	}
	if len(endpoints) == 0 {
		// legacy fallback
		var names []provSpan
		for _, loc := range provRe.FindAllStringSubmatchIndex(text, -1) {
			names = append(names, provSpan{text[loc[2]:loc[3]], loc[0]})
		}
		type row struct { tps, lat float64; prov string }
		var rows []row
		for _, m := range statsRe.FindAllStringSubmatchIndex(text, -1) {
			lat, _ := strconv.ParseFloat(text[m[2]:m[3]], 64)
			tp, _ := strconv.ParseFloat(text[m[4]:m[5]], 64)
			owner := ""
			for _, n := range names { if n.pos < m[0] { owner = n.name } }
			rows = append(rows, row{tp, lat, owner})
		}
		if len(rows) == 0 { return 0, 0, "", nil, false }
		sort.Slice(rows, func(i, j int) bool { if rows[i].tps != rows[j].tps { return rows[i].tps > rows[j].tps }; return rows[i].lat < rows[j].lat })
		return rows[0].lat, rows[0].tps, rows[0].prov, []map[string]any{}, true
	}
	sort.Slice(endpoints, func(i, j int) bool {
		a, b := endpoints[i], endpoints[j]
		at, _ := numF(a["p50_tps"]); bt, _ := numF(b["p50_tps"])
		if at != bt { return at > bt }
		al, _ := numF(a["p50_latency_ms"]); bl, _ := numF(b["p50_latency_ms"])
		return al < bl
	})
	best := endpoints[0]
	bl, _ := numF(best["p50_latency_ms"])
	bt, _ := numF(best["p50_tps"])
	prov, _ := best["provider"].(string)
	return bl, bt, prov, endpoints, true
}

// ORStats fetches and caches OpenRouter stats for a slug.
func ORStats(root, slug string) map[string]any {
	if cached := readCache(root, "or", slug); cached != nil {
		if _, ok := cached["endpoints"]; ok { return cached }
	}
	html, err := get(fmt.Sprintf(ORPage, slug))
	if err != nil { return nil }
	lat, tps, prov, endpoints, ok := ParseEndpoints(html)
	if !ok { return nil }
	record := map[string]any{
		"or_id": slug,
		"p50_latency_ms": lat,
		"p50_throughput_tps": tps,
		"provider": prov,
		"endpoints": endpoints,
	}
	writeCache(root, "or", slug, record)
	return record
}

// BuildORIndex mirrors build_or_index.
func BuildORIndex(models []map[string]any) map[string]map[string]any {
	index := map[string]map[string]any{}
	setdefault := func(k string, m map[string]any) { if _, ok := index[k]; !ok { index[k] = m } }
	for _, model := range models {
		mid := strings.ToLower(strings.TrimSpace(fmt.Sprint(model["id"])))
		if mid == "<nil>" { mid = "" }
		if strings.Contains(mid, ":") { continue }
		canon, _ := model["canonical_slug"].(string)
		canon = strings.ToLower(strings.TrimSpace(canon))
		for _, key := range []string{mid, canon} {
			if key == "" { continue }
			index[key] = model
			parts := strings.Split(key, "/")
			tail := parts[len(parts)-1]
			setdefault(tail, model)
			setdefault(norm(key), model)
			setdefault(norm(tail), model)
		}
	}
	return index
}

func orPick(model, slug string, index map[string]map[string]any) map[string]any {
	alias := orAliases[model]
	if alias == "" { alias = orAliases[slug] }
	if alias != "" {
		if hit, ok := index[alias]; ok { return hit }
	}
	for _, key := range []string{norm(slug), strings.ToLower(slug), norm(model), strings.ToLower(model), norm(model) + "-0", strings.ToLower(model) + "-0"} {
		if hit, ok := index[key]; ok { return hit }
	}
	return nil
}

// Run executes the tasktime refresh.
func Run(opts Options) (Result, error) {
	root := opts.Root
	res := Result{OK: true}
	if opts.NoCache || opts.RefreshCache {
		_ = os.RemoveAll(cacheDir(root))
	}
	_ = os.MkdirAll(cacheDir(root), 0o755)
	if opts.Show {
		dir := filepath.Join(root, "data", "research")
		if opts.Out != "" {
			b, _ := os.ReadFile(opts.Out)
			fmt.Print(string(b)); res.Out = opts.Out; return res, nil
		}
		entries, _ := os.ReadDir(dir)
		var names []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "or-tasktime-") && strings.HasSuffix(e.Name(), ".json") { names = append(names, e.Name()) }
		}
		if len(names) == 0 { return res, fmt.Errorf("no map yet") }
		sort.Strings(names)
		b, _ := os.ReadFile(filepath.Join(dir, names[len(names)-1]))
		fmt.Print(string(b))
		res.Out = filepath.Join(dir, names[len(names)-1])
		return res, nil
	}
	snapshot := LatestSnapshot(root)
	snapCollected, _ := snapshot["collectedAt"].(string)
	res.AA_Snapshot = snapCollected
	pairs, err := compute.ActiveAAPairs(root)
	if err != nil { return res, err }
	if opts.Model != "" {
		kw := strings.ToLower(opts.Model)
		var filtered []compute.AAPair
		for _, p := range pairs { if strings.Contains(strings.ToLower(p.Model), kw) { filtered = append(filtered, p) } }
		pairs = filtered
	}
	if opts.Limit > 0 && len(pairs) > opts.Limit { pairs = pairs[:opts.Limit] }
	res.Pairs = len(pairs)

	type pairKey struct { model, slug string; cpt *float64 }
	slugPairs := make([]pairKey, 0, len(pairs))
	seen := map[string]bool{}
	for _, p := range pairs {
		k := fmt.Sprintf("%s\x00%s\x00%v", p.Model, p.Slug, p.CostPerTask)
		if seen[k] { continue }
		seen[k] = true
		slugPairs = append(slugPairs, pairKey{p.Model, p.Slug, p.CostPerTask})
	}
	sort.Slice(slugPairs, func(i, j int) bool {
		a, b := slugPairs[i], slugPairs[j]
		if a.model != b.model { return a.model < b.model }
		if a.slug != b.slug { return a.slug < b.slug }
		ac, bc := -1.0, -1.0
		if a.cpt != nil { ac = *a.cpt }
		if b.cpt != nil { bc = *b.cpt }
		return ac < bc
	})

	type tokKey struct { model, slug string; cpt *float64 }
	aaTokens := map[string]map[string]any{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, Workers)
	keyOf := func(model, slug string, cpt *float64) string {
		c := "nil"
		if cpt != nil { c = fmt.Sprintf("%.6f", *cpt) }
		return model + "::" + slug + "::" + c
	}
	for _, sp := range slugPairs {
		sp := sp
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done(); defer func(){ <-sem }()
			rec := aaPageTokens(root, sp.slug, sp.cpt, sp.model)
			if rec != nil {
				mu.Lock(); aaTokens[keyOf(sp.model, sp.slug, sp.cpt)] = rec; mu.Unlock()
			}
		}()
	}
	wg.Wait()
	res.AATokens = len(aaTokens)

	// OpenRouter index
	modelsJSON, err := get(ModelsURL)
	if err != nil { return res, err }
	var modelsDoc struct{ Data []map[string]any `json:"data"` }
	if err := json.Unmarshal([]byte(modelsJSON), &modelsDoc); err != nil { return res, err }
	orIndex := BuildORIndex(modelsDoc.Data)
	picked := map[string]map[string]any{}
	for _, p := range pairs {
		if _, ok := picked[p.Model]; ok { continue }
		hit := orPick(p.Model, p.Slug, orIndex)
		if hit != nil { picked[p.Model] = hit }
	}
	res.MatchedOR = len(picked)
	orStatsByModel := map[string]map[string]any{}
	// deterministic order for fetch
	var pickedModels []string
	for m := range picked { pickedModels = append(pickedModels, m) }
	sort.Strings(pickedModels)
	for _, model := range pickedModels {
		model := model
		wg.Add(1); sem <- struct{}{}
		go func() {
			defer wg.Done(); defer func(){ <-sem }()
			slug, _ := picked[model]["id"].(string)
			rec := ORStats(root, slug)
			if rec != nil { mu.Lock(); orStatsByModel[model] = rec; mu.Unlock() }
		}()
	}
	wg.Wait()

	derived := derivedTokens(root)
	byModelSlug := map[string]map[string]any{}
	var noAA []string
	// preserve pair order: pairs list is first occurrence by model then sorted? Python iterates pairs order from aa_pairs, which is active record order.
	// We keep slugPairs sorted as Python sorted slug_cpts, but pairs iteration uses original order from aa_pairs.
	for _, p := range pairs {
		tokens := aaTokens[keyOf(p.Model, p.Slug, p.CostPerTask)]
		source := "aa-page"
		if tokens == nil {
			if d, ok := derived[p.Slug]; ok {
				tokens = map[string]any{"tokens_per_task": d}
				source = "aa-columns"
			}
		}
		orRow := orStatsByModel[p.Model]
		if tokens == nil || orRow == nil {
			if tokens == nil { noAA = append(noAA, fmt.Sprintf("%s (%s)", p.Model, p.Slug)) }
			continue
		}
		key := p.Model + "::" + p.Slug
		if _, exists := byModelSlug[key]; exists { continue }
		tpsVal, _ := numF(orRow["p50_throughput_tps"])
		latMs, _ := numF(orRow["p50_latency_ms"])
		tokVal, _ := numF(tokens["tokens_per_task"])
		generation := tokVal / tpsVal
		latency := 0.0
		if !opts.NoLatency { latency = latMs / 1000.0 }
		row := map[string]any{
			"aa_slug": p.Slug,
			"tokens_per_task": tokVal,
			"tokens_source": source,
			"reasoning_tokens": tokens["reasoning_tokens"],
			"answer_tokens": tokens["answer_tokens"],
			"or_id": orRow["or_id"],
			"or_url": fmt.Sprintf("https://openrouter.ai/%v", orRow["or_id"]),
			"or_provider": orRow["provider"],
			"p50_latency_ms": latMs,
			"p50_throughput_tps": tpsVal,
			"latency_used_s": round2(latency),
			"generation_s": round2(generation),
			"task_time_s": round2(latency + generation),
			"or_endpoints": orRow["endpoints"],
		}
		byModelSlug[key] = row
	}
	byModel := map[string]map[string]any{}
	var slugKeys []string
	for k := range byModelSlug { slugKeys = append(slugKeys, k) }
	sort.Strings(slugKeys)
	for _, k := range slugKeys {
		model := strings.SplitN(k, "::", 2)[0]
		if _, ok := byModel[model]; !ok { byModel[model] = byModelSlug[k] }
	}
	stamp := time.Now().Format("2006-01-02")
	outPath := opts.Out
	if outPath == "" { outPath = filepath.Join(root, "data", "research", fmt.Sprintf("or-tasktime-%s.json", stamp)) }
	for _, row := range byModelSlug { row["collected_at"] = stamp }
	if opts.Model != "" {
		baseFile := outPath
		if _, err := os.Stat(outPath); err != nil {
			dir := filepath.Join(root, "data", "research")
			entries, _ := os.ReadDir(dir)
			var names []string
			for _, e := range entries { if strings.HasPrefix(e.Name(), "or-tasktime-") && strings.HasSuffix(e.Name(), ".json") { names = append(names, e.Name()) } }
			if len(names) > 0 { sort.Strings(names); baseFile = filepath.Join(dir, names[len(names)-1]) }
		}
		if b, err := os.ReadFile(baseFile); err == nil {
			var prev map[string]any
			if json.Unmarshal(b, &prev) == nil {
				kw := strings.ToLower(opts.Model)
				mergedSlug := map[string]any{}
				if old, ok := prev["byModelSlug"].(map[string]any); ok {
					for k, v := range old {
						if !strings.Contains(strings.ToLower(strings.SplitN(k, "::", 2)[0]), kw) { mergedSlug[k] = v }
					}
				}
				for k, v := range byModelSlug { mergedSlug[k] = v }
				byModelSlug = map[string]map[string]any{}
				for k, v := range mergedSlug { byModelSlug[k], _ = v.(map[string]any) }
				// keep sorted in JSON via map encoding (Go sorts keys)
				mergedModel := map[string]any{}
				if old, ok := prev["byModel"].(map[string]any); ok {
					for k, v := range old { if !strings.Contains(strings.ToLower(k), kw) { mergedModel[k] = v } }
				}
				for k, v := range byModel { mergedModel[k] = v }
				byModel = map[string]map[string]any{}
				for k, v := range mergedModel { byModel[k], _ = v.(map[string]any) }
			}
		}
	}
	// normalize keys to sorted objects with deterministic map encoding
	formula := "task_time_s = p50_latency_ms/1000 + tokens_per_task / p50_throughput_tps"
	if opts.NoLatency { formula += "   [latency term disabled]" }
	sort.Strings(noAA)
	payload := map[string]any{
		"collectedAt": stamp,
		"aaSnapshot": snapCollected,
		"formula": formula,
		"tokensSource": "AA model pages — intelligenceIndexOutputTokensPerTask.output",
		"throughputSource": "OpenRouter model pages — p50_throughput (30-minute window)",
		"byModelSlug": byModelSlug,
		"byModel": byModel,
		"noAaTokens": noAA,
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil { return res, err }
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(payload); err != nil { return res, err }
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if err := project.WriteAtomic(outPath, b, 0o644); err != nil { return res, err }
	res.Out = outPath
	res.Models = len(byModel)
	res.NoAATokens = len(noAA)
	return res, nil
}
