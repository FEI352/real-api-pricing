// Package query implements the compact `realplan query <model>` view over
// derived/points.json and the deployed /var/www/real-plan/data/site.json.
package query

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const MaxOutputBytes = 1900

// DeployStatus compares matched points with the deployed site snapshot.
type DeployStatus struct {
	Site      bool   `json:"site"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Matched   int    `json:"matched"`
	InSync    int    `json:"inSync"`
}

// Point is one compact matched point row.
type Point struct {
	ID   string   `json:"id"`
	Real *float64 `json:"real,omitempty"`
	Yi   *float64 `json:"yi,omitempty"`
	B    string   `json:"b"`
	T    string   `json:"t"`
}

// Output is the compact JSON document printed by `realplan query`.
type Output struct {
	Query   string             `json:"query"`
	Model   string             `json:"model,omitempty"`
	Matched int                `json:"matched"`
	Shown   int                `json:"shown"`
	Omitted int                `json:"omitted,omitempty"`
	Scores  map[string]float64 `json:"scores,omitempty"`
	Deploy  *DeployStatus      `json:"deploy,omitempty"`
	Points  []Point            `json:"points"`
}

var boardShort = map[string]string{
	"aa_intelligence_index": "aa",
	"aa_terminal_bench_4":   "tb4_aa",
	"aa_coding_agent_index": "coding_agent",
	"terminal_bench_4":      "tb4",
	"arena_code":            "arena_code",
	"arena_agent_mode":      "arena_agent",
	"open_design_arena":     "open_design",
	"deepswe_1_1":           "deepswe",
}

type pointsDoc struct {
	Points []map[string]any `json:"points"`
}

type siteDoc struct {
	Conventions struct {
		UpdatedAt string `json:"updatedAt"`
	} `json:"conventions"`
	Points []struct {
		ID        string   `json:"id"`
		Real      *float64 `json:"real_usd_per_mtok"`
		MonthlyYi *float64 `json:"monthly_yi"`
	} `json:"points"`
}

func numPtr(m map[string]any, key string) *float64 {
	if v, ok := m[key]; ok && v != nil {
		if f, okf := v.(float64); okf {
			return &f
		}
	}
	return nil
}

func strVal(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, oks := v.(string); oks {
			return s
		}
	}
	return ""
}

func shortBilling(b string) string {
	switch b {
	case "subscription":
		return "sub"
	case "metered":
		return "api"
	default:
		return b
	}
}

func floatEq(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	diff := math.Abs(*a - *b)
	scale := math.Max(1, math.Max(math.Abs(*a), math.Abs(*b)))
	return diff <= 1e-12*scale
}

// Run reads the project data and returns compact JSON bytes (<=1900 bytes).
func Run(root, model string, limit int) ([]byte, error) {
	pointsPath := filepath.Join(root, "derived", "points.json")
	raw, err := os.ReadFile(pointsPath)
	if err != nil {
		return nil, err
	}
	var doc pointsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	kw := strings.ToLower(strings.TrimSpace(model))
	var exact, substr []map[string]any
	for _, p := range doc.Points {
		m := strings.ToLower(strVal(p, "model"))
		id := strings.ToLower(strVal(p, "id"))
		if m == kw {
			exact = append(exact, p)
		} else if strings.Contains(m, kw) || strings.Contains(id, kw) {
			substr = append(substr, p)
		}
	}
	matched := exact
	if len(matched) == 0 {
		matched = substr
	}
	out := Output{Query: model, Matched: len(matched), Points: make([]Point, 0)}
	if len(matched) > 0 {
		out.Model = strVal(matched[0], "model")
	}
	scores := map[string]float64{}
	for board, short := range boardShort {
		best := math.Inf(-1)
		found := false
		for _, p := range matched {
			if f := numPtr(p, board+"__score"); f != nil && *f > best {
				best = *f
				found = true
			}
		}
		if found {
			scores[short] = best
		}
	}
	if len(scores) > 0 {
		out.Scores = scores
	}

	// Deploy comparison against /var/www/real-plan/data/site.json.
	sitePath := os.Getenv("REALPLAN_SITE_JSON")
	if sitePath == "" {
		sitePath = "/var/www/real-plan/data/site.json"
	}
	if _, err := os.Stat(sitePath); err != nil {
		alt := filepath.Join(root, "web", "public", "data", "site.json")
		if _, err2 := os.Stat(alt); err2 == nil {
			sitePath = alt
		}
	}
	if sb, err := os.ReadFile(sitePath); err == nil {
		var sd siteDoc
		if json.Unmarshal(sb, &sd) == nil {
			byID := map[string]int{}
			for i, p := range sd.Points {
				byID[p.ID] = i
			}
			ds := &DeployStatus{Site: true, UpdatedAt: sd.Conventions.UpdatedAt, Matched: 0, InSync: 0}
			for _, p := range matched {
				id := strVal(p, "id")
				idx, ok := byID[id]
				if !ok {
					continue
				}
				ds.Matched++
				sp := sd.Points[idx]
				if sp.Real != nil && sp.MonthlyYi != nil {
					if floatEq(sp.Real, numPtr(p, "real_usd_per_mtok")) && floatEq(sp.MonthlyYi, numPtr(p, "monthly_yi")) {
						ds.InSync++
					}
				} else if sp.Real != nil && numPtr(p, "monthly_yi") == nil {
					if floatEq(sp.Real, numPtr(p, "real_usd_per_mtok")) {
						ds.InSync++
					}
				}
			}
			out.Deploy = ds
		}
	}

	// Sort compact rows by real price ascending (nil last), then id.
	sort.SliceStable(matched, func(i, j int) bool {
		ri, rj := numPtr(matched[i], "real_usd_per_mtok"), numPtr(matched[j], "real_usd_per_mtok")
		switch {
		case ri == nil && rj != nil:
			return false
		case ri != nil && rj == nil:
			return true
		case ri != nil && rj != nil && *ri != *rj:
			return *ri < *rj
		}
		return strVal(matched[i], "id") < strVal(matched[j], "id")
	})
	rows := make([]Point, 0, len(matched))
	for _, p := range matched {
		rows = append(rows, Point{
			ID: strVal(p, "id"), Real: numPtr(p, "real_usd_per_mtok"),
			Yi: numPtr(p, "monthly_yi"),
			B:  shortBilling(strVal(p, "billing")), T: strVal(p, "tier"),
		})
	}
	maxRows := len(rows)
	if limit > 0 && limit < maxRows {
		maxRows = limit
	}
	// Trim until the compact JSON fits the byte budget.
	for n := maxRows; n >= 0; n-- {
		cand := out
		cand.Points = append([]Point{}, rows[:n]...)
		cand.Shown = n
		cand.Omitted = len(rows) - n
		b, err := json.Marshal(cand)
		if err != nil {
			return nil, err
		}
		if len(b)+1 <= MaxOutputBytes || n == 0 {
			return b, nil
		}
	}
	return nil, fmt.Errorf("query output could not be compacted")
}
