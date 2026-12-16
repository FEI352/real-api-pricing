package subs

import "testing"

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
