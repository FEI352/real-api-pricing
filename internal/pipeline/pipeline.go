// Package pipeline runs the native Go update chain: build-adopted → compute →
// plot → node render_svg.cjs (sharp) → publish → web build → atomic deploy → check.
package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/FEI352/real-api-pricing/internal/adopted"
	"github.com/FEI352/real-api-pricing/internal/charts"
	"github.com/FEI352/real-api-pricing/internal/checks"
	"github.com/FEI352/real-api-pricing/internal/compute"
)

const (
	deployDir      = "/var/www/real-plan"
	updateLockPath = "/tmp/realplan-update.lock"
)

// Options controls optional pipeline stages, timeout, lock and check profile.
// Zero value preserves the historical Update behavior (all charts, full checks,
// no deadline, default update lock path).
type Options struct {
	NoCharts    bool
	FastChecks  bool
	MaxDuration time.Duration
	LockPath    string
	Progress    io.Writer
}

// StageTiming records one pipeline stage duration and failure (if any).
type StageTiming struct {
	Name       string `json:"name"`
	DurationMs int64  `json:"durationMs"`
	Err        string `json:"err,omitempty"`
}

func runCmdCtx(ctx context.Context, dir, name string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// Isolate child in its own process group and kill the whole group on
	// context timeout so npm/node/vite grandchildren cannot survive as orphans.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return string(out), fmt.Errorf("%s (in %s): %w", name+" "+strings.Join(args, " "), dir, ctx.Err())
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 8 {
			lines = lines[len(lines)-8:]
		}
		return string(out), fmt.Errorf("%s (in %s): %v: %s", name+" "+strings.Join(args, " "), dir, err, strings.Join(lines, "\n"))
	}
	return string(out), nil
}

func runCmd(dir, name string, args ...string) (string, error) {
	return runCmdCtx(context.Background(), dir, name, args...)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src); if err != nil { return err }
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { return err }
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); if err != nil { return err }
	if _, err := io.Copy(out, in); err != nil { _ = out.Close(); return err }
	return out.Close()
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src); if err != nil { return err }
	if !info.IsDir() { return copyFile(src, dst) }
	return filepath.Walk(src, func(path string, fi os.FileInfo, err error) error {
		if err != nil { return err }
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if fi.IsDir() { return os.MkdirAll(target, 0o755) }
		return copyFile(path, target)
	})
}

func trimToDist(deploy, dist string) error {
	var stale []string
	err := filepath.Walk(deploy, func(path string, fi os.FileInfo, err error) error {
		if err != nil { return err }
		rel, _ := filepath.Rel(deploy, path)
		if rel == "." { return nil }
		if _, err := os.Stat(filepath.Join(dist, rel)); err != nil { stale = append(stale, path) }
		return nil
	})
	if err != nil { return err }
	for _, p := range stale { _ = os.RemoveAll(p) }
	return nil
}

// SyncDistToDeploy mirrors cli.py sync_dist_to_deploy with an atomic staging swap.
func SyncDistToDeploy(distDir, deployDir string) error {
	if _, err := os.Stat(filepath.Join(distDir, "index.html")); err != nil {
		return fmt.Errorf("dist incomplete: missing index.html")
	}
	if st, err := os.Stat(filepath.Join(distDir, "assets")); err != nil || !st.IsDir() {
		return fmt.Errorf("dist incomplete: missing assets")
	}
	parent := filepath.Dir(deployDir)
	if err := os.MkdirAll(parent, 0o755); err != nil { return err }
	staging, err := os.MkdirTemp(parent, ".deploy-")
	if err != nil { return err }
	defer func() { _ = os.RemoveAll(staging) }()
	if _, err := os.Stat(deployDir); err == nil {
		if err := copyTree(deployDir, staging); err != nil { return err }
	}
	if err := copyTree(distDir, staging); err != nil { return err }
	if err := trimToDist(staging, distDir); err != nil { return err }
	if err := os.Chmod(staging, 0o755); err != nil { return err }
	backup := deployDir + ".prev"
	_ = os.RemoveAll(backup)
	if _, err := os.Stat(deployDir); err == nil {
		if err := os.Rename(deployDir, backup); err != nil { return err }
	}
	if err := os.Rename(staging, deployDir); err != nil {
		_ = os.Rename(backup, deployDir)
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}

func acquireLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open update lock %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		holder := "unknown"
		if b, readErr := os.ReadFile(path); readErr == nil {
			if text := strings.TrimSpace(string(b)); text != "" {
				holder = text
			}
		}
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("realplan update already running: lock %s held by %s", path, holder)
		}
		return nil, fmt.Errorf("lock update %s: %w", path, err)
	}
	holder := fmt.Sprintf("pid=%d time=%s", os.Getpid(), time.Now().Format(time.RFC3339))
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("truncate update lock %s: %w", path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("seek update lock %s: %w", path, err)
	}
	if _, err := f.WriteString(holder + "\n"); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write update lock %s: %w", path, err)
	}
	_ = f.Sync()
	release := func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
	return release, nil
}

func acquireUpdateLock() (func(), error) {
	return acquireLock(updateLockPath)
}

func progressWriter(opts Options) io.Writer {
	if opts.Progress != nil {
		return opts.Progress
	}
	return os.Stderr
}

func logStageEventTo(w io.Writer, stage, event string, elapsed time.Duration, runErr error) {
	ok := event == "end" && runErr == nil
	payload := map[string]any{
		"stage":       stage,
		"event":       event,
		"duration_ms": elapsed.Milliseconds(),
		"durationMs":  elapsed.Milliseconds(),
		"ok":          ok,
	}
	if runErr != nil {
		payload["error"] = runErr.Error()
	}
	line, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = w.Write(append(line, '\n'))
}

type stageDef struct {
	name   string
	charts bool
	run    func(ctx context.Context, root string, opts Options, res map[string]any) error
}

func checkOptions(opts Options) checks.Options {
	return checks.Options{Fast: opts.FastChecks || opts.NoCharts}
}

func stagePlan(opts Options) []stageDef {
	all := []stageDef{
		{name: "build-adopted", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			rows, err := adopted.WriteCSV(root)
			if err != nil {
				return err
			}
			res["adoptedRows"] = rows
			return nil
		}},
		{name: "compute", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			cr, err := compute.Run(root)
			if err != nil {
				return err
			}
			res["compute"] = cr
			return nil
		}},
		{name: "plot", charts: true, run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			pr, err := charts.Plot(root)
			if err != nil {
				return err
			}
			res["plot"] = pr
			return nil
		}},
		{name: "render_svg", charts: true, run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			out, err := runCmdCtx(ctx, root, "node", "scripts/render_svg.cjs")
			if err != nil {
				return fmt.Errorf("render_svg.cjs: %w", err)
			}
			res["renderedPngs"] = len(strings.Split(strings.TrimSpace(out), "\n"))
			return nil
		}},
		{name: "publish", charts: true, run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			pub, err := charts.PublishCharts(root)
			if err != nil {
				return err
			}
			res["publishedCharts"] = pub
			return nil
		}},
		{name: "web-build", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			webDir := filepath.Join(root, "web")
			if _, err := os.Stat(filepath.Join(webDir, "node_modules")); err == nil {
				if _, err := runCmdCtx(ctx, webDir, "npm", "run", "build"); err != nil {
					return err
				}
				res["webBuilt"] = true
			}
			return nil
		}},
		{name: "deploy", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := os.Stat("/var/www"); err == nil {
				if err := SyncDistToDeploy(filepath.Join(root, "web", "dist"), deployDir); err != nil {
					return err
				}
				res["deployed"] = deployDir
			}
			return nil
		}},
		{name: "check", run: func(ctx context.Context, root string, opts Options, res map[string]any) error {
			sum, err := checks.RunWithOptions(root, checkOptions(opts))
			if err != nil {
				return err
			}
			res["check"] = sum
			res["ok"] = sum.OK
			return nil
		}},
	}
	if !opts.NoCharts {
		return all
	}
	plan := make([]stageDef, 0, len(all))
	for _, st := range all {
		if st.charts {
			continue
		}
		plan = append(plan, st)
	}
	return plan
}

// runStages runs plan sequentially under ctx, recording per-stage timings and
// emitting one JSON progress line per event to opts.Progress (default stderr).
// On deadline or error it stops before any subsequent stage (notably deploy)
// and returns a non-nil error so callers never mistake partial work for success.
func runStages(ctx context.Context, root string, plan []stageDef, opts Options, res map[string]any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	stagesMs := map[string]int64{}
	timings := []StageTiming{}
	res["stages"] = stagesMs
	res["stageTimings"] = timings
	w := progressWriter(opts)
	for _, st := range plan {
		if err := ctx.Err(); err != nil {
			res["ok"] = false
			res["aborted"] = true
			res["stageTimings"] = append(timings, StageTiming{Name: st.name, Err: err.Error()})
			logStageEventTo(w, st.name, "timeout", 0, err)
			return fmt.Errorf("stage %s: %w", st.name, err)
		}
		logStageEventTo(w, st.name, "start", 0, nil)
		started := time.Now()
		runErr := st.run(ctx, root, opts, res)
		elapsed := time.Since(started)
		stagesMs[st.name] = elapsed.Milliseconds()
		info := StageTiming{Name: st.name, DurationMs: elapsed.Milliseconds()}
		if runErr != nil {
			info.Err = runErr.Error()
		}
		timings = append(timings, info)
		res["stageTimings"] = timings
		if runErr != nil {
			logStageEventTo(w, st.name, "error", elapsed, runErr)
			res["ok"] = false
			if ctxErr := ctx.Err(); ctxErr != nil {
				res["aborted"] = true
				return fmt.Errorf("stage %s: %w: %v", st.name, ctxErr, runErr)
			}
			return fmt.Errorf("stage %s: %w", st.name, runErr)
		}
		logStageEventTo(w, st.name, "end", elapsed, nil)
		if ctxErr := ctx.Err(); ctxErr != nil {
			// Non-cancellable in-process work (e.g. compute) finished after the
			// deadline: abort before later stages such as atomic deploy.
			res["ok"] = false
			res["aborted"] = true
			logStageEventTo(w, st.name, "timeout", elapsed, ctxErr)
			return fmt.Errorf("stage %s completed after deadline: %w", st.name, ctxErr)
		}
	}
	return nil
}

// UpdateWithOptions executes the native pipeline with optional chart skips,
// check profile and total duration cap, guarded by an exclusive flock.
func UpdateWithOptions(root string, opts Options) (map[string]any, error) {
	res := map[string]any{"ok": false}
	lockPath := opts.LockPath
	if lockPath == "" {
		lockPath = updateLockPath
	}
	release, err := acquireLock(lockPath)
	if err != nil {
		res["error"] = err.Error()
		return res, err
	}
	defer release()
	ctx := context.Background()
	cancel := func() {}
	if opts.MaxDuration > 0 {
		ctx, cancel = context.WithTimeout(ctx, opts.MaxDuration)
	}
	defer cancel()
	if opts.NoCharts {
		res["chartsSkipped"] = true
	}
	if opts.MaxDuration > 0 {
		res["maxDurationMs"] = opts.MaxDuration.Milliseconds()
	}
	if err := runStages(ctx, root, stagePlan(opts), opts, res); err != nil {
		res["ok"] = false
		res["error"] = err.Error()
		return res, err
	}
	return res, nil
}

// Update executes the complete native pipeline and returns a compact summary.
func Update(root string) (map[string]any, error) {
	return UpdateWithOptions(root, Options{})
}
