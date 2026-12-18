package labels

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func svgLabel(model, board string, px, py, dx, dy float64, anchor string, lines []string, withDataAttrs bool) string {
	lx, ly := px+dx, py+dy
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<g class="front-label" data-model="%s">`, model))
	if withDataAttrs {
		b.WriteString(fmt.Sprintf(`<path data-board="%s" data-x="%.3f" data-y="%.3f" d="M%.3f,%.3fQ%.3f,%.3f %.3f,%.3f" stroke="#ccc"/>`,
			board, px, py, lx+5, ly+10, lx+5, ly+20, lx+10, ly+20))
	} else {
		// legacy path without data attrs; geometry must recover the point
		endX := lx + 6
		if anchor != "end" {
			endX = lx - 6
		}
		endY := ly - 13
		if ly < py {
			endY = ly + 19
		}
		vx, vy := endX-px, endY-py
		l := math.Hypot(vx, vy)
		sx, sy := px+vx/l*15, py+vy/l*15
		b.WriteString(fmt.Sprintf(`<path d="M%.3f,%.3fQ%.3f,%.3f %.3f,%.3f" stroke="#ccc"/>`, sx, sy, sx, endY, endX, endY))
	}
	sizes := []float64{16, 11.5, 14}
	for i, line := range lines {
		if i >= 3 {
			break
		}
		b.WriteString(fmt.Sprintf(`<text x="%.3f" y="%.3f" font-size="%g" fill="#000" text-anchor="%s" font-weight="400">%s</text>`,
			lx, ly+float64(i*20), sizes[i], anchor, line))
	}
	b.WriteString(`</g>`)
	return b.String()
}

func writeChart(t *testing.T, root, lang, file string, body string) {
	t.Helper()
	dir := filepath.Join(root, "charts", lang, "pareto")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `<svg xmlns="http://www.w3.org/2000/svg" width="1440" height="964">` + body + `</svg>`
	if err := os.WriteFile(filepath.Join(dir, file), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTextWidth(t *testing.T) {
	if got := TextWidth("中", 16); got != 16 {
		t.Errorf("CJK width = %v", got)
	}
	if got := TextWidth("AB", 10); math.Abs(got-11.6) > 1e-9 {
		t.Errorf("ASCII width = %v", got)
	}
	if got := TextWidth("≈$0", 10); math.Abs(got-17.4) > 1e-9 {
		t.Errorf("ambiguous width = %v", got)
	}
	if got := TextWidth("Ａ", 10); got != 10 {
		t.Errorf("fullwidth width = %v", got)
	}
}

func TestFixLabelsResolvesCollisionsAcrossLanguages(t *testing.T) {
	root := t.TempDir()
	board := "aa_intelligence_index"
	bodyZH := svgLabel("model-a", board, 500, 300, -20, -52, "end",
		[]string{"模型 A", "套餐 X · $1.00", "$0.001"}, true) +
		svgLabel("model-b", board, 500, 300, -20, -52, "end",
			[]string{"模型 B", "套餐 Y · $2.00", "$0.002"}, true)
	bodyEN := svgLabel("model-a", board, 500, 300, -20, -52, "end",
		[]string{"Model A Long Name", "Plan X · $1.00", "$0.001"}, true) +
		svgLabel("model-b", board, 500, 300, -20, -52, "end",
			[]string{"Model B Long Name", "Plan Y · $2.00", "$0.002"}, true)
	writeChart(t, root, "zh", "帕累托_AA智力榜.svg", bodyZH)
	writeChart(t, root, "en", "pareto-aa-intelligence.svg", bodyEN)

	chk, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if chk.OK || chk.Before == 0 {
		t.Fatalf("expected overlap violations before fix: %+v", chk)
	}
	res, err := Fix(root, "2026-12-16")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.After != 0 || res.Before == 0 || !res.Updated {
		t.Fatalf("Fix result = %+v", res)
	}
	cfgPath := filepath.Join(root, filepath.FromSlash(ConfigRelPath))
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Offsets) != 2 {
		t.Fatalf("offsets = %+v", cfg.Offsets)
	}
	if _, ok := cfg.Offsets[ConfigKey(board, "model-a")]; !ok {
		t.Fatalf("missing offset key for model-a")
	}
	// Second solve with unchanged SVGs must be a deterministic no-op.
	res2, err := Fix(root, "2026-12-17")
	if err != nil {
		t.Fatal(err)
	}
	if res2.Updated {
		t.Fatalf("second Fix unexpectedly rewrote config: %+v", res2)
	}
	// Re-render synthetic SVGs using the solved offsets and verify with Check.
	for _, tc := range []struct {
		lang, file string
		wide       bool
	}{
		{"zh", "帕累托_AA智力榜.svg", false},
		{"en", "pareto-aa-intelligence.svg", true},
	} {
		var parts []string
		for _, model := range []string{"model-a", "model-b"} {
			off := cfg.Offsets[ConfigKey(board, model)]
			name := "模型 " + model
			plan := "套餐 · $1.00"
			if tc.wide {
				name = "Model " + model + " Long Name"
				plan = "Plan · $1.00"
			}
			parts = append(parts, svgLabel(model, board, 500, 300, off.DX, off.DY, off.Anchor,
				[]string{name, plan, "$0.001"}, true))
		}
		writeChart(t, root, tc.lang, tc.file, strings.Join(parts, ""))
	}
	post, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	if !post.OK || post.Before != 0 {
		t.Fatalf("post-fix Check = %+v", post)
	}
}

func TestFixBoundsMargin(t *testing.T) {
	root := t.TempDir()
	board := "arena_agent_mode"
	body := svgLabel("edge-model", board, 140, 300, -20, -52, "end",
		[]string{"Very Long Model Name Here", "Plan Name With Many Words", "$0.123"}, true)
	writeChart(t, root, "zh", "帕累托_AgentArena榜.svg", body)
	writeChart(t, root, "en", "pareto-agent-arena.svg", body)
	res, err := Fix(root, "2026-12-16")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.After != 0 || res.Before == 0 {
		t.Fatalf("bounds fix result = %+v", res)
	}
	cfg, _ := LoadConfig(filepath.Join(root, filepath.FromSlash(ConfigRelPath)))
	off := cfg.Offsets[ConfigKey(board, "edge-model")]
	b := BoxFor(140, 300, off.DX, off.DY, off.Anchor, []TextLine{
		{Content: "Very Long Model Name Here", Size: 16, RelY: 0},
		{Content: "Plan Name With Many Words", Size: 11.5, RelY: 20},
		{Content: "$0.123", Size: 14, RelY: 40},
	})
	if b.L < CanvasMargin || b.R > CanvasWidth-CanvasMargin || b.T < TopMargin {
		t.Fatalf("solved box still violates bounds: %+v", b)
	}
}

func TestGeometricFallbackPoint(t *testing.T) {
	root := t.TempDir()
	body := svgLabel("m", "aa_intelligence_index", 500, 300, 24, -50, "start",
		[]string{"Model", "Plan", "$0.01"}, false) +
		svgLabel("m2", "aa_intelligence_index", 900, 400, -20, -52, "end",
			[]string{"Model 2", "Plan", "$0.02"}, false)
	writeChart(t, root, "zh", "帕累托_AA智力榜.svg", body)
	svgs, _, _, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(svgs) != 1 || len(svgs[0].Labels) != 2 {
		t.Fatalf("parsed labels = %+v", svgs)
	}
	l0 := svgs[0].Labels[0]
	if math.Abs(l0.PointX-500) > 0.01 || math.Abs(l0.PointY-300) > 0.01 {
		t.Fatalf("fallback point = %.3f,%.3f", l0.PointX, l0.PointY)
	}
}
