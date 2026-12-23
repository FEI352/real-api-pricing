package subs

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FEI352/real-api-pricing/internal/adopted"
	"github.com/FEI352/real-api-pricing/internal/i18n"
)

func TestSanitizeURLPunct(t *testing.T) {
	in := "来源 (https://example.com/pricing): 官方价"
	want := "来源 — https://example.com/pricing — 官方价"
	if got := SanitizeURLPunct(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPlanGenAndWorkload(t *testing.T) {
	if got := planGenOf("glm_coding_old_149"); got != "v2" { t.Fatalf("planGen old = %q", got) }
	if got := planGenOf("glm_coding_new_149"); got != "v3" { t.Fatalf("planGen new = %q", got) }
	if got := planGenOf("kimi_plus_cn"); got != "v2" { t.Fatalf("planGen kimi = %q", got) }
	if got := workloadOf("opencode_go", "subscription", "deepseek-v4.1-flash"); got != "standard" { t.Fatalf("workload = %q", got) }
	if got := workloadOf("claude_pro", "subscription", "claude-haiku-5.5"); got != "anthropic" { t.Fatalf("workload anthropic = %q", got) }
	if got := sig8(0.032467532); got != "0.032467532" { t.Fatalf("sig8 = %q", got) }
}

func TestColorDistanceAndTitle(t *testing.T) {
	if colorDistance("#16A34A", "#16A34A") != 0 { t.Fatal("same color distance != 0") }
	if titleModel("gemini-4-carbon") != "Gemini 4 Carbon" { t.Fatalf("title = %q", titleModel("gemini-4-carbon")) }
}

func writeSubsFixtureFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, b, 0o644); err != nil { t.Fatal(err) }
}

func newSubsFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	doc := &adopted.Doc{
		SchemaVersion: adopted.SchemaVersion,
		Rows: []adopted.Row{{
			PlanID: "openai_plus", PlanName: "OpenAI Plus", PlanNameEn: "OpenAI Plus",
			Billing: "subscription", Price: "20.0", Currency: "USD", PriceUSD: "20.0",
			ServedModel: "gpt-base", MonthlyTokens: "100000000", MonthlyYi: "1.0",
			RealUSDPerMTok: "0.2", Confidence: "medium", ChartTier: "main",
			Source: "官方来源 https://example.com", DecisionNote: "基础备注",
			PlanGen: "", Workload: "measured",
			DataDate: "2026-12-01", DataDateKind: "official", DataDateFrom: "",
		}},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil { t.Fatal(err) }
	writeSubsFixtureFile(t, filepath.Join(root, adopted.PathRel), append(b, '\n'))
	writeSubsFixtureFile(t, filepath.Join(root, "config", "channel-colors.json"), []byte(
		`{"colors":{"OpenAI":"#10A37F","Existing":"#111111"},"aliases":{},"channels":[["openai","OpenAI"],["clash","Existing"]],"fallback":"#999999","frontier":"#000000"}`+"\n"))
	writeSubsFixtureFile(t, filepath.Join(root, "data", "conventions.json"), []byte(
		`{"usdPerCny":6.7787,"monthWeeks":4,"standardTokenMix":{"cache":0.5,"input":0.25,"output":0.25}}`+"\n"))
	writeSubsFixtureFile(t, filepath.Join(root, "data", "models.json"), []byte(
		`{"vendorPrefixes":[["gpt","OpenAI"],["claude","Anthropic"]]}`+"\n"))
	i18nDoc := &i18n.Doc{Doc: "fixture", KeepCJK: []string{}, Entries: []i18n.Entry{{Zh: "官方来源 https://example.com", En: "Official source https://example.com"}, {Zh: "基础备注", En: "Base note"}}}
	ib, err := json.MarshalIndent(i18nDoc, "", "  ")
	if err != nil { t.Fatal(err) }
	writeSubsFixtureFile(t, filepath.Join(root, i18n.PathRel), append(ib, '\n'))
	return root
}

func sampleBatchItems(n int) []BatchItem {
	out := make([]BatchItem, 0, n)
	for i := 0; i < n; i++ {
		suffix := string(rune('a' + i))
		out = append(out, BatchItem{
			PlanID: "openai_plan_" + suffix, PlanName: "OpenAI Plan " + suffix, PlanNameEn: "OpenAI Plan " + suffix,
			PriceUSD: 20, MonthlyYi: 2, Model: "gpt-batch-" + suffix, Channel: "OpenAI",
			InheritDate: "openai_plus,gpt-base",
			SourceZh: "批量来源 " + suffix, SourceEn: "Batch source " + suffix,
			NoteZh: "批量备注 " + suffix, NoteEn: "Batch note " + suffix,
		})
	}
	return out
}

func assertNoTempFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil { return err }
		if !info.IsDir() && strings.HasPrefix(info.Name(), ".realplan-tmp-") {
			t.Fatalf("leftover atomic temp file: %s", path)
		}
		return nil
	})
	if err != nil { t.Fatal(err) }
}

func TestUpsertBatchSingleDeployAndAtomicWrite(t *testing.T) {
	root := newSubsFixture(t)
	deployCalls := 0
	res, err := UpsertBatch(BatchOptions{
		Root: root, Items: sampleBatchItems(3),
		Deploy: func() (any, error) { deployCalls++; return map[string]any{"ok": true}, nil },
	})
	if err != nil { t.Fatalf("UpsertBatch: %v", err) }
	if res["changed"] != 3 || res["added"] != 3 || res["updated"] != 0 || res["deployed"] != true || res["ok"] != true {
		t.Fatalf("unexpected result summary: %v", res)
	}
	if deployCalls != 1 {
		t.Fatalf("deploy called %d times, want exactly 1", deployCalls)
	}
	doc, err := loadSubsDoc(root)
	if err != nil { t.Fatal(err) }
	if len(doc.Rows) != 4 {
		t.Fatalf("subscriptions rows = %d, want 4", len(doc.Rows))
	}
	csvBytes, err := os.ReadFile(filepath.Join(root, adopted.CSVRel))
	if err != nil { t.Fatal(err) }
	if got := strings.Count(string(csvBytes), "openai_plan_"); got != 3 {
		t.Fatalf("adopted.csv contains %d batch rows, want 3", got)
	}
	iDoc, err := i18n.LoadDoc(root)
	if err != nil { t.Fatal(err) }
	foundEN := false
	for _, e := range iDoc.Entries {
		if e.Zh == "批量来源 a" && e.En == "Batch source a" { foundEN = true }
	}
	if !foundEN { t.Fatal("i18n batch source entry missing or not merged") }
	assertNoTempFiles(t, root)
}

func TestUpsertBatchSkipsUnchangedRowsHash(t *testing.T) {
	root := newSubsFixture(t)
	items := sampleBatchItems(2)
	deployCalls := 0
	opts := BatchOptions{Root: root, Items: items, Deploy: func() (any, error) {
		deployCalls++
		return map[string]any{"ok": true}, nil
	}}
	if _, err := UpsertBatch(opts); err != nil { t.Fatal(err) }
	if deployCalls != 1 { t.Fatalf("first batch deploy calls = %d, want 1", deployCalls) }

	subsPath := filepath.Join(root, adopted.PathRel)
	csvPath := filepath.Join(root, adopted.CSVRel)
	beforeSubs, _ := os.ReadFile(subsPath)
	beforeCSV, _ := os.ReadFile(csvPath)
	stBefore, _ := os.Stat(subsPath)

	res, err := UpsertBatch(opts)
	if err != nil { t.Fatal(err) }
	if res["changed"] != 0 || res["unchanged"] != len(items)+1 || res["deployed"] != false {
		t.Fatalf("expected idempotent no-op, got %v", res)
	}
	if deployCalls != 1 {
		t.Fatalf("deploy called on unchanged rerun (total=%d, want 1)", deployCalls)
	}
	afterSubs, _ := os.ReadFile(subsPath)
	afterCSV, _ := os.ReadFile(csvPath)
	stAfter, _ := os.Stat(subsPath)
	if !bytes.Equal(beforeSubs, afterSubs) || !bytes.Equal(beforeCSV, afterCSV) {
		t.Fatal("unchanged rerun modified file contents")
	}
	if !stBefore.ModTime().Equal(stAfter.ModTime()) {
		t.Fatal("unchanged rerun rewrote subscriptions.json (mtime changed)")
	}
}

func TestUpsertBatchDryRunWritesNothing(t *testing.T) {
	root := newSubsFixture(t)
	subsPath := filepath.Join(root, adopted.PathRel)
	ccPath := filepath.Join(root, "config", "channel-colors.json")
	beforeSubs, _ := os.ReadFile(subsPath)
	beforeCC, _ := os.ReadFile(ccPath)

	items := sampleBatchItems(2)
	// Include a brand-new channel to prove channel-colors.json is also untouched.
	items = append(items, BatchItem{
		PlanID: "newco_pro", PlanName: "NewCo Pro", PriceUSD: 30, MonthlyYi: 5,
		Model: "gpt-newco", Channel: "NewCo", InheritDate: "openai_plus,gpt-base",
		SourceZh: "新渠道来源", SourceEn: "New channel source", NoteZh: "新渠道备注", NoteEn: "New channel note",
	})
	deployCalls := 0
	res, err := UpsertBatch(BatchOptions{Root: root, Items: items, DryRun: true, Deploy: func() (any, error) {
		deployCalls++
		return nil, nil
	}})
	if err != nil { t.Fatal(err) }
	if res["dryRun"] != true || res["changed"] != 3 || res["added"] != 3 {
		t.Fatalf("unexpected dry-run result: %v", res)
	}
	if deployCalls != 0 { t.Fatalf("dry-run invoked deploy %d times", deployCalls) }
	afterSubs, _ := os.ReadFile(subsPath)
	afterCC, _ := os.ReadFile(ccPath)
	if !bytes.Equal(beforeSubs, afterSubs) || !bytes.Equal(beforeCC, afterCC) {
		t.Fatal("dry-run modified existing files")
	}
	if _, statErr := os.Stat(filepath.Join(root, adopted.CSVRel)); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run created adopted.csv: %v", statErr)
	}
}

func TestUpsertBatchAllOrNothingOnInvalidItem(t *testing.T) {
	root := newSubsFixture(t)
	subsPath := filepath.Join(root, adopted.PathRel)
	ccPath := filepath.Join(root, "config", "channel-colors.json")
	beforeSubs, _ := os.ReadFile(subsPath)
	beforeCC, _ := os.ReadFile(ccPath)

	items := sampleBatchItems(2)
	// Item 2 hits channel prefix collision ("clash" already bound to "Existing").
	items[1].PlanID = "clash_pro"
	items[1].Channel = "ChanB"
	deployCalls := 0
	_, err := UpsertBatch(BatchOptions{Root: root, Items: items, Deploy: func() (any, error) {
		deployCalls++
		return nil, nil
	}})
	if err == nil {
		t.Fatal("expected error for conflicting channel prefix on item 2")
	}
	if deployCalls != 0 { t.Fatalf("deploy called %d times on preflight failure", deployCalls) }
	afterSubs, _ := os.ReadFile(subsPath)
	afterCC, _ := os.ReadFile(ccPath)
	if !bytes.Equal(beforeSubs, afterSubs) {
		t.Fatal("item 1 leaked into subscriptions.json despite item 2 failure")
	}
	if !bytes.Equal(beforeCC, afterCC) {
		t.Fatal("channel-colors.json modified during failed preflight")
	}
	if _, statErr := os.Stat(filepath.Join(root, adopted.CSVRel)); !os.IsNotExist(statErr) {
		t.Fatalf("adopted.csv written on failed preflight: %v", statErr)
	}
}

func TestSaveSubsDocAtomic(t *testing.T) {
	root := newSubsFixture(t)
	doc, err := loadSubsDoc(root)
	if err != nil { t.Fatal(err) }
	doc.Rows[0].PriceUSD = "25.0"
	if err := saveSubsDoc(root, doc); err != nil { t.Fatal(err) }
	reloaded, err := loadSubsDoc(root)
	if err != nil || reloaded.Rows[0].PriceUSD != "25.0" {
		t.Fatalf("reloaded doc mismatch: %+v %v", reloaded, err)
	}
	// Invalid schema must fail validation before replacing the file.
	before, _ := os.ReadFile(filepath.Join(root, adopted.PathRel))
	bad := *reloaded
	bad.SchemaVersion = 999
	if err := saveSubsDoc(root, &bad); err == nil {
		t.Fatal("expected validation error for schemaVersion=999")
	}
	after, _ := os.ReadFile(filepath.Join(root, adopted.PathRel))
	if !bytes.Equal(before, after) {
		t.Fatal("failed saveSubsDoc corrupted existing subscriptions.json")
	}
	assertNoTempFiles(t, root)
}

func TestUpsertBatchParityWithAdd(t *testing.T) {
	rootAdd := newSubsFixture(t)
	rootBatch := newSubsFixture(t)
	monthly := 3.5
	addOpts := AddOptions{
		Root: rootAdd, PlanID: "openai_parity", PlanName: "OpenAI Parity", PlanNameEn: "OpenAI Parity EN",
		PriceUSD: 25, MonthlyYi: &monthly, Model: "gpt-parity", Channel: "OpenAI",
		InheritDate: "openai_plus,gpt-base", CachedPrice: 0.003, InputPrice: 0.15, OutputPrice: 0.60,
		SourceZh: "同源来源 (https://example.com/p): 测试", SourceEn: "Same source https://example.com/p test",
		NoteZh: "同源备注", NoteEn: "Same note", NoDeploy: true,
	}
	if _, err := Add(addOpts); err != nil { t.Fatalf("Add: %v", err) }

	it := BatchItem{
		PlanID: "openai_parity", PlanName: "OpenAI Parity", PlanNameEn: "OpenAI Parity EN",
		PriceUSD: 25, MonthlyYi: 3.5, Model: "gpt-parity", Channel: "OpenAI",
		InheritDate: "openai_plus,gpt-base", CachedPrice: 0.003, InputPrice: 0.15, OutputPrice: 0.60,
		SourceZh: "同源来源 (https://example.com/p): 测试", SourceEn: "Same source https://example.com/p test",
		NoteZh: "同源备注", NoteEn: "Same note",
	}
	if _, err := UpsertBatch(BatchOptions{Root: rootBatch, Items: []BatchItem{it}, NoDeploy: true}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	csvA, _ := os.ReadFile(filepath.Join(rootAdd, adopted.CSVRel))
	csvB, _ := os.ReadFile(filepath.Join(rootBatch, adopted.CSVRel))
	if !bytes.Equal(csvA, csvB) {
		t.Fatalf("UpsertBatch row differs from Add golden CSV\nAdd:\n%s\nBatch:\n%s", csvA, csvB)
	}
	docA, _ := loadSubsDoc(rootAdd)
	docB, _ := loadSubsDoc(rootBatch)
	if !reflect.DeepEqual(docA.Rows, docB.Rows) {
		t.Fatalf("UpsertBatch rows not DeepEqual to Add rows:\n%+v\n%+v", docA.Rows[len(docA.Rows)-1], docB.Rows[len(docB.Rows)-1])
	}
}

func TestBatchItemUnmarshalAliases(t *testing.T) {
	var items []BatchItem
	data := `[{"plan_id":"p1","plan_name":"P1","price_usd":10,"monthly_yi":1,"served_model":"gpt-x","source_zh":"s","note_zh":"n"}]`
	if err := json.Unmarshal([]byte(data), &items); err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].Model != "gpt-x" || items[0].PriceUSD != 10 {
		t.Fatalf("unexpected unmarshalled item: %+v", items)
	}
}
