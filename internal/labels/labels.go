// Package labels parses rendered Pareto SVGs, applies the same geometric
// collision rules as scripts/checks/verify_front_label_overlap.py, and solves
// deterministic non-overlapping full-tier label offsets into
// config/label-offsets.json.
package labels

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	CanvasWidth   = 1440.0
	CanvasMargin  = 30.0
	TopMargin     = 120.0
	WidthShrink   = 0.92
	OverlapXMin   = 8.0
	OverlapYMin   = 5.0
	ConfigRelPath = "config/label-offsets.json"
)

// Offset overrides label_position(p, board, x, y, tier="full") in plot_svg.py.
type Offset struct {
	DX     float64 `json:"dx"`
	DY     float64 `json:"dy"`
	Anchor string  `json:"anchor"`
}

// Config is the JSON document stored at config/label-offsets.json.
type Config struct {
	Schema      int               `json:"schema"`
	GeneratedBy string            `json:"generatedBy,omitempty"`
	UpdatedAt   string            `json:"updatedAt,omitempty"`
	Offsets     map[string]Offset `json:"offsets"`
}

// TextLine is one <text> line inside a front-label group. RelY is the baseline
// y relative to the label's first line baseline.
type TextLine struct {
	Content string
	Size    float64
	RelY    float64
}

// ParsedLabel is one <g class="front-label"> element from a rendered SVG.
type ParsedLabel struct {
	Model          string
	Board          string
	PointX, PointY float64
	DX, DY         float64
	Anchor         string
	Lines          []TextLine
}

// ParsedSVG holds all front labels of one Pareto SVG.
type ParsedSVG struct {
	Path   string
	Lang   string
	Labels []ParsedLabel
}

// Observation is a language-specific rendering of one board/model label.
type Observation struct {
	Lang           string
	PointX, PointY float64
	Lines          []TextLine
}

// Entity is one frontier label keyed by (board, model), shared by zh/en SVGs.
type Entity struct {
	Board  string
	Model  string
	Obs    []Observation
	Offset Offset
}

// Box is an axis-aligned bounding box in SVG coordinates.
type Box struct {
	L, T, R, B float64
}

// Issue describes one geometry violation.
type Issue struct {
	SVG    string `json:"svg,omitempty"`
	Kind   string `json:"kind"`
	Model  string `json:"model"`
	Other  string `json:"other,omitempty"`
	Detail string `json:"detail"`
}

var (
	labelRe = regexp.MustCompile(`(?s)<g class="front-label" data-model="([^"]+)">(.*?)</g>`)
	textRe  = regexp.MustCompile(`<text x="(-?[0-9.]+)" y="(-?[0-9.]+)" font-size="([0-9.]+)"[^>]*text-anchor="([a-z]+)"[^>]*>([^<]*)</text>`)
	pathRe  = regexp.MustCompile(`d="M(-?[0-9.]+),(-?[0-9.]+)Q(-?[0-9.]+),(-?[0-9.]+) (-?[0-9.]+),(-?[0-9.]+)"`)
	numRe   = regexp.MustCompile(`^-?[0-9.]+$`)
)

var boardByTag = map[string]string{
	"AA智力榜":                      "aa_intelligence_index",
	"AA编程Agent榜":                 "aa_coding_agent_index",
	"AgentArena榜":                "arena_agent_mode",
	"CodeArena榜":                 "arena_code",
	"OpenDesign设计榜":              "open_design_arena",
	"TB4终端榜":                     "terminal_bench_4",
	"TB4·AA榜":                    "aa_terminal_bench_4",
	"DeepSWE榜":                   "deepswe_1_1",
	"pareto-aa-intelligence":     "aa_intelligence_index",
	"pareto-aa-coding-agent":     "aa_coding_agent_index",
	"pareto-agent-arena":         "arena_agent_mode",
	"pareto-code-arena":          "arena_code",
	"pareto-open-design-arena":   "open_design_arena",
	"pareto-terminal-bench-4":    "terminal_bench_4",
	"pareto-aa-terminal-bench-4": "aa_terminal_bench_4",
	"pareto-deepswe-1-1":         "deepswe_1_1",
}

func inferBoard(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if b, ok := boardByTag[base]; ok {
		return b
	}
	base = strings.TrimSuffix(base, "_全量")
	if b, ok := boardByTag[base]; ok {
		return b
	}
	return base
}

// TextWidth mirrors plot_svg.text_width: East Asian Wide/Fullwidth runes count
// as size, everything else as 0.58*size.
func TextWidth(content string, size float64) float64 {
	w := 0.0
	for _, r := range content {
		if eastAsianWide(r) {
			w += size
		} else {
			w += 0.58 * size
		}
	}
	return w
}

func eastAsianWide(r rune) bool {
	if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r) {
		return true
	}
	switch {
	case r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0x303E,
		r >= 0x3041 && r <= 0x33FF,
		r >= 0x3400 && r <= 0x4DBF,
		r >= 0x4E00 && r <= 0x9FFF,
		r >= 0xA000 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE10 && r <= 0xFE19,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF01 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1B000 && r <= 0x1B001,
		r >= 0x1F200 && r <= 0x1F251,
		r >= 0x20000 && r <= 0x3FFFD:
		return true
	}
	return false
}

// BoxFor computes the union bounding box for a label placed at point + offset.
func BoxFor(px, py, dx, dy float64, anchor string, lines []TextLine) Box {
	l, t, r, b := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	x := px + dx
	for _, line := range lines {
		w := TextWidth(line.Content, line.Size) * WidthShrink
		var left, right float64
		switch anchor {
		case "end":
			left, right = x-w, x
		case "middle":
			left, right = x-w/2, x+w/2
		default:
			left, right = x, x+w
		}
		y := py + dy + line.RelY
		top := y - line.Size*0.82
		bottom := y + line.Size*0.22
		if left < l {
			l = left
		}
		if right > r {
			r = right
		}
		if top < t {
			t = top
		}
		if bottom > b {
			b = bottom
		}
	}
	return Box{L: l, T: t, R: r, B: b}
}

func overlap(a, b Box) (float64, float64) {
	ox := math.Min(a.R, b.R) - math.Max(a.L, b.L)
	oy := math.Min(a.B, b.B) - math.Max(a.T, b.T)
	return ox, oy
}

func boundsIssue(b Box) string {
	if b.L < CanvasMargin || b.R > CanvasWidth-CanvasMargin {
		return fmt.Sprintf("out of canvas x %.0f..%.0f (allowed %.0f..%.0f)", b.L, b.R, CanvasMargin, CanvasWidth-CanvasMargin)
	}
	if b.T < TopMargin {
		return fmt.Sprintf("label top y %.0f < %.0f", b.T, TopMargin)
	}
	return ""
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// ParseSVGFile parses one rendered Pareto SVG.
func ParseSVGFile(path string) (ParsedSVG, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ParsedSVG{}, err
	}
	body := string(raw)
	lang := "zh"
	if strings.Contains(filepath.ToSlash(path), "/en/") || strings.Contains(filepath.Base(path), "_英文") {
		lang = "en"
	}
	out := ParsedSVG{Path: path, Lang: lang}
	for _, m := range labelRe.FindAllStringSubmatch(body, -1) {
		model, inner := m[1], m[2]
		texts := textRe.FindAllStringSubmatch(inner, -1)
		if len(texts) == 0 {
			continue
		}
		var lines []TextLine
		firstY, firstX := 0.0, 0.0
		anchor := "start"
		for i, t := range texts {
			x := parseNum(t[1])
			y := parseNum(t[2])
			size := parseNum(t[3])
			anchor = t[4]
			if i == 0 {
				firstX, firstY = x, y
			}
			lines = append(lines, TextLine{Content: t[5], Size: size, RelY: y - firstY})
		}
		board := ""
		if bm := regexp.MustCompile(`data-board="([^"]+)"`).FindStringSubmatch(inner); bm != nil {
			board = bm[1]
		}
		if board == "" {
			board = inferBoard(path)
		}
		px, py, ok := pathPoint(inner)
		if !ok {
			// Fallback for legacy SVGs without data-x/data-y on the leader path.
			px, py, ok = geometricPoint(inner)
			if !ok {
				return ParsedSVG{}, fmt.Errorf("%s: front-label %s has neither data-x/data-y nor a parseable leader path", path, model)
			}
		}
		out.Labels = append(out.Labels, ParsedLabel{
			Model: model, Board: board, PointX: px, PointY: py,
			DX: firstX - px, DY: firstY - py, Anchor: anchor, Lines: lines,
		})
	}
	return out, nil
}

func parseNum(s string) float64 {
	var v float64
	_, _ = fmt.Sscanf(s, "%g", &v)
	return v
}

func pathPoint(inner string) (float64, float64, bool) {
	xm := regexp.MustCompile(`data-x="(-?[0-9.]+)"`).FindStringSubmatch(inner)
	ym := regexp.MustCompile(`data-y="(-?[0-9.]+)"`).FindStringSubmatch(inner)
	if xm == nil || ym == nil {
		return 0, 0, false
	}
	return parseNum(xm[1]), parseNum(ym[1]), true
}

func geometricPoint(inner string) (float64, float64, bool) {
	m := pathRe.FindStringSubmatch(inner)
	if m == nil {
		return 0, 0, false
	}
	sx, sy := parseNum(m[1]), parseNum(m[2])
	ex, ey := parseNum(m[5]), parseNum(m[6])
	vx, vy := ex-sx, ey-sy
	l := math.Hypot(vx, vy)
	if l < 1e-9 {
		return 0, 0, false
	}
	return sx - 15*vx/l, sy - 15*vy/l, true
}

// Scan parses every committed Pareto SVG under charts/{zh,en}/pareto/.
func Scan(root string) ([]ParsedSVG, []Entity, int, error) {
	var paths []string
	for _, lang := range []string{"zh", "en"} {
		g, err := filepath.Glob(filepath.Join(root, "charts", lang, "pareto", "*.svg"))
		if err != nil {
			return nil, nil, 0, err
		}
		paths = append(paths, g...)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, nil, 0, errors.New("no rendered Pareto SVGs under charts/*/pareto/*.svg")
	}
	var svgs []ParsedSVG
	totalLabels := 0
	entities := map[string]*Entity{}
	for _, p := range paths {
		svg, err := ParseSVGFile(p)
		if err != nil {
			return nil, nil, 0, err
		}
		svgs = append(svgs, svg)
		for _, lab := range svg.Labels {
			totalLabels++
			key := lab.Board + "::" + lab.Model
			ent := entities[key]
			if ent == nil {
				ent = &Entity{Board: lab.Board, Model: lab.Model}
				entities[key] = ent
			}
			ent.Obs = append(ent.Obs, Observation{
				Lang: svg.Lang, PointX: lab.PointX, PointY: lab.PointY, Lines: lab.Lines,
			})
			if ent.Offset.Anchor == "" {
				ent.Offset = Offset{DX: round3(lab.DX), DY: round3(lab.DY), Anchor: lab.Anchor}
			}
		}
	}
	keys := make([]string, 0, len(entities))
	for k := range entities {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Entity, 0, len(keys))
	for _, k := range keys {
		e := entities[k]
		sort.Slice(e.Obs, func(i, j int) bool { return e.Obs[i].Lang < e.Obs[j].Lang })
		out = append(out, *e)
	}
	return svgs, out, totalLabels, nil
}

// CheckParsed applies the exact verify_front_label_overlap geometry rules to
// the committed SVGs (with their current rendered positions).
func CheckParsed(svgs []ParsedSVG, root string) []Issue {
	var issues []Issue
	for _, svg := range svgs {
		rel, err := filepath.Rel(root, svg.Path)
		if err != nil {
			rel = svg.Path
		}
		type item struct {
			model string
			box   Box
		}
		boxes := make([]item, 0, len(svg.Labels))
		for _, lab := range svg.Labels {
			b := BoxFor(lab.PointX, lab.PointY, lab.DX, lab.DY, lab.Anchor, lab.Lines)
			boxes = append(boxes, item{lab.Model, b})
			if detail := boundsIssue(b); detail != "" {
				issues = append(issues, Issue{SVG: rel, Kind: "bounds", Model: lab.Model, Detail: detail})
			}
		}
		for i := 0; i < len(boxes); i++ {
			for j := i + 1; j < len(boxes); j++ {
				ox, oy := overlap(boxes[i].box, boxes[j].box)
				if ox > OverlapXMin && oy > OverlapYMin {
					issues = append(issues, Issue{
						SVG: rel, Kind: "overlap", Model: boxes[i].model, Other: boxes[j].model,
						Detail: fmt.Sprintf("overlap %.0fx%.0f px", ox, oy),
					})
				}
			}
		}
	}
	return issues
}

func boardViolations(entities []Entity, boardIdxs []int, offsets map[int]Offset) []Issue {
	type obsBox struct {
		idx int
		box Box
	}
	byLang := map[string][]obsBox{}
	var issues []Issue
	for _, ei := range boardIdxs {
		e := entities[ei]
		off := offsets[ei]
		for _, obs := range e.Obs {
			b := BoxFor(obs.PointX, obs.PointY, off.DX, off.DY, off.Anchor, obs.Lines)
			if detail := boundsIssue(b); detail != "" {
				issues = append(issues, Issue{Kind: "bounds", Model: e.Model, Detail: detail})
			}
			byLang[obs.Lang] = append(byLang[obs.Lang], obsBox{idx: ei, box: b})
		}
	}
	langs := make([]string, 0, len(byLang))
	for l := range byLang {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	for _, lang := range langs {
		list := byLang[lang]
		for i := 0; i < len(list); i++ {
			for j := i + 1; j < len(list); j++ {
				ox, oy := overlap(list[i].box, list[j].box)
				if ox > OverlapXMin && oy > OverlapYMin {
					a, b := entities[list[i].idx].Model, entities[list[j].idx].Model
					if a > b {
						a, b = b, a
					}
					issues = append(issues, Issue{
						Kind: "overlap", Model: a, Other: b,
						Detail: fmt.Sprintf("[%s] overlap %.0fx%.0f px", lang, ox, oy),
					})
				}
			}
		}
	}
	return issues
}

func anchorSet(cur string) []string {
	out := []string{cur}
	for _, a := range []string{"start", "middle", "end"} {
		if a != cur {
			out = append(out, a)
		}
	}
	return out
}

func dedupNums(vals []float64) []float64 {
	sort.Float64s(vals)
	out := vals[:0]
	for i, v := range vals {
		if i == 0 || math.Abs(v-out[len(out)-1]) > 1e-9 {
			out = append(out, v)
		}
	}
	return out
}

type candGrid struct {
	dxs, dys []float64
	anchors  []string
}

func gridFor(cur Offset, wide bool) candGrid {
	step := 4.0
	xr, yr := 300.0, 240.0
	if wide {
		step = 10.0
		xr, yr = 520.0, 360.0
	}
	var dxs, dys []float64
	for v := -xr; v <= xr+1e-9; v += step {
		dxs = append(dxs, math.Round(v))
	}
	for v := -yr; v <= yr+1e-9; v += step {
		dys = append(dys, math.Round(v))
	}
	dxs = dedupNums(append(dxs, cur.DX))
	dys = dedupNums(append(dys, cur.DY))
	return candGrid{dxs: dxs, dys: dys, anchors: anchorSet(cur.Anchor)}
}

// findBestOffset finds the cheapest offset for entity ei that is valid against
// all other entities in its board (across every rendered language).
func findBestOffset(entities []Entity, boardIdxs []int, ei int, offsets map[int]Offset, wide bool) (Offset, float64, bool) {
	cur := offsets[ei]
	e := entities[ei]
	// Precompute other entities' boxes per language.
	otherBoxes := map[string][]Box{}
	for _, oi := range boardIdxs {
		if oi == ei {
			continue
		}
		o := entities[oi]
		off := offsets[oi]
		for _, obs := range o.Obs {
			otherBoxes[obs.Lang] = append(otherBoxes[obs.Lang],
				BoxFor(obs.PointX, obs.PointY, off.DX, off.DY, off.Anchor, obs.Lines))
		}
	}
	valid := func(cand Offset) bool {
		for _, obs := range e.Obs {
			b := BoxFor(obs.PointX, obs.PointY, cand.DX, cand.DY, cand.Anchor, obs.Lines)
			if boundsIssue(b) != "" {
				return false
			}
			for _, ob := range otherBoxes[obs.Lang] {
				ox, oy := overlap(b, ob)
				if ox > OverlapXMin && oy > OverlapYMin {
					return false
				}
			}
		}
		return true
	}
	grid := gridFor(cur, wide)
	best := Offset{}
	bestCost := math.Inf(1)
	found := false
	consider := func(cand Offset) {
		cand.DX = round3(cand.DX)
		cand.DY = round3(cand.DY)
		if !valid(cand) {
			return
		}
		ddx, ddy := cand.DX-cur.DX, cand.DY-cur.DY
		cost := ddx*ddx + ddy*ddy
		if cand.Anchor != cur.Anchor {
			cost += 2500
		}
		if !found || cost < bestCost-1e-9 {
			found = true
			bestCost = cost
			best = cand
		}
	}
	for _, anchor := range grid.anchors {
		for _, dx := range grid.dxs {
			for _, dy := range grid.dys {
				costBase := (dx-cur.DX)*(dx-cur.DX) + (dy-cur.DY)*(dy-cur.DY)
				if found && costBase >= bestCost {
					// Still need the exact anchor penalty check below; skip only
					// when the base displacement alone cannot beat the best.
					continue
				}
				consider(Offset{DX: dx, DY: dy, Anchor: anchor})
			}
		}
	}
	return best, bestCost, found
}

func solveBoard(entities []Entity, boardIdxs []int, offsets map[int]Offset) []Issue {
	idxByModel := map[string]int{}
	for _, ei := range boardIdxs {
		idxByModel[entities[ei].Model] = ei
	}
	for iter := 0; iter < 600; iter++ {
		issues := boardViolations(entities, boardIdxs, offsets)
		if len(issues) == 0 {
			return nil
		}
		issue := issues[0]
		var candidates []int
		if issue.Kind == "bounds" {
			if ei, ok := idxByModel[issue.Model]; ok {
				candidates = []int{ei}
			}
		} else if issue.Kind == "overlap" {
			a, okA := idxByModel[issue.Model]
			b, okB := idxByModel[issue.Other]
			if okA && okB {
				candidates = []int{a, b}
			}
		}
		if len(candidates) == 0 {
			return issues
		}
		bestIdx := -1
		var bestOff Offset
		bestCost := math.Inf(1)
		for _, ei := range candidates {
			for _, wide := range []bool{false, true} {
				off, cost, ok := findBestOffset(entities, boardIdxs, ei, offsets, wide)
				if !ok {
					continue
				}
				if bestIdx < 0 || cost < bestCost-1e-9 || (math.Abs(cost-bestCost) <= 1e-9 && ei < bestIdx) {
					bestIdx, bestOff, bestCost = ei, off, cost
				}
				break // narrow grid already produced a valid candidate
			}
		}
		if bestIdx < 0 {
			return issues
		}
		if bestOff == offsets[bestIdx] {
			return issues
		}
		offsets[bestIdx] = bestOff
	}
	return boardViolations(entities, boardIdxs, offsets)
}

func entityViolations(entities []Entity, offsets map[int]Offset) []Issue {
	boards := map[string][]int{}
	for i, e := range entities {
		boards[e.Board] = append(boards[e.Board], i)
	}
	keys := make([]string, 0, len(boards))
	for b := range boards {
		keys = append(keys, b)
	}
	sort.Strings(keys)
	var all []Issue
	for _, b := range keys {
		all = append(all, boardViolations(entities, boards[b], offsets)...)
	}
	return all
}

// LoadConfig reads config/label-offsets.json.
func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := &Config{Schema: 1, Offsets: map[string]Offset{}}
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, err
	}
	if cfg.Offsets == nil {
		cfg.Offsets = map[string]Offset{}
	}
	for k, v := range cfg.Offsets {
		if v.Anchor != "start" && v.Anchor != "middle" && v.Anchor != "end" {
			return nil, fmt.Errorf("%s: offset %s has invalid anchor %q", path, k, v.Anchor)
		}
		cfg.Offsets[k] = Offset{DX: round3(v.DX), DY: round3(v.DY), Anchor: v.Anchor}
	}
	return cfg, nil
}

// SaveConfig writes config/label-offsets.json atomically.
func SaveConfig(path string, cfg *Config) error {
	cfg.Schema = 1
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return project.WriteAtomic(path, b, 0o644)
}

// ConfigKey is the canonical map key for a label offset.
func ConfigKey(board, model string) string { return board + "::" + model }

func configEqual(a, b map[string]Offset) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va != vb {
			return false
		}
	}
	return true
}

// SolveResult is the compact JSON summary returned by fix-labels.
type SolveResult struct {
	OK      bool    `json:"ok"`
	Mode    string  `json:"mode"`
	SVGs    int     `json:"svgs"`
	Labels  int     `json:"labels"`
	Before  int     `json:"before"`
	After   int     `json:"after"`
	Updated bool    `json:"updated"`
	Config  string  `json:"config,omitempty"`
	Issues  []Issue `json:"issues,omitempty"`
}

// Check verifies the committed SVG labels with the exact guard geometry.
func Check(root string) (SolveResult, error) {
	svgs, _, total, err := Scan(root)
	if err != nil {
		return SolveResult{}, err
	}
	issues := CheckParsed(svgs, root)
	res := SolveResult{
		OK: len(issues) == 0, Mode: "check", SVGs: len(svgs), Labels: total,
		Before: len(issues), After: len(issues), Issues: issues,
	}
	if len(issues) > 20 {
		res.Issues = issues[:20]
	}
	return res, nil
}

// Fix deterministically solves clean offsets and updates config/label-offsets.json.
func Fix(root, date string) (SolveResult, error) {
	svgs, entities, total, err := Scan(root)
	if err != nil {
		return SolveResult{}, err
	}
	beforeIssues := CheckParsed(svgs, root)
	boards := map[string][]int{}
	for i, e := range entities {
		boards[e.Board] = append(boards[e.Board], i)
	}
	keys := make([]string, 0, len(boards))
	for b := range boards {
		keys = append(keys, b)
	}
	sort.Strings(keys)
	offsets := map[int]Offset{}
	for i, e := range entities {
		offsets[i] = e.Offset
	}
	var unresolved []Issue
	for _, b := range keys {
		if rem := solveBoard(entities, boards[b], offsets); len(rem) > 0 {
			unresolved = append(unresolved, rem...)
		}
	}
	afterIssues := entityViolations(entities, offsets)
	desired := map[string]Offset{}
	for i, e := range entities {
		off := offsets[i]
		off.DX, off.DY = round3(off.DX), round3(off.DY)
		desired[ConfigKey(e.Board, e.Model)] = off
	}
	configPath := filepath.Join(root, filepath.FromSlash(ConfigRelPath))
	existing, err := LoadConfig(configPath)
	if err != nil && !os.IsNotExist(err) {
		return SolveResult{}, err
	}
	changed := existing == nil || !configEqual(existing.Offsets, desired)
	if changed {
		cfg := &Config{
			Schema: 1, GeneratedBy: "realplan fix-labels", UpdatedAt: date, Offsets: desired,
		}
		if err := SaveConfig(configPath, cfg); err != nil {
			return SolveResult{}, err
		}
	}
	res := SolveResult{
		OK: len(afterIssues) == 0, Mode: "fix", SVGs: len(svgs), Labels: total,
		Before: len(beforeIssues), After: len(afterIssues), Updated: changed,
		Config: ConfigRelPath, Issues: unresolved,
	}
	if len(res.Issues) > 20 {
		res.Issues = res.Issues[:20]
	}
	return res, nil
}
