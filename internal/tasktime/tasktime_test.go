package tasktime

import "testing"

func TestNormAndORIndex(t *testing.T) {
	if norm("deepseek-v4.1-flash") != "deepseek-v4-1-flash" { t.Fatalf("norm = %q", norm("deepseek-v4.1-flash")) }
	models := []map[string]any{
		{"id": "deepseek/deepseek-v4.1-flash-1214", "canonical_slug": "deepseek/deepseek-v4.1-flash"},
	}
	idx := BuildORIndex(models)
	if len(idx) == 0 { t.Fatal("empty OR index") }
	if _, ok := idx["deepseek-v4-1-flash-1214"]; !ok { t.Fatalf("missing normalized key in %v", idx) }
}

func TestParseEndpointsEmpty(t *testing.T) {
	lat, tps, prov, eps, ok := ParseEndpoints("<html>no stats</html>")
	if ok || lat != 0 || tps != 0 || prov != "" || len(eps) != 0 { t.Fatalf("unexpected parse: %v %v %v %v %v", lat, tps, prov, eps, ok) }
}
