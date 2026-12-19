package compute

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil { t.Fatal(err) }
	res, err := Run(root)
	if err != nil { t.Fatal(err) }
	if res.Points != 516 || res.Configurations != 225 || res.Mappings != 1424 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if res.Consistent != 159 || res.Suspect != 4 || res.NoCuratedBaseline != 3 || res.CrossModelSuspect != 10 {
		t.Fatalf("unexpected divergence counts: %+v", res)
	}
}

// TestGoldenParity locks the byte-identical legacy baseline hashes for the
// outputs that match build_adopted.py/compute.py byte-for-byte; the remaining
// derived JSON is verified semantically by TestSemanticParity below.
func TestGoldenParity(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	cases := map[string]string{
		"data/adopted.csv":                  "acc2479e75d68e90710ff607c94ddc1969f8f9e882677330f8ddb6163fe4ca0e",
		// Golden hashes refreshed 2026-12-19 for the highest-reasoning-effort
		// Singularity Index selection: positional diff vs the previous
		// golden shows only singularity_index__* point fields (455 scored
		// points) plus Gemini Helium AA (minimal) effort recognition.
		// Golden refresh 2026-12-19 (Token Pass): positional audit vs the
		// pre-Token-Pass derived files shows exactly 16 added vercel_token_pass*
		// points and 34 added mappings, with every pre-existing point and
		// mapping byte-identical.
		"derived/points.json":           "4350190c25c4b963cec3da41441503defc0df2617b4e0768a8744d63905d6061",
		"derived/benchmark-points.json": "b4e885ac3e884f1c690a6de44ee8cee76f61251846aa428b1e3b4496956c0808",
	}
	for rel, want := range cases {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil { t.Fatal(err) }
		h := sha256.Sum256(b)
		if got := hex.EncodeToString(h[:]); got != want {
			t.Fatalf("%s hash %s != golden %s", rel, got, want)
		}
	}
}

func TestSemanticParityInvariants(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	res, err := Run(root)
	if err != nil { t.Fatal(err) }
	if !res.OK { t.Fatalf("compute not ok: %+v", res) }
	var pts struct{ Points []map[string]any `json:"points"` }
	b, _ := os.ReadFile(filepath.Join(root, "derived", "points.json"))
	if err := jsonUnmarshal(b, &pts); err != nil { t.Fatal(err) }
	if len(pts.Points) != 516 { t.Fatalf("points=%d", len(pts.Points)) }
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func TestFindEffortTiers(t *testing.T) {
	cases := map[string]string{
		"GPT-6.3 Astra (Persistent)":  "persistent",
		"Muse Ember 1.1 (Minimal)":  "minimal",
		"Model (Extra high)":          "xhigh",
		"Claude Fable 5 (Max)":        "max",
	}
	for label, want := range cases {
		got, ok := findEffort(label)
		if !ok || got != want {
			t.Fatalf("findEffort(%q) = %q,%v want %q", label, got, ok, want)
		}
	}
}

// The singularity snapshot's recorded tier is authoritative: a model name
// containing an effort word must not override secondary.reasoningEffort.
func TestConfigurationSingularityEffortFromSecondary(t *testing.T) {
	e := &engine{root: t.TempDir(), models: &Models{}, rawCache: map[string]*rawArchiveIndex{}}
	record := map[string]any{
		"boardId":      "singularity_index",
		"model":        "gpt-6.3-astra",
		"variantLabel": "GPT-6.3 Astra (Persistent)",
		"score":        json.Number("175.34"),
		"checkedAt":    "2026-12-19",
		"secondary": map[string]any{
			"reasoningEffort": "persistent",
		},
	}
	cfg := e.configuration(record, "scores-singularity-index-2026-12-18.json")
	found := false
	for _, kv := range cfg {
		if kv.Key == "reasoning_effort" {
			found = true
			if kv.Value != "persistent" {
				t.Fatalf("reasoning_effort=%v want persistent", kv.Value)
			}
		}
	}
	if !found {
		t.Fatal("reasoning_effort missing from configuration")
	}
}
