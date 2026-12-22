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
