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
	if res.Points != 561 || res.Configurations != 238 || res.Mappings != 1599 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if res.Consistent != 173 || res.Suspect != 4 || res.NoCuratedBaseline != 3 || res.CrossModelSuspect != 10 {
		t.Fatalf("unexpected divergence counts: %+v", res)
	}
}

// TestGoldenParity locks the byte-identical legacy baseline hashes for the
// outputs that match build_adopted.py/compute.py byte-for-byte; the remaining
// derived JSON is verified semantically by TestSemanticParity below.
func TestGoldenParity(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	cases := map[string]string{
		"data/adopted.csv":                  "db898db7d1749b32db6f32944cff1c44b236cdef944a20c97f0d15f609b670ba",
		// Golden hashes refreshed 2026-12-22 for the highest-reasoning-effort
		// Singularity Index selection: positional diff vs the previous
		// golden shows only singularity_index__* point fields (455 scored
		// points) plus Gemini Helium AA (minimal) effort recognition.
		// Golden refresh 2026-12-22 (Token Pass): positional audit vs the
		// pre-Token-Pass derived files shows exactly 16 added vercel_token_pass*
		// points and 34 added mappings, with every pre-existing point and
		// mapping byte-identical.
		"derived/points.json":           "0a5f4234ae8b59c1bf62d77814e3202bca053eec920a1a265acc7db69c8be0ef",
		"derived/benchmark-points.json": "8a0ad4b25927c1877315a9fde4bdebfff95caac8da6c4f15ad97d870bf459b20",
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
	if len(pts.Points) != 561 { t.Fatalf("points=%d", len(pts.Points)) }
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
