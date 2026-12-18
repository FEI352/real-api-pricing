// Package report computes AA cost/price frontiers and a machine-readable diff
// against data/research/frontier-state.json (Go port of cli.py report/diff).
package report

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type frontierItem struct {
	ID        string  `json:"id"`
	Variant   string  `json:"variant,omitempty"`
	Score     float64 `json:"score"`
	Cost      float64 `json:"cost,omitempty"`
	RealPrice float64 `json:"real_price,omitempty"`
}

type Report struct {
	Date          string         `json:"date"`
	TotalPoints   int            `json:"total_points"`
	CostFrontier  []frontierItem `json:"cost_frontier"`
	PriceFrontier []frontierItem `json:"price_frontier"`
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// roundTo mirrors Python round(v, digits) (round-half-to-even), which is what
// the authoritative cli.py frontier_state() used before it was removed.
func roundTo(v float64, digits int) float64 {
	p := math.Pow10(digits)
	return math.RoundToEven(v*p) / p
}

type siteData struct {
	Date           string
	Points         []map[string]any
	Configurations []map[string]any
	Mappings       []map[string]any
}

// loadSite reads the published site snapshot. config=all (every effort tier of
// every AA intelligence-index mapping) only exists here; derived/points.json
// keeps a single adopted configuration per point and cannot produce the
// all-effort cost frontier (the 2026-12-18 regression).
func loadSite(root string) (siteData, error) {
	path := filepath.Join(root, "web", "public", "data", "site.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return siteData{}, err
	}
	var doc struct {
		GeneratedAt    string           `json:"generatedAt"`
		Points         []map[string]any `json:"points"`
		Configurations []map[string]any `json:"configurations"`
		Mappings       []map[string]any `json:"mappings"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return siteData{}, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Points) == 0 || len(doc.Configurations) == 0 || len(doc.Mappings) == 0 {
		return siteData{}, fmt.Errorf("%s: points/configurations/mappings 必须非空", path)
	}
	return siteData{
		Date:           doc.GeneratedAt,
		Points:         doc.Points,
		Configurations: doc.Configurations,
		Mappings:       doc.Mappings,
	}, nil
}

// visiblePoint is the config=all default view (identical to the removed
// cli.py::_is_visible_default). site.json already folds plan/model-billing and
// deprecated filtering into hiddenByDefault/deprecated.
func visiblePoint(p map[string]any) bool {
	if d, _ := p["deprecated"].(bool); d {
		return false
	}
	if h, _ := p["hiddenByDefault"].(bool); h {
		return false
	}
	if gen := str(p["plan_gen"]); gen == "v1" || gen == "v2" {
		return false
	}
	model := str(p["model"])
	id := str(p["id"])
	if model == "claude-haiku-5.5" && !strings.Contains(id, "over100k") {
		return false
	}
	// Local hardware rows have no AA benchmark board of their own (board=None
	// in site mappings) and must never enter either frontier.
	if strings.HasPrefix(id, "hyperqwen_local_") {
		return false
	}
	return true
}

// pointTaskCost reproduces cli.py::_point_task_cost:
// mean_cost_usd_per_task × (real_usd_per_mtok ÷ benchmark_list_price), with
// benchmark_list_price falling back to the point's list_blended_usd_per_mtok,
// and finally the 3.51759 × real fallback when no list price is available.
func pointTaskCost(p, cfg map[string]any) (float64, bool) {
	real, ok := num(p["real_usd_per_mtok"])
	if !ok {
		return 0, false
	}
	lp, hasLP := 0.0, false
	if v, ok := num(cfg["benchmark_list_price"]); ok && v != 0 {
		lp, hasLP = v, true
	} else if v, ok := num(p["list_blended_usd_per_mtok"]); ok && v != 0 {
		lp, hasLP = v, true
	}
	if cv, ok := num(cfg["mean_cost_usd_per_task"]); ok && hasLP && lp > 0 {
		return cv * real / lp, true
	}
	if real > 0 {
		return 3.51759 * real, true
	}
	return 0, false
}

// Generate builds the AA cost and price frontiers for config=all, using every
// AA effort configuration mapped to each point (not just the adopted maximum).
func Generate(root string) (Report, error) {
	sd, err := loadSite(root)
	if err != nil {
		return Report{}, err
	}
	date := sd.Date
	if date == "" {
		date = "unknown"
	}
	configs := map[string]map[string]any{}
	for _, c := range sd.Configurations {
		configs[str(c["configuration_id"])] = c
	}
	// point_id -> every AA intelligence-index configuration mapped to it.
	byPoint := map[string][]map[string]any{}
	for _, m := range sd.Mappings {
		cfg := configs[str(m["configuration_id"])]
		if cfg == nil || str(cfg["board"]) != "aa_intelligence_index" {
			continue
		}
		merged := make(map[string]any, len(cfg)+len(m))
		for k, v := range cfg {
			merged[k] = v
		}
		for k, v := range m {
			if v != nil {
				merged[k] = v
			}
		}
		pid := str(m["point_id"])
		byPoint[pid] = append(byPoint[pid], merged)
	}

	type frow struct {
		id, variant     string
		score           float64
		cost, realPrice float64
	}
	var costRows, priceRows []frow
	for _, p := range sd.Points {
		if !visiblePoint(p) {
			continue
		}
		id := str(p["id"])
		maps := byPoint[id]
		if len(maps) == 0 {
			continue
		}
		real, hasReal := num(p["real_usd_per_mtok"])
		for _, cfg := range maps {
			score, ok := num(cfg["score"])
			if !ok {
				continue
			}
			variant := str(cfg["variant"])
			if tc, ok := pointTaskCost(p, cfg); ok {
				costRows = append(costRows, frow{id: id, variant: variant, score: score, cost: tc})
			}
			if hasReal {
				priceRows = append(priceRows, frow{id: id, variant: variant, score: score, realPrice: real})
			}
		}
	}

	sort.SliceStable(costRows, func(i, j int) bool {
		if costRows[i].cost != costRows[j].cost {
			return costRows[i].cost < costRows[j].cost
		}
		return costRows[i].score > costRows[j].score
	})
	var costFront []frontierItem
	best := -1.0
	for _, r := range costRows {
		if r.score > best {
			best = r.score
			costFront = append(costFront, frontierItem{
				ID: r.id, Variant: r.variant,
				Score: roundTo(r.score, 4),
				Cost:  roundTo(r.cost, 6),
			})
		}
	}

	sort.SliceStable(priceRows, func(i, j int) bool {
		if priceRows[i].realPrice != priceRows[j].realPrice {
			return priceRows[i].realPrice < priceRows[j].realPrice
		}
		return priceRows[i].score > priceRows[j].score
	})
	var priceFront []frontierItem
	best = -1.0
	for _, r := range priceRows {
		if r.score > best {
			best = r.score
			priceFront = append(priceFront, frontierItem{
				ID: r.id, Variant: r.variant,
				Score:     roundTo(r.score, 4),
				RealPrice: r.realPrice,
			})
		}
	}
	return Report{Date: date, TotalPoints: len(sd.Points), CostFrontier: costFront, PriceFrontier: priceFront}, nil
}

type Diff struct {
	Changed          bool             `json:"changed"`
	Alert            bool             `json:"alert"`
	Baseline         bool             `json:"baseline"`
	Added            []frontierItem   `json:"added"`
	Removed          []frontierItem   `json:"removed"`
	ScoreChanged     []map[string]any `json:"score_changed"`
	TotalPointsDelta int              `json:"total_points_delta"`
	Date             string           `json:"date,omitempty"`
}

func keyOf(it frontierItem, kind string) string {
	if kind == "cost" {
		return fmt.Sprintf("%s|%s|%s|%s", it.ID, it.Variant, strconv.FormatFloat(it.Score, 'g', -1, 64), strconv.FormatFloat(it.Cost, 'g', -1, 64))
	}
	return fmt.Sprintf("%s|%s|%s|%s", it.ID, it.Variant, strconv.FormatFloat(it.Score, 'g', -1, 64), strconv.FormatFloat(it.RealPrice, 'g', -1, 64))
}

// DiffAgainstState compares the current report frontiers to frontier-state.json.
func DiffAgainstState(root string) (Diff, Report, error) {
	rep, err := Generate(root)
	if err != nil {
		return Diff{}, Report{}, err
	}
	d := Diff{Added: []frontierItem{}, Removed: []frontierItem{}, ScoreChanged: []map[string]any{}}
	statePath := filepath.Join(root, "data", "research", "frontier-state.json")
	if b, err := os.ReadFile(statePath); err == nil {
		var state Report
		if json.Unmarshal(b, &state) == nil {
			d.Baseline = true
			d.TotalPointsDelta = rep.TotalPoints - state.TotalPoints
			cmp := func(old, cur []frontierItem, kind string) {
				oldSet := map[string]frontierItem{}
				for _, it := range old {
					oldSet[keyOf(it, kind)] = it
				}
				curSet := map[string]frontierItem{}
				for _, it := range cur {
					curSet[keyOf(it, kind)] = it
				}
				for k, it := range curSet {
					if _, ok := oldSet[k]; !ok {
						d.Added = append(d.Added, it)
					}
				}
				for k, it := range oldSet {
					if _, ok := curSet[k]; !ok {
						d.Removed = append(d.Removed, it)
					}
				}
				for k, curIt := range curSet {
					if o, ok := oldSet[k]; ok && math.Abs(o.Score-curIt.Score) > 1e-9 {
						d.ScoreChanged = append(d.ScoreChanged, map[string]any{"kind": kind, "id": curIt.ID, "old": o.Score, "new": curIt.Score})
					}
				}
			}
			cmp(state.CostFrontier, rep.CostFrontier, "cost")
			cmp(state.PriceFrontier, rep.PriceFrontier, "price")
		}
	}
	d.Changed = d.Baseline && (len(d.Added) > 0 || len(d.Removed) > 0 || len(d.ScoreChanged) > 0 || d.TotalPointsDelta != 0)
	if !d.Baseline {
		d.Changed = true
		d.Alert = true
	}
	d.Date = rep.Date
	return d, rep, nil
}
