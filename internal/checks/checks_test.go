package checks

import (
	"sort"
	"strings"
	"testing"
)

func TestCheckProfiles(t *testing.T) {
	full := selectedChecks(Options{})
	if len(full) != 22 {
		t.Fatalf("full check count = %d, want 22", len(full))
	}

	fast := selectedChecks(Options{Fast: true})
	if len(fast) != 14 {
		t.Fatalf("fast check count = %d, want 14", len(fast))
	}

	fastNames := map[string]bool{}
	for _, c := range fast {
		fastNames[c.name] = true
		if c.skipFast {
			t.Errorf("fast profile includes skipFast check %s", c.name)
		}
	}

	fullNames := map[string]bool{}
	for _, c := range full {
		fullNames[c.name] = true
	}

	skipped := make([]string, 0, len(full)-len(fast))
	for _, c := range full {
		if !fastNames[c.name] {
			skipped = append(skipped, c.name)
		}
	}
	sort.Strings(skipped)
	want := []string{
		"scripts/checks/verify_boards.py",
		"scripts/checks/verify_chart_labels.py",
		"scripts/checks/verify_configuration_html.cjs",
		"scripts/checks/verify_deploy_assets.py",
		"scripts/checks/verify_front_label_overlap.py",
		"scripts/checks/verify_label_overlap.py",
		"scripts/checks/verify_publication.py",
		"scripts/checks/verify_svg.py",
	}
	sort.Strings(want)
	if strings.Join(skipped, ",") != strings.Join(want, ",") {
		t.Fatalf("skipped checks = %v, want %v", skipped, want)
	}

	for _, name := range want {
		if !fullNames[name] {
			t.Errorf("full profile missing %s", name)
		}
	}
}

func TestRunDefaultRecordsAll22Durations(t *testing.T) {
	if len(checkChain) != 22 {
		t.Fatalf("len(checkChain) = %d, want 22 (default chain unchanged)", len(checkChain))
	}
	sum, err := Run(t.TempDir())
	if err != nil {
		t.Fatalf("Run returned err: %v", err)
	}
	if sum.Total != 22 || len(sum.DurationsMs) != 22 {
		t.Fatalf("default Total=%d len(DurationsMs)=%d, want 22/22", sum.Total, len(sum.DurationsMs))
	}
	if len(sum.Skipped) != 0 {
		t.Fatalf("default profile Skipped=%v, want empty", sum.Skipped)
	}
	for _, c := range checkChain {
		ms, ok := sum.DurationsMs[c.name]
		if !ok || ms < 0 {
			t.Fatalf("missing or negative duration for %s: %v", c.name, ms)
		}
	}
	if sum.OK != (sum.FailCount == 0) {
		t.Fatalf("OK=%v inconsistent with FailCount=%d", sum.OK, sum.FailCount)
	}
}

func TestRunFastRecordsSkippedAnd14Durations(t *testing.T) {
	sum, err := RunWithOptions(t.TempDir(), Options{Fast: true})
	if err != nil {
		t.Fatalf("RunWithOptions fast returned err: %v", err)
	}
	if sum.Total != 14 || len(sum.DurationsMs) != 14 {
		t.Fatalf("fast Total=%d len(DurationsMs)=%d, want 14/14", sum.Total, len(sum.DurationsMs))
	}
	if len(sum.Skipped) != 8 {
		t.Fatalf("fast Skipped len=%d (%v), want 8", len(sum.Skipped), sum.Skipped)
	}
	for _, skippedName := range sum.Skipped {
		if _, ran := sum.DurationsMs[skippedName]; ran {
			t.Fatalf("skipped check %s appears in DurationsMs", skippedName)
		}
	}
}
