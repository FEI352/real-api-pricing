package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGenerateUsesAllEffortConfigurations guards the 2026-12-18 regression:
// derived/points.json only keeps the adopted max tier, so the report must read
// site.json mappings and let every AA effort tier compete in the frontier.
func TestGenerateUsesAllEffortConfigurations(t *testing.T) {
	root := t.TempDir()
	site := map[string]any{
		"generatedAt": "2026-12-18",
		"points": []map[string]any{
			{"id": "p1::m1", "model": "m1", "real_usd_per_mtok": 1.0, "list_blended_usd_per_mtok": 10.0, "plan_gen": ""},
			// Must be excluded even though it would dominate the cost frontier.
			{"id": "p2::m2", "model": "m2", "real_usd_per_mtok": 0.01, "list_blended_usd_per_mtok": 10.0, "hiddenByDefault": true},
			{"id": "hyperqwen_local_x", "model": "m3", "real_usd_per_mtok": 0.01, "list_blended_usd_per_mtok": 10.0},
		},
		"configurations": []map[string]any{
			{"configuration_id": "c-low", "board": "aa_intelligence_index", "variant": "M1 (low)", "score": 10.0, "mean_cost_usd_per_task": 1.0, "benchmark_list_price": 10.0},
			{"configuration_id": "c-mid", "board": "aa_intelligence_index", "variant": "M1 (medium)", "score": 20.0, "mean_cost_usd_per_task": 2.0, "benchmark_list_price": 10.0},
			{"configuration_id": "c-high", "board": "aa_intelligence_index", "variant": "M1 (high)", "score": 30.0, "mean_cost_usd_per_task": 3.0, "benchmark_list_price": 10.0},
			{"configuration_id": "c-hidden", "board": "aa_intelligence_index", "variant": "M2 (max)", "score": 50.0, "mean_cost_usd_per_task": 1.0, "benchmark_list_price": 10.0},
			{"configuration_id": "c-local", "board": "aa_intelligence_index", "variant": "M3 (max)", "score": 60.0, "mean_cost_usd_per_task": 1.0, "benchmark_list_price": 10.0},
		},
		"mappings": []map[string]any{
			{"point_id": "p1::m1", "configuration_id": "c-low"},
			{"point_id": "p1::m1", "configuration_id": "c-mid"},
			{"point_id": "p1::m1", "configuration_id": "c-high"},
			{"point_id": "p2::m2", "configuration_id": "c-hidden"},
			{"point_id": "hyperqwen_local_x", "configuration_id": "c-local"},
		},
	}
	writeJSON(t, filepath.Join(root, "web", "public", "data", "site.json"), site)

	rep, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalPoints != 3 || rep.Date != "2026-12-18" {
		t.Fatalf("header = %+v", rep)
	}
	if len(rep.CostFrontier) != 3 {
		t.Fatalf("cost frontier = %d items, want 3 (all effort tiers): %+v", len(rep.CostFrontier), rep.CostFrontier)
	}
	wantVariants := []string{"M1 (low)", "M1 (medium)", "M1 (high)"}
	wantCosts := []float64{0.1, 0.2, 0.3}
	for i, it := range rep.CostFrontier {
		if it.ID != "p1::m1" || it.Variant != wantVariants[i] {
			t.Fatalf("cost[%d] = %+v", i, it)
		}
		if it.Cost != wantCosts[i] || it.Score != float64((i+1)*10) {
			t.Fatalf("cost[%d] cost/score = %+v", i, it)
		}
	}
}

func TestDiffAgainstStateUnchanged(t *testing.T) {
	root := t.TempDir()
	site := map[string]any{
		"generatedAt": "2026-12-18",
		"points": []map[string]any{
			{"id": "p1::m1", "model": "m1", "real_usd_per_mtok": 1.0, "list_blended_usd_per_mtok": 10.0, "plan_gen": ""},
		},
		"configurations": []map[string]any{
			{"configuration_id": "c-low", "board": "aa_intelligence_index", "variant": "M1 (low)", "score": 10.0, "mean_cost_usd_per_task": 1.0, "benchmark_list_price": 10.0},
			{"configuration_id": "c-high", "board": "aa_intelligence_index", "variant": "M1 (high)", "score": 30.0, "mean_cost_usd_per_task": 3.0, "benchmark_list_price": 10.0},
		},
		"mappings": []map[string]any{
			{"point_id": "p1::m1", "configuration_id": "c-low"},
			{"point_id": "p1::m1", "configuration_id": "c-high"},
		},
	}
	writeJSON(t, filepath.Join(root, "web", "public", "data", "site.json"), site)

	rep, err := Generate(root)
	if err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(root, "data", "research", "frontier-state.json"), rep)

	d, _, err := DiffAgainstState(root)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Baseline || d.Changed || len(d.Added) != 0 || len(d.Removed) != 0 || d.TotalPointsDelta != 0 {
		t.Fatalf("diff = %+v, want baseline and unchanged", d)
	}
}
