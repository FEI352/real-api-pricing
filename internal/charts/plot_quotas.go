package charts

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/FEI352/real-api-pricing/internal/project"
)

var quotaViewCN = map[string]string{"quotas": "额度", "prices": "单价"}
var boardCN = map[string]string{
	"arena_code": "CodeArena榜", "arena_agent_mode": "AgentArena榜",
	"aa_intelligence_index": "AA智力榜", "aa_coding_agent_index": "AA编程Agent榜",
	"open_design_arena": "OpenDesign设计榜", "terminal_bench_4": "TB4终端榜",
	"aa_terminal_bench_4": "TB4·AA榜", "deepswe_1_1": "DeepSWE榜",
}

type quotaText struct {
	quotasTitle, pricesTitle, quotasSubtitle, pricesSubtitle, quotasAxis, pricesAxis,
	quotasOrder, pricesOrder, mixedNote, footer, shared, metered string
	headers []string
}

func quotaTexts(stdMix [3]float64) map[string]quotaText {
	cachePct := fmt.Sprintf("%.0f%%", stdMix[0]*100)
	inputPct := fmt.Sprintf("%.1f%%", stdMix[1]*100)
	outputPct := fmt.Sprintf("%.1f%%", stdMix[2]*100)
	return map[string]quotaText{
		"zh": {
			quotasTitle: "订阅额度总览 · 套餐 × 实际服务模型",
			pricesTitle: "真实单价总览 · 订阅与 API 统一对比",
			quotasSubtitle: "默认月 = 4 周，Kimi独立月池 = 周池×5，Droid 月 = 周×2；饱和使用；全口径 token；按量 API 无月额度",
			pricesSubtitle: fmt.Sprintf("美元/credits与API三段价统一按%s缓存 / %s输入 / %s输出折算；直接total-token实测不重算", cachePct, inputPct, outputPct),
			quotasAxis: "月可用 token（亿，对数轴）", pricesAxis: "真实单价（美元 / 百万 token，对数轴）",
			quotasOrder: "额度从高到低", pricesOrder: "单价从低到高",
			mixedNote: "03及以后保持对数轴；仅重画01、02，其像素长度分别为03的{ratio1:.1f}×和{ratio2:.1f}×。01超出左栏后沿左栏右缘折下，不再穿越右栏。",
			footer: "颜色 = 套餐/API 提供方；置信度 [H] 高 / [M] 中 / [L] 低；编号为排序序号，同值依次列出，不代表模型能力排名。",
			shared: "同套餐各模型额度不可相加。Claude Max (9/14+)：2026-09-14起永久额度估算，非当前活动期上限。数据：adopted.csv。",
			metered: "按量计费",
			headers: []string{"序号", "套餐", "价格/月", "服务模型", "月额度(亿)", "$/MTok", "置信度"},
		},
		"en": {
			quotasTitle: "Monthly token allowance | Subscription plan x served model",
			pricesTitle: "Effective token price | Subscriptions and APIs compared",
			quotasSubtitle: "Default month = 4 weeks; Kimi monthly pool = 5× weekly, Droid month = 2× weekly; full utilization, all token types; APIs have no allowance",
			pricesSubtitle: fmt.Sprintf("Dollar/credit and API rates use %s cache / %s input / %s output; direct total-token measurements are not normalized", cachePct, inputPct, outputPct),
			quotasAxis: "Monthly tokens (billions, log scale)", pricesAxis: "Effective price (USD per million tokens, log scale)",
			quotasOrder: "Highest allowance first", pricesOrder: "Lowest price first",
			mixedNote: "Rows 03 onward stay on the log scale. Only rows 01–02 are redrawn at {ratio1:.1f}× and {ratio2:.1f}× row 03's pixel length; row 01 folds down at the right edge of the left column and never crosses the right column.",
			footer: "Color = plan/API provider; confidence [H] high / [M] medium / [L] low; numbers indicate row order, not model capability. Ties listed sequentially.",
			shared: "Allowances within a plan are not additive. Claude Max (9/14+): estimated permanent allowances from 2026-09-14, not current boosted limits. Source: adopted.csv.",
			metered: "Pay-as-you-go",
			headers: []string{"No.", "Plan", "Monthly fee", "Served model", "Monthly tokens (B)", "USD/MTok", "Confidence"},
		},
	}
}

var vendorCodes = map[string]string{
	"OpenAI": "OA", "Anthropic": "AN", "SpaceXAI": "XA", "Cursor": "CU",
	"Kimi": "KI", "Zhipu": "GL", "MiniMax": "MM", "Alibaba": "AL",
	"OpenCode": "OC", "OpenDesign": "OD", "OpenKodo": "OK", "Command Code": "CC", "Ollama": "OL",
	"DeepSeek": "DS", "Google": "GE", "Tencent": "TC", "StepFun": "SF", "Devin": "DV",
	"Xiaomi": "MI", "Factory": "FA", "Test": "TE", "Mistral": "MS", "Local": "LO",
}

type quotaCtx struct {
	root    string
	theme   *Theme
	texts   map[string]quotaText
	stdMix  [3]float64
	conv    map[string]any
	feeBands []map[string]any
	points  []map[string]any
	boards  []map[string]any
	pointsMeta map[string]map[string]any
	renderStems []string
}

func readAdoptedStrings(root string) ([]map[string]string, error) {
	f, err := os.Open(filepath.Join(root, "data", "adopted.csv"))
	if err != nil { return nil, err }
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil { return nil, err }
	recs[0][0] = strings.TrimPrefix(recs[0][0], "\ufeff")
	fields := recs[0]
	var out []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, k := range fields { if i < len(rec) { row[k] = rec[i] } }
		out = append(out, row)
	}
	return out, nil
}

func rowToAny(r map[string]string) map[string]any {
	m := map[string]any{}
	for k, v := range r { m[k] = v }
	return m
}

func feeBandRows(rows []map[string]any, band map[string]any) []map[string]any {
	var out []map[string]any
	minF, maxF := toF(band["min"]), toF(band["max"])
	minInc, _ := band["minInclusive"].(bool)
	maxInc, _ := band["maxInclusive"].(bool)
	for _, row := range rows {
		if toS(row["billing"]) != "subscription" || toS(row["monthly_tokens"]) == "" || toS(row["price_usd"]) == "" { continue }
		fee := toF(row["price_usd"])
		lower := fee >= minF
		if !minInc { lower = fee > minF }
		upper := fee <= maxF
		if !maxInc { upper = fee < maxF }
		if lower && upper { out = append(out, row) }
	}
	return out
}

func qPlanName(row map[string]any, lang string) string {
	if lang == "en" && toS(row["plan_name_en"]) != "" {
		name := toS(row["plan_name_en"])
		if strings.HasPrefix(toS(row["plan_id"]), "kimi_") { name += " †" }
		return name
	}
	name := toS(row["plan_name"])
	if strings.HasPrefix(name, "GLM ") {
		name = strings.ReplaceAll(strings.ReplaceAll(name, "老客", "v2"), "新客", "v3")
	}
	if toS(row["plan_gen"]) != "" && !strings.HasPrefix(name, "GLM ") {
		name += " (" + toS(row["plan_gen"]) + ")"
	}
	if strings.HasPrefix(toS(row["plan_id"]), "kimi_") { name += " †" }
	if lang == "en" {
		repls := [][2]string{
			{"Kimi 会员 49", "Kimi Andante (CN)"}, {"Kimi 会员 ", "Kimi CN "},
			{"新客", "New"}, {"老客", "Existing"}, {"阿里云百炼", "Alibaba Cloud CN"},
			{"闲时", "Off-peak"}, {"中间值", "Midpoint"}, {"忙时", "Peak"}, {"学生版", "(Student)"},
			{"（Haiku >100k 档）", " (>100k tier)"}, {"（Haiku 50/50 混合档）", " (50/50 mixed tier)"},
		}
		for _, r := range repls { name = strings.ReplaceAll(name, r[0], r[1]) }
		if strings.HasPrefix(toS(row["plan_id"]), "kimi_") { name = strings.ReplaceAll(name, "Kimi CN ", "Kimi CN CNY ") }
		// regex (促销至 M/D) -> (promo until M/D)
		idx := strings.Index(name, "(促销至 ")
		if idx >= 0 {
			if end := strings.Index(name[idx:], ")"); end > 0 {
				mid := name[idx+len("(促销至 "):idx+end]
				name = name[:idx] + "(promo until " + mid + ")" + name[idx+end+1:]
			}
		}
	}
	return name
}

func qFeeText(row map[string]any, lang string) string {
	price := toS(row["price"])
	if price == "" { return quotaTexts([3]float64{})[lang].metered }
	if toS(row["plan_name_en"]) != "" && toS(row["currency"]) == "CNY" {
		usd := toF(row["price_usd"])
		if lang == "zh" { return fmt.Sprintf("¥%s（国际 $%s）", price, formatG(usd)) }
		return fmt.Sprintf("$%s · CN ¥%s", formatG(usd), price)
	}
	return toS(row["currency"]) + " " + price
}

func qTextWidth(s string) int {
	w := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || r >= 0x3000 && r <= 0x303e || r >= 0xff01 && r <= 0xff60 || (r >= 0x1100 && r <= 0x115e) || (r >= 0xac00 && r <= 0xd7a3) || (r >= 0x20000) {
			w += 2
		} else { w += 1 }
	}
	return w
}
func qPad(s string, width int) string {
	w := qTextWidth(s)
	if w < width { return s + strings.Repeat(" ", width-w) }
	return s
}
func monthlyValue(row map[string]any, lang string) float64 {
	v := toF(row["monthly_yi"])
	if lang == "en" { return v / 10 }
	return v
}

func sortedQuotaRows(rows []map[string]any, view string) []map[string]any {
	out := make([]map[string]any, len(rows))
	copy(out, rows)
	if view == "quotas" {
		var filtered []map[string]any
		for _, r := range out {
			if toS(r["billing"]) == "subscription" && (toS(r["monthly_tokens"]) != "" || toS(r["unmetered"]) == "true") {
				filtered = append(filtered, r)
			}
		}
		out = filtered
		sort.SliceStable(out, func(i, j int) bool {
			ui := toS(out[i]["unmetered"]) != "true"
			uj := toS(out[j]["unmetered"]) != "true"
			if ui != uj { return !ui } // Python key (unmetered != "true", -yi): false<true -> unmetered first
			return toF(out[i]["monthly_yi"]) > toF(out[j]["monthly_yi"])
		})
		return out
	}
	sort.SliceStable(out, func(i, j int) bool { return toF(out[i]["real_usd_per_mtok"]) < toF(out[j]["real_usd_per_mtok"]) })
	return out
}

func frontierRows(rows []map[string]any, points []map[string]any, board string) []map[string]any {
	index := map[string]map[string]any{}
	for _, p := range points { index[toS(p["id"])] = p }
	var candidates []map[string]any
	for _, row := range rows {
		point := index[toS(row["plan_id"])+"::"+toS(row["served_model"])]
		if point == nil || point[board+"__score"] == nil { continue }
		c := map[string]any{}
		for k, v := range row { c[k] = v }
		c["board_score"] = toF(point[board+"__score"])
		c["board_variant"] = toS(point[board+"__variant"])
		c["plan_gen"] = toS(point["plan_gen"])
		c["board_harness"] = point[board+"__agent_harness"]
		c["board_effort"] = point[board+"__reasoning_effort"]
		c["board_mapping"] = point[board+"__mapping_kind"]
		c["board_mapping_confidence"] = point[board+"__mapping_confidence"]
		c["board_mapping_note"] = point[board+"__mapping_note"]
		candidates = append(candidates, c)
	}
	var out []map[string]any
	for _, row := range candidates {
		dominated := false
		rp := toF(row["real_usd_per_mtok"])
		rs := toF(row["board_score"])
		for _, other := range candidates {
			if toS(other["plan_id"]) == toS(row["plan_id"]) && toS(other["served_model"]) == toS(row["served_model"]) { continue }
			op := toF(other["real_usd_per_mtok"])
			os := toF(other["board_score"])
			if op <= rp && os >= rs && (op < rp || os > rs) { dominated = true; break }
		}
		if !dominated { out = append(out, row) }
	}
	return out
}

func qPriceText(value float64) string {
	return formatG(math.Round(value*1e5) / 1e5)
}
func promoUntilText(row map[string]any) string {
	until := toS(row["promo_until"])
	if until == "" { return "" }
	mm := strings.TrimLeft(until[5:7], "0")
	dd := strings.TrimLeft(until[8:10], "0")
	return mm + "/" + dd
}
func unmeteredLabel(row map[string]any, lang string, withDollar bool) string {
	price := "≈0"
	if withDollar { price = "≈$0" }
	md := promoUntilText(row)
	if md != "" {
		if lang == "en" { return fmt.Sprintf("%s · promo until %s, unmetered", price, md) }
		return fmt.Sprintf("%s · 促销至%s，不计额度", price, md)
	}
	if lang == "en" { return price + " · permanent unmetered" }
	return price + " · 永久不计额度"
}

func qLocaliseVariant(variant, lang string) string {
	if lang == "zh" {
		return strings.ReplaceAll(variant, " [vendor self-report]", " [厂商自报]")
	}
	return variant
}

func wrapText(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 { return s }
	lines := []string{}
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) <= width { cur += " " + w } else { lines = append(lines, cur); cur = w }
	}
	lines = append(lines, cur)
	return strings.Join(lines, "\n")
}

func chartVariant(row map[string]any, lang string) string {
	variant := qLocaliseVariant(toS(row["board_variant"]), lang)
	if len([]rune(variant)) <= 60 { return variant }
	harness := toS(row["board_harness"])
	marker := " [vendor self-report]"
	if lang == "zh" { marker = " [厂商自报]" }
	if harness != "" && strings.HasPrefix(variant, harness+" - ") {
		model := strings.TrimPrefix(variant, harness+" - ")
		source := ""
		if strings.HasSuffix(model, marker) {
			if lang == "zh" { source = " · 厂商自报" } else { source = " · vendor self-report" }
			model = strings.TrimSuffix(model, marker)
		}
		return model + "\n" + harness + source
	}
	return wrapText(variant, 60)
}

func quotaFrontierCaption(board map[string]any) string {
	return fmt.Sprintf("%s | %s | %s", toS(board["name"]), toS(board["metric"]), toS(board["snapshot"]))
}
func quotaFrontierRule(lang string) string {
	if lang == "zh" { return "前沿按全量订阅/API（含不计额度的 ≈$0 促销点，与帕累托图一致）的单价与得分筛选，非额度排名；同价同分套餐均保留；缺分模型不参与，估算不确定性未纳入筛选。" }
	return "Selected by price and score across all subscriptions/APIs (including unmetered ≈$0 promo points, as in the Pareto charts), not by allowance. Equivalent plans retained; unscored models excluded; uncertainty not modeled."
}
func quotaEvidenceNote(lang string) string {
	if lang == "zh" { return "† Kimi：¥199的K3点以K3-256K为主，约84%反推周池×5得14.51亿；K2.7纯样本11.9M/月0.76%得15.68亿；其余档按官方倍率推算；同名档国内外并点，月费/单价按国际版美元标价（$19/$39/$99），¥价为国内实付。OpenCode Go按官方美元池和三段价套统一标准负载换算。" }
	return "† Kimi: CNY199 K3 uses a K3-256K-dominant / ~84% weekly sample ×5 = 1.451B; pure K2.7 uses 11.9M / 0.76% = 1.568B. Other tiers are scaled by official ratios. Same-name CN/global tiers are merged; fee and unit price use the international USD list ($19/$39/$99), ¥ is the domestic list price. OpenCode Go uses official dollar pools and rates under the standard workload."
}
func quotaExchangeNote(conv map[string]any, lang string) string {
	rate := toF(conv["usdPerCny"])
	fx := toMap(conv["exchangeRate"])
	if lang == "zh" { return fmt.Sprintf("汇率：1 USD = %s CNY（%s，%s）；人民币月费 ÷ 汇率换算美元（Kimi 同名并点档除外，按国际版美元标价）。", formatG(rate), toS(fx["date"]), toS(fx["labelZh"])) }
	return fmt.Sprintf("FX: 1 USD = %s CNY (%s, %s); CNY monthly fees divided by this rate (merged same-name Kimi tiers use the international USD list instead).", formatG(rate), toS(fx["date"]), toS(fx["labelEn"]))
}

func quotaOutputStem(view string, board map[string]any, lang string, table bool, feeBand map[string]any) string {
	var base string
	if board != nil { base = "前沿" + quotaViewCN[view] } else { base = quotaViewCN[view] + "总览" }
	if table { base += "表" }
	if board != nil { base += "_" + boardCN[toS(board["id"])] }
	if feeBand != nil { base += "_月费" + toS(feeBand["id"]) + "美元" }
	if lang == "en" { base += "_英文" }
	return base
}

func (q *quotaCtx) writeTextTable(rows []map[string]any, view, lang string, board map[string]any, feeBand map[string]any) error {
	text := q.texts[lang]
	head := append([]string{}, text.headers...)
	if board != nil {
		head = append(head, toS(board["metric"]), map[string]string{"zh": "得分版本", "en": "Score variant"}[lang],
			"Harness", map[string]string{"zh": "思考强度", "en": "Reasoning effort"}[lang],
			map[string]string{"zh": "映射", "en": "Mapping"}[lang])
	}
	var body [][]string
	for i, r := range rows {
		name := qPlanName(r, lang)
		monthly := "-"
		unm := toS(r["unmetered"]) == "true"
		if unm {
			if lang == "zh" { monthly = "不计额度" } else { monthly = "unmetered" }
		} else if toS(r["monthly_tokens"]) != "" {
			monthly = formatG(monthlyValue(r, lang))
		}
		price := qPriceText(toF(r["real_usd_per_mtok"]))
		if unm { price = unmeteredLabel(r, lang, false) }
		conf := toS(r["confidence"])
		row := []string{strconv.Itoa(i + 1), name, qFeeText(r, lang), func() string {
			if d := toS(r["model_display"]); d != "" { return d }
			return toS(r["served_model"])
		}(), monthly, price, conf}
		if board != nil {
			variant := qLocaliseVariant(toS(r["board_variant"]), lang)
			h := toS(r["board_harness"]); if h == "" { h = "—" }
			eff := toS(r["board_effort"]); if eff == "" { eff = "—" }
			row = append(row, formatG(toF(r["board_score"])), variant, h, eff, toS(r["board_mapping"]))
		}
		body = append(body, row)
	}
	widths := make([]int, len(head))
	for i, h := range head {
		widths[i] = qTextWidth(h)
		for _, b := range body { if w := qTextWidth(b[i]); w > widths[i] { widths[i] = w } }
	}
	joinRow := func(cells []string) string {
		parts := make([]string, len(cells))
		for i, c := range cells { parts[i] = qPad(c, widths[i]) }
		return strings.TrimRight(strings.Join(parts, "  "), " ")
	}
	line := joinRow(head)
	seps := make([]string, len(widths))
	for i, w := range widths { seps[i] = strings.Repeat("-", w) }
	sep := strings.Join(seps, "  ")
	out := []string{qTitle(text, view), qSubtitle(text, view), text.shared, text.footer,
		quotaEvidenceNote(lang), quotaExchangeNote(q.conv, lang),
		map[string]string{"zh": "汇率来源：", "en": "FX source: "}[lang] + toS(toMap(q.conv["exchangeRate"])["source"]),
		line, sep}
	for _, b := range body { out = append(out, joinRow(b)) }
	if board != nil {
		out = append([]string{quotaFrontierCaption(board), quotaFrontierRule(lang)}, out...)
	}
	if feeBand != nil {
		labelKey := "labelZh"
		if lang == "en" { labelKey = "labelEn" }
		prefix := map[string]string{"zh": "订阅月费：", "en": "Monthly subscription fee: "}[lang]
		out = append([]string{prefix + toS(feeBand[labelKey])}, out...)
	}
	stem := quotaOutputStem(view, board, lang, true, feeBand)
	if err := os.MkdirAll(filepath.Join(q.root, "_build"), 0o755); err != nil { return err }
	return os.WriteFile(filepath.Join(q.root, "_build", stem+".txt"), []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

func (q *quotaCtx) annotationOf(row map[string]any, value float64, view, lang string, board map[string]any) string {
	var valueLabel string
	if toS(row["unmetered"]) == "true" {
		md := promoUntilText(row)
		if view == "prices" { valueLabel = unmeteredLabel(row, lang, true) } else if lang == "zh" {
			valueLabel = "永久不计额度"
		} else if md != "" {
			valueLabel = "unmetered · promo until " + md
		} else { valueLabel = "permanent unmetered" }
	} else if view == "quotas" { valueLabel = formatG(value) } else { valueLabel = "$" + qPriceText(value) }
	ch := q.theme.ChannelOfID(toS(row["plan_id"]))
	code := vendorCodes[ch]
	if code == "" && len(ch) >= 2 { code = strings.ToUpper(ch[:2]) }
	conf := strings.ToUpper(toS(row["confidence"])[:1])
	ann := fmt.Sprintf("%s  %s [%s]", valueLabel, code, conf)
	if board != nil {
		score := formatG(toF(row["board_score"]))
		if strings.Contains(toS(board["metric"]), "%") { score = fmt.Sprintf("%+g%%", toF(row["board_score"])) }
		if lang == "zh" { ann += "\n得分: " + score } else { ann += "\nScore: " + score }
	}
	return ann
}

func xmlEsc(s string) string { return svgEscape(s) }

func (q *quotaCtx) drawQuotaChart(rows []map[string]any, view, lang string, board map[string]any, feeBand map[string]any, mixed bool) error {
	text := q.texts[lang]
	ncols := 1
	if board == nil { ncols = 2 }
	half := (len(rows) + ncols - 1) / ncols
	width := 1600
	height := 260 + half*24
	if height < 600 { height = 600 }
	left, right, top := 360.0, 40.0, 110.0
	plotW := float64(width) - left - right
	colW := plotW / float64(ncols)
	// values
	values := make([]float64, len(rows))
	var positive []float64
	for i, r := range rows {
		if toS(r["unmetered"]) == "true" { values[i] = 0 } else if view == "quotas" { values[i] = monthlyValue(r, lang) } else { values[i] = toF(r["real_usd_per_mtok"]) }
		if values[i] > 0 { positive = append(positive, values[i]) }
	}
	baseline := 1e-9
	if len(positive) > 0 { baseline = positive[0]*0.6; for _, v := range positive { if v < baseline { baseline = v } }; baseline = baseline * 0.6 }
	xhi := 1.0
	if len(positive) > 0 { mx := positive[0]; for _, v := range positive { if v > mx { mx = v } }; xhi = mx * 1.4 }
	if view == "quotas" { xhi *= 2.2 }
	if board != nil && view == "quotas" { xhi *= 1.2 }
	logRatio := math.Log(xhi / baseline)
	if logRatio <= 0 { logRatio = 1 }
	var s []string
	title := qTitle(text, view)
	if feeBand != nil {
		labelKey := "labelEn"; if lang == "zh" { labelKey = "labelZh" }
		title += " | " + map[string]string{"zh": "月费 ", "en": "Monthly fee "}[lang] + toS(feeBand[labelKey])
	}
	if mixed { if lang == "zh" { title += " · 混合比例" } else { title += " | mixed scale" } }
	if board != nil {
		if lang == "zh" { title = "最高配置参考前沿 · " + title } else { title = "Top-configuration reference frontier | " + title }
	}
	s = append(s, fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img">`, width, height, width, height),
		fmt.Sprintf(`<rect width="%d" height="%d" fill="#FAF9F6"/>`, width, height),
		svgText(24, 38, title, 20, "#1F2328", "start", 700, ""),
		svgText(24, 64, func() string { if board != nil { return quotaFrontierCaption(board) }; return qSubtitle(text, view) }(), 11, "#505A64", "start", 400, ""))
	var legend []string
	seenCh := map[string]bool{}
	for _, r := range rows {
		ch := q.theme.ChannelOfID(toS(r["plan_id"]))
		if ch != "" && !seenCh[ch] { seenCh[ch] = true; legend = append(legend, ch) }
	}
	lx := 24.0
	for _, ch := range legend {
		c := q.theme.ColorOf(ch)
		label := vendorCodes[ch]
		if label == "" && len(ch) >= 2 { label = strings.ToUpper(ch[:2]) }
		s = append(s, fmt.Sprintf(`<rect x="%.0f" y="80" width="10" height="10" fill="%s"/>`, lx, c),
			svgText(lx+14, 89, label+" "+ch, 10, "#505A64", "start", 400, ""))
		lx += 110
	}
	rowH := 22.0
	for col := 0; col < ncols; col++ {
		start := col * half
		end := start + half
		if end > len(rows) { end = len(rows) }
		x0 := left + float64(col)*colW + 10
		barMax := colW - 230
		if barMax < 80 { barMax = 80 }
		titleS := fmt.Sprintf("%02d–%02d  |  %s", start+1, end, qOrder(text, view))
		s = append(s, svgText(x0, top-8, titleS, 12, "#505A64", "start", 600, ""))
		for i := start; i < end; i++ {
			r := rows[i]
			y := top + float64(i-start)*rowH + 14
			ch := q.theme.ChannelOfID(toS(r["plan_id"]))
			color := q.theme.ColorOf(ch); if color == "" { color = q.theme.Fallback }
			sep := " · "
			if board != nil { sep = "\n" }
			label := fmt.Sprintf("%02d. %s%s%s", i+1, qPlanName(r, lang), sep, func() string {
				if board != nil { return chartVariant(r, lang) }
				if d := toS(r["model_display"]); d != "" { return d }
				return toS(r["served_model"])
			}())
			if board != nil {
				parts := strings.SplitN(label, "\n", 2)
				s = append(s, svgText(x0, y, parts[0], 10, "#20252B", "start", 400, ""))
				if len(parts) > 1 { s = append(s, svgText(x0, y+12, parts[1], 8.5, "#20252B", "start", 400, "")) }
			} else {
				s = append(s, svgText(x0, y, label, 9.5, "#20252B", "start", 400, ""))
			}
			val := values[i]
			barLen := 0.0
			if val > 0 {
				frac := math.Log(val/baseline) / logRatio
				if frac < 0 { frac = 0 }; if frac > 1 { frac = 1 }
				barLen = frac * barMax
			}
			if val > 0 {
				s = append(s, fmt.Sprintf(`<rect x="%.1f" y="%.1f" width="%.1f" height="12" rx="2" fill="%s"/>`, x0+barMax+8, y-10, barLen, color))
			}
			ann := q.annotationOf(r, val, view, lang, board)
			annLines := strings.Split(ann, "\n")
			ax := x0 + barMax + 16 + barLen
			for li, line := range annLines { s = append(s, svgText(ax, y-10+float64(li)*11, line, 9, "#20252B", "start", 500, "")) }
		}
	}
	yFoot := float64(height) - 30
	s = append(s,
		svgText(24, yFoot, text.footer, 9, "#505A64", "start", 400, ""),
		svgText(24, yFoot+14, text.shared+" · "+quotaEvidenceNote(lang), 9, "#505A64", "start", 400, ""),
		svgText(24, yFoot+28, quotaExchangeNote(q.conv, lang), 9, "#505A64", "start", 400, ""),
		`</svg>`,
	)
	stem := quotaOutputStem(view, board, lang, false, feeBand)
	if mixed { stem += "_混合比例" }
	if err := os.MkdirAll(filepath.Join(q.root, "_build"), 0o755); err != nil { return err }
	if err := os.WriteFile(filepath.Join(q.root, "_build", stem+".svg"), []byte(strings.Join(s, "\n")), 0o644); err != nil { return err }
	q.renderStems = append(q.renderStems, stem)
	return nil
}

// PlotQuotas renders overview/frontier tables+SVGs and 前沿筛选结果.json.
func PlotQuotas(root string) (int, error) {
	theme, err := LoadTheme(root)
	if err != nil { return 0, err }
	var conv map[string]any
	if err := readJSON(root, "data/conventions.json", &conv); err != nil { return 0, err }
	std := toMap(conv["standardTokenMix"])
	stdMix := [3]float64{toF(std["cache"]), toF(std["input"]), toF(std["output"])}
	bands, err := loadFeeBands(root)
	if err != nil { return 0, err }
	dep := loadDeprecated(root)
	rawRows, err := readAdoptedStrings(root)
	if err != nil { return 0, err }
	var allRows []map[string]any
	for _, r := range rawRows {
		if _, isDep := dep[r["served_model"]]; isDep { continue }
		allRows = append(allRows, rowToAny(r))
	}
	var positiveRows []map[string]any
	for _, r := range allRows {
		if price := toF(r["real_usd_per_mtok"]); price > 0 { positiveRows = append(positiveRows, r) }
	}
	var doc struct {
		Boards map[string]map[string]any `json:"boards"`
		Points []map[string]any          `json:"points"`
	}
	if err := readJSON(root, "derived/points.json", &doc); err != nil { return 0, err }
	var points []map[string]any
	for _, p := range doc.Points {
		if _, isDep := dep[toS(p["model"])]; isDep { continue }
		points = append(points, p)
	}
	q := &quotaCtx{root: root, theme: theme, texts: quotaTexts(stdMix), stdMix: stdMix, conv: conv,
		feeBands: bands, points: points, pointsMeta: doc.Boards}
	_ = qThemeNoop
	for _, band := range bands {
		selected := sortedQuotaRows(feeBandRows(positiveRows, band), "quotas")
		if len(selected) == 0 { continue }
		for _, lang := range []string{"zh", "en"} {
			if err := q.writeTextTable(selected, "quotas", lang, nil, band); err != nil { return 0, err }
			if err := q.drawQuotaChart(selected, "quotas", lang, nil, band, false); err != nil { return 0, err }
		}
	}
	count := 0
	for _, view := range []string{"quotas", "prices"} {
		ordered := sortedQuotaRows(positiveRows, view)
		for _, lang := range []string{"zh", "en"} {
			if err := q.writeTextTable(ordered, view, lang, nil, nil); err != nil { return 0, err }
			if err := q.drawQuotaChart(ordered, view, lang, nil, nil, false); err != nil { return 0, err }
			if view == "quotas" {
				if err := q.drawQuotaChart(ordered, view, lang, nil, nil, true); err != nil { return 0, err }
			}
		}
	}
	selections := map[string]any{}
	for _, boardID := range []string{"aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code",
		"arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1"} {
		meta := doc.Boards[boardID]
		if meta == nil { continue }
		selected := frontierRows(allRows, points, boardID)
		var frontierOut []map[string]any
		sortedSelected := sortedQuotaRows(selected, "prices")
		for _, r := range sortedSelected {
			unm := toS(r["unmetered"]) == "true"
			var promo any
			if p := toS(r["promo_until"]); p != "" { promo = p }
			frontierOut = append(frontierOut, map[string]any{
				"id": toS(r["plan_id"]) + "::" + toS(r["served_model"]),
				"model": toS(r["served_model"]),
				"price_usd_per_mtok": toF(r["real_usd_per_mtok"]),
				"unmetered": unm, "promo_until": promo,
				"score": r["board_score"], "variant": toS(r["board_variant"]),
				"agent_harness": r["board_harness"], "reasoning_effort": r["board_effort"],
				"mapping_kind": r["board_mapping"], "mapping_confidence": r["board_mapping_confidence"],
				"mapping_note": r["board_mapping_note"], "confidence": r["confidence"],
			})
		}
		var unscored []string
		key := boardID + "__score"
		for _, p := range points {
			if p[key] == nil { unscored = append(unscored, toS(p["id"])) }
		}
		sel := map[string]any{
			"name": meta["name"], "metric": meta["metric"], "url": meta["url"], "snapshot": meta["snapshot"],
			"frontier": frontierOut, "unscored": unscored,
		}
		selections[boardID] = sel
		board := map[string]any{"id": boardID, "name": meta["name"], "metric": meta["metric"], "url": meta["url"], "snapshot": meta["snapshot"]}
		for _, view := range []string{"quotas", "prices"} {
			ordered := sortedQuotaRows(selected, view)
			if len(ordered) == 0 { continue }
			for _, lang := range []string{"zh", "en"} {
				if err := q.writeTextTable(ordered, view, lang, board, nil); err != nil { return 0, err }
				if err := q.drawQuotaChart(ordered, view, lang, board, nil, false); err != nil { return 0, err }
				count++
			}
		}
	}
	frontDoc := map[string]any{"criterion": quotaFrontierRule("en"), "boards": selections}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false); enc.SetIndent("", "  ")
	if err := enc.Encode(frontDoc); err != nil { return 0, err }
	if err := project.WriteAtomic(filepath.Join(root, "_build", "前沿筛选结果.json"), bytes.TrimSuffix(buf.Bytes(), []byte("\n")), 0o644); err != nil { return 0, err }
	return count, nil
}

var qThemeNoop = 0

// ChannelOfID helper wrapper for quotaCtx.
func (t *Theme) ChannelOfID(id string) string {
	ch, err := t.ChannelOf(id, nil)
	if err != nil { return "" }
	return ch
}

func qTitle(t quotaText, view string) string {
	if view == "quotas" { return t.quotasTitle }
	return t.pricesTitle
}
func qSubtitle(t quotaText, view string) string {
	if view == "quotas" { return t.quotasSubtitle }
	return t.pricesSubtitle
}
func qOrder(t quotaText, view string) string {
	if view == "quotas" { return t.quotasOrder }
	return t.pricesOrder
}

// Plot runs PlotSVG + PlotQuotas and writes _build/render-manifest.json for
// scripts/render_svg.cjs (sharp PNG rendering of both Pareto and quota SVGs).
func Plot(root string) (map[string]any, error) {
	nPareto, err := PlotSVG(root)
	if err != nil { return nil, err }
	nFront, err := PlotQuotas(root)
	if err != nil { return nil, err }
	var svgs []svgChartResult
	if b, err := os.ReadFile(filepath.Join(root, "_build", "SVG坐标核对.json")); err == nil {
		_ = json.Unmarshal(b, &svgs)
	}
	var stems []string
	for _, s := range svgs { stems = append(stems, s.Stem) }
	entries, _ := os.ReadDir(filepath.Join(root, "_build"))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".svg") { continue }
		stem := strings.TrimSuffix(name, ".svg")
		if strings.HasPrefix(stem, "前沿") || strings.HasPrefix(stem, "额度总览") || strings.HasPrefix(stem, "单价总览") {
			stems = append(stems, stem)
		}
	}
	sort.Strings(stems)
	b, _ := json.MarshalIndent(stems, "", "  ")
	b = append(b, '\n')
	if err := os.WriteFile(filepath.Join(root, "_build", "render-manifest.json"), b, 0o644); err != nil { return nil, err }
	htmlBytes := 0
	if n, err := BuildHTML(root); err == nil { htmlBytes = n } else { return nil, err }
	return map[string]any{"ok": true, "paretoSvgs": nPareto, "frontierCharts": nFront, "renderStems": len(stems), "htmlBytes": htmlBytes}, nil
}

// ChartVariant exposes the chart_variant label wrapper for the check suite.
func ChartVariant(row map[string]any, lang string) string { return chartVariant(row, lang) }
