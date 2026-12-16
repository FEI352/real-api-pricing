// Package project locates the real-api-pricing repository and provides small
// process/file helpers shared by the Go engine.
package project

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FindRoot resolves the repository root. Order:
//  1. REALPLAN_ROOT environment override
//  2. ancestors of the resolved executable (bin/realplan -> repo root)
//  3. ancestors of the current working directory (go run / tests)
func FindRoot() (string, error) {
	if v := strings.TrimSpace(os.Getenv("REALPLAN_ROOT")); v != "" {
		abs, err := filepath.Abs(v)
		if err != nil {
			return "", err
		}
		if isRepoRoot(abs) {
			return abs, nil
		}
		return "", errors.New("REALPLAN_ROOT does not look like the repository root: " + abs)
	}
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		if root := walkUp(filepath.Dir(exe)); root != "" {
			return root, nil
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		if root := walkUp(cwd); root != "" {
			return root, nil
		}
	}
	return "", errors.New("could not locate real-api-pricing repository root")
}

func isRepoRoot(dir string) bool {
	if st, err := os.Stat(filepath.Join(dir, "data", "research")); err != nil || !st.IsDir() {
		return false
	}
	if st, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil || st.IsDir() {
		return false
	}
	return true
}

func walkUp(dir string) string {
	cur := dir
	for {
		if isRepoRoot(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// Python returns the repository venv interpreter when present, else python3.
func Python(root string) string {
	venv := filepath.Join(root, ".venv", "bin", "python")
	if st, err := os.Stat(venv); err == nil && !st.IsDir() {
		return venv
	}
	return "python3"
}

// Run executes a command in dir and returns combined stdout/stderr.
func Run(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// WriteAtomic writes data to path via a temp file in the same directory.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".realplan-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Exists reports whether path exists as a regular file.
func Exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
