package singularity

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/FEI352/real-api-pricing/internal/checks"
	"github.com/FEI352/real-api-pricing/internal/pipeline"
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

func TestCatalogMappingWarnings(t *testing.T) {
	models := []indexModel{
		{ID: "claude-opus-5.6", Name: "Opus 5.6", Ranked: true, SI: f64(176.32)},
		{ID: "aa-amazon-ergo", Name: "Amazon Ergo", Ranked: true, SI: f64(159.42)},
		{ID: "mapped-model", Name: "Mapped", Ranked: true, SI: f64(100)},
		{ID: "unranked-model", Name: "Unranked", Ranked: false, SI: f64(99)},
		{ID: "not-in-catalog", Name: "Other", Ranked: true, SI: f64(80)},
	}
	active := map[string]bool{
		"claude-opus-5.6": true,
		"amazon-ergo":     true,
		"mapped-model":    true,
		"unranked-model":  true,
	}
	modelMap := map[string]string{"mapped-model": "mapped-model"}
	ranks := map[string]int{"claude-opus-5.6": 2, "aa-amazon-ergo": 40}
	got := catalogMappingWarnings(models, modelMap, active, ranks)
	if len(got) != 2 {
		t.Fatalf("warnings=%+v want 2", got)
	}
	if got[0].OfficialID != "claude-opus-5.6" || got[0].ProjectModel != "claude-opus-5.6" || got[0].Rank != 2 || got[0].SI != 176.32 {
		t.Fatalf("warning[0]=%+v", got[0])
	}
	if got[1].OfficialID != "aa-amazon-ergo" || got[1].ProjectModel != "amazon-ergo" || got[1].Rank != 40 || got[1].SI != 159.42 {
		t.Fatalf("warning[1]=%+v", got[1])
	}
	if n := normalizeModelIdentity("AA-Amazon-Ergo"); n != "amazonergo" {
		t.Fatalf("normalize=%q", n)
	}
}

func TestRepoActiveCatalogSingularityMapping(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	research := filepath.Join(root, "data", "research")
	idxPath, err := latestGlob(research, "singularity-index-*.json", "rankings", "efforts")
	if err != nil {
		t.Fatalf("locate raw SI index: %v", err)
	}
	raw, err := os.ReadFile(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	var idx indexDoc
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatalf("parse %s: %v", idxPath, err)
	}
	rankPath, err := latestGlob(research, "singularity-index-rankings-*.json")
	if err != nil {
		t.Fatalf("locate SI rankings: %v", err)
	}
	rawRank, err := os.ReadFile(rankPath)
	if err != nil {
		t.Fatal(err)
	}
	var rk rankingsDoc
	if err := json.Unmarshal(rawRank, &rk); err != nil {
		t.Fatalf("parse %s: %v", rankPath, err)
	}
	ranks := map[string]int{}
	for _, it := range rk.Items {
		if it.ID != "" {
			ranks[it.ID] = it.Rank
		}
	}
	var slugDoc slugMapDoc
	mapBytes, err := os.ReadFile(filepath.Join(root, SlugMapRel))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mapBytes, &slugDoc); err != nil {
		t.Fatal(err)
	}
	active := loadActiveCatalogModels(root)
	if len(active) == 0 {
		t.Fatal("active catalog is empty")
	}
	warnings := catalogMappingWarnings(idx.Models, slugDoc.ModelMap, active, ranks)
	if len(warnings) > 0 {
		b, _ := json.Marshal(warnings)
		t.Fatalf("active models missing from singularity-slug-map: %s", b)
	}
	expected := []struct {
		officialID, projectID string
		reportedSI            float64
		rank                  int
	}{
		{"claude-opus-5.6", "claude-opus-5.6", 176.32, 2},
		{"claude-sonnet-5.6", "claude-sonnet-5.6", 172.14, 5},
		{"aa-amazon-ergo", "amazon-ergo", 159.42, 40},
	}
	byID := map[string]indexModel{}
	for _, m := range idx.Models {
		byID[m.ID] = m
	}
	for _, e := range expected {
		if got := slugDoc.ModelMap[e.officialID]; got != e.projectID {
			t.Errorf("modelMap[%s]=%q want %q", e.officialID, got, e.projectID)
		}
		m, ok := byID[e.officialID]
		if !ok {
			t.Errorf("official SI id %s not found in %s", e.officialID, idxPath)
			continue
		}
		if !m.Ranked || m.SI == nil || math.Abs(*m.SI-e.reportedSI) > 0.0001 {
			t.Errorf("%s ranked=%v si=%v want ranked=true si=%v", e.officialID, m.Ranked, m.SI, e.reportedSI)
		}
		if got := ranks[e.officialID]; got != e.rank {
			t.Errorf("%s rank=%d want %d", e.officialID, got, e.rank)
		}
	}
	if t.Failed() {
		// keep failure output explicit without hiding which expectation failed
		t.Logf("repo root=%s map=%s", root, SlugMapRel)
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

func TestSnapshotContentHashIgnoresCollectedAndCheckedAt(t *testing.T) {
	base := snapshotDoc{
		CollectedAt: "2026-12-20T00:00:00Z",
		Extraction:  map[string]any{"snapshotDate": "2026-12-18", "k": "v"},
		Scores: []scoreRecord{
			{Model: "m1", Score: 90.5, CheckedAt: "2026-12-20"},
			{Model: "m2", Score: 80.25, CheckedAt: "2026-12-20"},
		},
	}
	h1 := snapshotContentHash(base)
	t2 := base
	t2.CollectedAt = "2026-12-24T12:34:56Z"
	t2.Scores = append([]scoreRecord(nil), base.Scores...)
	t2.Scores[0].CheckedAt = "2026-12-24"
	t2.Scores[1].CheckedAt = "2026-12-24"
	if h2 := snapshotContentHash(t2); h1 != h2 {
		t.Fatalf("content hash changed on timestamp-only edit: %s vs %s", h1, h2)
	}
	t3 := t2
	t3.Scores = append([]scoreRecord(nil), t2.Scores...)
	t3.Scores[1].Score = 80.26
	if h3 := snapshotContentHash(t3); h3 == h1 {
		t.Fatal("content hash did not change when score changed")
	}
}

func newSingularityTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/data/index.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":1,"siOffset":1,"siOffsetN":2,"models":[
				{"id":"model-a","name":"Model A","lab":"lab-a","date":"2026-12-01","n":40,"si":100,"siLo":90,"siHi":110,"ranked":true}
			]}`))
		case "/api/v1/rankings.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","total":1,"items":[{"id":"model-a","rank":1}]}`))
		case "/data/efforts.json":
			_, _ = w.Write([]byte(`{"date":"2026-12-18","models":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newSingularityTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, SlugMapRel), `{"modelMap":{"model-a":"model-a"}}`)
	writeFile(t, filepath.Join(root, "data", "research", "manifest.json"), `{"scoreFiles":[]}`)
	writeFile(t, filepath.Join(root, "data", "conventions.json"), `{"updatedAt":"2026-12-18"}`)
	return root
}

func TestRunSyncForwardsOptionsToPipeline(t *testing.T) {
	srv := newSingularityTestServer(t)
	root := newSingularityTestRoot(t)

	origUpdate := updatePipeline
	t.Cleanup(func() { updatePipeline = origUpdate })
	var captured pipeline.Options
	calls := 0
	updatePipeline = func(r string, opts pipeline.Options) (map[string]any, error) {
		calls++
		if r != root {
			t.Errorf("pipeline root = %q, want %q", r, root)
		}
		captured = opts
		return map[string]any{
			"ok":     true,
			"stages": map[string]int64{"compute": 12},
			"check":  checks.Summary{OK: true},
		}, nil
	}

	sum, err := RunSync(Options{
		Root: root, Date: "2026-12-19", Deploy: true,
		NoCharts: true, MaxDuration: 2 * time.Minute,
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	})
	if err != nil { t.Fatalf("RunSync: %v", err) }
	if calls != 1 || captured.NoCharts != true || captured.MaxDuration != 2*time.Minute {
		t.Fatalf("pipeline options not forwarded: calls=%d opts=%+v", calls, captured)
	}
	if !sum.OK || sum.Deploy == nil || !sum.Deploy.Ran || !sum.Deploy.OK || sum.Deploy.Stages == nil {
		t.Fatalf("unexpected deploy summary: %+v", sum.Deploy)
	}
	if sum.ContentHash == "" {
		t.Fatal("ContentHash not populated")
	}
	hb, readErr := os.ReadFile(filepath.Join(root, "data", "research", "singularity-index-content.hash"))
	if readErr != nil || string(hb) != sum.ContentHash+"\n" {
		t.Fatalf("hash file mismatch: %q %v", hb, readErr)
	}
}

func TestRunSyncSkipDeployWhenUnchanged(t *testing.T) {
	srv := newSingularityTestServer(t)
	root := newSingularityTestRoot(t)

	origUpdate := updatePipeline
	t.Cleanup(func() { updatePipeline = origUpdate })
	calls := 0
	updatePipeline = func(r string, opts pipeline.Options) (map[string]any, error) {
		calls++
		return map[string]any{"ok": true, "check": checks.Summary{OK: true}}, nil
	}

	baseOpts := Options{
		Root: root, Deploy: true, SkipDeployIfUnchanged: true,
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	}
	o1 := baseOpts
	o1.Date = "2026-12-19"
	s1, err := RunSync(o1)
	if err != nil { t.Fatal(err) }
	if s1.Deploy == nil || !s1.Deploy.Ran || calls != 1 {
		t.Fatalf("first run should deploy once: deploy=%+v calls=%d", s1.Deploy, calls)
	}

	// Same content on a later sync date (different collectedAt/checkedAt) skips deploy.
	o2 := baseOpts
	o2.Date = "2026-12-20"
	s2, err := RunSync(o2)
	if err != nil { t.Fatal(err) }
	if s2.Deploy == nil || s2.Deploy.Ran || s2.Deploy.Reason != "unchanged" || !s2.OK {
		t.Fatalf("second unchanged run should skip deploy: deploy=%+v ok=%v", s2.Deploy, s2.OK)
	}
	if calls != 1 {
		t.Fatalf("pipeline ran %d times on unchanged hash, want 1", calls)
	}

	// Force overrides skip-deploy-if-unchanged.
	o3 := baseOpts
	o3.Date = "2026-12-21"
	o3.Force = true
	s3, err := RunSync(o3)
	if err != nil { t.Fatal(err) }
	if s3.Deploy == nil || !s3.Deploy.Ran || calls != 2 {
		t.Fatalf("Force=true must still run deploy: deploy=%+v calls=%d", s3.Deploy, calls)
	}
}

func TestRunSyncPipelineErrorNotMarkedOK(t *testing.T) {
	srv := newSingularityTestServer(t)
	root := newSingularityTestRoot(t)

	origUpdate := updatePipeline
	t.Cleanup(func() { updatePipeline = origUpdate })
	updatePipeline = func(r string, opts pipeline.Options) (map[string]any, error) {
		return map[string]any{"ok": false, "aborted": true}, context.DeadlineExceeded
	}
	sum, err := RunSync(Options{
		Root: root, Date: "2026-12-19", Deploy: true, MaxDuration: time.Second,
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	})
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded from pipeline, got %v", err)
	}
	if sum.OK || sum.Deploy == nil || sum.Deploy.OK {
		t.Fatalf("failed/timed out pipeline marked summary OK: %+v", sum)
	}
}

func TestRunSyncCheckFailurePropagatesOKFalse(t *testing.T) {
	srv := newSingularityTestServer(t)
	root := newSingularityTestRoot(t)

	origUpdate := updatePipeline
	t.Cleanup(func() { updatePipeline = origUpdate })
	cases := []struct {
		name string
		res  map[string]any
	}{
		{"checks failed with ok false", map[string]any{
			"ok":     false,
			"stages": map[string]int64{"check": 12},
			"check":  checks.Summary{OK: false, ExitCode: 1, FailCount: 1},
		}},
		{"ok false overrides passing check summary", map[string]any{
			"ok":    false,
			"check": checks.Summary{OK: true, ExitCode: 0},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updatePipeline = func(r string, opts pipeline.Options) (map[string]any, error) {
				return tc.res, nil
			}
			sum, err := RunSync(Options{
				Root: root, Date: "2026-12-24", Deploy: true,
				DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
				EffortsURL: srv.URL + "/data/efforts.json",
			})
			if err != nil {
				t.Fatalf("RunSync should stay error-compatible on checks failure, got %v", err)
			}
			if sum.OK {
				t.Fatalf("Summary.OK = true on failed checks, want false: %+v", sum)
			}
			if sum.Deploy == nil || !sum.Deploy.Ran || sum.Deploy.OK {
				t.Fatalf("Deploy info wrong on failed checks: %+v", sum.Deploy)
			}
		})
	}
}

func TestRunSyncNonDeployDryRunAndPassingDeployOK(t *testing.T) {
	srv := newSingularityTestServer(t)
	root := newSingularityTestRoot(t)

	origUpdate := updatePipeline
	t.Cleanup(func() { updatePipeline = origUpdate })
	calls := 0
	updatePipeline = func(r string, opts pipeline.Options) (map[string]any, error) {
		calls++
		return map[string]any{
			"ok":    true,
			"check": checks.Summary{OK: true, ExitCode: 0},
		}, nil
	}
	baseOpts := Options{
		Root: root, Date: "2026-12-24",
		DataURL: srv.URL + "/data/index.json", RankingsURL: srv.URL + "/api/v1/rankings.json",
		EffortsURL: srv.URL + "/data/efforts.json",
	}

	noDeploy := baseOpts
	noDeploy.Deploy = false
	sum, err := RunSync(noDeploy)
	if err != nil || !sum.OK || sum.Deploy != nil {
		t.Fatalf("non-deploy run must stay OK with no deploy info: sum.OK=%v deploy=%+v err=%v", sum.OK, sum.Deploy, err)
	}
	if calls != 0 {
		t.Fatalf("non-deploy run invoked pipeline %d times", calls)
	}

	dryRun := baseOpts
	dryRun.Deploy = true
	dryRun.DryRun = true
	sum, err = RunSync(dryRun)
	if err != nil || !sum.OK || sum.Deploy != nil {
		t.Fatalf("dry-run must stay OK: sum.OK=%v deploy=%+v err=%v", sum.OK, sum.Deploy, err)
	}
	if calls != 0 {
		t.Fatalf("dry-run invoked pipeline %d times", calls)
	}

	deploy := baseOpts
	deploy.Deploy = true
	sum, err = RunSync(deploy)
	if err != nil || !sum.OK || sum.Deploy == nil || !sum.Deploy.OK {
		t.Fatalf("passing deploy run must be OK: sum.OK=%v deploy=%+v err=%v", sum.OK, sum.Deploy, err)
	}
}
