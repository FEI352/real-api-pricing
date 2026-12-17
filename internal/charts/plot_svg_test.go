package charts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/FEI352/real-api-pricing/internal/labels"
)

func TestPlotSVGParityAndOverlap(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	n, err := PlotSVG(root)
	if err != nil { t.Fatal(err) }
	if n != 28 { t.Fatalf("charts = %d", n) }
	var results []svgChartResult
	b, _ := os.ReadFile(filepath.Join(root, "_build", "SVG坐标核对.json"))
	if err := json.Unmarshal(b, &results); err != nil { t.Fatal(err) }
	var svgs []labels.ParsedSVG
	for _, res := range results {
		if res.Tier != "full" { continue }
		p := filepath.Join(root, "_build", res.Stem+".svg")
		s, err := labels.ParseSVGFile(p)
		if err != nil { t.Fatalf("%s: %v", p, err) }
		svgs = append(svgs, s)
	}
	issues := labels.CheckParsed(svgs, root)
	if len(issues) > 0 {
		for _, is := range issues[:min(10, len(issues))] { t.Logf("issue: %+v", is) }
		t.Fatalf("front label issues: %d", len(issues))
	}
}
func min(a, b int) int { if a < b { return a }; return b }

func TestPlotAndPublish(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	res, err := Plot(root)
	if err != nil { t.Fatal(err) }
	t.Logf("plot: %+v", res)
	// verify expected quota charts exist
	need := []string{"额度总览.svg", "额度总览_英文.svg", "额度总览_混合比例.svg", "额度总览_英文_混合比例.svg",
		"额度总览_月费0-30美元.svg", "单价总览.svg", "单价总览_英文.svg", "前沿单价_AA智力榜.svg", "前沿额度表_TB4·AA榜_英文.txt"}
	for _, n := range need {
		if _, err := os.Stat(filepath.Join(root, "_build", n)); err != nil { t.Fatalf("missing %s", n) }
	}
}
