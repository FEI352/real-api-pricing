package charts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var publishBoards = [][3]string{
	{"AA智力榜", "aa-intelligence", "AA Intelligence"},
	{"AA编程Agent榜", "aa-coding-agent", "AA Coding Agent"},
	{"CodeArena榜", "code-arena", "Code Arena"},
	{"AgentArena榜", "agent-arena", "Agent Arena"},
	{"OpenDesign设计榜", "open-design-arena", "OpenDesign Arena"},
	{"TB4终端榜", "terminal-bench-4", "Terminal-Bench 4.0"},
	{"TB4·AA榜", "aa-terminal-bench-4", "Terminal-Bench 4.0 (AA)"},
	{"DeepSWE榜", "deepswe-1-1", "DeepSWE v1.1"},
}

var publishOverviews = [][2]string{
	{"monthly-allowance-overview-fee-0-30-usd", "Monthly allowance · $0–30 / 月额度 · $0–30"},
	{"monthly-allowance-overview-fee-30-100-usd", "Monthly allowance · $30–100 / 月额度 · $30–100"},
	{"monthly-allowance-overview-fee-100-300-usd", "Monthly allowance · $100–300 / 月额度 · $100–300"},
	{"monthly-allowance-overview", "Monthly allowance · all plans / 月额度 · 全部"},
	{"monthly-allowance-overview-hybrid-scale", "Monthly allowance · hybrid scale / 月额度 · 混合比例"},
	{"real-price-overview", "Real unit price / 真实单价总览"},
}

var publishFrontierKinds = [][3]string{
	{"frontier-price", "Frontier price", "前沿单价"},
	{"frontier-allowance", "Frontier allowance", "前沿额度"},
}

type exportPair struct {
	Source      string
	Destination string
}

func boardByTag(tag string) (string, string, bool) {
	for _, b := range publishBoards {
		if b[0] == tag { return b[1], b[2], true }
	}
	return "", "", false
}
func boardBySlug(slug string) (string, string, bool) {
	for _, b := range publishBoards {
		if b[1] == slug { return b[0], b[2], true }
	}
	return "", "", false
}

// ExportList mirrors publish_charts.exports().
func ExportList(root string) []exportPair {
	build := filepath.Join(root, "_build")
	charts := filepath.Join(root, "charts")
	out := []exportPair{{filepath.Join(build, "帕累托交互图.html"), filepath.Join(charts, "zh", "pareto", "帕累托交互图.html")}}
	entries, err := os.ReadDir(build)
	if err != nil { return out }
	var names []string
	for _, e := range entries {
		if e.IsDir() { continue }
		ext := filepath.Ext(e.Name())
		if ext != ".svg" && ext != ".png" && ext != ".txt" { continue }
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		source := filepath.Join(build, name)
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		lang := "zh"
		if strings.Contains(stem, "_英文") { lang = "en" }
		base := strings.ReplaceAll(stem, "_英文", "")
		var category, destName string
		if strings.HasPrefix(base, "帕累托_") {
			if !strings.HasSuffix(base, "_全量") { continue }
			tag := strings.TrimSuffix(strings.TrimPrefix(base, "帕累托_"), "_全量")
			slug, _, ok := boardByTag(tag)
			if !ok { continue }
			category = "pareto"
			if lang == "en" { destName = "pareto" + "-" + slug } else { destName = "帕累托_" + tag }
		} else if strings.Contains(base, "总览") {
			category = "overview"
			destName = base
			if lang == "en" {
				if strings.HasPrefix(base, "额度") { destName = "monthly-allowance-overview" } else { destName = "real-price-overview" }
				if idx := strings.Index(base, "_月费"); idx >= 0 {
					fee := strings.TrimSuffix(base[idx+len("_月费"):], "美元")
					destName += "-fee-" + fee + "-usd"
				}
				if strings.Contains(base, "混合比例") { destName += "-hybrid-scale" }
				if strings.Contains(base, "表") { destName += "-table" }
			}
		} else if strings.HasPrefix(base, "前沿") {
			category = "frontier"
			parts := strings.SplitN(base, "_", 2)
			if len(parts) < 2 { continue }
			prefix, tag := parts[0], parts[1]
			slug, _, ok := boardByTag(tag)
			if !ok { continue }
			if lang == "zh" {
				destName = base
			} else {
				kind := "price"
				if strings.Contains(prefix, "额度") { kind = "allowance" }
				destName = "frontier-" + kind + "-" + slug
				if strings.Contains(prefix, "表") { destName += "-table" }
			}
		} else {
			continue
		}
		dest := filepath.Join(charts, lang, category, destName+ext)
		out = append(out, exportPair{Source: source, Destination: dest})
	}
	return out
}

// PublishCharts copies _build exports into charts/ and writes the bilingual index.
func PublishCharts(root string) (int, error) {
	exports := ExportList(root)
	destToSource := map[string]string{}
	exported := make([]string, 0, len(exports))
	for _, e := range exports {
		if err := os.MkdirAll(filepath.Dir(e.Destination), 0o755); err != nil { return 0, err }
		b, err := os.ReadFile(e.Source)
		if err != nil { return 0, err }
		if err := os.WriteFile(e.Destination, b, 0o644); err != nil { return 0, err }
		destToSource[e.Destination] = e.Source
		rel, _ := filepath.Rel(root, e.Destination)
		exported = append(exported, filepath.ToSlash(rel))
	}
	zhPair := func(en string) string {
		src := destToSource[en]
		want := strings.ReplaceAll(filepath.Base(src), "_英文", "")
		dir := filepath.Dir(src)
		for _, e := range exports {
			if filepath.Dir(e.Source) == dir && filepath.Base(e.Source) == want { return e.Destination }
		}
		return en
	}
	lines := []string{"# Charts / 图表目录", "",
		"All Pareto charts use the full dataset. Static charts summarize the highest archived configuration reference. / 帕累托图均使用全量套餐；静态图为最高存档配置参考汇总。", "",
		"[All-configuration interactive view / 全配置交互图（中文）](zh/pareto/帕累托交互图.html) · Download the HTML to open locally; Plotly requires network access. / 下载HTML后本地打开，Plotly需要联网。", "",
		"Token mixes and conversion rules: [CONVENTIONS.md](../CONVENTIONS.md). / 负载与换算规则见 [CONVENTIONS.md](../CONVENTIONS.md)。", ""}
	header := []string{"| Chart / 图表 | English SVG | 中文 SVG | English PNG | 中文 PNG |", "|---|---|---|---|---|"}
	chartRow := func(label, enName, category string) {
		enSVG := filepath.Join(root, "charts", "en", category, enName+".svg")
		zhSVG := zhPair(enSVG)
		chartRel := func(p string) string { r, _ := filepath.Rel(filepath.Join(root, "charts"), p); return filepath.ToSlash(r) }
		links := []string{
			"[SVG](" + chartRel(enSVG) + ")", "[SVG](" + chartRel(zhSVG) + ")",
			"[PNG](" + chartRel(strings.TrimSuffix(enSVG, ".svg")+".png") + ")",
			"[PNG](" + chartRel(strings.TrimSuffix(zhSVG, ".svg")+".png") + ")",
		}
		lines = append(lines, "| "+label+" | "+strings.Join(links, " | ")+" |")
	}
	lines = append(lines, "## Pareto charts / 帕累托图", "")
	lines = append(lines, header...)
	for _, b := range publishBoards {
		chartRow(b[2]+" / "+b[0], "pareto-"+b[1], "pareto")
	}
	lines = append(lines, "", "## Overviews / 总览", "")
	lines = append(lines, header...)
	for _, ov := range publishOverviews { chartRow(ov[1], ov[0], "overview") }
	lines = append(lines, "", "## Frontier subsets / 按榜前沿", "")
	lines = append(lines, header...)
	for _, fk := range publishFrontierKinds {
		for _, b := range publishBoards {
			chartRow(fk[1]+" · "+b[2]+" / "+fk[2]+" · "+b[0], fk[0]+"-"+b[1], "frontier")
		}
	}
	type tableEntry struct{ category, enName, label string }
	var tables []tableEntry
	for _, fk := range publishFrontierKinds {
		for _, b := range publishBoards {
			tables = append(tables, tableEntry{"frontier", fk[0] + "-" + b[1] + "-table", fk[1] + " · " + b[2] + " / " + fk[2] + " · " + b[0]})
		}
	}
	for _, ov := range publishOverviews {
		tables = append(tables, tableEntry{"overview", ov[0] + "-table", ov[1]})
	}
	lines = append(lines, "", "## Data tables / 数据表", "", "| Table | 中文 TXT | English TXT |", "|---|---|---|")
	for _, t := range tables {
		en := filepath.Join(root, "charts", "en", t.category, t.enName+".txt")
		if _, err := os.Stat(en); err != nil { continue }
		zh := zhPair(en)
		chartRel := func(p string) string { r, _ := filepath.Rel(filepath.Join(root, "charts"), p); return filepath.ToSlash(r) }
		lines = append(lines, "| "+t.label+" | [TXT]("+chartRel(zh)+") | [TXT]("+chartRel(en)+") |")
	}
	if err := os.WriteFile(filepath.Join(root, "charts", "README.md"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil { return 0, err }
	pub, _ := json.MarshalIndent(exported, "", "  ")
	pub = append(pub, '\n')
	_ = os.WriteFile(filepath.Join(root, "_build", "published-charts.json"), pub, 0o644)
	return len(exports), nil
}
