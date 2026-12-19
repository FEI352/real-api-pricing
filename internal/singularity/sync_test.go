package singularity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func f64(v float64) *float64 { return &v }

func TestPickHighestEffort(t *testing.T) {
	cases := []struct {
		name     string
		profiles map[string]effortProfile
		want     string
		wantSI   float64
		ok       bool
	}{
		{"persistent beats max", map[string]effortProfile{
			"max": {SI: f64(173.55)}, "persistent": {SI: f64(175.34), Best: true},
		}, "persistent", 175.34, true},
		{"max when no persistent", map[string]effortProfile{
			"low": {SI: f64(90)}, "xhigh": {SI: f64(95)}, "max": {SI: f64(97)},
		}, "max", 97, true},
		{"tier rank beats SI value", map[string]effortProfile{
			"high": {SI: f64(154.7), Best: true}, "max": {SI: f64(153.87)},
		}, "max", 153.87, true},
		{"xhigh beats high", map[string]effortProfile{
			"high": {SI: f64(161.37)}, "xhigh": {SI: f64(161.59)},
		}, "xhigh", 161.59, true},
		{"none only", map[string]effortProfile{
			"none": {SI: f64(151.22)},
		}, "none", 151.22, true},
		{"nil SI tier skipped", map[string]effortProfile{
			"low": {SI: f64(90)}, "max": {},
		}, "low", 90, true},
		{"empty", map[string]effortProfile{}, "", 0, false},
		{"unknown tier not eligible", map[string]effortProfile{
			"turbo": {SI: f64(999)},
		}, "", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, prof, ok := pickHighestEffort(tc.profiles)
			if ok != tc.ok {
				t.Fatalf("ok=%v want %v (tier=%q)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if got != tc.want || *prof.SI != tc.wantSI {
				t.Fatalf("got %s/%v want %s/%v", got, *prof.SI, tc.want, tc.wantSI)
			}
		})
	}
}

func TestSortedEffortTiers(t *testing.T) {
	known, unknown := sortedEffortTiers(map[string]effortProfile{
		"max": {}, "none": {}, "persistent": {}, "low": {}, "turbo": {}, "ultra": {},
	})
	want := []string{"none", "low", "max", "persistent"}
	if len(known) != len(want) {
		t.Fatalf("known=%v want %v", known, want)
	}
	for i := range want {
		if known[i] != want[i] {
			t.Fatalf("known=%v want %v", known, want)
		}
	}
	if len(unknown) != 2 || unknown[0] != "turbo" || unknown[1] != "ultra" {
		t.Fatalf("unknown=%v", unknown)
	}
}

func TestBestEffortTier(t *testing.T) {
	got, ok := bestEffortTier(map[string]effortProfile{
		"high": {SI: f64(154.7), Best: true}, "max": {SI: f64(153.87)},
	})
	if !ok || got != "high" {
		t.Fatalf("got %q ok=%v want high/true", got, ok)
	}
	if _, ok := bestEffortTier(map[string]effortProfile{"low": {SI: f64(1)}}); ok {
		t.Fatal("expected no best tier")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunSyncHighestEffortSelection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/index.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":10,"siOffset":1,"siOffsetN":2,"models":[
				{"id":"model-a","name":"Model A","lab":"lab-a","date":"2026-12-01","n":40,"si":100,"siLo":90,"siHi":110,"ranked":true},
				{"id":"model-b","name":"Model B","lab":"lab-b","date":"2026-12-02","n":20,"si":50,"siLo":45,"siHi":55,"ranked":true}
			]}`))
		case "/api/v1/rankings.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":2,"items":[{"id":"model-a","rank":1},{"id":"model-b","rank":2}]}`))
		case "/data/efforts.json":
			// model-a: highest tier is max (SI 97) even though high is
			// upstream best=true with a higher SI (98); tier rank wins.
			// model-b: no profiles -> standard (Reported SI) fallback.
			_, _ = w.Write([]byte(`{"date":"2026-12-18","models":{
				"model-a":{"profiles":{
					"low":{"si":90,"best":false,"delta":-8,"observed":[],"values":{"bench-x":0.5}},
					"high":{"si":98,"best":true,"delta":0,"observed":["bench-x"],"values":{"bench-x":0.6}},
					"max":{"si":97,"best":false,"delta":-1,"basis":"Measured","observed":["bench-x"],"values":{"bench-x":0.55}}
				}}
			}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, SlugMapRel), `{"modelMap":{"model-a":"model-a","model-b":"model-b"}}`)
	writeFile(t, filepath.Join(root, "data", "research", "manifest.json"), `{"scoreFiles":[]}`)
	writeFile(t, filepath.Join(root, "data", "conventions.json"), `{"updatedAt":"2026-12-18"}`)

	sum, err := RunSync(Options{
		Root: root, Date: "2026-12-19",
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sum.OK || sum.WithExplicitEffort != 1 || sum.StandardFallback != 1 {
		t.Fatalf("summary=%+v", sum)
	}
	if sum.EffortTierCounts["max"] != 1 {
		t.Fatalf("tierCounts=%v", sum.EffortTierCounts)
	}
	b, err := os.ReadFile(filepath.Join(root, "data", "research", sum.SnapshotFile))
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Scores []struct {
			Model        string         `json:"model"`
			VariantLabel string         `json:"variantLabel"`
			Score        float64        `json:"score"`
			Secondary    map[string]any `json:"secondary"`
		} `json:"scores"`
	}
	if err := json.Unmarshal(b, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Scores) != 2 {
		t.Fatalf("scores=%d", len(snap.Scores))
	}
	byModel := map[string]int{}
	for i, s := range snap.Scores {
		byModel[s.Model] = i
	}
	a := snap.Scores[byModel["model-a"]]
	if a.Score != 97 || a.VariantLabel != "Model A (Max)" {
		t.Fatalf("model-a score=%v variant=%q", a.Score, a.VariantLabel)
	}
	if a.Secondary["reasoningEffort"] != "max" || a.Secondary["bestReasoningEffort"] != "high" {
		t.Fatalf("model-a effort fields=%v", a.Secondary)
	}
	if a.Secondary["reportedSI"] != float64(100) {
		t.Fatalf("model-a reportedSI=%v", a.Secondary["reportedSI"])
	}
	if _, bad := a.Secondary["ciMinus"]; bad {
		t.Fatal("explicit-effort row must not carry Reported-SI ciMinus")
	}
	if _, bad := a.Secondary["siLo"]; bad {
		t.Fatal("explicit-effort row must not carry Reported-SI siLo")
	}
	bb := snap.Scores[byModel["model-b"]]
	if bb.Score != 50 || bb.Secondary["reasoningEffort"] != "standard" {
		t.Fatalf("model-b score=%v effort=%v", bb.Score, bb.Secondary["reasoningEffort"])
	}
	if bb.Secondary["ciMinus"] == nil {
		t.Fatal("standard fallback row must retain ciMinus")
	}
	if _, err := os.Stat(filepath.Join(root, "data", "research", "singularity-index-efforts-2026-12-18.json")); err != nil {
		t.Fatalf("efforts raw archive not written: %v", err)
	}
}

func TestRunSyncRejectsSnapshotDateMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/index.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":0,"models":[]}`))
		case "/api/v1/rankings.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":0,"items":[]}`))
		default:
			_, _ = w.Write([]byte(`{"date":"2026-12-17","models":{}}`))
		}
	}))
	defer srv.Close()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, SlugMapRel), `{"modelMap":{}}`)
	writeFile(t, filepath.Join(root, "data", "research", "manifest.json"), `{"scoreFiles":[]}`)
	_, err := RunSync(Options{
		Root: root, Date: "2026-12-19",
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	})
	if err == nil {
		t.Fatal("expected snapshot date mismatch error")
	}
}
