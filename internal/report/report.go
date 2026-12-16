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
func mp(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func loadData(root string) ([]map[string]any, string, error) {
	derived := filepath.Join(root, "derived", "points.json")
	b, err := os.ReadFile(derived)
	if err != nil {
		return nil, "", err
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, "", err
	}
	var out []map[string]any
	if pts, ok := doc["points"].([]any); ok {
		for _, pv := range pts {
			if m := mp(pv); m != nil {
				out = append(out, m)
			}
		}
	}
	return out, str(doc["generatedAt"]), nil
}

type hiddenConfig struct {
	ModelBilling []map[string]any `json:"modelBilling"`
	PlanIDs      []map[string]any `json:"planIds"`
}
type hiddenFilter struct {
	deprecated   map[string]bool
	plans        map[string]bool
	modelBilling map[string]bool
}

func loadHidden(root string) hiddenFilter {
	f := hiddenFilter{deprecated: map[string]bool{}, plans: map[string]bool{}, modelBilling: map[string]bool{}}
	var dep struct {
		Models map[string]any `json:"models"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "config", "deprecated-models.json")); err == nil && json.Unmarshal(b, &dep) == nil {
		for m := range dep.Models {
			f.deprecated[m] = true
		}
	}
	var h hiddenConfig
	if b, err := os.ReadFile(filepath.Join(root, "config", "hidden-by-default.json")); err == nil && json.Unmarshal(b, &h) == nil {
		for _, r := range h.ModelBilling {
			f.modelBilling[str(r["model"])+"|"+str(r["billing"])] = true
		}
		for _, r := range h.PlanIDs {
			f.plans[str(r["plan_id"])] = true
		}
	}
	return f
}
func (f hiddenFilter) visible(p map[string]any) bool {
	if d, _ := p["deprecated"].(bool); d {
		return false
	}
	if h, _ := p["hiddenByDefault"].(bool); h {
		return false
	}
	model := str(p["model"])
	id := str(p["id"])
	planID := strings.SplitN(id, "::", 2)[0]
	billing := str(p["billing"])
	if billing == "" {
		billing = "subscription"
	}
	if f.deprecated[model] || f.plans[planID] || f.modelBilling[model+"|"+billing] {
		return false
	}
	if gen := str(p["plan_gen"]); gen == "v1" || gen == "v2" {
		return false
	}
	if model == "claude-haiku-5.5" && !strings.Contains(id, "over100k") {
		return false
	}
	if strings.HasPrefix(id, "hyperqwen_local_") {
		return false
	}
	return true
}

// Generate builds the AA cost and price frontiers.
func Generate(root string) (Report, error) {
	points, date, err := loadData(root)
	if err != nil {
		return Report{}, err
	}
	if date == "" {
		date = "unknown"
	}
	type row struct {
		it                 frontierItem
		cost, price, score float64
	}
	var rows []row
	hf := loadHidden(root)
	for _, p := range points {
		if !hf.visible(p) {
			continue
		}
		score, ok := num(p["aa_intelligence_index__score"])
		if !ok {
			continue
		}
		real, okR := num(p["real_usd_per_mtok"])
		if !okR {
			continue
		}
		// cost per task on aa_intelligence_index
		cost, okCost := num(p["aa_intelligence_index__mean_cost_usd_per_task"])
		var list float64
		okList := false
		if v, ok := num(p["aa_intelligence_index__benchmark_list_price"]); ok && v != 0 {
			list, okList = v, true
		} else if v, ok := num(p["list_blended_usd_per_mtok"]); ok && v != 0 {
			list, okList = v, true
		}
		var taskCost float64
		hasCost := false
		if okCost && okList && list > 0 {
			taskCost = cost * real / list
			hasCost = true
		} else if real > 0 {
			taskCost = 3.51759 * real
			hasCost = true
		}
		variant := str(p["aa_intelligence_index__variant"])
		item := frontierItem{ID: str(p["id"]), Variant: variant, Score: score, RealPrice: real, Cost: taskCost}
		rows = append(rows, row{it: item, cost: taskCost, price: real, score: score})
		if !hasCost {
			_ = taskCost
		}
	}
	// cost frontier: sort cost asc, score desc; strictly increasing score
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].cost != rows[j].cost {
			return rows[i].cost < rows[j].cost
		}
		return rows[i].score > rows[j].score
	})
	var costFront []frontierItem
	best := math.Inf(-1)
	for _, r := range rows {
		if r.score > best {
			best = r.score
			it := r.it
			it.RealPrice = 0
			costFront = append(costFront, it)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].price != rows[j].price {
			return rows[i].price < rows[j].price
		}
		return rows[i].score > rows[j].score
	})
	var priceFront []frontierItem
	best = math.Inf(-1)
	for _, r := range rows {
		if r.score > best {
			best = r.score
			it := r.it
			it.Cost = 0
			priceFront = append(priceFront, it)
		}
	}
	// fix the shared fields (cost survives in costFront, price in priceFront)
	for i := range costFront {
		for _, r := range rows {
			if r.it.ID == costFront[i].ID && r.it.Variant == costFront[i].Variant {
				costFront[i].Cost = r.cost
				break
			}
		}
	}
	for i := range priceFront {
		for _, r := range rows {
			if r.it.ID == priceFront[i].ID && r.it.Variant == priceFront[i].Variant {
				priceFront[i].RealPrice = r.price
				break
			}
		}
	}
	return Report{Date: date, TotalPoints: len(points), CostFrontier: costFront, PriceFrontier: priceFront}, nil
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
