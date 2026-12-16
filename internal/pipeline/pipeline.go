// Package pipeline runs the native Go update chain: build-adopted → compute →
// plot → node render_svg.cjs (sharp) → publish → web build → atomic deploy → check.
package pipeline

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/adopted"
	"github.com/FEI352/real-api-pricing/internal/charts"
	"github.com/FEI352/real-api-pricing/internal/checks"
	"github.com/FEI352/real-api-pricing/internal/compute"
)

const deployDir = "/var/www/real-plan"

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

// Update executes the complete native pipeline and returns a compact summary.
func Update(root string) (map[string]any, error) {
	res := map[string]any{"ok": false}
	// 1. build-adopted
	rows, err := adopted.WriteCSV(root)
	if err != nil { return res, err }
	res["adoptedRows"] = rows
	// 2. compute
	cr, err := compute.Run(root)
	if err != nil { return res, err }
	res["compute"] = cr
	// 3. plot + build-html
	pr, err := charts.Plot(root)
	if err != nil { return res, err }
	res["plot"] = pr
	// 4. node sharp render
	if out, err := runCmd(root, "node", "scripts/render_svg.cjs"); err != nil {
		return res, fmt.Errorf("render_svg.cjs: %w", err)
	} else {
		res["renderedPngs"] = len(strings.Split(strings.TrimSpace(out), "\n"))
	}
	// 5. publish charts
	pub, err := charts.PublishCharts(root)
	if err != nil { return res, err }
	res["publishedCharts"] = pub
	// 6. web build
	webDir := filepath.Join(root, "web")
	if _, err := os.Stat(filepath.Join(webDir, "node_modules")); err == nil {
		if out, err := runCmd(webDir, "npm", "run", "data"); err != nil { return res, err } else { _ = out }
		if out, err := runCmd(webDir, "npm", "run", "build"); err != nil { return res, err } else { _ = out }
		res["webBuilt"] = true
	}
	// 7. atomic deploy when /var/www exists
	if _, err := os.Stat("/var/www"); err == nil {
		if err := SyncDistToDeploy(filepath.Join(webDir, "dist"), deployDir); err != nil { return res, err }
		res["deployed"] = deployDir
	}
	// 8. native checks
	sum, err := checks.Run(root)
	if err != nil { return res, err }
	res["check"] = sum
	res["ok"] = sum.OK
	return res, nil
}
