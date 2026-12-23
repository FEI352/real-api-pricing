package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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

func TestUpdateWithOptionsMaxDurationImmediateDeadline(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "custom-update.lock")
	var progress bytes.Buffer
	started := time.Now()
	res, err := UpdateWithOptions(t.TempDir(), Options{
		MaxDuration: time.Nanosecond,
		LockPath:    lockPath,
		Progress:    &progress,
	})
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("deadline abort took too long: %v", time.Since(started))
	}
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("timed out update marked ok=true: %v", res)
	}
	if aborted, _ := res["aborted"].(bool); !aborted {
		t.Fatalf("expected res[aborted]=true, got %v", res)
	}
	if res["deployed"] != nil {
		t.Fatalf("timed out update must not deploy: %v", res["deployed"])
	}
	// Lock must be released after timeout so a subsequent run can recover.
	rel, err := acquireLock(lockPath)
	if err != nil {
		t.Fatalf("lock not released after timeout: %v", err)
	}
	rel()
}

func TestUpdateLockContentionExternalFlock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "contended.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_, _ = f.WriteString("external-holder\n")

	started := time.Now()
	res, err := UpdateWithOptions(t.TempDir(), Options{LockPath: lockPath})
	if err == nil || !strings.Contains(err.Error(), "lock") {
		t.Fatalf("expected lock contention error mentioning lock, got %v", err)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("lock contention did not fail fast: %v", time.Since(started))
	}
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("lock contention returned ok=true: %v", res)
	}
}

func TestRunStagesTimeoutAbortsBeforeDeployKeepsWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	root := t.TempDir()
	var progress bytes.Buffer
	plan := []stageDef{
		{name: "compute", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			// Simulate non-cancellable in-process compute that exceeds deadline.
			time.Sleep(80 * time.Millisecond)
			if err := os.WriteFile(filepath.Join(root, "derived-marker"), []byte("computed"), 0o644); err != nil {
				return err
			}
			return nil
		}},
		{name: "deploy", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			res["deployed"] = "/var/www/real-plan"
			return nil
		}},
	}
	res := map[string]any{"ok": false}
	err := runStages(ctx, root, plan, Options{MaxDuration: time.Hour, Progress: &progress}, res)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("aborted runStages marked ok=true: %v", res)
	}
	if _, ok := res["deployed"]; ok {
		t.Fatalf("deploy stage ran after timeout: %v", res)
	}
	if b, readErr := os.ReadFile(filepath.Join(root, "derived-marker")); readErr != nil || string(b) != "computed" {
		t.Fatalf("intermediate recoverable work not preserved: %q %v", b, readErr)
	}
	stages, ok := res["stages"].(map[string]int64)
	if !ok || stages["compute"] < 50 {
		t.Fatalf("stages timing missing compute duration: %v", res["stages"])
	}
	lines := strings.Split(strings.TrimSpace(progress.String()), "\n")
	last := map[string]any{}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("progress last line invalid JSON: %q: %v", lines[len(lines)-1], err)
	}
	if last["event"] != "timeout" || last["ok"] != false {
		t.Fatalf("expected timeout progress event with ok=false, got %v", last)
	}
}

func TestUpdateStageTimingsLogged(t *testing.T) {
	var progress bytes.Buffer
	plan := []stageDef{
		{name: "alpha", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			time.Sleep(5 * time.Millisecond)
			return nil
		}},
		{name: "beta", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			return nil
		}},
	}
	res := map[string]any{"ok": false}
	if err := runStages(context.Background(), t.TempDir(), plan, Options{Progress: &progress}, res); err != nil {
		t.Fatal(err)
	}
	stages, ok := res["stages"].(map[string]int64)
	if !ok || len(stages) != 2 || stages["alpha"] < 3 {
		t.Fatalf("unexpected stages map: %#v", res["stages"])
	}
	details, ok := res["stageTimings"].([]StageTiming)
	if !ok || len(details) != 2 || details[0].Name != "alpha" || details[0].DurationMs < 3 {
		t.Fatalf("unexpected stageTimings: %#v", res["stageTimings"])
	}
	lines := strings.Split(strings.TrimSpace(progress.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 progress lines (start/end x2), got %d: %q", len(lines), progress.String())
	}
	for _, ln := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(ln), &ev); err != nil {
			t.Fatalf("invalid progress JSON %q: %v", ln, err)
		}
		if ev["stage"] == nil || ev["durationMs"] == nil || ev["ok"] == nil {
			t.Fatalf("progress JSON missing keys: %v", ev)
		}
	}

	// Error path records Err in StageTiming and stops remaining stages.
	calledThird := false
	errPlan := []stageDef{
		{name: "ok-stage", run: func(ctx context.Context, root string, opts Options, res map[string]any) error { return nil }},
		{name: "fail-stage", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			return fmt.Errorf("boom")
		}},
		{name: "after-fail", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			calledThird = true
			res["ok"] = true
			return nil
		}},
	}
	errRes := map[string]any{"ok": false}
	err := runStages(context.Background(), t.TempDir(), errPlan, Options{Progress: &progress}, errRes)
	if err == nil || !strings.Contains(err.Error(), "boom") || calledThird {
		t.Fatalf("expected error propagation without running later stages, err=%v third=%v", err, calledThird)
	}
	details = errRes["stageTimings"].([]StageTiming)
	if len(details) != 2 || details[1].Err == "" {
		t.Fatalf("expected failing StageTiming Err populated: %#v", details)
	}
}

func TestRunCmdCtxTimeoutKillsProcessGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	started := time.Now()
	_, err := runCmdCtx(ctx, "", "sh", "-c", fmt.Sprintf(`(sleep 30 & echo $! > %s); sleep 30`, pidFile))
	elapsed := time.Since(started)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline error from runCmdCtx, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("runCmdCtx took %v, grandchild pipes likely still held open", elapsed)
	}
	b, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatalf("read grandchild pid: %v", readErr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	// Grandchild should not survive as a running orphan.
	for i := 0; i < 20; i++ {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		// Check /proc state for zombie (already dead, awaiting init reap).
		if statB, statErr := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); statErr == nil {
			if s := string(statB); strings.Contains(s, ") Z") {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d still running after process-group kill", pid)
}
