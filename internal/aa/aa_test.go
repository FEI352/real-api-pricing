package aa

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jsPush(chunk string) string {
	q, _ := json.Marshal(chunk)
	return "self.__next_f.push([1," + string(q) + "])"
}

func modelsHTML(payload string, version string) string {
	return "<!doctype html><html><body><h1>Intelligence Index " + version + "</h1><script>" + jsPush(payload) + "</script></body></html>"
}

func agentsHTML(objects string, version string) string {
	return "<!doctype html><html><body><h1>Coding Agent Index " + version + "</h1><script>" + jsPush(objects) + "</script></body></html>"
}

func TestDecodeRSC(t *testing.T) {
	html := `<script>` + jsPush(`{"a":1}`) + `</script><script>` + jsPush(`{"b":"x"}`) + `</script>`
	got := DecodeRSC(html)
	if got != `{"a":1}{"b":"x"}` {
		t.Fatalf("DecodeRSC = %q", got)
	}
}

func TestParseModelsHTML(t *testing.T) {
	payload := `[
		{"name":"Alpha","shortName":"Alpha (max)","slug":"alpha-1","intelligenceIndex":50.5,"scores":{"terminalbench-4-0":0.25}},
		{"name":"Beta","release":{"slug":"beta"},"suffix":"High Effort","intelligenceIndex":null},
		{"name":"Gamma","release":{"slug":"gamma"},"intelligenceIndex":10}
	]`
	small := `[{"name":"NotThePayload","slug":"x"}]`
	html := modelsHTML(payload+small, "v5.0.2")
	priorNames := map[string]string{"Gamma": "gamma-from-prior"}
	rows, err := ParseModelsHTML(html, priorNames)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d, want 3", len(rows))
	}
	if rows[0]["slug"] != "alpha-1" {
		t.Fatalf("slug = %v", rows[0]["slug"])
	}
	if rows[0]["terminalBench40"] != 0.25 {
		t.Fatalf("terminalBench40 backfill missing: %v", rows[0]["terminalBench40"])
	}
	if rows[1]["slug"] != "beta-high-effort" {
		t.Fatalf("derived slug = %v", rows[1]["slug"])
	}
	if rows[2]["slug"] != "gamma-from-prior" {
		t.Fatalf("prior slug = %v", rows[2]["slug"])
	}
}

func TestParseCodingHTML(t *testing.T) {
	objects := `{"id":"a1","displayLabel":"Agent - A","indexScore":0.5,"agentName":"Agent"}
{"id":"a2","displayLabel":"Agent - B","indexScore":0.6,"agentName":"Agent"}
{"id":"a1","displayLabel":"Agent - A v2","indexScore":0.7,"agentName":"Agent"}`
	rows, err := ParseCodingHTML(agentsHTML(objects, "v2.1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d, want 2", len(rows))
	}
	if rows[0]["id"] != "a1" || rows[0]["displayLabel"] != "Agent - A v2" {
		t.Fatalf("dedupe/order wrong: %v", rows[0])
	}
	if rows[1]["id"] != "a2" {
		t.Fatalf("order wrong: %v", rows[1]["id"])
	}
}

func TestEffortOf(t *testing.T) {
	cases := map[string]any{
		"Claude Fable 5.2 (Max, Default Fallback)": "max",
		"DeepSeek V4.1 Flash 1214 (Xhigh)":         "xhigh",
		"Plain":                                    nil,
		"DeepSeek V4.1 Flash 1017 (non-reasoning)": nil,
		"Model (High)":                             "high",
	}
	for label, want := range cases {
		got := effortOf(label)
		if want == nil {
			if got != nil {
				t.Errorf("effortOf(%q)=%v want nil", label, got)
			}
		} else if got != want {
			t.Errorf("effortOf(%q)=%v want %v", label, got, want)
		}
	}
}

func TestVersionDetectionAndBuildSnapshot(t *testing.T) {
	payload := `[
		{"name":"Model A","shortName":"Model A (max)","slug":"m-1","intelligenceIndex":50.12345,
		 "intelligenceIndexCostPerTask":1.23456,"intelligenceIndexIsEstimated":null,
		 "price1mInputTokens":0.3,"price1mOutputTokens":1.2,"cacheHitPrice":0.03,
		 "isReasoning":true,"deprecated":false,"modelCreatorName":"Vendor",
		 "scores":{"terminalbench-4-1":0.5},"scicode":12,"hle":30},
		{"name":"Model B","shortName":"Model B","slug":"m-2","intelligenceIndex":60.0,
		 "intelligenceIndexCostPerTask":2.0,"scores":{"terminalbench-4-1":0.6}},
		{"name":"Unmapped C","slug":"m-3","intelligenceIndex":40.0,"scores":{"terminalbench-4-1":0.4}}
	]`
	agents := `{"id":"a1","displayLabel":"Agent - Model A (max)","indexScore":0.55,"agentName":"Agent",
		"provider":"vend","display":{"model":"Model A (max)"},"isUnavailable":false,"variantOf":null,
		"evals":[{"score":77.5}],"mean":{"costUsd":3.5,"agentWallTimeSec":100,"steps":10,"totalTokens":1000,"cacheHitRate":0.9},
		"versions":{"v":"1.0"}}
	{"id":"a2","displayLabel":"Agent - Unmapped","indexScore":0.4,"agentName":"Other"}`
	prior := &Snapshot{
		CollectedAt: "2026-12-15",
		Boards: []Board{
			{BoardID: "aa_intelligence_index", Name: "Artificial Analysis Intelligence Index v5.0.1"},
			{BoardID: "aa_coding_agent_index", Name: "Artificial Analysis Coding Agent Index v2.0"},
			{BoardID: "aa_terminal_bench_4", Name: "Terminal-Bench 4.0 (AA)"},
		},
		Scores: []Score{
			{Model: "model-a", BoardID: "aa_intelligence_index", Secondary: map[string]any{"slug": "m-1"}},
			{Model: "model-old", BoardID: "aa_coding_agent_index", Secondary: map[string]any{"hostModelSlug": "old-host", "hostConfigId": "old-host"}},
		},
		RawRecords: map[string]any{
			"aa_intelligence_index": []map[string]any{
				{"name": "Model A", "slug": "m-1"},
			},
		},
	}
	slugMap := &SlugMap{
		IntelligenceSlug: map[string]string{"m-2": "model-b"},
		CodingHost:       map[string]string{"a1": "model-a"},
	}
	res, err := BuildSnapshot(BuildOptions{
		Date: "2026-12-16", Round: 7,
		ModelsHTML: []byte(modelsHTML(payload, "v5.0.2")),
		AgentsHTML: []byte(agentsHTML(agents, "v2.1")),
		PriorFile:  "scores-aa-round7-2026-12-15.json", Prior: prior, SlugMap: slugMap,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Versions.Intelligence != "5.0.2" || res.Versions.CodingAgent != "2.1" || res.Versions.TerminalBench != "4.1" {
		t.Fatalf("versions = %+v", res.Versions)
	}
	if res.AddedSlugMaps["m-2"] != "model-b" || res.AddedHostMaps["a1"] != "model-a" {
		t.Fatalf("mapping additions = %+v %+v", res.AddedSlugMaps, res.AddedHostMaps)
	}
	snap := res.Snapshot
	if snap.Boards[0].Name != "Artificial Analysis Intelligence Index v5.0.2" {
		t.Fatalf("board0=%s", snap.Boards[0].Name)
	}
	if snap.Boards[1].Name != "Artificial Analysis Coding Agent Index v2.1" {
		t.Fatalf("board1=%s", snap.Boards[1].Name)
	}
	if snap.Boards[2].Name != "Terminal-Bench 4.1 (AA)" {
		t.Fatalf("board2=%s", snap.Boards[2].Name)
	}
	var intScores, tbScores, codingScores []Score
	for _, s := range snap.Scores {
		switch s.BoardID {
		case "aa_intelligence_index":
			intScores = append(intScores, s)
		case "aa_terminal_bench_4":
			tbScores = append(tbScores, s)
		case "aa_coding_agent_index":
			codingScores = append(codingScores, s)
		}
	}
	if len(intScores) != 2 || len(tbScores) != 2 || len(codingScores) != 1 {
		t.Fatalf("scores counts int=%d tb=%d coding=%d", len(intScores), len(tbScores), len(codingScores))
	}
	if intScores[0].Score != 50.1235 || intScores[0].Secondary["configurationRank"] != 2 {
		t.Fatalf("int score/rank: %v %v", intScores[0].Score, intScores[0].Secondary["configurationRank"])
	}
	if intScores[1].Secondary["configurationRank"] != 1 {
		t.Fatalf("model-b rank = %v", intScores[1].Secondary["configurationRank"])
	}
	if codingScores[0].Score != 55.0 || codingScores[0].Secondary["deepSWE"] != 77.5 {
		t.Fatalf("coding score = %+v", codingScores[0])
	}
	if tbScores[0].Score != 50.0 || tbScores[0].Secondary["terminalBenchVersion"] != "4.1" {
		t.Fatalf("tb score = %+v", tbScores[0])
	}
	if len(snap.RawRecords["aa_intelligence_index"].([]map[string]any)) != 3 {
		t.Fatalf("raw int rows wrong")
	}
	unmapped := snap.UnmappedPublicRows["aa_coding_agent_index"].([][]string)
	if len(unmapped) != 1 || unmapped[0][0] != "a2" {
		t.Fatalf("unmapped coding = %v", unmapped)
	}
}

func TestSlugMapMergeAndLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "map.json")
	if err := os.WriteFile(p, []byte(`{"intelligenceSlug":{"m-1":"model-a","m-2":"model-b"},"codingHost":{"h-1":"model-a"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadSlugMap(p)
	if err != nil {
		t.Fatal(err)
	}
	slug := map[string]string{"m-1": "old-a"}
	host := map[string]string{}
	addedSlug, addedHost := m.MergeInto(slug, host)
	if slug["m-1"] != "model-a" || slug["m-2"] != "model-b" {
		t.Fatalf("slug map = %v", slug)
	}
	if addedSlug["m-1"] != "model-a" || addedSlug["m-2"] != "model-b" {
		t.Fatalf("addedSlug = %v", addedSlug)
	}
	if addedHost["h-1"] != "model-a" || host["h-1"] != "model-a" {
		t.Fatalf("host map = %v / %v", host, addedHost)
	}
}

func TestExtractMetaNonReasoningAndPrices(t *testing.T) {
	content := `{"releaseName":"DeepSeek V4.1 Flash 1214","selected":{"label":"Max"},` +
		`"models":[{"name":"DeepSeek V4.1 Flash 1017 (Non-reasoning)","intelligenceIndex":18.51321},` +
		`{"name":"DeepSeek V4.1 Flash 1017 (Max)","intelligenceIndex":40.6424}],` +
		`"slug":"deepseek-v4-1-flash-1017-non-reasoning","intelligenceIndexCostPerTask":{"cost":{"total":0.42542}},` +
		`"price1mInputTokens":0.3,"price1mOutputTokens":1.2,"cacheHitPrice":0.006}`
	html := "<html><script>" + jsPush(content) + "</script></html>"
	score, release, variant, ok := extractMeta(html, "deepseek-v4-1-flash-1017-non-reasoning")
	if !ok {
		t.Fatal("extractMeta did not find non-reasoning candidate")
	}
	if round4(score) != 18.5132 {
		t.Fatalf("score=%v", score)
	}
	if release != "DeepSeek V4.1 Flash 1017" || variant != "non-reasoning" {
		t.Fatalf("release=%q variant=%q", release, variant)
	}
	cp := extractCostAndPrices(html, "deepseek-v4-1-flash-1017-non-reasoning")
	if cp["costPerTaskUsd"] != 0.4254 || cp["price1mInputTokens"] != 0.3 || cp["price1mOutputTokens"] != 1.2 || cp["cacheHitPrice"] != 0.006 {
		t.Fatalf("cost/prices = %v", cp)
	}
}

func TestExtractMetaCurrentModel(t *testing.T) {
	content := `{"currentModel":{"slug":"m","intelligenceIndex":12.34567},"releaseName":"Model X","selected":{"label":"Max"}}`
	html := "<html><script>" + jsPush(content) + "</script></html>"
	score, release, variant, ok := extractMeta(html, "m")
	if !ok || round4(score) != 12.3457 || release != "Model X" || variant != "Max" {
		t.Fatalf("got %v %q %q %v", score, release, variant, ok)
	}
}

func TestSlugToModelIDNonReasoning(t *testing.T) {
	cases := map[string]string{
		"muse-spark-1-3":                         "muse-spark-1.3",
		"claude-fable-5-1-high":                  "claude-fable-5.1-high",
		"deepseek-v4-1-flash-1017-non-reasoning": "deepseek-v4.1-flash-1017",
		"deepseek-v4-1-flash-1017":               "deepseek-v4.1-flash-1017",
		"plain-model":                            "plain-model",
	}
	for in, want := range cases {
		if got := slugToModelID(in); got != want {
			t.Errorf("slugToModelID(%q)=%q want %q", in, got, want)
		}
	}
}

func TestRecoverDeprecatedFull(t *testing.T) {
	prior := &Snapshot{
		CollectedAt: "2026-12-15",
		Scores: []Score{
			{Model: "deepseek-v4.1-flash-1017", BoardID: "aa_intelligence_index", VariantLabel: "DeepSeek V4.1 Flash 1017 (non-reasoning)",
				Secondary: map[string]any{"slug": "deepseek-v4-1-flash-1017-non-reasoning", "effort": nil, "terminalBench40": 0.0909}},
			{Model: "deepseek-v4.1-flash-1017", BoardID: "aa_terminal_bench_4", VariantLabel: "Artificial Analysis - DeepSeek V4.1 Flash 1017 (non-reasoning)",
				Secondary: map[string]any{"slug": "deepseek-v4-1-flash-1017-non-reasoning", "agentHarness": "Artificial Analysis"}},
		},
		RawRecords: map[string]any{
			"aa_intelligence_index": []map[string]any{
				{"slug": "deepseek-v4-1-flash-1017-non-reasoning", "name": "DeepSeek V4.1 Flash 1017 (non-reasoning)",
					"shortName": "DeepSeek V4.1 Flash 1017 (non-reasoning)", "intelligenceIndex": 17.0,
					"scores": map[string]any{"terminalbench-4-1": 0.0909}},
			},
		},
	}
	snap := &Snapshot{
		CollectedAt: "2026-12-16",
		Scores:      []Score{{Model: "other", BoardID: "aa_intelligence_index", Secondary: map[string]any{"slug": "other"}}},
		RawRecords: map[string]any{
			"aa_intelligence_index": []map[string]any{{"slug": "other", "intelligenceIndex": 10.0}},
		},
		Extraction: map[string]any{"counts": map[string]any{}},
	}
	// Dry-run must not mutate or fetch.
	dry, err := RecoverDeprecated(snap, prior, true)
	if err != nil || len(dry.Vanished) != 1 || dry.Skipped != "dry-run" {
		t.Fatalf("dry recovery = %+v err=%v", dry, err)
	}
	if len(snap.Scores) != 1 {
		t.Fatalf("dry-run mutated snapshot")
	}

	orig := detailFetch
	defer func() { detailFetch = orig }()
	content := `{"models":[{"name":"DeepSeek V4.1 Flash 1017 (Non-reasoning)","intelligenceIndex":18.51321}],` +
		`"slug":"deepseek-v4-1-flash-1017-non-reasoning","intelligenceIndexCostPerTask":{"cost":{"total":0.42542}},` +
		`"price1mInputTokens":0.3,"price1mOutputTokens":1.2,"cacheHitPrice":0.006}`
	detailFetch = func(url string, timeout time.Duration, attempts int) ([]byte, int, error) {
		if strings.Contains(url, "deepseek-v4-1-flash-1017-non-reasoning") {
			return []byte("<html><script>" + jsPush(content) + "</script></html>"), 200, nil
		}
		return nil, 404, nil
	}
	res, err := RecoverDeprecated(snap, prior, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 || len(res.Recovered) != 1 {
		t.Fatalf("recovery = %+v", res)
	}
	var recovered *Score
	for i := range snap.Scores {
		if strings.Contains(snap.Scores[i].BoardID, "intelligence") && snap.Scores[i].Model == "deepseek-v4.1-flash-1017" {
			recovered = &snap.Scores[i]
		}
	}
	if recovered == nil || recovered.Score != 18.5132 {
		t.Fatalf("recovered score missing: %+v", snap.Scores)
	}
	if recovered.Secondary["costPerTaskUsd"] != 0.4254 {
		t.Fatalf("recovered prices: %v", recovered.Secondary)
	}
	counts := snap.Extraction["counts"].(map[string]any)
	if counts["recoveredDeprecated"] != 1 {
		t.Fatalf("counts = %v", counts)
	}
	// TB4 row preserved from prior payload.
	foundTB := false
	for _, s := range snap.Scores {
		if s.BoardID == "aa_terminal_bench_4" && s.Model == "deepseek-v4.1-flash-1017" {
			foundTB = true
			if s.Score != 9.09 || s.Secondary["terminalBenchVersion"] != "4.1" {
				t.Fatalf("tb recovery = %+v", s)
			}
		}
	}
	if !foundTB {
		t.Fatalf("missing recovered TB4 row")
	}
}

func TestRecoverDeprecatedFailureReturnsError(t *testing.T) {
	prior := &Snapshot{RawRecords: map[string]any{"aa_intelligence_index": []map[string]any{{"slug": "gone"}}}}
	snap := &Snapshot{RawRecords: map[string]any{"aa_intelligence_index": []map[string]any{{"slug": "other"}}}}
	orig := detailFetch
	defer func() { detailFetch = orig }()
	detailFetch = func(url string, timeout time.Duration, attempts int) ([]byte, int, error) {
		return nil, 0, errors.New("offline")
	}
	if _, err := RecoverDeprecated(snap, prior, false); err == nil {
		t.Fatal("expected network failure error")
	}
}
