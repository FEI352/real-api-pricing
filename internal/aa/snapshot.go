package aa

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Board is one benchmark entry in the snapshot boards array.
type Board struct {
	BoardID      string `json:"boardId"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Metric       string `json:"metric"`
	SnapshotDate string `json:"snapshotDate"`
	Note         string `json:"note"`
}

// Score is one curated score record.
type Score struct {
	Model        string         `json:"model"`
	BoardID      string         `json:"boardId"`
	VariantLabel string         `json:"variantLabel"`
	Score        float64        `json:"score"`
	Secondary    map[string]any `json:"secondary"`
	Source       string         `json:"source"`
	CheckedAt    string         `json:"checkedAt"`
	Note         string         `json:"note,omitempty"`
}

// Snapshot is the scores-aa-round<N>-<date>.json document.
type Snapshot struct {
	CollectedAt        string         `json:"collectedAt"`
	Revises            string         `json:"revises,omitempty"`
	RevisionNote       string         `json:"revisionNote,omitempty"`
	Extraction         map[string]any `json:"extraction"`
	Boards             []Board        `json:"boards"`
	Scores             []Score        `json:"scores"`
	UnmappedPublicRows map[string]any `json:"unmappedPublicRows"`
	NotFound           []any          `json:"notFound"`
	RawRecords         map[string]any `json:"rawRecords"`
}

// BoardVersions holds detected AA board version labels.
type BoardVersions struct {
	Intelligence  string `json:"intelligence"`
	CodingAgent   string `json:"codingAgent"`
	TerminalBench string `json:"terminalBench"`
}

// BuildOptions contains everything needed to construct a snapshot.
type BuildOptions struct {
	Date       string
	Round      int
	ModelsHTML []byte
	AgentsHTML []byte
	ModelsURL  string
	AgentsURL  string
	PriorFile  string
	Prior      *Snapshot
	SlugMap    *SlugMap
}

// BuildResult is the in-memory output plus compact stats for the JSON summary.
type BuildResult struct {
	Snapshot      *Snapshot
	PayloadSha    string
	AgentsSha     string
	Versions      BoardVersions
	AddedSlugMaps map[string]string
	AddedHostMaps map[string]string
	Counts        map[string]int
}

// LoadSnapshot reads a snapshot JSON document.
func LoadSnapshot(path string) (*Snapshot, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Extraction == nil {
		s.Extraction = map[string]any{}
	}
	if s.RawRecords == nil {
		s.RawRecords = map[string]any{}
	}
	return s, nil
}

// Marshal renders the snapshot with the same 1-space indentation and no HTML
// escaping used by aa_build_snapshot.py.
func (s *Snapshot) Marshal() ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

// RawRows returns a rawRecords sub-array as maps regardless of whether it was
// built in memory ([]map[string]any) or reloaded from JSON ([]any).
func (s *Snapshot) RawRows(key string) []map[string]any {
	return toRows(s.RawRecords[key])
}

func toRows(v any) []map[string]any {
	switch rows := v.(type) {
	case []map[string]any:
		return rows
	case []any:
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			if m := asMap(r); m != nil {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// ModelSlugs returns the union of every slug referenced by raw int rows or
// score secondary records, mirroring aa_recover_deprecated.model_slugs.
func (s *Snapshot) ModelSlugs() map[string]bool {
	out := map[string]bool{}
	for _, r := range s.RawRows("aa_intelligence_index") {
		if slug := str(r["slug"]); slug != "" {
			out[slug] = true
		}
	}
	for _, sc := range s.Scores {
		if slug := str(sc.Secondary["slug"]); slug != "" {
			out[slug] = true
		}
	}
	return out
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func priorBoardName(prior *Snapshot, boardID string) string {
	if prior == nil {
		return ""
	}
	for _, b := range prior.Boards {
		if b.BoardID == boardID {
			return b.Name
		}
	}
	return ""
}

var (
	intVerRe    = regexp.MustCompile(`Intelligence Index v([0-9]+(\.[0-9]+)*)`)
	codingVerRe = regexp.MustCompile(`Coding Agent Index v([0-9]+(\.[0-9]+)*)`)
	tbNameRe    = regexp.MustCompile(`Terminal-Bench ([0-9]+(\.[0-9]+)*)`)
	tbScoreKey  = regexp.MustCompile(`^terminalbench-([0-9]+(-[0-9]+)*)$`)
)

func detectVersionByRe(text string, re *regexp.Regexp) string {
	if m := re.FindStringSubmatch(text); m != nil {
		return strings.ReplaceAll(m[1], "-", ".")
	}
	return ""
}

func compareVersions(a, b string) int {
	ap, bp := strings.Split(a, "."), strings.Split(b, ".")
	n := len(ap)
	if len(bp) > n {
		n = len(bp)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(ap) {
			_, _ = fmt.Sscanf(ap[i], "%d", &av)
		}
		if i < len(bp) {
			_, _ = fmt.Sscanf(bp[i], "%d", &bv)
		}
		if av != bv {
			if av < bv {
				return -1
			}
			return 1
		}
	}
	return 0
}

func detectTerminalVersion(rows []map[string]any) string {
	seen := map[string]bool{}
	for _, row := range rows {
		scores := asMap(row["scores"])
		if scores == nil {
			continue
		}
		for k := range scores {
			if m := tbScoreKey.FindStringSubmatch(k); m != nil {
				seen[strings.ReplaceAll(m[1], "-", ".")] = true
			}
		}
		if v, ok := row["terminalBench40"]; ok && v != nil {
			seen["4.0"] = true
		}
	}
	if len(seen) == 0 {
		return ""
	}
	best := ""
	for v := range seen {
		if best == "" || compareVersions(v, best) > 0 {
			best = v
		}
	}
	return best
}

func tb4Of(row map[string]any) (float64, string, bool) {
	if scores := asMap(row["scores"]); scores != nil {
		if v, ok := scores["terminalbench-4-1"]; ok && v != nil {
			if f, okf := asFloat(v); okf {
				return f, "4.1", true
			}
		}
	}
	if v, ok := row["terminalBench40"]; ok && v != nil {
		if f, okf := asFloat(v); okf {
			return f, "4.0", true
		}
	}
	if scores := asMap(row["scores"]); scores != nil {
		if v, ok := scores["terminalbench-4-0"]; ok && v != nil {
			if f, okf := asFloat(v); okf {
				return f, "4.0", true
			}
		}
	}
	return 0, "", false
}

// BuildSnapshot builds the snapshot in memory from parsed HTML bytes.
func BuildSnapshot(opts BuildOptions) (*BuildResult, error) {
	prior := opts.Prior
	if prior == nil {
		return nil, fmt.Errorf("prior snapshot is required")
	}
	modelsURL := opts.ModelsURL
	if modelsURL == "" {
		modelsURL = ModelsURL
	}
	agentsURL := opts.AgentsURL
	if agentsURL == "" {
		agentsURL = AgentsURL
	}

	// Inherit slug/host mappings from prior scores, then apply config overrides.
	inheritedSlug := map[string]string{}
	inheritedHost := map[string]string{}
	for _, s := range prior.Scores {
		if slug := str(s.Secondary["slug"]); slug != "" {
			if _, exists := inheritedSlug[slug]; !exists {
				inheritedSlug[slug] = s.Model
			}
		}
		for _, key := range []string{"hostModelSlug", "hostConfigId"} {
			if v := str(s.Secondary[key]); v != "" {
				if _, exists := inheritedHost[v]; !exists {
					inheritedHost[v] = s.Model
				}
			}
		}
	}
	slugMap := map[string]string{}
	for k, v := range inheritedSlug {
		slugMap[k] = v
	}
	hostMap := map[string]string{}
	for k, v := range inheritedHost {
		hostMap[k] = v
	}
	addedSlug, addedHost := map[string]string{}, map[string]string{}
	if opts.SlugMap != nil {
		addedSlug, addedHost = opts.SlugMap.MergeInto(slugMap, hostMap)
	}

	priorNameSlug := map[string]string{}
	for _, r := range prior.RawRows("aa_intelligence_index") {
		name, slug := str(r["name"]), str(r["slug"])
		if name != "" && slug != "" {
			priorNameSlug[name] = slug
		}
	}

	payload, err := ParseModelsHTML(string(opts.ModelsHTML), priorNameSlug)
	if err != nil {
		return nil, err
	}
	agents, err := ParseCodingHTML(string(opts.AgentsHTML))
	if err != nil {
		return nil, err
	}

	versions := BoardVersions{
		Intelligence:  detectVersionByRe(string(opts.ModelsHTML), intVerRe),
		CodingAgent:   detectVersionByRe(string(opts.AgentsHTML), codingVerRe),
		TerminalBench: detectTerminalVersion(payload),
	}
	if versions.Intelligence == "" {
		versions.Intelligence = detectVersionByRe(priorBoardName(prior, "aa_intelligence_index"), intVerRe)
	}
	if versions.CodingAgent == "" {
		versions.CodingAgent = detectVersionByRe(priorBoardName(prior, "aa_coding_agent_index"), codingVerRe)
	}
	if versions.TerminalBench == "" {
		versions.TerminalBench = detectVersionByRe(priorBoardName(prior, "aa_terminal_bench_4"), tbNameRe)
	}

	type scoredRow struct {
		row   map[string]any
		score float64
	}
	ranked := make([]scoredRow, 0, len(payload))
	for _, r := range payload {
		if f, ok := asFloat(r["intelligenceIndex"]); ok && r["intelligenceIndex"] != nil {
			ranked = append(ranked, scoredRow{r, f})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	rank := map[string]int{}
	for i, sr := range ranked {
		if slug := str(sr.row["slug"]); slug != "" {
			rank[slug] = i + 1
		}
	}

	scores := make([]Score, 0, len(payload)*2)
	for _, r := range payload {
		slug := str(r["slug"])
		model := slugMap[slug]
		intVal, hasInt := asFloat(r["intelligenceIndex"])
		if model == "" || !hasInt || r["intelligenceIndex"] == nil {
			continue
		}
		short := firstNonEmpty(str(r["shortName"]), str(r["name"]))
		tbVal, tbVer, hasTB := tb4Of(r)
		var tbValAny any
		var tbVerAny any
		if hasTB {
			tbValAny, tbVerAny = tbVal, tbVer
		}
		var costAny any
		if c, ok := asFloat(r["intelligenceIndexCostPerTask"]); ok && r["intelligenceIndexCostPerTask"] != nil {
			costAny = round4(c)
		}
		sec := map[string]any{
			"configurationRank":            rank[slug],
			"costPerTaskUsd":               costAny,
			"scoreRoundedDisplay":          int(math.Round(intVal)),
			"intelligenceIndexIsEstimated": r["intelligenceIndexIsEstimated"],
			"slug":                         slug,
			"shortName":                    short,
			"isReasoning":                  r["isReasoning"],
			"deprecated":                   r["deprecated"],
			"modelCreatorName":             r["modelCreatorName"],
			"effort":                       effortOf(short),
			"terminalBench40":              tbValAny,
			"terminalBenchVersion":         tbVerAny,
			"scicode":                      r["scicode"],
			"hle":                          r["hle"],
			"price1mInputTokens":           r["price1mInputTokens"],
			"price1mOutputTokens":          r["price1mOutputTokens"],
			"cacheHitPrice":                r["cacheHitPrice"],
		}
		sc := Score{
			Model: model, BoardID: "aa_intelligence_index", VariantLabel: short,
			Score: round4(intVal), Secondary: sec, Source: modelsURL, CheckedAt: opts.Date,
		}
		if note := str(r["note"]); note != "" {
			sc.Note = note
		}
		scores = append(scores, sc)
	}

	terminalName := "Terminal-Bench"
	if versions.TerminalBench != "" {
		terminalName += " " + versions.TerminalBench
	}
	terminalName += " (AA)"
	tbDone := 0
	for _, r := range payload {
		slug := str(r["slug"])
		model := slugMap[slug]
		tbVal, tbVer, hasTB := tb4Of(r)
		if model == "" || !hasTB {
			continue
		}
		short := firstNonEmpty(str(r["shortName"]), str(r["name"]))
		var rk any
		if v, ok := rank[slug]; ok {
			rk = v
		}
		sec := map[string]any{
			"configurationRank":       rk,
			"agentHarness":            "Artificial Analysis",
			"reasoningEffort":         effortOf(short),
			"slug":                    slug,
			"shortName":               short,
			"terminalBench40Fraction": tbVal,
			"terminalBenchVersion":    tbVer,
		}
		scores = append(scores, Score{
			Model: model, BoardID: "aa_terminal_bench_4",
			VariantLabel: "Artificial Analysis - " + short,
			Score:        round4(tbVal * 100),
			Secondary:    sec, Source: modelsURL, CheckedAt: opts.Date,
			Note: fmt.Sprintf("AA 自家 harness 独立实测的 Terminal-Bench %s（models 榜载荷 scores.terminalbench-4-1 优先、缺失回退 terminalBench40/4.0，fraction×100）；与 tbench.ai 官方榜分开计分。", tbVer),
		})
		tbDone++
	}

	codingDone := 0
	unmatchedSet := map[[2]string]bool{}
	for _, a := range agents {
		hostKey := str(a["hostModelSlug"])
		if hostKey == "" {
			hostKey = str(a["id"])
		}
		model := hostMap[hostKey]
		if model == "" {
			unmatchedSet[[2]string{hostKey, str(a["agentName"])}] = true
			continue
		}
		ev := asMap(a["mean"])
		var deepSWE any
		if evals := asSlice(a["evals"]); len(evals) > 0 {
			if first := asMap(evals[0]); first != nil {
				deepSWE = first["score"]
			}
		}
		var displayModel any
		if d := asMap(a["display"]); d != nil {
			displayModel = d["model"]
		}
		evGet := func(key string) any {
			if ev == nil {
				return nil
			}
			return ev[key]
		}
		sec := map[string]any{
			"configurationRank":  nil,
			"agentHarness":       a["agentName"],
			"provider":           a["provider"],
			"hostModelSlug":      hostKey,
			"displayModel":       displayModel,
			"isUnavailable":      a["isUnavailable"],
			"variantOf":          a["variantOf"],
			"deepSWE":            deepSWE,
			"meanCostUsdPerTask": evGet("costUsd"),
			"agentWallTimeSec":   evGet("agentWallTimeSec"),
			"meanSteps":          evGet("steps"),
			"meanTotalTokens":    evGet("totalTokens"),
			"cacheHitRate":       evGet("cacheHitRate"),
			"hostConfigId":       a["id"],
			"versions":           a["versions"],
		}
		idxScore, _ := asFloat(a["indexScore"])
		scores = append(scores, Score{
			Model: model, BoardID: "aa_coding_agent_index",
			VariantLabel: str(a["displayLabel"]),
			Score:        round4(idxScore * 100),
			Secondary:    sec, Source: agentsURL, CheckedAt: opts.Date,
		})
		codingDone++
	}

	unmatched := make([][]string, 0, len(unmatchedSet))
	for pair := range unmatchedSet {
		unmatched = append(unmatched, []string{pair[0], pair[1]})
	}
	sort.Slice(unmatched, func(i, j int) bool {
		if unmatched[i][0] != unmatched[j][0] {
			return unmatched[i][0] < unmatched[j][0]
		}
		return unmatched[i][1] < unmatched[j][1]
	})

	distinctModels := map[string]bool{}
	for _, s := range scores {
		distinctModels[s.Model] = true
	}

	priorFile := opts.PriorFile
	revises := "data/research/" + priorFile
	revNote := fmt.Sprintf(
		"全量刷新 %s AA models 榜与 coding-agents 页，替换 %s 的 aa_intelligence_index / aa_terminal_bench_4 / aa_coding_agent_index 三个榜。",
		opts.Date, priorFile)
	if len(addedSlug) > 0 {
		revNote += fmt.Sprintf("新增模型映射 %d 条。", len(addedSlug))
	}

	intelligenceName := priorBoardName(prior, "aa_intelligence_index")
	if versions.Intelligence != "" {
		intelligenceName = "Artificial Analysis Intelligence Index v" + versions.Intelligence
	}
	if intelligenceName == "" {
		intelligenceName = "Artificial Analysis Intelligence Index"
	}
	codingName := priorBoardName(prior, "aa_coding_agent_index")
	if versions.CodingAgent != "" {
		codingName = "Artificial Analysis Coding Agent Index v" + versions.CodingAgent
	}
	if codingName == "" {
		codingName = "Artificial Analysis Coding Agent Index"
	}
	if versions.TerminalBench != "" {
		terminalName = "Terminal-Bench " + versions.TerminalBench + " (AA)"
	} else if priorName := priorBoardName(prior, "aa_terminal_bench_4"); priorName != "" {
		terminalName = priorName
	}

	payloadSha := sha256Hex(opts.ModelsHTML)
	agentsSha := sha256Hex(opts.AgentsHTML)
	counts := map[string]int{
		"intelligencePayloadModels": len(payload),
		"intelligenceScored":        len(ranked),
		"codingConfigurations":      len(agents),
		"adoptedServedModels":       len(distinctModels),
	}
	inheritedFile := map[string]any{
		"file": priorFile, "inheritedSlugs": len(inheritedSlug), "inheritedHosts": len(inheritedHost),
	}
	extraction := map[string]any{
		"method":  fmt.Sprintf("%s 下载公开 HTML（Go realplan 引擎）；RSC flight push 载荷解码后取 models 数组（去重按 slug）与 coding-agents 配置数组（按 id 去重）。", opts.Date),
		"tempDir": fmt.Sprintf("_build/aa-update-round%d/", opts.Round),
		"pages": map[string]string{
			"modelsLeaderboard": modelsURL,
			"codingAgents":      agentsURL,
		},
		"payloadSha256":       payloadSha,
		"agentsPayloadSha256": agentsSha,
		"counts":              counts,
		"mappingRule":         "沿用 prior 快照的 slug 与 hostModelSlug 映射，并合并 config/aa-slug-map.json；新增项见 mappingAdditions，仅精确同名匹配，不做近似。",
		"mappingAdditions": map[string]any{
			"intelligenceSlug": addedSlug,
			"codingHost":       addedHost,
			"inheritedFiles":   []any{inheritedFile},
		},
	}

	snap := &Snapshot{
		CollectedAt:  opts.Date,
		Revises:      revises,
		RevisionNote: revNote,
		Extraction:   extraction,
		Boards: []Board{
			{
				BoardID: "aa_intelligence_index", Name: intelligenceName, URL: modelsURL,
				Metric: "Intelligence Index", SnapshotDate: opts.Date,
				Note: fmt.Sprintf("Fresh download %s; scores from public HTML RSC embedded model payload; page UI rounds to integer.", opts.Date),
			},
			{
				BoardID: "aa_coding_agent_index", Name: codingName, URL: agentsURL,
				Metric: "Coding Agent Index", SnapshotDate: opts.Date,
				Note: fmt.Sprintf("Fresh download %s; %d configurations.", opts.Date, len(agents)),
			},
			{
				BoardID: "aa_terminal_bench_4", Name: terminalName, URL: modelsURL,
				Metric: "Resolution Rate %", SnapshotDate: opts.Date,
				Note: fmt.Sprintf("AA 自家 harness 独立实测的 Terminal-Bench %s（models 榜载荷 scores.terminalbench-4-1 优先、缺失回退 terminalBench40/4.0，fraction×100）；与 tbench.ai 官方榜分开计分。", tbVerOrUnknown(versions.TerminalBench)),
			},
		},
		Scores: scores,
		UnmappedPublicRows: map[string]any{
			"aa_coding_agent_index": unmatched,
		},
		NotFound: []any{},
		RawRecords: map[string]any{
			"aa_coding_agent_index": agents,
			"aa_intelligence_index": payload,
			"note":                  "AA 公开载荷原样留存，供 verify_aa_snapshot.py 交叉核对。",
		},
	}
	return &BuildResult{
		Snapshot: snap, PayloadSha: payloadSha, AgentsSha: agentsSha,
		Versions: versions, AddedSlugMaps: addedSlug, AddedHostMaps: addedHost,
		Counts: counts,
	}, nil
}

func tbVerOrUnknown(v string) string {
	if v == "" {
		return "4.x"
	}
	return v
}
