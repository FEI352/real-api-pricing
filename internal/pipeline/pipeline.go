// Package pipeline runs the native Go update chain: build-adopted → compute →
// plot → node render_svg.cjs (sharp) → publish → web build → atomic deploy → check.
package pipeline

import (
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

// Options controls optional pipeline stages and the check profile.
type Options struct {
	NoCharts   bool
	FastChecks bool
}

func runCmd(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 8 { lines = lines[len(lines)-8:] }
		return string(out), fmt.Errorf("%s (in %s): %v: %s", name+" "+strings.Join(args, " "), dir, err, strings.Join(lines, "\n"))
	}
	return string(out), nil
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

func logStageEvent(stage, event string, elapsed time.Duration) {
	line, err := json.Marshal(map[string]any{
		"stage":       stage,
		"event":       event,
		"duration_ms": elapsed.Milliseconds(),
	})
	if err != nil {
		return
	}
	_, _ = os.Stderr.Write(append(line, '\n'))
}

type stageDef struct {
	name   string
	charts bool
	run    func(root string, opts Options, res map[string]any) error
}

func checkOptions(opts Options) checks.Options {
	return checks.Options{Fast: opts.FastChecks || opts.NoCharts}
}

func stagePlan(opts Options) []stageDef {
	all := []stageDef{
		{name: "build-adopted", run: func(root string, opts Options, res map[string]any) error {
			rows, err := adopted.WriteCSV(root)
			if err != nil {
				return err
			}
			res["adoptedRows"] = rows
			return nil
		}},
		{name: "compute", run: func(root string, opts Options, res map[string]any) error {
			cr, err := compute.Run(root)
			if err != nil {
				return err
			}
			res["compute"] = cr
			return nil
		}},
		{name: "plot", charts: true, run: func(root string, opts Options, res map[string]any) error {
			pr, err := charts.Plot(root)
			if err != nil {
				return err
			}
			res["plot"] = pr
			return nil
		}},
		{name: "render_svg", charts: true, run: func(root string, opts Options, res map[string]any) error {
			out, err := runCmd(root, "node", "scripts/render_svg.cjs")
			if err != nil {
				return fmt.Errorf("render_svg.cjs: %w", err)
			}
			res["renderedPngs"] = len(strings.Split(strings.TrimSpace(out), "\n"))
			return nil
		}},
		{name: "publish", charts: true, run: func(root string, opts Options, res map[string]any) error {
			pub, err := charts.PublishCharts(root)
			if err != nil {
				return err
			}
			res["publishedCharts"] = pub
			return nil
		}},
		{name: "web-build", run: func(root string, opts Options, res map[string]any) error {
			webDir := filepath.Join(root, "web")
			if _, err := os.Stat(filepath.Join(webDir, "node_modules")); err == nil {
				if _, err := runCmd(webDir, "npm", "run", "build"); err != nil {
					return err
				}
				res["webBuilt"] = true
			}
			return nil
		}},
		{name: "deploy", run: func(root string, opts Options, res map[string]any) error {
			if _, err := os.Stat("/var/www"); err == nil {
				if err := SyncDistToDeploy(filepath.Join(root, "web", "dist"), deployDir); err != nil {
					return err
				}
				res["deployed"] = deployDir
			}
			return nil
		}},
		{name: "check", run: func(root string, opts Options, res map[string]any) error {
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

// UpdateWithOptions executes the native pipeline with optional chart skips and
// check profile, guarded by an exclusive flock on /tmp/realplan-update.lock.
func UpdateWithOptions(root string, opts Options) (map[string]any, error) {
	res := map[string]any{"ok": false}
	release, err := acquireUpdateLock()
	if err != nil {
		return res, err
	}
	defer release()
	if opts.NoCharts {
		res["chartsSkipped"] = true
	}
	for _, st := range stagePlan(opts) {
		logStageEvent(st.name, "start", 0)
		started := time.Now()
		if err := st.run(root, opts, res); err != nil {
			logStageEvent(st.name, "error", time.Since(started))
			return res, err
		}
		logStageEvent(st.name, "end", time.Since(started))
	}
	return res, nil
}

// Update executes the complete native pipeline and returns a compact summary.
func Update(root string) (map[string]any, error) {
	return UpdateWithOptions(root, Options{})
}
