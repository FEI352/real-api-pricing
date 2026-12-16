// Package compute is the Go implementation of scripts/compute.py: it joins
// adopted.csv × benchmark score snapshots × list prices into the derived
// points/configurations/mappings JSON+CSV files with golden parity.
package compute

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/manifest"
	"github.com/FEI352/real-api-pricing/internal/project"
)

// Result is the compact summary emitted by `realplan compute`.
type Result struct {
	OK                bool   `json:"ok"`
	Points            int    `json:"points"`
	Configurations    int    `json:"configurations"`
	Mappings          int    `json:"mappings"`
	Consistent        int    `json:"consistent"`
	Suspect           int    `json:"suspect"`
	NoCuratedBaseline int    `json:"noCuratedBaseline"`
	CrossModelSuspect int    `json:"crossModelSuspect"`
	DivergenceFile    string `json:"divergenceFile,omitempty"`
}

type listPrice struct {
	Cached   Num
	Input    Num
	Output   Num
	Currency string
	Blended  float64
}

const (
	priceDivergenceMin = 0.5
	priceDivergenceMax = 2.0
)

func parseFloatStr(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func readAdoptedCSV(root string) ([]map[string]string, error) {
	f, err := os.Open(filepath.Join(root, "data", "adopted.csv"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("empty adopted.csv")
	}
	recs[0][0] = strings.TrimPrefix(recs[0][0], "\ufeff")
	fields := recs[0]
	var rows []map[string]string
	for _, rec := range recs[1:] {
		row := make(map[string]string, len(fields))
		for i, k := range fields {
			if i < len(rec) {
				row[k] = rec[i]
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func intOrFloatFromAny(v any) Num {
	if n, ok := isNum(v); ok {
		return n
	}
	return Float(0)
}

func mixOf(m map[string]any, def Mix) Mix {
	if m == nil {
		return def
	}
	out := def
	if n, ok := isNum(m["cache"]); ok {
		out.Cache = n.Float64()
	}
	if n, ok := isNum(m["input"]); ok {
		out.Input = n.Float64()
	}
	if n, ok := isNum(m["output"]); ok {
		out.Output = n.Float64()
	}
	return out
}

func (e *engine) loadListPrices(scores []OMap) (map[string]*listPrice, error) {
	out := map[string]*listPrice{}
	for _, name := range e.listFiles {
		path := filepath.Join(e.root, "data", "research", name)
		var doc map[string]any
		if err := decodeJSONFile(path, &doc); err != nil {
			return nil, err
		}
		for _, mv := range sliceOf(doc["models"]) {
			m := mapOf(mv)
			if m == nil {
				continue
			}
			input := intOrFloatFromAny(m["input"])
			var cached Num
			if cv, ok := mapGetExists(m, "cachedInput"); ok && cv != nil {
				cached = intOrFloatFromAny(cv)
			} else {
				cached = Float(input.Float64() * 0.1)
			}
			output := intOrFloatFromAny(m["output"])
			currency := mapGetString(m, "currency")
			rate := 1.0
			if currency == "CNY" {
				rate = e.conv.USDPerCNY
			}
			mix := e.conv.Standard
			if tm := mapOf(m["tokenMix"]); tm != nil && len(tm) > 0 {
				mix = mixOf(tm, e.conv.Standard)
			}
			blended := (mix.Cache*cached.Float64() + mix.Input*input.Float64() + mix.Output*output.Float64()) / rate
			out[mapGetString(m, "model")] = &listPrice{
				Cached: cached, Input: input, Output: output, Currency: currency, Blended: blended,
			}
		}
	}
	if scores != nil {
		for _, s := range scores {
			board, _ := s.Get("board")
			// s has no raw boardId; aa_intelligence_index is the only board with raw pricing fallback.
			if strOf(board) != "aa_intelligence_index" {
				// In Python the check is (s.get("boardId") or s.get("board")) == "aa_intelligence_index".
				// configuration objects expose "board", so this matches.
				continue
			}
			model, _ := s.Get("model")
			modelStr := strOf(model)
			if modelStr == "" {
				continue
			}
			if _, exists := out[modelStr]; exists {
				continue
			}
			raw, _ := s.Get("raw_record")
			rawMap := mapOf(raw)
			sec := mapOf(mapGet(rawMap, "secondary"))
			pick := func(a, b any) any {
				if pyTruthy(a) { return a }
				return b
			}
			inpAny := pick(mapGet(sec, "price1mInputTokens"), mapGet(rawMap, "price1mInputTokens"))
			outAny := pick(mapGet(sec, "price1mOutputTokens"), mapGet(rawMap, "price1mOutputTokens"))
			cacheAny := pick(mapGet(sec, "cacheHitPrice"), mapGet(rawMap, "cacheHitPrice"))
			inp, okInp := isNum(inpAny)
			outp, okOut := isNum(outAny)
			if !okInp || !okOut {
				continue
			}
			var cached Num
			if c, ok := isNum(cacheAny); ok {
				cached = c
			} else {
				cached = Float(inp.Float64() * 0.1)
			}
			std := e.conv.Standard
			blended := std.Cache*cached.Float64() + std.Input*inp.Float64() + std.Output*outp.Float64()
			out[modelStr] = &listPrice{Cached: cached, Input: inp, Output: outp, Currency: "USD", Blended: blended}
		}
	}
	addFallback := func(list [][]any) {
		std := e.conv.Standard
		for _, t := range list {
			if len(t) < 5 {
				continue
			}
			model := fmt.Sprint(t[0])
			if _, exists := out[model]; exists {
				continue
			}
			cRead := Float(0)
			if f, ok := t[2].(float64); ok { cRead = Float(f) }
			inp := Float(0)
			if f, ok := t[3].(float64); ok { inp = Float(f) }
			outp := Float(0)
			if f, ok := t[4].(float64); ok { outp = Float(f) }
			blended := std.Cache*cRead.Float64() + std.Input*inp.Float64() + std.Output*outp.Float64()
			out[model] = &listPrice{Cached: cRead, Input: inp, Output: outp, Currency: "USD", Blended: blended}
		}
	}
	addFallback(e.models.OpenCodeGoModels)
	addFallback(e.models.CommandCodeGoatModels)
	for _, pair := range [][2]string{
		{"muse-spark-1.3-contributor", "muse-spark-1.3"},
		{"muse-spark-1.2-contributor", "muse-spark-1.2"},
	} {
		if target, ok := out[pair[1]]; ok {
			if _, exists := out[pair[0]]; !exists {
				cp := *target
				out[pair[0]] = &cp
			}
		}
	}
	return out, nil
}

func (e *engine) loadScores() ([]OMap, error) {
	records := currentScoreRecords(e.archives)
	out := make([]OMap, 0, len(records))
	for _, rec := range records {
		out = append(out, e.configuration(rec.Record, rec.Name))
	}
	return out, nil
}

// Run executes the full compute step and writes derived/*.
func Run(root string) (Result, error) {
	conv, err := loadConventions(root)
	if err != nil {
		return Result{}, err
	}
	models, err := loadModels(root)
	if err != nil {
		return Result{}, err
	}
	if _, err := loadBoardsConfig(root); err != nil {
		return Result{}, err
	}
	man, err := manifest.Load(manifest.FilePath(root))
	if err != nil {
		return Result{}, err
	}
	goodManifest := man
	archives, err := loadArchives(root, goodManifest.ScoreFiles)
	if err != nil {
		return Result{}, err
	}
	e := &engine{
		root: root, conv: conv, models: models,
		manifest: goodManifest.ScoreFiles, listFiles: goodManifest.ListPriceFiles,
		archives: archives, rawCache: map[string]*rawArchiveIndex{},
	}
	scores, err := e.loadScores()
	if err != nil {
		return Result{}, err
	}
	listPrices, err := e.loadListPrices(scores)
	if err != nil {
		return Result{}, err
	}
	curated, err := e.loadListPrices(nil)
	if err != nil {
		return Result{}, err
	}
	speedOverrides, err := e.loadSpeedOverrides()
	if err != nil {
		return Result{}, err
	}

	boardsMeta := map[string]map[string]any{}
	for _, a := range e.archives {
		isSupp := pyTruthy(a.Doc["supplement"])
		for _, bv := range sliceOf(a.Doc["boards"]) {
			b := mapOf(bv)
			if b == nil { continue }
			bid := mapGetString(b, "boardId")
			if bid == "" { continue }
			if isSupp {
				if _, ok := boardsMeta[bid]; !ok {
					boardsMeta[bid] = b
				}
			} else {
				boardsMeta[bid] = b
			}
		}
	}

	rows, err := readAdoptedCSV(root)
	if err != nil {
		return Result{}, err
	}
	var points []OMap
	var configPoints []OMap
	var crossModel []OMap

	for _, r := range rows {
		model := r["served_model"]
		real := parseFloatStr(r["real_usd_per_mtok"])
		lp := listPrices[model]
		var lb float64
		hasLB := lp != nil
		if hasLB {
			lb = lp.Blended
		}
		planEN := r["plan_name_en"]
		planEnAny := any(nil)
		if planEN != "" { planEnAny = planEN }
		gen := r["plan_gen"]
		genTag := ""
		if gen != "" { genTag = " (" + gen + ")" }
		display := models.displayOf(model)
		modelDisplay := display + genTag
		vendor := models.vendorOf(model)
		var localPrice any
		if planEN != "" && r["currency"] == "CNY" {
			localPrice = "¥" + r["price"]
		}
		label := r["plan_name"]
		if r["billing"] != "metered" {
			label = display + genTag + " · " + r["plan_name"]
		}
		var listPriceOut any
		if lp != nil {
			listPriceOut = OMap{
				{"cached", lp.Cached},
				{"input", lp.Input},
				{"output", lp.Output},
				{"currency", lp.Currency},
			}
		}
		var priceUSD any
		if r["price_usd"] != "" { priceUSD = Float(parseFloatStr(r["price_usd"])) }
		var monthlyYi any
		if r["monthly_yi"] != "" { monthlyYi = Float(parseFloatStr(r["monthly_yi"])) }
		var listBlended any
		var dVal any
		if hasLB {
			listBlended = Float(pyRound(lb, 4))
			dVal = Float(pyRound(real/lb, 4))
		}
		var promo any
		if r["promo_until"] != "" { promo = r["promo_until"] }
		var dataDate any
		if r["data_date"] != "" { dataDate = r["data_date"] }
		var dataKind any
		if r["data_date_kind"] != "" { dataKind = r["data_date_kind"] }
		var dataFrom any
		if r["data_date_from"] != "" { dataFrom = r["data_date_from"] }
		var quotaWindow, quotaWindowEn any
		if r["quota_window"] != "" { quotaWindow = r["quota_window"] }
		if r["quota_window_en"] != "" { quotaWindowEn = r["quota_window_en"] }

		pointID := r["plan_id"] + "::" + model
		p := OMap{
			{"id", pointID},
			{"plan", r["plan_name"]},
			{"plan_en", planEnAny},
			{"billing", r["billing"]},
			{"model", model},
			{"model_display", modelDisplay},
			{"plan_gen", gen},
			{"vendor", vendor},
			{"local_price", localPrice},
			{"label", label},
			{"workload", r["workload"]},
			{"list_price", listPriceOut},
			{"price_usd", priceUSD},
			{"monthly_yi", monthlyYi},
			{"real_usd_per_mtok", Float(real)},
			{"list_blended_usd_per_mtok", listBlended},
			{"d", dVal},
			{"confidence", r["confidence"]},
			{"tier", r["chart_tier"]},
			{"source", r["source"]},
			{"note", r["decision_note"]},
			{"unmetered", r["unmetered"] == "true"},
			{"promo_until", promo},
			{"data_date", dataDate},
			{"data_date_kind", dataKind},
			{"data_date_from", dataFrom},
			{"quota_window", quotaWindow},
			{"quota_window_en", quotaWindowEn},
		}

		override := speedOverrides[pointID]
		var overridePtr *speedOverride
		if override.Kind != "" {
			cp := override
			overridePtr = &cp
		}
		for _, board := range BoardOrder {
			options := candidates(r, scores, models, board)
			var selected OMap
			var bestScore float64
			for i, opt := range options {
				sc, _ := omapFloat(opt, "score")
				if i == 0 || sc > bestScore {
					bestScore = sc
					selected = opt
				}
			}
			var selection any
			if selected != nil {
				selection = "highest_archived_reference"
			}
			p = append(p, KV{board + "__selection", selection})
			p = append(p, KV{board + "__configuration_count", Int(len(options))})
			selFields := scoreFields(selected, model)
			selFields = applyMeasuredSpeed(selFields, selected, overridePtr)
			for _, kv := range selFields {
				if kv.Key == "speed_source" || kv.Key == "speed_detail" {
					continue
				}
				p = append(p, KV{board + "__" + kv.Key, kv.Value})
			}
			if selected != nil {
				selModel, _ := selected.Get("model")
				if strOf(selModel) != model {
					if benchVal, ok := p.Get(board + "__benchmark_list_price"); ok {
						if bench, okNum := isNum(benchVal); okNum && bench.Float64() > 0 && hasLB && lb > 0 {
							ratio := bench.Float64() / lb
							status := "consistent"
							if !(priceDivergenceMin <= ratio && ratio <= priceDivergenceMax) {
								status = "data_quality_suspect"
							}
							crossModel = append(crossModel, OMap{
								{"point", pointID},
								{"board", board},
								{"point_model", model},
								{"configuration_model", strOf(selModel)},
								{"benchmark_list_price", bench},
								{"point_list_blended", Float(pyRound(lb, 6))},
								{"ratio", Float(pyRound(ratio, 4))},
								{"status", status},
							})
						}
					}
				}
			}
			for _, opt := range options {
				optionFields := scoreFields(opt, model)
				optionFields = applyMeasuredSpeed(optionFields, opt, overridePtr)
				cp := OMap{{"point_id", pointID}, {"board", board}}
				cp = append(cp, optionFields...)
				configPoints = append(configPoints, cp)
			}
		}
		points = append(points, p)
	}

	// price divergence report (informational)
	priceAudit := make([]OMap, 0, len(scores))
	for _, s := range scores {
		priceVal, ok := s.Get("benchmark_list_price")
		if !ok || priceVal == nil {
			continue
		}
		priceNum, okNum := isNum(priceVal)
		if !okNum {
			continue
		}
		modelAny, _ := s.Get("model")
		modelStr := strOf(modelAny)
		baseline := curated[modelStr]
		var base float64
		hasBase := baseline != nil && baseline.Blended != 0
		if baseline != nil {
			base = baseline.Blended
		}
		cid, _ := s.Get("configuration_id")
		board, _ := s.Get("board")
		variant, _ := s.Get("variant")
		entry := OMap{
			{"configuration_id", cid},
			{"board", board},
			{"model", modelAny},
			{"variant", variant},
			{"benchmark_list_price", priceNum},
			{"curated_list_blended", func() any {
				if hasBase {
					return Float(pyRound(base, 6))
				}
				return nil
			}()},
			{"ratio", nil},
			{"status", "consistent"},
		}
		if !hasBase || base <= 0 {
			entry[len(entry)-1].Value = "no_curated_baseline"
		} else {
			ratio := priceNum.Float64() / base
			entry[len(entry)-2].Value = Float(pyRound(ratio, 4))
			if !(priceDivergenceMin <= ratio && ratio <= priceDivergenceMax) {
				entry[len(entry)-1].Value = "data_quality_suspect"
			}
		}
		entry = append(entry, KV{"affected_point_board_cells", Int(0)})
		priceAudit = append(priceAudit, entry)
	}

	counts := map[string]int{"consistent": 0, "data_quality_suspect": 0, "no_curated_baseline": 0}
	suspectSet := map[string]bool{}
	for _, a := range priceAudit {
		st, _ := a.Get("status")
		switch st {
		case "consistent":
			counts["consistent"]++
		case "data_quality_suspect":
			counts["data_quality_suspect"]++
			m, _ := a.Get("model")
			if s, ok := m.(string); ok { suspectSet[s] = true }
		case "no_curated_baseline":
			counts["no_curated_baseline"]++
		}
	}
	crossSuspect := 0
	for _, c := range crossModel {
		if st, _ := c.Get("status"); st == "data_quality_suspect" { crossSuspect++ }
	}
	suspectModels := make([]string, 0, len(suspectSet))
	for m := range suspectSet { suspectModels = append(suspectModels, m) }
	sort.Strings(suspectModels)

	// output directory & JSON
	outDir := filepath.Join(root, "derived")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Result{}, err
	}
	if err := writeJSONFile(filepath.Join(outDir, "benchmark-configurations.json"), scores, 2); err != nil {
		return Result{}, err
	}
	if err := writeJSONFile(filepath.Join(outDir, "benchmark-points.json"), configPoints, 2); err != nil {
		return Result{}, err
	}
	if err := writeCSVModels(filepath.Join(outDir, "benchmark-configurations.csv"), scores, []string{"raw_record", "speed_detail"}); err != nil {
		return Result{}, err
	}
	if err := writeCSVModels(filepath.Join(outDir, "benchmark-points.csv"), configPoints, []string{"raw_record", "speed_detail"}); err != nil {
		return Result{}, err
	}
	if err := writeCSVModels(filepath.Join(outDir, "points.csv"), points, nil); err != nil {
		return Result{}, err
	}

	mixOut := OMap{
		{"cache", Float(pyRound(e.conv.Standard.Cache, 4))},
		{"input", Float(pyRound(e.conv.Standard.Input, 4))},
		{"output", Float(pyRound(e.conv.Standard.Output, 4))},
	}
	boardsOut := OMap{}
	for _, board := range BoardOrder {
		b := boardsMeta[board]
		if b == nil {
			continue
		}
		name := mapGetString(b, "name")
		name = strings.Replace(name, "🏆 ", "", 1)
		boardsOut = append(boardsOut, KV{board, OMap{
			{"name", name},
			{"metric", mapGetString(b, "metric")},
			{"url", mapGetString(b, "url")},
			{"snapshot", mapGetString(b, "snapshotDate")},
		}})
	}
	pointsDoc := OMap{
		{"generatedAt", e.conv.UpdatedAt},
		{"mix", mixOut},
		{"boards", boardsOut},
		{"points", toAnySlice(points)},
	}
	if err := writeJSONFile(filepath.Join(outDir, "points.json"), pointsDoc, 1); err != nil {
		return Result{}, err
	}

	desc := "informational（2026-10-08 修正）：前端每任务成本 = cost × real ÷ list，cost ÷ list 是 AA 任务的 token 数，list 必须是 AA 价（benchmark_list_price），换分母即篡改 token 数。比值在 [min, max] 内标 consistent；超界标 data_quality_suspect（提示**项目档价可能错**，人工核实，不改数据）；无项目档价标 no_curated_baseline（保留 AA 价）。"
	divDoc := OMap{
		{"generatedAt", e.conv.UpdatedAt},
		{"rule", OMap{
			{"min", Float(priceDivergenceMin)},
			{"max", Float(priceDivergenceMax)},
			{"description", desc},
		}},
		{"counts", OMap{
			{"consistent", Int(counts["consistent"])},
			{"data_quality_suspect", Int(counts["data_quality_suspect"])},
			{"no_curated_baseline", Int(counts["no_curated_baseline"])},
			{"cross_model_suspect", Int(crossSuspect)},
		}},
		{"suspect_models", stringsToAny(suspectModels)},
		{"cross_model_cells", toAnySlice(crossModel)},
		{"configurations", toAnySlice(priceAudit)},
	}
	if err := writeJSONFile(filepath.Join(outDir, "list-price-divergence.json"), divDoc, 1); err != nil {
		return Result{}, err
	}

	return Result{
		OK: true, Points: len(points), Configurations: len(scores), Mappings: len(configPoints),
		Consistent: counts["consistent"], Suspect: counts["data_quality_suspect"],
		NoCuratedBaseline: counts["no_curated_baseline"], CrossModelSuspect: crossSuspect,
		DivergenceFile: "derived/list-price-divergence.json",
	}, nil
}

func toAnySlice[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

func stringsToAny(in []string) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

func writeJSONFile(path string, v any, indent int) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", strings.Repeat(" ", indent))
	if err := enc.Encode(v); err != nil {
		return err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return project.WriteAtomic(path, b, 0o644)
}

func csvValueString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x { return "True" }
		return "False"
	case Num:
		return x.String()
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return pyFloatString(x)
	case json.Number:
		return string(x)
	case OMap:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func writeCSVModels(path string, rows []OMap, exclude []string) error {
	if len(rows) == 0 {
		return fmt.Errorf("no rows for %s", path)
	}
	ex := map[string]bool{}
	for _, k := range exclude { ex[k] = true }
	var header []string
	for _, kv := range rows[0] {
		if ex[kv.Key] { continue }
		header = append(header, kv.Key)
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(header); err != nil { return err }
	for _, row := range rows {
		vals := make(map[string]string, len(row))
		for _, kv := range row {
			vals[kv.Key] = csvValueString(kv.Value)
		}
		rec := make([]string, len(header))
		for i, k := range header { rec[i] = vals[k] }
		if err := w.Write(rec); err != nil { return err }
	}
	w.Flush()
	if err := w.Error(); err != nil { return err }
	return project.WriteAtomic(path, buf.Bytes(), 0o644)
}

// AAPair is one active aa_intelligence_index model/slug pair.
type AAPair struct {
	Model       string
	Slug        string
	CostPerTask *float64
}

// ActiveAAPairs returns de-duplicated (model, slug, costPerTaskUsd) pairs across
// currently active AA intelligence records (manifest order + supplement rules).
func ActiveAAPairs(root string) ([]AAPair, error) {
	man, err := manifest.Load(manifest.FilePath(root))
	if err != nil {
		return nil, err
	}
	archives, err := loadArchives(root, man.ScoreFiles)
	if err != nil {
		return nil, err
	}
	records := currentScoreRecords(archives)
	var out []AAPair
	seen := map[string]bool{}
	for _, rec := range records {
		if mapGetString(rec.Record, "boardId") != "aa_intelligence_index" {
			continue
		}
		sec := mapOf(rec.Record["secondary"])
		slug := mapGetString(sec, "slug")
		model := mapGetString(rec.Record, "model")
		if slug == "" || model == "" || seen[model+"\x00"+slug] {
			continue
		}
		seen[model+"\x00"+slug] = true
		var cpt *float64
		if n, ok := isNum(mapGet(sec, "costPerTaskUsd")); ok {
			v := n.Float64()
			cpt = &v
		}
		out = append(out, AAPair{Model: model, Slug: slug, CostPerTask: cpt})
	}
	return out, nil
}
