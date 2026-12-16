// Package probe ports scripts/probe_sources.py: live AA + OpenRouter probing and
// local/deployed snapshot parity checks for one model.
package probe

import (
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
	"time"

	"github.com/FEI352/real-api-pricing/internal/aa"
	"github.com/FEI352/real-api-pricing/internal/tasktime"
)

const (
	ua      = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	orModels = "https://openrouter.ai/api/v1/models"
	aaModels = "https://artificialanalysis.ai/leaderboards/models"
	deploySite = "/var/www/real-plan/data/site.json"
)

type aaRow struct {
	Name           string   `json:"name"`
	II             *float64 `json:"ii"`
	TB4Pct         *float64 `json:"tb4_pct"`
	CptUSD         *float64 `json:"cpt_usd"`
	TokensPerTask  *float64 `json:"tokens_per_task"`
	ReasoningTok   *float64 `json:"reasoning_tokens"`
	AnswerTok      *float64 `json:"answer_tokens"`
	PriceIn        any      `json:"price_in"`
	PriceOut       any      `json:"price_out"`
	PriceCache     any      `json:"price_cache"`
}

type orEndpoint struct {
	EndpointID    string  `json:"endpoint_id"`
	Label         string  `json:"label"`
	P50LatencyMs  float64 `json:"p50_latency_ms"`
	P50Tps        float64 `json:"p50_tps"`
}

type pricingTier struct {
	Provider  any     `json:"provider"`
	Tag       string  `json:"tag"`
	InMTok    *float64 `json:"in_mtok"`
	OutMTok   *float64 `json:"out_mtok"`
	CacheMTok *float64 `json:"cache_mtok"`
}

type orResult struct {
	ORID         any          `json:"or_id"`
	Best         any          `json:"best"`
	Endpoints    []orEndpoint `json:"endpoints"`
	PricingTiers []pricingTier `json:"pricing_tiers"`
}

type localCfg struct {
	Variant       any     `json:"variant"`
	Effort        any     `json:"reasoning_effort"`
	Score         any     `json:"score"`
	AACpt         any     `json:"mean_cost_usd_per_task"`
	BenchmarkList any     `json:"benchmark_list_price"`
	Tps           any     `json:"output_speed_tps"`
	Time          any     `json:"response_time_seconds"`
}

type localPointRow struct {
	ID        string   `json:"id"`
	Yi        any      `json:"yi"`
	Real      float64  `json:"real"`
	SubCPT    *float64 `json:"sub_cpt"`
	Tps       any      `json:"tps"`
	Time      any      `json:"time"`
	Deploy    string   `json:"deploy"`
}

type Result struct {
	OK        bool             `json:"ok"`
	Model     string           `json:"model"`
	AALive    []aaRow          `json:"aa_live"`
	ORLive    orResult         `json:"or_live"`
	LocalCfgs []localCfg       `json:"local_configs"`
	LocalPts  []localPointRow  `json:"local_points"`
	Error     string           `json:"error,omitempty"`
}

func normKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') { b.WriteRune(r) }
	}
	return b.String()
}

func httpGet(url string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("User-Agent", ua)
		resp, err := client.Do(req)
		if err == nil {
			b, rerr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if rerr == nil && resp.StatusCode == 200 { return string(b), nil }
			if rerr != nil { last = rerr } else { last = fmt.Errorf("HTTP %d", resp.StatusCode) }
		} else { last = err }
		time.Sleep(time.Second)
	}
	return "", last
}

func numPtr(v any) *float64 {
	switch x := v.(type) {
	case float64: return &x
	case int: f := float64(x); return &f
	case json.Number: if f, err := x.Float64(); err == nil { return &f }
	}
	return nil
}

func roundPtr(v float64, nd int) *float64 {
	p := math.Pow10(nd)
	r := math.Round(v*p) / p
	return &r
}

// Run probes live AA + OpenRouter and compares local/deployed data.
func Run(root, model, orSlug, aaSlug string) (Result, error) {
	res := Result{OK: true, Model: model}
	aaKey := normKey(aaSlug)
	if aaKey == "" { aaKey = normKey(model) }
	// [1] live AA
	var aaRows []map[string]any
	if html, err := httpGet(aaModels); err == nil {
		if rows, err := aa.ParseModelsHTML(html, map[string]string{}); err == nil { aaRows = rows }
	}
	baseSlug := regexp.MustCompile(`-(?:xhigh|high|medium|low|non-reasoning|minimal|max)$`).ReplaceAllString(
		func() string { if aaSlug != "" { return aaSlug }; return strings.ReplaceAll(model, ".", "-") }(), "")
	type tokBlock struct { cpt *float64; tok, reasoning, answer float64 }
	var blocks []tokBlock
	taskRe := regexp.MustCompile(`"intelligenceIndexOutputTokensPerTask"\s*:\s*(\{[^}]+\})`)
	costRe := regexp.MustCompile(`"cost"\s*:\s*\{\s*"total"\s*:\s*([0-9.]+)`)
	for _, cand := range []string{baseSlug, "tencent-" + baseSlug} {
		mhtml, err := httpGet(fmt.Sprintf(aa.ModelURLFmt, cand))
		if err != nil { continue }
		dec := strings.ReplaceAll(strings.ReplaceAll(mhtml, `\"`, `"`), `\\`, `\`)
		for _, loc := range taskRe.FindAllStringSubmatchIndex(dec, -1) {
			var obj map[string]any
			if json.Unmarshal([]byte(dec[loc[2]:loc[3]]), &obj) != nil { continue }
			tok := numPtr(obj["output"]); if tok == nil { continue }
			ctxStart := loc[0] - 1200; if ctxStart < 0 { ctxStart = 0 }
			ctxEnd := loc[1] + 400; if ctxEnd > len(dec) { ctxEnd = len(dec) }
			var cpt *float64
			cms := costRe.FindAllStringSubmatch(dec[ctxStart:ctxEnd], -1)
			if len(cms) > 0 { if f, err := strconv.ParseFloat(cms[len(cms)-1][1], 64); err == nil { cpt = &f } }
			reason := numPtr(obj["reasoning"]); ans := numPtr(obj["answer"])
			rv, av := 0.0, 0.0
			if reason != nil { rv = *reason }; if ans != nil { av = *ans }
			blocks = append(blocks, tokBlock{cpt, *tok, rv, av})
		}
		if len(blocks) > 0 { break }
	}
	for _, r := range aaRows {
		cand := normKey(fmt.Sprint(func() string {
			if s, ok := r["slug"].(string); ok && s != "" { return s }
			if s, ok := r["shortName"].(string); ok && s != "" { return s }
			if s, ok := r["name"].(string); ok { return s }
			return ""
		}()))
		if !strings.Contains(cand, aaKey) && !strings.Contains(strings.ToLower(cand), strings.ToLower(aaSlug)) { continue }
		// also accept containment either direction when aaKey non-empty
		if aaKey != "" && !strings.Contains(cand, aaKey) { continue }
		tb4Any := r["terminalBench40"]
		if tb4Any == nil {
			if sc := r["scores"].(map[string]any); sc != nil { tb4Any = sc["terminalbench-4-0"] }
		}
		cptPtr := numPtr(r["intelligenceIndexCostPerTask"])
		matched := (*tokBlock)(nil)
		if cptPtr != nil {
			for i := range blocks {
				if blocks[i].cpt != nil && math.Abs(*blocks[i].cpt-*cptPtr) < 0.002 { matched = &blocks[i]; break }
			}
		}
		name, _ := r["shortName"].(string)
		if name == "" { name, _ = r["name"].(string) }
		row := aaRow{Name: name, PriceIn: r["price1mInputTokens"], PriceOut: r["price1mOutputTokens"], PriceCache: r["cacheHitPrice"]}
		if p := numPtr(r["intelligenceIndex"]); p != nil { row.II = roundPtr(*p, 4) }
		if p := numPtr(tb4Any); p != nil { row.TB4Pct = roundPtr(*p*100, 4) }
		if cptPtr != nil { row.CptUSD = roundPtr(*cptPtr, 4) }
		if matched != nil {
			row.TokensPerTask = roundPtr(matched.tok, 1)
			row.ReasoningTok = roundPtr(matched.reasoning, 1)
			row.AnswerTok = roundPtr(matched.answer, 1)
		}
		res.AALive = append(res.AALive, row)
	}
	sort.Slice(res.AALive, func(i, j int) bool {
		ai, aj := -1.0, -1.0
		if res.AALive[i].II != nil { ai = *res.AALive[i].II }
		if res.AALive[j].II != nil { aj = *res.AALive[j].II }
		return ai > aj
	})

	// [2] OpenRouter live
	orRes := orResult{Endpoints: []orEndpoint{}, PricingTiers: []pricingTier{}}
	if body, err := httpGet(orModels); err == nil {
		var doc struct{ Data []map[string]any `json:"data"` }
		if json.Unmarshal([]byte(body), &doc) == nil {
			idx := tasktime.BuildORIndex(doc.Data)
			pickedID := orSlug
			if pickedID == "" {
				for _, k := range []string{tasktimeAlias(model), normKey(model), strings.ToLower(model)} {
					if k != "" {
						if m, ok := idx[k]; ok {
							if id, _ := m["id"].(string); id != "" { pickedID = id; break }
						}
					}
				}
			}
			if pickedID != "" {
				orRes.ORID = pickedID
				// pricing metadata
				if epBody, err := httpGet("https://openrouter.ai/api/v1/models/" + pickedID + "/endpoints"); err == nil {
					var epDoc struct{ Data struct{ Endpoints []map[string]any `json:"endpoints"` } `json:"data"` }
					if json.Unmarshal([]byte(epBody), &epDoc) == nil {
						for _, e := range epDoc.Data.Endpoints {
							tag, _ := e["tag"].(string)
							pricing, _ := e["pricing"].(map[string]any)
							pt := pricingTier{Provider: e["provider_name"], Tag: tag}
							if pricing != nil {
								toM := func(k string) *float64 {
									if s, ok := pricing[k].(string); ok {
										if f, err := strconv.ParseFloat(s, 64); err == nil { return roundPtr(f*1e6, 4) }
									}
									if f, ok := pricing[k].(float64); ok { return roundPtr(f*1e6, 4) }
									return nil
								}
								pt.InMTok = toM("prompt"); pt.OutMTok = toM("completion"); pt.CacheMTok = toM("input_cache_read")
							}
							orRes.PricingTiers = append(orRes.PricingTiers, pt)
						}
					}
				}
				if page, err := httpGet("https://openrouter.ai/" + pickedID); err == nil {
					lat, tps, prov, eps, ok := tasktime.ParseEndpoints(page)
					if ok {
						orRes.Best = map[string]any{"p50_latency_ms": lat, "p50_tps": tps, "provider": prov}
						// find provider display names for endpoint labels via ep mapping heuristic
						for _, ep := range eps {
							eid, _ := ep["endpoint_id"].(string)
							if eid == "" { eid = fmt.Sprint(ep["provider"]) }
							latv, _ := ep["p50_latency_ms"].(float64)
							tpsv, _ := ep["p50_tps"].(float64)
							orRes.Endpoints = append(orRes.Endpoints, orEndpoint{
								EndpointID: trunc12(eid), Label: fmt.Sprint(ep["provider"]),
								P50LatencyMs: latv, P50Tps: tpsv,
							})
						}
						sort.Slice(orRes.Endpoints, func(i, j int) bool { return orRes.Endpoints[i].P50Tps > orRes.Endpoints[j].P50Tps })
					}
				}
			}
		}
	}
	res.ORLive = orRes

	// [3] local configs
	var cfgs []map[string]any
	if b, err := os.ReadFile(filepath.Join(root, "derived", "benchmark-configurations.json")); err == nil {
		_ = json.Unmarshal(b, &cfgs)
	}
	for _, c := range cfgs {
		if fmt.Sprint(c["model"]) == model && fmt.Sprint(c["board"]) == "aa_intelligence_index" {
			res.LocalCfgs = append(res.LocalCfgs, localCfg{
				Variant: c["variant"], Effort: c["reasoning_effort"], Score: c["score"],
				AACpt: c["mean_cost_usd_per_task"], BenchmarkList: c["benchmark_list_price"],
				Tps: c["output_speed_tps"], Time: c["response_time_seconds"],
			})
		}
	}
	// [4] local vs deployed
	var ptsDoc struct{ Points []map[string]any `json:"points"` }
	if b, err := os.ReadFile(filepath.Join(root, "derived", "points.json")); err == nil {
		_ = json.Unmarshal(b, &ptsDoc)
	}
	depMap := map[string]map[string]any{}
	if b, err := os.ReadFile(deploySite); err == nil {
		var depDoc struct{ Points []map[string]any `json:"points"` }
		if json.Unmarshal(b, &depDoc) == nil {
			for _, p := range depDoc.Points { if id, ok := p["id"].(string); ok { depMap[id] = p } }
		}
	}
	for _, p := range ptsDoc.Points {
		if fmt.Sprint(p["model"]) != model { continue }
		id, _ := p["id"].(string)
		real, _ := p["real_usd_per_mtok"].(float64)
		bl := p["aa_intelligence_index__benchmark_list_price"]
		if bl == nil { bl = p["list_blended_usd_per_mtok"] }
		cpt := p["aa_intelligence_index__mean_cost_usd_per_task"]
		var subCPT *float64
		cf := numPtr(cpt); blf := numPtr(bl); ok1, ok2 := cf != nil, blf != nil
		if ok1 && ok2 && blf != nil && *blf != 0 && real != 0 {
			v := *cf * real / *blf
			subCPT = roundPtr(v, 5)
		}
		dep := "DRIFT/MISSING"
		if dp, ok := depMap[id]; ok {
			if fmt.Sprint(dp["real_usd_per_mtok"]) == fmt.Sprint(p["real_usd_per_mtok"]) && fmt.Sprint(dp["monthly_yi"]) == fmt.Sprint(p["monthly_yi"]) {
				dep = "IN_SYNC"
			}
		}
		res.LocalPts = append(res.LocalPts, localPointRow{
			ID: id, Yi: p["monthly_yi"], Real: real, SubCPT: subCPT,
			Tps: p["aa_intelligence_index__output_speed_tps"], Time: p["aa_intelligence_index__response_time_seconds"], Deploy: dep,
		})
	}
	return res, nil
}

func tasktimeAlias(model string) string {
	// mirror or_tasktime.OR_ALIASES lookup keyed by project model id
	switch model {
	case "mistral-large-4": return "mistralai/mistral-large-4-0"
	}
	return ""
}

func trunc12(s string) string {
	if len(s) > 12 { return s[:12] }
	return s
}
