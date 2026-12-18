package query

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeQueryFixture(t *testing.T, root string, points []map[string]any, site []map[string]any) {
	t.Helper()
	dir := filepath.Join(root, "derived")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"points": points})
	if err := os.WriteFile(filepath.Join(dir, "points.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	sitePath := filepath.Join(root, "site.json")
	sb, _ := json.Marshal(map[string]any{
		"conventions": map[string]any{"updatedAt": "2026-12-16"},
		"points":      site,
	})
	if err := os.WriteFile(sitePath, sb, 0o644); err != nil {
		t.Fatal(err)
	}
	os.Setenv("REALPLAN_SITE_JSON", sitePath)
}

func TestCompactQueryAndSync(t *testing.T) {
	root := t.TempDir()
	points := []map[string]any{
		{
			"id": "plan_a::deepseek-v4.1-flash", "model": "deepseek-v4.1-flash", "billing": "subscription",
			"tier": "main", "real_usd_per_mtok": 0.001, "monthly_yi": 100.0,
			"aa_intelligence_index__score": 40.6424, "arena_agent_mode__score": 2.5,
			"singularity_index__score": 155.8,
		},
		{
			"id": "plan_b::deepseek-v4.1-flash", "model": "deepseek-v4.1-flash", "billing": "metered",
			"tier": "main", "real_usd_per_mtok": 0.01, "monthly_yi": nil,
			"aa_intelligence_index__score": 40.6424,
		},
		{
			"id": "plan_c::deepseek-v4.1-flash-eco", "model": "deepseek-v4.1-flash-eco", "billing": "subscription",
			"tier": "full", "real_usd_per_mtok": 0.0005, "monthly_yi": 200.0,
			"aa_intelligence_index__score": 39.0,
		},
		{"id": "other::model-x", "model": "model-x", "billing": "metered", "tier": "main", "real_usd_per_mtok": 1.0},
	}
	site := []map[string]any{
		{"id": "plan_a::deepseek-v4.1-flash", "real_usd_per_mtok": 0.001, "monthly_yi": 100.0},
		{"id": "plan_b::deepseek-v4.1-flash", "real_usd_per_mtok": 0.01, "monthly_yi": nil},
	}
	writeQueryFixture(t, root, points, site)
	defer os.Unsetenv("REALPLAN_SITE_JSON")
	b, err := Run(root, "deepseek-v4.1-flash", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)+1 > MaxOutputBytes {
		t.Fatalf("output %d bytes exceeds %d", len(b)+1, MaxOutputBytes)
	}
	var out Output
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	// Exact model match wins over substring matches (eco excluded).
	if out.Matched != 2 || out.Shown != 2 || out.Omitted != 0 {
		t.Fatalf("matched/shown/omitted = %d/%d/%d", out.Matched, out.Shown, out.Omitted)
	}
	if out.Scores["aa"] != 40.6424 || out.Scores["arena_agent"] != 2.5 || out.Scores["singularity"] != 155.8 {
		t.Fatalf("scores = %v", out.Scores)
	}
	if out.Deploy == nil || !out.Deploy.Site || out.Deploy.Matched != 2 || out.Deploy.InSync != 2 {
		t.Fatalf("deploy = %+v", out.Deploy)
	}
	if !strings.Contains(string(b), `"b":"api"`) || !strings.Contains(string(b), `"b":"sub"`) {
		t.Fatalf("billing short codes missing: %s", b)
	}
}

func TestCompactQueryTruncatesToBudget(t *testing.T) {
	root := t.TempDir()
	var points []map[string]any
	for i := 0; i < 60; i++ {
		points = append(points, map[string]any{
			"id":    fmt.Sprintf("very_long_plan_identifier_number_%02d::deepseek-v4.1-flash", i),
			"model": "deepseek-v4.1-flash", "billing": "subscription", "tier": "main",
			"real_usd_per_mtok": 0.001 + float64(i)*0.0001, "monthly_yi": 100.0 + float64(i),
			"aa_intelligence_index__score": 40.6424,
		})
	}
	writeQueryFixture(t, root, points, nil)
	defer os.Unsetenv("REALPLAN_SITE_JSON")
	b, err := Run(root, "deepseek-v4.1-flash", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)+1 > MaxOutputBytes {
		t.Fatalf("output %d bytes exceeds budget", len(b)+1)
	}
	var out Output
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Matched != 60 || out.Shown == 0 || out.Shown >= 60 || out.Omitted != 60-out.Shown {
		t.Fatalf("truncation wrong: matched=%d shown=%d omitted=%d", out.Matched, out.Shown, out.Omitted)
	}
	// Explicit limit must be respected even when budget allows more.
	b2, _ := Run(root, "deepseek-v4.1-flash", 3)
	var out2 Output
	_ = json.Unmarshal(b2, &out2)
	if out2.Shown != 3 {
		t.Fatalf("limit not respected: shown=%d", out2.Shown)
	}
}
