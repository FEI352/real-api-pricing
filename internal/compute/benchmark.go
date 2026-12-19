package compute

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

const scoreTolerance = 1e-9

// archive is one parsed scores-*.json payload.
type archive struct {
	Name string
	Doc  map[string]any
}

// engine holds all inputs of the compute step.
type engine struct {
	root        string
	conv        *Conventions
	models      *Models
	manifest    []string // score files order
	listFiles   []string
	archives    []*archive
	rawCache    map[string]*rawArchiveIndex
	orMap       map[string]any
	orLoaded    bool
	speedMap    map[string]speedOverride
	speedLoaded bool
}

type rawArchiveIndex struct {
	bySlug map[string]map[string]any
	byName map[string]map[string]any
}

type speedOverride struct {
	Kind        string
	Tps         float64
	TtftSeconds float64
	MeasuredAt  any
	Evidence    string
	Screenshot  any
	TimedReqs   any
	Requests    any
	Tokens      any
	TokensLabel any
	CostUSD      any
	CacheHitPct any
	SharePct    any
	TpsRange    any
	TtftBasis   any
	CommunityEv any
}

func mapOf(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func sliceOf(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func strOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func mapGet(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func mapGetExists(m map[string]any, key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	return v, ok
}

func mapGetString(m map[string]any, key string) string {
	return strOf(mapGet(m, key))
}

func mapGetNum(m map[string]any, key string) (Num, bool) {
	return isNum(mapGet(m, key))
}

func numOrNil(v any) any {
	if n, ok := isNum(v); ok {
		return n
	}
	return nil
}

func strOrNil(v any) any {
	if s, ok := v.(string); ok {
		return s
	}
	return nil
}

func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		n, ok := parseJSONNumber(string(x))
		if !ok { return false }
		if n.IsInt { return n.I != 0 }
		return n.F != 0
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case OMap:
		return len(x) > 0
	}
	return true
}

func loadArchives(root string, manifest []string) ([]*archive, error) {
	var out []*archive
	for _, name := range manifest {
		path := filepath.Join(root, "data", "research", name)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		var doc map[string]any
		if err := decodeJSONFile(path, &doc); err != nil {
			return nil, err
		}
		out = append(out, &archive{Name: name, Doc: doc})
	}
	return out, nil
}

// routedBoard mirrors benchmark_configs.routed_board.
func routedBoard(record map[string]any) string {
	return mapGetString(record, "boardId")
}

// currentScoreRecords mirrors compute.current_score_records.
func currentScoreRecords(archives []*archive) []struct {
	Name   string
	Record map[string]any
} {
	latest := map[string]string{}
	position := map[string]int{}
	for index, a := range archives {
		if !pyTruthy(a.Doc["supplement"]) {
			for _, bv := range sliceOf(a.Doc["boards"]) {
				b := mapOf(bv)
				bid := mapGetString(b, "boardId")
				if boardSet[bid] {
					latest[bid] = a.Name
					position[bid] = index
				}
			}
		}
	}
	current := func(index int, name string, a *archive, record map[string]any) bool {
		bid := mapGetString(record, "boardId")
		if !pyTruthy(a.Doc["supplement"]) {
			return latest[bid] == name
		}
		if base, ok := a.Doc["baseSnapshot"]; ok {
			return strOf(base) == latest[bid]
		}
		pos, ok := position[routedBoard(record)]
		if !ok {
			pos = -1
		}
		return pos < index
	}
	var out []struct {
		Name   string
		Record map[string]any
	}
	for index, a := range archives {
		for _, rv := range sliceOf(a.Doc["scores"]) {
			rec := mapOf(rv)
			if rec == nil {
				continue
			}
			if !boardSet[routedBoard(rec)] {
				continue
			}
			if current(index, a.Name, a, rec) {
				out = append(out, struct {
					Name   string
					Record map[string]any
				}{a.Name, rec})
			}
		}
	}
	return out
}

func (e *engine) loadRawIndex(archiveName string) *rawArchiveIndex {
	if idx, ok := e.rawCache[archiveName]; ok {
		return idx
	}
	idx := &rawArchiveIndex{bySlug: map[string]map[string]any{}, byName: map[string]map[string]any{}}
	path := filepath.Join(e.root, "data", "research", archiveName)
	if b, err := os.ReadFile(path); err == nil {
		var data map[string]any
		dec := json.NewDecoder(strings.NewReader(string(b)))
		dec.UseNumber()
		if err := dec.Decode(&data); err == nil {
			raw := mapOf(mapOf(data["rawRecords"])["aa_intelligence_index"])
			_ = raw
			rr := mapOf(data["rawRecords"])
			if rr != nil {
				for _, rv := range sliceOf(rr["aa_intelligence_index"]) {
					r := mapOf(rv)
					if r == nil {
						continue
					}
					if slug := mapGetString(r, "slug"); slug != "" {
						idx.bySlug[slug] = r
					}
					if name := mapGetString(r, "name"); name != "" {
						idx.byName[name] = r
					}
				}
			}
		}
	}
	e.rawCache[archiveName] = idx
	return idx
}

// getRawRecordWithArchive mirrors benchmark_configs.get_raw_record_with_archive.
func (e *engine) getRawRecordWithArchive(archiveName, slug, name, model string, modelIsNil bool) (map[string]any, string) {
	targets := []string{archiveName}
	if archiveName != "scores-aa-round5-2026-09-30.json" {
		targets = append(targets, "scores-aa-round5-2026-09-30.json")
	}
	for _, arch := range targets {
		c := e.loadRawIndex(arch)
		var res map[string]any
		if slug != "" {
			res = c.bySlug[slug]
		}
		if res == nil && name != "" {
			res = c.byName[name]
		}
		if res != nil {
			return res, arch
		}
		if slug != "" {
			norm := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(slug, "-preview", ""), "-0420", ""), "-0202", "")
			if r := c.bySlug[norm]; r != nil {
				return r, arch
			}
		}
		if !modelIsNil && model != "" {
			norm := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(model, "-preview", ""), ".5", "-5"), ".", "-")
			if r := c.bySlug[norm]; r != nil {
				return r, arch
			}
		}
	}
	return nil, ""
}

var (
	effortPhraseRe = regexp.MustCompile(`(?i)\bextra[-\s]high\b`)
	paramsRe       = regexp.MustCompile(`\((\{.*\})\)\s*$`)
	effortRe       = regexp.MustCompile(`(?i)(persistent|minimal|xhigh|high|medium|low|max|none|thinking)`)
	effortDecl     = regexp.MustCompile(`['"]reasoning_effort['"]\s*:\s*['"]([^'"]+)['"]`)
)

// normaliseLabel strips a trailing Python dict literal and returns its raw body.
func normaliseLabel(label string) (string, string) {
	loc := paramsRe.FindStringSubmatchIndex(label)
	if loc == nil {
		return label, ""
	}
	// Ensure it is trailing (regex suffix already anchored).
	return label[:loc[0]], label[loc[2]:loc[3]]
}

func declaredEffort(params string) string {
	if params == "" {
		return ""
	}
	if m := effortDecl.FindStringSubmatch(params); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

func findEffort(label string) (string, bool) {
	// "Extra high" is the display label for the xhigh tier; without this
	// phrase check it would be misread as plain "high".
	if effortPhraseRe.MatchString(label) {
		return "xhigh", true
	}
	locs := effortRe.FindAllStringSubmatchIndex(label, -1)
	for _, loc := range locs {
		s, e := loc[2], loc[3]
		okBefore := s == 0 || !isASCIIAlnum(label[s-1])
		okAfter := e >= len(label) || !isASCIIAlnum(label[e])
		if okBefore && okAfter {
			return strings.ToLower(label[s:e]), true
		}
	}
	return "", false
}

func isASCIIAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// pyJSONString renders a string like Python json.dumps(ensure_ascii=True).
func pyJSONString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else if r < 0x80 {
				b.WriteRune(r)
			} else if r <= 0xFFFF {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				u1, u2 := utf16.EncodeRune(r)
				fmt.Fprintf(&b, `\u%04x\u%04x`, u1, u2)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func pyJSONNullableString(v any) string {
	if s, ok := v.(string); ok {
		return pyJSONString(s)
	}
	return "null"
}

func (e *engine) configurationID(board string, model any, modelIsNil bool, label string, checkedAt any, archiveName string) string {
	modelJSON := "null"
	if !modelIsNil {
		modelJSON = pyJSONString(fmt.Sprint(model))
	}
	identity := "[" + pyJSONString(board) + ", " + modelJSON + ", " + pyJSONString(label) + ", " +
		pyJSONNullableString(checkedAt) + ", " + pyJSONString(archiveName) + "]"
	h := sha256.Sum256([]byte(identity))
	return board + ":" + hex.EncodeToString(h[:])[:16]
}

func (e *engine) configuration(record map[string]any, archiveName string) OMap {
	secondary := mapOf(record["secondary"])
	variantLabel := mapGetString(record, "variantLabel")
	label, params := normaliseLabel(variantLabel)
	board := routedBoard(record)
	estimated, estKeyExists := mapGetExists(secondary, "intelligenceIndexIsEstimated")
	if !estKeyExists {
		estimated = record["scoreIsEstimated"]
	}
	selfReported := pyTruthy(mapGet(secondary, "selfReported"))

	var modelAny any
	modelIsNil := true
	if mv, ok := record["model"]; ok && pyTruthy(mv) {
		modelAny = mv
		modelIsNil = false
	}
	modelStr := ""
	if !modelIsNil {
		modelStr = fmt.Sprint(modelAny)
		// preserve JSON string if record carried string
		if s, ok := modelAny.(string); ok { modelStr = s }
	}
	checkedAt := record["checkedAt"]
	// identity: omit missing checkedAt as null
	cid := e.configurationID(board, modelStr, modelIsNil, label, checkedAt, archiveName)

	declared := declaredEffort(params)
	var reasoningEffort any
	if declared != "" {
		reasoningEffort = declared
	} else if board == "singularity_index" {
		// The singularity snapshot records the selected highest-effort
		// tier authoritatively in secondary.reasoningEffort; a model
		// name containing an effort word (e.g. "Qwen 3.8 Max") must not
		// override it by label parsing.
		if s, ok := secondary["reasoningEffort"].(string); ok && s != "" {
			reasoningEffort = strings.ToLower(s)
		} else if eff, ok := findEffort(label); ok {
			reasoningEffort = eff
		}
	} else if eff, ok := findEffort(label); ok {
		reasoningEffort = eff
	}

	var harness any
	harnessIsNil := true
	if hv, ok := secondary["agentHarness"]; ok && hv != nil {
		harness = hv
		harnessIsNil = false
	}
	if harnessIsNil && strings.Contains(strings.ToLower(label), "codex-harness") {
		harness = "Codex"
		harnessIsNil = false
	}

	scoreNum, _ := mapGetNum(record, "score")
	var scoreLow any
	if minus, ok := isNum(mapGet(secondary, "ciMinus")); ok {
		v := numSub(scoreNum, minus)
		scoreLow = v
	}
	var scoreHigh any
	if plus, ok := isNum(mapGet(secondary, "ciPlus")); ok {
		v := numAdd(scoreNum, plus)
		scoreHigh = v
	}

	var meanCost any
	if v, ok := mapGetExists(secondary, "meanCostUsdPerTask"); ok {
		meanCost = toJSONNum(v)
	} else if v2, ok2 := mapGetExists(secondary, "cost"); ok2 {
		meanCost = toJSONNum(v2)
	} else if v3, ok3 := mapGetExists(secondary, "costPerTaskUsd"); ok3 {
		meanCost = toJSONNum(v3)
	}
	var medianCost any
	if v, ok := mapGetExists(secondary, "medianCostPerTaskUsd"); ok {
		medianCost = toJSONNum(v)
	}

	// benchmark list price
	var inpAny any
	if v, ok := mapGetExists(secondary, "price1mInputTokens"); ok && v != nil {
		inpAny = v
	} else if v, ok := mapGetExists(record, "price1mInputTokens"); ok {
		inpAny = v
	}
	var outAny any
	if v, ok := mapGetExists(secondary, "price1mOutputTokens"); ok && v != nil {
		outAny = v
	} else if v, ok := mapGetExists(record, "price1mOutputTokens"); ok {
		outAny = v
	}
	var cacheAny any
	if v, ok := mapGetExists(secondary, "cacheHitPrice"); ok && v != nil {
		cacheAny = v
	} else if v, ok := mapGetExists(record, "cacheHitPrice"); ok {
		cacheAny = v
	}
	var benchmarkListPrice any
	if inp, ok := isNum(inpAny); ok {
		if outp, ok2 := isNum(outAny); ok2 {
			var cached Num
			if c, okc := isNum(cacheAny); okc {
				cached = c
			} else {
				cached = Float(inp.Float64() * 0.1)
			}
			bl := 0.97*cached.Float64() + 0.025*inp.Float64() + 0.005*outp.Float64()
			benchmarkListPrice = Float(pyRound(bl, 6))
		}
	}

	// raw record lookup
	slug := mapGetString(secondary, "slug")
	rawItem, rawArch := e.getRawRecordWithArchive(archiveName, slug, variantLabel, modelStr, modelIsNil)

	var respTime any
	var tps any
	var speedSource any
	var speedDetail any
	rtNum, rtOK := isNum(mapGet(rawItem, "medianEndToEndResponseTimeSeconds"))
	if !rtOK || !pyTruthy(mapGet(rawItem, "medianEndToEndResponseTimeSeconds")) {
		rtNum, rtOK = isNum(mapGet(rawItem, "intelligenceIndexTimePerTask"))
		if rtOK && !pyTruthy(mapGet(rawItem, "intelligenceIndexTimePerTask")) {
			// Python `or`: 0 is falsy
			if n, ok := isNum(mapGet(rawItem, "intelligenceIndexTimePerTask")); ok && n.Float64() == 0 { rtOK = false }
		}
	}
	if rawItem != nil {
		if mapGet(rawItem, "medianEndToEndResponseTimeSeconds") != nil {
			if n, ok := isNum(mapGet(rawItem, "medianEndToEndResponseTimeSeconds")); ok && n.Float64() != 0 {
				rtNum, rtOK = n, true
			} else if n2, ok2 := isNum(mapGet(rawItem, "intelligenceIndexTimePerTask")); ok2 {
				rtNum, rtOK = n2, true
			} else { rtOK = false }
		} else if n2, ok2 := isNum(mapGet(rawItem, "intelligenceIndexTimePerTask")); ok2 {
			rtNum, rtOK = n2, true
		} else { rtOK = false }
		if rtOK {
			respTime = Float(pyRound(rtNum.Float64(), 2))
		}
		sp := mapGet(rawItem, "medianOutputTokensPerSecond")
		spNum, spOK := isNum(sp)
		if !spOK || spNum.Float64() == 0 {
			sp = mapGet(rawItem, "outputSpeed")
			spNum, spOK = isNum(sp)
		}
		if spOK {
			tps = Float(pyRound(spNum.Float64(), 1))
		}
		if respTime != nil || tps != nil {
			archVal := rawArch
			if archVal == "" { archVal = archiveName }
			speedSource = "aa_archive"
			speedDetail = OMap{
				{"source", "aa_archive"},
				{"archive", archVal},
				{"tps", tps},
				{"task_time_s", respTime},
			}
		}
	}
	if respTime == nil {
		if fb, ok := e.models.TimeFallbacks[slug]; ok {
			respTime = Float(fb)
			if speedSource == nil {
				speedSource = "reference_fallback"
				speedDetail = OMap{
					{"source", "reference_fallback"},
					{"tps", tps},
					{"task_time_s", respTime},
				}
			}
		}
	}

	// OpenRouter current task-time overrides archived AA timing.
	fromOR := false
	orMap := e.loadORMap()
	var orRow map[string]any
	if orMap != nil {
		byModelSlug := mapOf(orMap["byModelSlug"])
		// Python f"{model}::{slug}" uses "None" when model is null.
		modelKey := "None"
		if !modelIsNil { modelKey = modelStr }
		if v := mapOf(byModelSlug[modelKey+"::"+slug]); v != nil {
			orRow = v
		} else if v := mapOf(byModelSlug["None::"+slug]); false {
			_ = v
		}
		if orRow == nil {
			byModel := mapOf(orMap["byModel"])
			if !modelIsNil {
				orRow = mapOf(byModel[modelStr])
			} else {
				orRow = mapOf(byModel["None"])
			}
		}
		if orRow != nil {
			if tt, ok := isNum(orRow["task_time_s"]); ok {
				respTime = Float(pyRound(tt.Float64(), 2))
				if pt, ok2 := isNum(orRow["p50_throughput_tps"]); ok2 {
					tps = Float(pyRound(pt.Float64(), 1))
				}
				fromOR = true
				speedSource = "openrouter"
				matchKind := "model"
				if v := mapOf(mapOf(orMap["byModelSlug"])[modelKey+"::"+slug]); v != nil && len(v) > 0 {
					matchKind = "slug"
				}
				collectedAt := orRow["collected_at"]
				if !pyTruthy(collectedAt) { collectedAt = orMap["collectedAt"] }
				orID := orRow["or_id"]
				orURL := orRow["or_url"]
				if !pyTruthy(orURL) && pyTruthy(orID) {
					orURL = "https://openrouter.ai/" + fmt.Sprint(orID)
				} else if !pyTruthy(orURL) {
					orURL = nil
				}
				orProvider := orRow["or_provider"]
				if !pyTruthy(orProvider) { orProvider = orRow["provider"] }
				eps := sliceOf(orRow["or_endpoints"])
				if eps == nil { eps = []any{} }
				if len(eps) > 12 { eps = eps[:12] }
				speedDetail = OMap{
					{"source", "openrouter"},
					{"match_kind", matchKind},
					{"collected_at", toJSONNumOrStr(collectedAt)},
					{"or_id", toJSONNumOrStr(orID)},
					{"or_url", toJSONNumOrStr(orURL)},
					{"or_provider", toJSONNumOrStr(orProvider)},
					{"p50_tps", toJSONNumOrNil(tps)},
					{"p50_latency_ms", numOrNil(orRow["p50_latency_ms"])},
					{"tokens_per_task", numOrNil(orRow["tokens_per_task"])},
					{"tokens_source", toJSONNumOrStr(orRow["tokens_source"])},
					{"reasoning_tokens", numOrNil(orRow["reasoning_tokens"])},
					{"answer_tokens", numOrNil(orRow["answer_tokens"])},
					{"generation_s", numOrNil(orRow["generation_s"])},
					{"task_time_s", toJSONNumOrNil(respTime)},
					{"endpoints", eps},
				}
			}
		}
	}

	// Antigravity correction for gemini-3.8-flash.
	if modelStr == "gemini-3.8-flash" && !modelIsNil && !fromOR {
		oldTps := 145.4
		if t, ok := isNum(tps); ok { oldTps = t.Float64() }
		tps = Float(200.0)
		if rt, ok := isNum(respTime); ok {
			respTime = Float(pyRound(rt.Float64()*(oldTps/200.0), 2))
		}
		speedSource = "antigravity_measured"
		speedDetail = OMap{
			{"source", "antigravity_measured"},
			{"tps", toJSONNumOrNil(tps)},
			{"task_time_s", toJSONNumOrNil(respTime)},
		}
	}

	var modelOut any
	if !modelIsNil {
		if s, ok := modelAny.(string); ok { modelOut = s } else { modelOut = modelStr }
	}

	// variant label with estimate/self-report suffixes
	variant := label
	if pyTruthy(estimated) {
		variant += " [AA estimate]"
	}
	if selfReported {
		variant += " [vendor self-report]"
	}

	var serviceMode any
	if recModel := mapGetString(record, "model"); recModel == "composer-2.5" {
		switch strings.ToLower(label) {
		case "cursor cli - composer 2.5 fast":
			serviceMode = "fast"
		case "cursor cli - composer 2.5":
			serviceMode = "standard"
		}
	}
	_ = modelIsNil

	return OMap{
		{"configuration_id", cid},
		{"board", board},
		{"model", modelOut},
		{"variant", variant},
		{"score_is_estimated", estimated},
		{"score_is_self_reported", selfReported},
		{"agent_harness", toJSONNumOrStr(harness)},
		{"reasoning_effort", toJSONNumOrStr(reasoningEffort)},
		{"service_mode", toJSONNumOrStr(serviceMode)},
		{"score", scoreNum},
		{"score_low", scoreLow},
		{"score_high", scoreHigh},
		{"mean_cost_usd_per_task", meanCost},
		{"median_cost_usd_per_task", medianCost},
		{"benchmark_list_price", benchmarkListPrice},
		{"response_time_seconds", respTime},
		{"output_speed_tps", tps},
		{"speed_source", speedSource},
		{"speed_detail", speedDetail},
		{"source", toJSONNumOrStr(record["source"])},
		{"checked_at", toJSONNumOrStr(checkedAt)},
		{"archive", archiveName},
		{"raw_record", record},
	}
}

func toJSONNumOrStr(v any) any {
	if n, ok := isNum(v); ok {
		return n
	}
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return nil
	}
	return v
}

func toJSONNumOrNil(v any) any {
	if n, ok := isNum(v); ok {
		return n
	}
	return nil
}

func (e *engine) loadORMap() map[string]any {
	if e.orLoaded {
		return e.orMap
	}
	e.orLoaded = true
	dir := filepath.Join(e.root, "data", "research")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, ent := range entries {
		n := ent.Name()
		if !ent.IsDir() && strings.HasPrefix(n, "or-tasktime-") && strings.HasSuffix(n, ".json") {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	path := filepath.Join(dir, names[len(names)-1])
	var doc map[string]any
	if err := decodeJSONFile(path, &doc); err != nil {
		return nil
	}
	e.orMap = doc
	return e.orMap
}

func (e *engine) loadSpeedOverrides() (map[string]speedOverride, error) {
	if e.speedLoaded {
		return e.speedMap, nil
	}
	e.speedLoaded = true
	e.speedMap = map[string]speedOverride{}
	file := "opencode-opendesign-speed-measured-2026-12-15.json"
	path := filepath.Join(e.root, "data", "research", file)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) { return e.speedMap, nil }
		return nil, err
	}
	var doc map[string]any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	collectedAt := doc["collectedAt"]
	screenshot := doc["screenshot"]
	for _, rv := range sliceOf(doc["rows"]) {
		row := mapOf(rv)
		if mapGetString(row, "kind") != "measured" || mapGetString(row, "pointId") == "" {
			continue
		}
		tps, _ := mapGetNum(row, "tps")
		ttft, _ := mapGetNum(row, "ttftSeconds")
		e.speedMap[mapGetString(row, "pointId")] = speedOverride{
			Kind: "measured", Tps: tps.Float64(), TtftSeconds: ttft.Float64(),
			MeasuredAt: collectedAt, Evidence: "data/research/" + file,
			Screenshot: screenshot, TimedReqs: toJSONNum(row["timedRequests"]),
			Requests: toJSONNum(row["requests"]), Tokens: toJSONNum(row["tokens"]),
			TokensLabel: toJSONNum(row["tokensLabel"]), CostUSD: toJSONNum(row["costUsd"]),
			CacheHitPct: toJSONNum(row["cacheHitRatePct"]), SharePct: toJSONNum(row["sharePct"]),
		}
	}
	if est := mapOf(doc["communityEstimate"]); est != nil && mapGetString(est, "pointId") != "" {
		tps, _ := mapGetNum(est, "tps")
		ttft, _ := mapGetNum(est, "ttftSeconds")
		e.speedMap[mapGetString(est, "pointId")] = speedOverride{
			Kind: "community_estimate", Tps: tps.Float64(), TtftSeconds: ttft.Float64(),
			MeasuredAt: collectedAt, Evidence: "data/research/" + file,
			Screenshot: est["screenshot"], TpsRange: est["tpsRange"], TtftBasis: est["ttftBasis"],
			CommunityEv: est["evidence"],
		}
	}
	return e.speedMap, nil
}

// scoreFields mirrors benchmark_configs.score_fields.
func scoreFields(record OMap, aliasedFrom string) OMap {
	keys := []string{
		"configuration_id", "variant", "score", "score_is_estimated", "score_is_self_reported",
		"agent_harness", "reasoning_effort", "service_mode", "score_low", "score_high",
		"mean_cost_usd_per_task", "median_cost_usd_per_task", "benchmark_list_price",
		"response_time_seconds", "output_speed_tps", "source",
	}
	out := OMap{}
	for _, k := range keys {
		var v any
		if record != nil {
			if x, ok := record.Get(k); ok { v = x }
		}
		out = append(out, KV{k, v})
	}
	if record == nil {
		out = append(out,
			KV{"mapping_kind", nil}, KV{"mapping_confidence", nil}, KV{"mapping_note", nil}, KV{"quota_effort_matched", nil})
		return out
	}
	board, _ := record.Get("board")
	boardStr := strOf(board)
	agent := isAgentBoard(boardStr)
	note := "Exact served-model reference; quota-measurement effort is unverified."
	if agent {
		note = "Exact served-model reference only; product harness and quota-measurement effort are unverified. Not a benchmark measurement of this subscription or API channel."
	}
	if aliasedFrom != "" {
		recModel := strOrNilMust(record, "model")
		if aliasedFrom != recModel {
			note = fmt.Sprintf("Served-model alias: %s is the same model as %s (user decision 2026-09-30); reference inherited. ", aliasedFrom, recModel) + note
		}
	}
	if v, ok := record.Get("score_is_self_reported"); ok && pyTruthy(v) {
		note += " Vendor self-reported score, not an official leaderboard run."
	}
	mk := "model_configuration_reference"
	mc := "medium"
	if agent { mk = "agent_configuration_reference"; mc = "low" }
	out = append(out,
		KV{"mapping_kind", mk},
		KV{"mapping_confidence", mc},
		KV{"mapping_note", note},
		KV{"quota_effort_matched", nil},
	)
	return out
}

func strOrNilMust(o OMap, k string) string {
	if v, ok := o.Get(k); ok {
		if s, ok := v.(string); ok { return s }
	}
	return "None"
}

func hasOverride(override *speedOverride) bool { return override != nil }

func applyMeasuredSpeed(fields OMap, option OMap, override *speedOverride) OMap {
	if override == nil || option == nil {
		return fields
	}
	detail := mapOfAny(option, "speed_detail")
	if detail == nil {
		detail = map[string]any{}
	}
	tokens, tokensOK := isNum(detail["tokens_per_task"])
	tps := Float(pyRound(override.Tps, 1))
	ttft := override.TtftSeconds
	out := OMap{}
	for _, kv := range fields {
		out = append(out, kv)
	}
	// copy/replace output_speed_tps and response_time_seconds preserving position
	var generation float64
	genOK := tokensOK
	if genOK {
		generation = tokens.Float64() / tps.Float64()
		genOK = true
	}
	var taskTime *float64
	if tokensOK {
		v := pyRound(ttft+generation, 2)
		taskTime = &v
	}
	repl := func(k string, v any) {
		found := false
		for i := range out {
			if out[i].Key == k {
				out[i].Value = v
				found = true
				break
			}
		}
		if !found {
			out = append(out, KV{k, v})
		}
	}
	repl("output_speed_tps", tps)
	if taskTime != nil {
		repl("response_time_seconds", Float(*taskTime))
	}
	source := "community_estimate"
	if override.Kind == "measured" { source = "maintainer_measured" }
	repl("speed_source", source)
	var baseline any
	if len(detail) > 0 {
		baseline = OMap{
			{"p50_tps", numOrNilAny(detail["p50_tps"])},
			{"p50_latency_ms", numOrNilAny(detail["p50_latency_ms"])},
			{"task_time_s", numOrNilAny(detail["task_time_s"])},
			{"or_provider", toJSONNumOrStr(detail["or_provider"])},
		}
	}
	var taskTimeAny any
	if taskTime != nil { taskTimeAny = Float(*taskTime) }
	var genAny any
	if genOK { genAny = Float(pyRound(generation, 2)) }
	speedDetail := OMap{
		{"source", source},
		{"collected_at", override.MeasuredAt},
		{"evidence", override.Evidence},
		{"screenshot", override.Screenshot},
		{"p50_tps", tps},
		{"p50_latency_ms", Float(pyRound(ttft*1000, 1))},
		{"ttft_s", Float(ttft)},
		{"tokens_per_task", toJSONNumOrNil(tokens)},
		{"tokens_source", toJSONNumOrStr(detail["tokens_source"])},
		{"reasoning_tokens", numOrNilAny(detail["reasoning_tokens"])},
		{"answer_tokens", numOrNilAny(detail["answer_tokens"])},
		{"generation_s", genAny},
		{"task_time_s", taskTimeAny},
		{"timed_requests", override.TimedReqs},
		{"requests", override.Requests},
		{"tokens", override.Tokens},
		{"tokens_label", override.TokensLabel},
		{"cost_usd", override.CostUSD},
		{"cache_hit_rate_pct", override.CacheHitPct},
		{"share_pct", override.SharePct},
		{"baseline_openrouter", baseline},
	}
	if override.Kind != "measured" {
		speedDetail = append(speedDetail,
			KV{"tps_range", override.TpsRange},
			KV{"ttft_basis", override.TtftBasis},
			KV{"community_evidence", override.CommunityEv},
		)
	}
	repl("speed_detail", speedDetail)
	return out
}

func mapOfAny(o OMap, key string) map[string]any {
	if v, ok := o.Get(key); ok {
		if m := mapOf(v); m != nil { return m }
		if om, ok2 := v.(OMap); ok2 {
			m := make(map[string]any, len(om))
			for _, kv := range om { m[kv.Key] = kv.Value }
			return m
		}
	}
	return nil
}

func numOrNilAny(v any) any {
	if n, ok := isNum(v); ok { return n }
	return nil
}

// candidates mirrors benchmark_configs.candidates.
func candidates(row map[string]string, configs []OMap, models *Models, board string) []OMap {
	served := row["served_model"]
	if a := models.aliasFor(served, board); a != "" {
		served = a
	}
	var out []OMap
	for _, c := range configs {
		cb, _ := c.Get("board")
		cm, _ := c.Get("model")
		if strOf(cb) != board || strOf(cm) != served {
			continue
		}
		out = append(out, c)
	}
	if row["served_model"] == "composer-2.5" {
		mode := "standard"
		if strings.HasSuffix(row["plan_id"], "_composer_fast") { mode = "fast" }
		var filtered []OMap
		for _, c := range out {
			sm, _ := c.Get("service_mode")
			if strOf(sm) == mode {
				filtered = append(filtered, c)
			}
		}
		out = filtered
	}
	return out
}

func omapFloat(o OMap, key string) (float64, bool) {
	if v, ok := o.Get(key); ok {
		if n, ok2 := isNum(v); ok2 { return n.Float64(), true }
	}
	return 0, false
}

func omapString(o OMap, key string) string {
	if v, ok := o.Get(key); ok {
		if s, ok2 := v.(string); ok2 { return s }
	}
	return ""
}

func omapGet(o OMap, key string) (any, bool) { return o.Get(key) }

// ensure math import used
var _ = math.Round
