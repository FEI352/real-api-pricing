package pipeline

import (
	"os"
	"strings"
	"testing"
)

func TestUpdateLockExclusive(t *testing.T) {
	release, err := acquireUpdateLock()
	if err != nil {
		t.Fatalf("acquireUpdateLock: %v", err)
	}
	released := false
	defer func() {
		if !released {
			release()
		}
	}()

	content, err := os.ReadFile(updateLockPath)
	if err != nil {
		t.Fatalf("read lock file: %v", err)
	}
	holder := strings.TrimSpace(string(content))
	if !strings.Contains(holder, "pid=") || !strings.Contains(holder, "time=") {
		t.Fatalf("lock file missing pid/time: %q", holder)
	}

	if _, err := acquireUpdateLock(); err == nil {
		t.Fatal("second acquireUpdateLock succeeded while lock held")
	} else {
		msg := err.Error()
		if !strings.Contains(msg, "already running") || !strings.Contains(msg, holder) {
			t.Fatalf("unexpected lock error: %v", err)
		}
	}

	if _, err := UpdateWithOptions(t.TempDir(), Options{NoCharts: true}); err == nil {
		t.Fatal("UpdateWithOptions succeeded while update lock held")
	} else if !strings.Contains(err.Error(), "already running") {
		t.Fatalf("UpdateWithOptions lock error mismatch: %v", err)
	}
	if _, err := Update(t.TempDir()); err == nil {
		t.Fatal("Update succeeded while update lock held")
	} else if !strings.Contains(err.Error(), "already running") {
		t.Fatalf("Update lock error mismatch: %v", err)
	}

	release()
	released = true

	release2, err := acquireUpdateLock()
	if err != nil {
		t.Fatalf("reacquire after release: %v", err)
	}
	release2()
}

func stageNames(plan []stageDef) []string {
	names := make([]string, 0, len(plan))
	for _, st := range plan {
		names = append(names, st.name)
	}
	return names
}

func TestNoChartsStagePlan(t *testing.T) {
	full := stageNames(stagePlan(Options{}))
	wantFull := []string{"build-adopted", "compute", "plot", "render_svg", "publish", "web-build", "deploy", "check"}
	if strings.Join(full, ",") != strings.Join(wantFull, ",") {
		t.Fatalf("full stage plan = %v, want %v", full, wantFull)
	}

	fast := stageNames(stagePlan(Options{NoCharts: true}))
	wantFast := []string{"build-adopted", "compute", "web-build", "deploy", "check"}
	if strings.Join(fast, ",") != strings.Join(wantFast, ",") {
		t.Fatalf("no-charts stage plan = %v, want %v", fast, wantFast)
	}
	for _, skipped := range []string{"plot", "render_svg", "publish"} {
		for _, name := range fast {
			if name == skipped {
				t.Fatalf("NoCharts plan still contains %s", skipped)
			}
		}
	}
}

func TestCheckOptionsWiring(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		want bool
	}{
		{"default", Options{}, false},
		{"fast-checks", Options{FastChecks: true}, true},
		{"no-charts", Options{NoCharts: true}, true},
		{"no-charts-plus-fast", Options{NoCharts: true, FastChecks: true}, true},
	}
	for _, tc := range cases {
		if got := checkOptions(tc.opts).Fast; got != tc.want {
			t.Errorf("%s: checkOptions.Fast = %v, want %v", tc.name, got, tc.want)
		}
	}
}
