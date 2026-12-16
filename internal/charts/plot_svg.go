package charts

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/labels"
	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	svgLeft   = 120.0
	svgRight  = 1338.0
	svgTop    = 233.0
	svgBottom = 705.0
)

var svgBoards = map[string][2]string{
	"arena_code":             {"CodeArena榜", "Code Arena"},
	"arena_agent_mode":       {"AgentArena榜", "Agent Arena"},
	"aa_intelligence_index":  {"AA智力榜", "Artificial Analysis"},
	"aa_coding_agent_index":  {"AA编程Agent榜", "AA Coding Agent"},
	"open_design_arena":      {"OpenDesign设计榜", "OpenDesign Arena"},
	"terminal_bench_4":       {"TB4终端榜", "Terminal-Bench 4.0"},
	"aa_terminal_bench_4":    {"TB4·AA榜", "TB4 (AA)"},
	"deepswe_1_1":            {"DeepSWE榜", "DeepSWE v1.1"},
}

// order matches plot_svg.py COLORS palette order
var svgColorOrder = []string{"OpenAI", "Anthropic", "SpaceXAI", "Cursor", "Kimi", "Zhipu", "MiniMax", "Alibaba",
	"OpenCode", "OpenKodo", "Command Code", "Ollama", "DeepSeek", "Google", "Xiaomi",
	"Tencent", "StepFun", "Devin", "Factory"}

type svgChartResult struct {
	Stem        string           `json:"stem"`
	Board       string           `json:"board"`
	Tier        string           `json:"tier"`
	Language    string           `json:"language"`
	Bounds      [4]float64       `json:"bounds"`
	Coordinates []map[string]any `json:"coordinates"`
	Frontier    []map[string]any `json:"frontier"`
}

type svgGroup struct {
	Base    map[string]any
	Members []map[string]any
	Price   float64
	Score   float64
	ID      string
	Billing string
}

type svgCtx struct {
	root      string
	theme     *Theme
	colors    map[string]string
	fullOff   map[string][3]any // model::board -> {dx,dy,anchor}
	configOff map[string][3]any // board::model -> {dx,dy,anchor}
	stdMix    [3]float64
}

func svgEscape(s string) string {
	// Python html.escape: & < > " '
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")
	return r.Replace(s)
}

func svgText(x, y float64, content string, size float64, fill, anchor string, weight int, extra string) string {
	return fmt.Sprintf(`<text x="%.3f" y="%.3f" font-size="%g" fill="%s" text-anchor="%s" font-weight="%d" %s>%s</text>`,
		x, y, size, fill, anchor, weight, extra, svgEscape(content))
}

func fmtPrice(x float64) string {
	if x == 0 { return "≈$0" }
	s := fmt.Sprintf("%.5f", x)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return "$" + s
}

func promoText(p map[string]any, language string) string {
	until, _ := p["promo_until"].(string)
	if until != "" && len(until) >= 10 {
		mm := strings.TrimLeft(until[5:7], "0")
		dd := strings.TrimLeft(until[8:10], "0")
		if language == "en" { return fmt.Sprintf("≈$0 · promo until %s/%s, unmetered", mm, dd) }
		return fmt.Sprintf("≈$0 · 促销至%s/%s，不计额度", mm, dd)
	}
	if language == "en" { return "≈$0 · permanent unmetered" }
	return "≈$0 · 永久不计额度"
}

func svgPlanName(plan, language string) string {
	if strings.HasPrefix(plan, "GLM ") {
		plan = strings.ReplaceAll(strings.ReplaceAll(plan, "老客", "v2"), "新客", "v3")
	}
	plan = strings.ReplaceAll(plan, "Claude ", "")
	plan = strings.ReplaceAll(plan, "ChatGPT ", "")
	plan = strings.ReplaceAll(plan, "GLM Coding ", "GLM ")
	if language == "en" {
		repls := [][2]string{
			{" (9/14+)", " · from Sep 14"}, {" (促销至 10/31)", " · promo until Oct 31"},
			{" (老客 ¥149)", " · existing ¥149"}, {" (老客 ¥49)", " · existing ¥49"},
			{" (老客 ¥469)", " · existing ¥469"}, {" (老客 ¥699)", " · existing ¥699"},
			{" (新客 ¥118)", " · new ¥118"}, {" (新客 ¥538)", " · new ¥538"}, {" (新客 ¥1078)", " · new ¥1078"},
			{"阿里云百炼", "Alibaba Cloud"}, {"Kimi 会员", "Kimi Membership"},
			{"闲时", "off-peak"}, {"中间值", "midpoint"}, {"忙时", "peak"}, {"学生版", "(Student)"},
			{" (印度)", " (India)"}, {"印度", "India"},
			{"（Haiku >100k 档）", " · >100k tier"}, {"（Haiku 50/50 混合档）", " · 50/50 mixed tier"},
		}
		for _, r := range repls { plan = strings.ReplaceAll(plan, r[0], r[1]) }
		return plan
	}
	plan = strings.ReplaceAll(plan, " (9/14+)", " · 9/14+")
	plan = strings.ReplaceAll(plan, " (老客 ¥149)", " · 老客 ¥149")
	plan = strings.ReplaceAll(plan, " (促销至 10/31)", " · 促销至 10/31")
	return plan
}

func planLabel(q map[string]any, language string) string {
	planEn, _ := q["plan_en"].(string)
	if planEn == "" {
		return svgPlanName(toS(q["plan"]), language)
	}
	usd := "$" + strconv.FormatFloat(toF(q["price_usd"]), 'g', -1, 64)
	local, hasLocal := q["local_price"].(string)
	if language == "en" {
		if hasLocal && local != "" { return planEn + " · " + usd + " / CN " + local }
		return planEn
	}
	if hasLocal && local != "" { return svgPlanName(toS(q["plan"]), language) + " · " + local + " / 国际 " + usd }
	return svgPlanName(toS(q["plan"]), language)
}

func labelLines(g *svgGroup, language, board string) (string, string, string) {
	var plans []string
	for _, q := range g.Members {
		pl := planLabel(q, language)
		found := false
		for _, x := range plans { if x == pl { found = true; break } }
		if !found { plans = append(plans, pl) }
	}
	if len(plans) == 2 && strings.HasPrefix(plans[0], "Max ") && strings.HasPrefix(plans[1], "Max ") {
		if language == "en" { plans = []string{"Max 5x / 20x · from Sep 14"} } else { plans = []string{"Max 5x / 20x · 9/14+"} }
	}
	var models []string
	for _, q := range g.Members {
		m := toS(q["model_display"])
		found := false
		for _, x := range models { if x == m { found = true; break } }
		if !found { models = append(models, m) }
	}
	name := strings.Join(models, " / ")
	if board != "" {
		for _, q := range g.Members {
			if v := q[board+"__score_is_estimated"]; v != nil && v != false {
				if language == "en" { name += " [AA estimate]" } else { name += " [AA估计]" }
				break
			}
		}
		for _, q := range g.Members {
			if v := q[board+"__score_is_self_reported"]; v == true {
				if language == "en" { name += " [self-reported]" } else { name += " [厂商自报]" }
				break
			}
		}
		if effort := toS(g.Base[board+"__reasoning_effort"]); effort != "" { name += " · " + effort }
		if harness := toS(g.Base[board+"__agent_harness"]); harness != "" { name = harness + " · " + name }
	}
	var price string
	if unm, _ := g.Base["unmetered"].(bool); unm {
		price = promoText(g.Base, language)
	} else {
		price = fmtPrice(g.Price)
	}
	return name, strings.Join(plans, " / "), price
}

func loadLabelOffsets(root string) map[string][3]any {
	out := map[string][3]any{}
	var doc struct {
		Offsets map[string]struct {
			DX float64 `json:"dx"`
			DY float64 `json:"dy"`
			Anchor string `json:"anchor"`
		} `json:"offsets"`
	}
	b, err := os.ReadFile(filepath.Join(root, "config", "label-offsets.json"))
	if err != nil { return out }
	if json.Unmarshal(b, &doc) != nil { return out }
	for k, v := range doc.Offsets {
		anchor := v.Anchor
		if anchor != "start" && anchor != "middle" && anchor != "end" { anchor = "start" }
		out[k] = [3]any{v.DX, v.DY, anchor}
	}
	return out
}

func (c *svgCtx) channel(p map[string]any) string {
	var vendor *string
	if v, ok := p["vendor"].(string); ok { vendor = &v }
	ch, err := c.theme.ChannelOf(toS(p["id"]), vendor)
	if err != nil { return "other" }
	return ch
}

func (c *svgCtx) channelID(id string) string {
	ch, err := c.theme.ChannelOf(id, nil)
	if err != nil { return "" }
	return ch
}

func luminance(hexColor string) float64 {
	h := strings.TrimPrefix(hexColor, "#")
	if len(h) != 6 { return 0 }
	vals := [3]float64{}
	for i := 0; i < 3; i++ {
		n, _ := strconv.ParseInt(h[i*2:i*2+2], 16, 64)
		c := float64(n) / 255
		if c <= 0.03928 { vals[i] = c / 12.92 } else { vals[i] = math.Pow((c+0.055)/1.055, 2.4) }
	}
	return 0.2126*vals[0] + 0.7152*vals[1] + 0.0722*vals[2]
}

func shade(hexColor string, amount float64) string {
	h := strings.TrimPrefix(hexColor, "#")
	var b strings.Builder
	b.WriteString("#")
	for i := 0; i < 3; i++ {
		n, _ := strconv.ParseInt(h[i*2:i*2+2], 16, 64)
		v := int(math.Round(float64(n) * (1 - amount)))
		if v < 0 { v = 0 }
		b.WriteString(fmt.Sprintf("%02X", v))
	}
	return b.String()
}

var fullTierLabelOffsets = map[string][3]any{
	"deepseek-v4.1-flash-1214::aa_intelligence_index": {40.0, 40.0, "middle"},
	"claude-haiku-5.5::aa_intelligence_index": { -8.0, -60.0, "middle"},
	"deepseek-v4.1-flash-1214::aa_terminal_bench_4": { -32.0, -20.0, "end"},
	"claude-haiku-5.5::aa_terminal_bench_4": { -8.0, 40.0, "end"},
	"claude-sonnet-5.5::arena_agent_mode": { -220.0, 20.0, "end"},
	"deepseek-v4.1-flash-1017::arena_agent_mode": {40.0, 60.0, "middle"},
	"claude-haiku-5.5::arena_agent_mode": { -8.0, -60.0, "middle"},
	"claude-sonnet-5.5::arena_code": { -8.0, 20.0, "end"},
	"deepseek-v4.1-flash-1017::arena_code": { -8.0, -60.0, "start"},
	"claude-haiku-5.5::arena_code": { -8.0, 20.0, "end"},
	"claude-opus-5.5::terminal_bench_4": {16.0, 40.0, "end"},
	"claude-sonnet-5.5::terminal_bench_4": {40.0, -40.0, "middle"},
	"deepseek-v4.1-flash-1017::terminal_bench_4": { -32.0, -20.0, "end"},
	"mimo-v2.6-flash::open_design_arena": { -8.0, -140.0, "end"},
	"deepseek-v4.1-flash-eco::aa_intelligence_index": { -20.0, -7.0, "end"},
	"deepseek-v4.1-flash-eco::aa_coding_agent_index": { -20.0, 45.0, "end"},
	"deepseek-v4.1-flash-eco::aa_terminal_bench_4": { -20.0, -70.0, "end"},
	"kimi-k3.1-pro::aa_terminal_bench_4": { -20.0, -110.0, "end"},
	"gemini-4-carbon::aa_terminal_bench_4": { -250.0, 40.0, "end"},
}

// labelPosition ports plot_svg.label_position: it only moves labels, never points.
func (c *svgCtx) labelPosition(model, board string, x, y float64, tier string) (float64, float64, string) {
	off := func(dx, dy float64, anchor string) (float64, float64, string) { return x + dx, y + dy, anchor }
	if tier == "full" {
		if v, ok := c.configOff[board+"::"+model]; ok {
			return x + v[0].(float64), y + v[1].(float64), v[2].(string)
		}
		if v, ok := fullTierLabelOffsets[model+"::"+board]; ok {
			return x + v[0].(float64), y + v[1].(float64), v[2].(string)
		}
	}
	switch model {
	case "claude-opus-5":
		if board == "aa_coding_agent_index" { return off(24, -72, "start") }
		return off(-24, -49, "end")
	case "gpt-6-astra":
		if board == "aa_intelligence_index" { return off(-24, 30, "end") }
		if board == "aa_coding_agent_index" { return off(24, -108, "start") }
	case "claude-opus-4.8":
		if board == "aa_intelligence_index" { return off(24, 43, "start") }
		if board == "aa_coding_agent_index" { return off(-24, 47, "end") }
		return off(-24, 13, "end")
	case "claude-sonnet-5":
		if board == "arena_agent_mode" && tier == "full" { return off(-40, -100, "end") }
		return off(22, -54, "start")
	case "deepseek-v4.1-flash-eco":
		if board == "arena_agent_mode" { return off(-26, -46, "end") }
	case "claude-sonnet-5.5":
		if board == "aa_terminal_bench_4" { return off(16, -80, "start") }
		if tier == "full" {
			switch board {
			case "aa_coding_agent_index": return off(-16, -35, "end")
			case "aa_intelligence_index": return off(24, -40, "start")
			case "arena_code": return off(-90, -20, "end")
			case "open_design_arena": return off(-64, -70, "end")
			}
		}
	case "claude-opus-5.5":
		if board == "aa_intelligence_index" { return off(-20, -18, "end") }
		if tier == "full" {
			if board == "aa_terminal_bench_4" { return off(12, -20, "start") }
			if board == "aa_coding_agent_index" { return off(12, -80, "start") }
		}
	case "gpt-6.3-astra":
		if board == "aa_intelligence_index" { return off(63, -57, "end") }
	case "gpt-6.1-sol":
		if board == "open_design_arena" && tier == "full" { return off(0, -90, "end") }
	case "muse-spark-1.3-contributor":
		if board == "aa_intelligence_index" && tier == "full" { return off(-40, -52, "end") }
	case "gpt-6-sol":
		if board == "open_design_arena" && tier == "full" { return off(-20, 80, "end") }
	case "mimo-v2.6-pro":
		if board == "aa_intelligence_index" { return off(-30, 20, "end") }
		if board == "arena_code" { return off(28, -47, "start") }
	case "mimo-v2.6-flash":
		if board == "deepswe_1_1" { return off(112, 159, "end") }
		if board == "aa_intelligence_index" && tier == "full" { return off(10, 0, "start") }
		if board == "aa_terminal_bench_4" && tier == "full" { return off(-168, -236, "end") }
		if board == "open_design_arena" && tier == "full" { return off(-40, -40, "end") }
	case "mimo-v2.5":
		if board == "aa_intelligence_index" { return off(22, -25, "start") }
		if board == "arena_code" && tier == "full" { return off(0, 20, "start") }
	}
	if model == "muse-spark-1.3-contributor" {
		if board == "aa_intelligence_index" { return off(20, -150, "end") }
	}
	switch model {
	case "step-5-preview":
		if board == "aa_intelligence_index" { return off(45, -140, "start") }
		if board == "aa_terminal_bench_4" {
			if tier == "full" { return off(-4, -156, "start") }
			return off(-1, 41, "end")
		}
	case "gemini-3.8-flash":
		if board == "aa_coding_agent_index" { return off(-30, -30, "end") }
	case "gemini-4-hydrogen":
		if board == "aa_intelligence_index" { return off(-20, 8, "end") }
		if board == "aa_terminal_bench_4" { return off(-20, 20, "end") }
		if board == "aa_coding_agent_index" { return off(-20, 20, "end") }
	case "glm-5.3":
		if board == "aa_intelligence_index" { return off(24, -108, "start") }
		if board == "arena_code" {
			if tier == "full" { return off(-5, 201, "middle") }
			return off(10, -65, "start")
		}
		return off(24, -31, "start")
	case "glm-5.3-flash":
		if board == "aa_intelligence_index" { return off(95, -93, "start") }
		if board == "open_design_arena" { return off(-24, 45, "end") }
		if board == "arena_agent_mode" { return off(14, -68, "start") }
		if board == "arena_code" {
			if tier == "full" { return off(-120, -23, "end") }
			return off(16, 15, "start")
		}
		if board == "aa_terminal_bench_4" && tier == "full" { return off(-292, 20, "end") }
		return off(23, -40, "start")
	case "deepseek-v4-flash":
		return off(-24, 49, "end")
	case "deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-1017":
		if board == "aa_intelligence_index" {
			if tier == "full" { return off(-20, 25, "end") }
			return off(10, -50, "start")
		}
		if model == "deepseek-v4.1-flash-1017" && board == "deepswe_1_1" { return off(-24, -52, "end") }
		if model == "deepseek-v4.1-flash-1017" && board == "terminal_bench_4" { return off(-141, 21, "end") }
		if model == "deepseek-v4.1-flash-1017" && board == "arena_agent_mode" && tier == "full" { return off(0, -170, "middle") }
		if model == "deepseek-v4.1-flash-1017" && board == "arena_code" && tier == "full" { return off(0, -160, "middle") }
		if board == "aa_terminal_bench_4" && tier == "full" { return off(-4, 124, "end") }
		if board == "aa_coding_agent_index" { return off(-20, -60, "end") }
		return off(-24, 49, "end")
	case "gpt-6-luna":
		if board == "aa_terminal_bench_4" {
			if tier == "full" { return off(-8, 28, "end") }
			return off(-150, -30, "end")
		}
		if board == "aa_intelligence_index" { return off(20, -40, "start") }
		if board == "aa_coding_agent_index" {
			if tier == "full" { return off(0, -110, "middle") }
			return off(10, -78, "end")
		}
		if board == "arena_agent_mode" && tier == "full" { return off(0, -140, "middle") }
		if board == "arena_code" && tier == "full" { return off(0, -140, "middle") }
		if board == "open_design_arena" && tier == "full" { return off(-10, 118, "end") }
		return off(-20, -52, "end")
	case "gpt-5.6-luna":
		if board == "terminal_bench_4" || board == "aa_terminal_bench_4" { return off(5, 25, "end") }
		if board == "aa_intelligence_index" { return off(-24, 58, "end") }
		if board == "aa_coding_agent_index" && tier == "full" { return off(-30, -20, "end") }
		if board == "arena_code" && tier == "full" { return off(-10, 110, "end") }
		return off(5, 57, "end")
	case "gpt-5.6-terra":
		if board == "aa_intelligence_index" { return off(-24, 65, "end") }
		return off(24, -55, "start")
	case "step-3.7-flash":
		if board == "aa_intelligence_index" { return off(0, -70, "start") }
	case "step-3.5-flash":
		if board == "aa_intelligence_index" { return off(0, 20, "end") }
	case "swe-2":
		if board == "terminal_bench_4" { return off(74, 27, "end") }
	case "claude-haiku-5.5":
		if board == "aa_coding_agent_index" { return off(-20, 30, "end") }
	case "gemini-4-carbon":
		if board == "aa_terminal_bench_4" { return off(-20, 40, "end") }
		if board == "aa_intelligence_index" { return off(16, -80, "start") }
		return off(24, 10, "start")
	case "gemini-4-neon":
		if board == "aa_terminal_bench_4" { return off(20, -52, "start") }
		if board == "aa_intelligence_index" { return off(24, -64, "start") }
		if board == "aa_coding_agent_index" { return off(-28, -82, "end") }
	case "gpt-6.1-terra":
		if board == "aa_intelligence_index" { return off(16, -45, "start") }
		if board == "aa_terminal_bench_4" { return off(16, 30, "start") }
	}
	if x-180 < svgLeft { return off(20, -52, "start") }
	return off(-20, -52, "end")
}

func mergeGroups(points []map[string]any, key string) []*svgGroup {
	var groups []*svgGroup
	index := map[string]int{}
	for _, p := range points {
		price := toF(p["real_usd_per_mtok"])
		score := toF(p[key])
		k := fmt.Sprintf("%v|%v", price, score)
		if idx, ok := index[k]; ok {
			groups[idx].Members = append(groups[idx].Members, p)
			continue
		}
		g := &svgGroup{Base: p, Members: []map[string]any{p}, Price: price, Score: score,
			ID: toS(p["id"]), Billing: toS(p["billing"])}
		index[k] = len(groups)
		groups = append(groups, g)
	}
	return groups
}

func paretoGroups(groups []*svgGroup, key string) []*svgGroup {
	sorted := make([]*svgGroup, len(groups))
	copy(sorted, groups)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Price != sorted[j].Price { return sorted[i].Price < sorted[j].Price }
		return sorted[i].Score > sorted[j].Score
	})
	best := math.Inf(-1)
	var out []*svgGroup
	for _, g := range sorted {
		if g.Score > best {
			best = g.Score
			out = append(out, g)
		}
	}
	return out
}

func pyFloat(f float64) string {
	if f == 0 { return "0.0" }
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if math.Abs(f) >= 1e-4 && math.Abs(f) < 1e15 {
		s = strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") { s += ".0" }
	}
	return s
}

func formatG(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

func (c *svgCtx) draw(board string, meta map[string]any, points []map[string]any, tier, language string) (svgChartResult, error) {
	key := board + "__score"
	var valid []map[string]any
	for _, p := range points {
		if p[key] == nil { continue }
		price := toF(p["real_usd_per_mtok"])
		unm, _ := p["unmetered"].(bool)
		if !(price > 0 || unm) { continue }
		if tier != "full" && toS(p["tier"]) != "main" { continue }
		valid = append(valid, p)
	}
	var subPts, apiPts []map[string]any
	for _, p := range valid {
		if toS(p["billing"]) == "subscription" { subPts = append(subPts, p) } else if toS(p["billing"]) == "metered" { apiPts = append(apiPts, p) }
	}
	subs := mergeGroups(subPts, key)
	api := mergeGroups(apiPts, key)
	all := append(append([]*svgGroup{}, subs...), api...)
	frontier := paretoGroups(all, key)
	frontIDs := map[string]bool{}
	for _, g := range frontier { frontIDs[g.ID] = true }

	var priced []float64
	hasZero := false
	for _, p := range valid {
		price := toF(p["real_usd_per_mtok"])
		if price > 0 { priced = append(priced, price) }
		if price == 0 { hasZero = true }
	}
	xmin := 0.001 / 1.48
	if len(priced) > 0 {
		mn, mx := priced[0], priced[0]
		for _, v := range priced { if v < mn { mn = v }; if v > mx { mx = v } }
		xmin = mn / 1.48
	}
	xmax := 1.6
	if len(priced) > 0 {
		mx := priced[0]
		for _, v := range priced { if v > mx { mx = v } }
		xmax = mx * 1.6
	}
	zeroSlot := 0.0
	if hasZero { zeroSlot = 0.055 }
	logRight := svgRight - (svgRight-svgLeft)*zeroSlot
	ystep := 5.0
	if board == "arena_code" { ystep = 50.0 }
	yminVal := math.Inf(1)
	ymaxVal := math.Inf(-1)
	for _, p := range valid {
		sc := toF(p[key])
		if sc < yminVal { yminVal = sc }
		if sc > ymaxVal { ymaxVal = sc }
	}
	if math.IsInf(yminVal, 0) { yminVal = 0 }
	if math.IsInf(ymaxVal, 0) { ymaxVal = 10 }
	ymin := math.Floor(yminVal/ystep)*ystep - ystep*0.2
	ymax := math.Ceil(ymaxVal/ystep)*ystep + ystep*0.4
	sx := func(v float64) float64 {
		if v == 0 { return svgRight - 22 }
		return svgLeft + math.Log(xmax/v)/math.Log(xmax/xmin)*(logRight-svgLeft)
	}
	sy := func(v float64) float64 {
		return svgBottom - (v-ymin)/(ymax-ymin)*(svgBottom-svgTop)
	}
	suffix := ""
	if tier == "full" { suffix = "_全量" }
	langSuffix := ""
	if language == "en" { langSuffix = "_英文" }
	stem := fmt.Sprintf("帕累托_%s%s%s", svgBoards[board][0], suffix, langSuffix)
	scope := "精选"
	if tier == "full" { scope = "全量" }
	if language == "en" {
		if tier == "full" { scope = "Full" } else { scope = "Selected" }
	}
	headline := "真实单价 × 评测配置参考"
	frontierCaption := "帕累托前沿 · " + scope
	snapshotCaption := "榜单快照  "
	if language == "en" {
		headline = "Real price × benchmark reference"
		frontierCaption = "Pareto frontier · " + scope
		snapshotCaption = "Leaderboard snapshot  "
	}
	presentByChannel := map[string]string{}
	for _, g := range valid {
		ch := c.channel(g)
		if _, ok := presentByChannel[ch]; !ok { presentByChannel[ch] = c.colors[ch] }
	}
	type legendItem struct { w float64; kind string; name, color, label string }
	mappedLabel := map[string]string{"Anthropic": "Claude", "Zhipu": "GLM"}
	var present []string
	for _, name := range svgColorOrder {
		if _, ok := presentByChannel[name]; ok { present = append(present, name) }
	}
	var legend []legendItem
	for _, name := range present {
		label := mappedLabel[name]
		if label == "" { label = name }
		legend = append(legend, legendItem{17 + labels.TextWidth(label, 12), "mark", name, c.colors[name], label})
	}
	frontierLabel := "帕累托前沿"
	apiLabel := "按量 API"
	if language == "en" { frontierLabel = "Pareto frontier"; apiLabel = "Metered API" }
	legend = append(legend,
		legendItem{39 + labels.TextWidth(frontierLabel, 12), "line", "", "", frontierLabel},
		legendItem{19 + labels.TextWidth(apiLabel, 12), "diamond", "", "", apiLabel},
	)
	rows, xx := 1, 57.0
	for _, it := range legend {
		if xx > 57 && xx+it.w > 1384 { xx, rows = 57, rows+1 }
		xx += it.w + 26
	}
	legendBase := 834 + 24*(rows-1)
	height := legendBase + 106
	if hasZero { height += 21 }

	metaName := toS(meta["name"])
	metaSnapshot := toS(meta["snapshot"])
	metaMetric := toS(meta["metric"])
	metaURL := toS(meta["url"])
	metricSuffix := ""
	if strings.Contains(metaName, " v") {
		parts := strings.Split(metaName, " ")
		metricSuffix = " " + parts[len(parts)-1]
	}
	bo := svgBoards[board]
	var s []string
	s = append(s,
		fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="1440" height="%d" viewBox="0 0 1440 %d" role="img" aria-labelledby="title desc">`, height, height),
		fmt.Sprintf(`<title id="title">%s · %s · %s</title>`, svgEscape(metaName), map[string]string{"en": "Pareto frontier", "zh": "帕累托前沿"}[language], scope),
	)
	if language == "en" {
		s = append(s, `<desc id="desc">Real unit price uses a logarithmic scale and gets cheaper to the right. Higher scores are better. Subscriptions and metered APIs both participate in the Pareto frontier.</desc>`)
	} else {
		s = append(s, `<desc id="desc">价格为对数轴，越右越便宜；分数越高越好。订阅和按量API共同参与帕累托前沿。</desc>`)
	}
	s = append(s,
		`<style>text{font-family:"Microsoft YaHei","Segoe UI",sans-serif} .serif{font-family:"Times New Roman",serif} .number{font-family:"Segoe UI",sans-serif;font-variant-numeric:tabular-nums} .label-name{paint-order:stroke;stroke:#fff;stroke-width:5px;stroke-linejoin:round} .point:hover{opacity:1}</style>`,
		fmt.Sprintf(`<rect width="1440" height="%d" fill="#FAF9F6"/>`, height),
		svgText(56, 32, "REAL API PRICING", 10, "#90968D", "start", 400, `letter-spacing="2.1"`),
		svgText(54, 85, headline, 36, "#343A33", "start", 300, `letter-spacing=".8"`),
		`<path d="M61 147 Q197 141 343 147" stroke="#9FDDD0" stroke-width="17" stroke-linecap="round" opacity=".55" fill="none"/>`,
		svgText(56, 146, "Pareto frontier", 44, "#35483E", "start", 400, `class="serif" font-style="italic"`),
		svgText(384, 143, frontierCaption, 16, "#858B81", "start", 400, ""),
		svgText(1388, 76, bo[1], 31, "#343A33", "end", 400, `class="serif"`),
		svgText(1388, 107, snapshotCaption+metaSnapshot, 12, "#737771", "end", 400, ""),
		svgText(1388, 136, metaMetric+metricSuffix, 12, "#737771", "end", 400, ""),
		`<rect x="40" y="184" width="1360" height="612" rx="20" fill="#FFFFFF"/>`,
	)
	ticks := []float64{.001, .002, .005, .01, .02, .05, .1, .2, .5, 1, 2, 5, 10}
	for _, tick := range ticks {
		if xmin <= tick && tick <= xmax {
			x := sx(tick)
			s = append(s,
				fmt.Sprintf(`<path d="M%.3f %.3fV%.3f" stroke="#E8EBE7" stroke-dasharray="2 7" opacity=".8"/>`, x, svgTop, svgBottom),
				svgText(x, 735, "$"+formatG(tick), 12, "#747B74", "middle", 400, `class="number"`),
			)
		}
	}
	if hasZero {
		bx := (logRight+sx(0))/2 - 8
		s = append(s,
			fmt.Sprintf(`<path d="M%.3f %.3fV%.3f" stroke="#D6DBD5" stroke-dasharray="4 4"/>`, logRight, svgTop, svgBottom),
			fmt.Sprintf(`<path d="M%.3f %.3f l5 -7 5 7 M%.3f %.3f l5 -7 5 7" stroke="#8B958D" stroke-width="1.2" fill="none"/>`, bx, svgBottom-6, bx+6, svgBottom+6),
			svgText(sx(0), 735, "≈$0", 12, "#747B74", "middle", 400, `class="number"`),
			svgText(sx(0), 750, map[string]string{"en": "unmetered", "zh": "不计额度"}[language], 9.5, "#8B958D", "middle", 400, ""),
		)
	}
	for tick := math.Ceil(ymin/ystep) * ystep; tick <= math.Floor(ymax/ystep)*ystep+1e-9; tick += ystep {
		y := sy(tick)
		suffixPct := ""
		if strings.Contains(metaMetric, "%") { suffixPct = "%" }
		s = append(s,
			fmt.Sprintf(`<path d="M%.3f %.3fH%.3f" stroke="#E8EBE7" stroke-dasharray="2 7" opacity=".8"/>`, svgLeft, y, svgRight),
			svgText(svgLeft-20, y+4, fmt.Sprintf("%.0f%s", tick, suffixPct), 12, "#747B74", "end", 400, `class="number"`),
		)
	}
	s = append(s,
		fmt.Sprintf(`<path d="M%.3f %.3fV%.3fH%.3f" fill="none" stroke="#E3E7E2"/>`, svgLeft, svgTop, svgBottom, svgRight),
		svgText(66, (svgTop+svgBottom)/2, metaMetric, 12, "#697169", "middle", 400, fmt.Sprintf(`transform="rotate(-90 66 %.1f)"`, (svgTop+svgBottom)/2)),
		svgText(720, 775, map[string]string{"en": "Real price · USD per million tokens", "zh": "真实单价 · 美元 / 百万 token"}[language], 13, "#5D655E", "middle", 400, ""),
		svgText(1338, 775, map[string]string{"en": "Cheaper →", "zh": "越右越便宜 →"}[language], 12, "#737B74", "end", 400, ""),
	)
	if len(frontier) > 0 {
		type xy struct{ x, y float64 }
		var pts []xy
		pts = append(pts, xy{svgLeft, sy(frontier[len(frontier)-1].Score)})
		for i := len(frontier) - 1; i >= 0; i-- {
			g := frontier[i]
			pts = append(pts, xy{sx(g.Price), sy(g.Score)})
		}
		pts = append(pts, xy{svgRight, sy(frontier[0].Score)})
		var pstr []string
		for _, p := range pts { pstr = append(pstr, fmt.Sprintf("%.3f,%.3f", p.x, p.y)) }
		s = append(s, fmt.Sprintf(`<path id="frontier" d="M%s" fill="none" stroke="#303630" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"/>`, strings.Join(pstr, " L")))
	}
	var coords []map[string]any
	for _, g := range all {
		x, y := sx(g.Price), sy(g.Score)
		ch := c.channel(g.Base)
		color := c.colors[ch]
		if color == "" { color = c.theme.Fallback }
		isFront := frontIDs[g.ID]
		var tlabels []string
		for _, q := range g.Members {
			tlabels = append(tlabels, fmt.Sprintf("%s · %s", toS(q["model_display"]), planLabel(q, language)))
		}
		conf := toS(g.Base["confidence"])
		tooltip := strings.Join(tlabels, " / ") + fmt.Sprintf(" · %s/MTok · %s · %s", fmtPrice(g.Price), formatG(g.Score), conf)
		var tails []string
		for _, q := range g.Members {
			tails = append(tails, fmt.Sprintf("%v · %v", q[board+"__variant"], q[board+"__mapping_note"]))
		}
		tooltip += strings.Join(tails, "")
		s = append(s, fmt.Sprintf(`<g class="point" data-billing="%s" data-frontier="%t" data-price="%s" data-score="%s" data-x="%.3f" data-y="%.3f" transform="translate(%.3f %.3f)"><title>%s</title>`,
			g.Billing, isFront, pyFloat(g.Price), pyFloat(g.Score), x, y, x, y, svgEscape(tooltip)))
		if isFront && g.Billing == "metered" {
			s = append(s,
				fmt.Sprintf(`<path d="M0 -12L12 0 0 12 -12 0Z" fill="#FFF" stroke="%s" stroke-width="1.35"/>`, color),
				fmt.Sprintf(`<path d="M0 -4L4 0 0 4 -4 0Z" fill="%s"/>`, color))
		} else if ch == "Devin" {
			if isFront {
				s = append(s,
					fmt.Sprintf(`<rect x="-11" y="-11" width="22" height="22" rx="6" fill="#FFF" stroke="%s" stroke-width="1.35"/>`, color),
					fmt.Sprintf(`<path d="M0 -7L7 0 0 7 -7 0Z" fill="%s"/>`, color))
			} else {
				s = append(s, fmt.Sprintf(`<path d="M0 -6L6 0 0 6 -6 0Z" fill="%s" opacity=".68"/>`, color))
			}
		} else if isFront {
			s = append(s,
				fmt.Sprintf(`<rect x="-11" y="-11" width="22" height="22" rx="6" fill="#FFF" stroke="%s" stroke-width="1.35"/>`, color),
				fmt.Sprintf(`<circle r="4" fill="%s"/>`, color))
		} else if g.Billing == "metered" {
			s = append(s, fmt.Sprintf(`<path d="M0 -5.5L5.5 0 0 5.5 -5.5 0Z" fill="white" stroke="%s" stroke-width="1.5" opacity=".68"/>`, color))
		} else {
			edge := ""
			if luminance(color) > .45 { edge = fmt.Sprintf(` stroke="%s" stroke-width=".9"`, shade(color, .32)) }
			s = append(s, fmt.Sprintf(`<rect x="-3.5" y="-3.5" width="7" height="7" rx="1.8" fill="%s" opacity=".68"%s/>`, color, edge))
		}
		s = append(s, `</g>`)
		coords = append(coords, map[string]any{
			"price": g.Price, "score": g.Score, "billing": g.Billing,
			"x": math.Round(x*1000) / 1000, "y": math.Round(y*1000) / 1000,
		})
	}
	for i := len(frontier) - 1; i >= 0; i-- {
		g := frontier[i]
		x, y := sx(g.Price), sy(g.Score)
		model := "None"
		if v, ok := g.Base["model"].(string); ok { model = v }
		lx, ly, anchor := c.labelPosition(model, board, x, y, tier)
		name, plan, price := labelLines(g, language, board)
		endY := ly - 13
		if ly < y { endY = ly + 19 }
		endX := lx - 6
		if anchor == "end" { endX = lx + 6 }
		vx, vy := endX-x, endY-y
		length := math.Hypot(vx, vy)
		startX := x + vx/length*15
		startY := y + vy/length*15
		s = append(s,
			fmt.Sprintf(`<g class="front-label" data-model="%s">`, model),
			fmt.Sprintf(`<path data-board="%s" data-x="%.3f" data-y="%.3f" d="M%.3f,%.3fQ%.3f,%.3f %.3f,%.3f" stroke="#C4CDC3" stroke-width=".8" fill="none"/>`,
				board, x, y, startX, startY, startX, endY, endX, endY),
			svgText(lx, ly, name, 16, "#343C34", anchor, 400, `class="label-name"`),
			svgText(lx, ly+20, plan, 11.5, "#8B9487", anchor, 400, ""),
			svgText(lx, ly+40, price, 14, "#566150", anchor, 400, `class="number"`),
			`</g>`,
		)
	}
	xx, row := 57.0, 0
	for _, it := range legend {
		if xx > 57 && xx+it.w > 1384 { xx, row = 57, row+1 }
		ty := 834.0 + 24*float64(row)
		switch it.kind {
		case "mark":
			label := it.label
			if it.name == "Devin" {
				s = append(s, fmt.Sprintf(`<path d="M%.0f %.0fL%.0f %.0fL%.0f %.0fL%.0f %.0fZ" fill="%s" opacity=".68"/>`, xx+4, ty-12, xx+8, ty-4, xx+4, ty+4, xx, ty-4, it.color))
			} else {
				s = append(s, fmt.Sprintf(`<rect x="%.0f" y="%.0f" width="8" height="8" fill="%s"/>`, xx, ty-8, it.color))
			}
			s = append(s, svgText(xx+17, ty, label, 12, "#687168", "start", 400, ""))
		case "line":
			s = append(s,
				fmt.Sprintf(`<path d="M%.0f %.0f h22" stroke="#303630" stroke-width="1.65"/>`, xx+9, ty-4),
				svgText(xx+39, ty, it.label, 12, "#687168", "start", 400, ""))
		default:
			s = append(s,
				fmt.Sprintf(`<path d="M%.0f %.0f l5 5 -5 5 -5 -5Z" fill="none" stroke="#8B958D" stroke-width="1.2"/>`, xx+5, ty-9),
				svgText(xx+19, ty, it.label, 12, "#687168", "start", 400, ""))
		}
		xx += it.w + 26
	}
	noteEn := "Claude Max: permanent allowance estimate from Sep 14; Pro: historical Opus 4.8 measurement. Y uses the top archived variant per model."
	noteZh := "Claude Max：9/14 起永久额度估算；Pro：Opus 5 周池面板反推。Y 取同模型存档最高分变体。"
	if board == "open_design_arena" {
		noteEn = "OpenDesign Harness reference; product/quota alignment unverified, not channel measurements."
		noteZh = "OpenDesign Harness 配置参考；产品/额度实测配置未对齐，不代表各渠道的实测成绩。"
	} else if board == "aa_coding_agent_index" || board == "terminal_bench_4" || board == "aa_terminal_bench_4" || board == "deepswe_1_1" {
		noteEn = "Highest archived configuration reference; harness and effort shown. Product/quota alignment unverified, not channel measurements."
		noteZh = "最高存档配置参考；标注harness与effort。产品/额度实测配置未对齐，不代表各渠道的实测成绩。"
	}
	note := noteZh
	if language == "en" { note = noteEn }
	promo := "≈$0 为 SWE-2 永久免费权益：Devin Desktop 与 CLI 中，Teams、Pro、Max 不计额度"
	if board == "terminal_bench_4" { promo += "；TB4 分数为 Cognition 自报" }
	promo += "。"
	if language == "en" {
		promo = "≈$0 = free SWE-2 in Devin Desktop and CLI: a permanent unmetered benefit on Teams, Pro and Max"
		if board == "terminal_bench_4" { promo += "; TB4 score self-reported by Cognition" }
		promo += "."
	}
	y := float64(legendBase + 40)
	mixLine := fmt.Sprintf("默认月=4周；Kimi月池=周池×5，Droid月=周×2 · 美元/credits换算：缓存%.0f%% / 输入%.1f%% / 输出%.1f%% · 直接total实测不重算", c.stdMix[0]*100, c.stdMix[1]*100, c.stdMix[2]*100)
	countLine := fmt.Sprintf("%d 个订阅位置 / %d 个 API 位置 / %d 个前沿位置", len(subs), len(api), len(frontier))
	if language == "en" {
		mixLine = fmt.Sprintf("Default month = 4 weeks; Kimi pool = 5×, Droid = 2× weekly · Dollar/credit: %.0f%% cache / %.1f%% input / %.1f%% output · Direct totals unchanged", c.stdMix[0]*100, c.stdMix[1]*100, c.stdMix[2]*100)
		countLine = fmt.Sprintf("%d subscription positions / %d API positions / %d frontier positions", len(subs), len(api), len(frontier))
	}
	s = append(s,
		svgText(56, y, mixLine, 12, "#727B72", "start", 400, ""),
		svgText(1384, y, countLine, 12, "#727B72", "end", 400, ""),
		svgText(56, y+24, note, 11, "#929A90", "start", 400, ""),
	)
	y += 45
	if hasZero {
		s = append(s, svgText(56, y, promo, 11, "#929A90", "start", 400, ""))
		y += 21
	}
	footer := "订阅与按量API共同参与前沿；连线中间不代表可购套餐。完整出处与假设见项目核对报告。"
	if language == "en" { footer = "Subscriptions and metered APIs share one frontier; line segments are visual guides, not purchasable plans." }
	s = append(s,
		svgText(56, y, footer, 11, "#929A90", "start", 400, ""),
		svgText(1384, y, strings.ReplaceAll(metaURL, "https://", ""), 11, "#929A90", "end", 400, ""),
		`</svg>`,
	)
	outDir := filepath.Join(c.root, "_build")
	if err := os.MkdirAll(outDir, 0o755); err != nil { return svgChartResult{}, err }
	if err := os.WriteFile(filepath.Join(outDir, stem+".svg"), []byte(strings.Join(s, "\n")), 0o644); err != nil {
		return svgChartResult{}, err
	}
	bounds := [4]float64{xmin, xmax, ymin, ymax}
	var frontOut []map[string]any
	for _, g := range frontier {
		frontOut = append(frontOut, map[string]any{"price": g.Price, "score": g.Score})
	}
	return svgChartResult{Stem: stem, Board: board, Tier: tier, Language: language, Bounds: bounds,
		Coordinates: coords, Frontier: frontOut}, nil
}

// PlotSVG generates all 32 Pareto SVGs and _build/SVG坐标核对.json.
func PlotSVG(root string) (int, error) {
	theme, err := LoadTheme(root)
	if err != nil { return 0, err }
	c := &svgCtx{root: root, theme: theme, colors: theme.Palette(svgColorOrder), configOff: loadLabelOffsets(root)}
	var conv map[string]any
	if err := readJSON(root, "data/conventions.json", &conv); err != nil { return 0, err }
	if mix := toMap(conv["standardTokenMix"]); mix != nil {
		c.stdMix = [3]float64{toF(mix["cache"]), toF(mix["input"]), toF(mix["output"])}
	}
	var doc struct {
		Boards map[string]map[string]any `json:"boards"`
		Points []map[string]any          `json:"points"`
	}
	if err := readJSON(root, "derived/points.json", &doc); err != nil { return 0, err }
	dep := loadDeprecated(root)
	var points []map[string]any
	for _, p := range doc.Points {
		if _, isDep := dep[toS(p["model"])]; isDep { continue }
		points = append(points, p)
	}
	// board iteration order from points.json object (json decode into map loses order);
	// use canonical BoardOrder list from compute order matching data["boards"] insertion.
	boardOrder := []string{"aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code",
		"arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1"}
	var results []svgChartResult
	for _, board := range boardOrder {
		meta := doc.Boards[board]
		if meta == nil { continue }
		for _, tier := range []string{"main", "full"} {
			for _, lang := range []string{"zh", "en"} {
				r, err := c.draw(board, meta, points, tier, lang)
				if err != nil { return 0, err }
				results = append(results, r)
			}
		}
	}
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil { return 0, err }
	if err := project.WriteAtomic(filepath.Join(root, "_build", "SVG坐标核对.json"), b, 0o644); err != nil { return 0, err }
	return len(results), nil
}
