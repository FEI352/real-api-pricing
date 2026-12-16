// Package check runs the repository check chain and parses its output into a
// compact structured summary (counts + failing lines only).
package check

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/project"
)

// Failure is one failing check with its compact diagnostic lines.
type Failure struct {
	Check string   `json:"check"`
	Lines []string `json:"lines,omitempty"`
}

// Summary is the compact JSON summary of the full check suite.
type Summary struct {
	OK               bool      `json:"ok"`
	Total            int       `json:"total"`
	OKCount          int       `json:"okCount"`
	KnownNoise       int       `json:"knownNoise"`
	FailCount        int       `json:"failCount"`
	ExitCode         int       `json:"exitCode"`
	DurationSec      float64   `json:"durationSec,omitempty"`
	KnownNoiseChecks []string  `json:"knownNoiseChecks,omitempty"`
	Failures         []Failure `json:"failures,omitempty"`
}

var (
	checkLineRe   = regexp.MustCompile(`^\[\s*\d+\s*/\s*\d+\]\s+(OK|KNOWN-NOISE|FAIL)\s+(\S+)\s+\(`)
	summaryLineRe = regexp.MustCompile(`^summary:\s*(\d+)\s+OK,\s*(\d+)\s+KNOWN-NOISE,\s*(\d+)\s+FAIL`)
)

// ParseRunAll parses run_all.py output into a compact Summary.
func ParseRunAll(output string, exitCode int) Summary {
	sum := Summary{ExitCode: exitCode}
	type result struct {
		status string
		path   string
		lines  []string
	}
	var results []result
	current := -1
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimRight(raw, "\r")
		if m := checkLineRe.FindStringSubmatch(line); m != nil {
			results = append(results, result{status: m[1], path: strings.TrimSpace(m[2])})
			current = len(results) - 1
			continue
		}
		if current >= 0 && results[current].status == "FAIL" {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "|") {
				detail := strings.TrimSpace(strings.TrimPrefix(trimmed, "|"))
				if detail != "" && len(results[current].lines) < 8 {
					if len(detail) > 220 {
						detail = detail[:220] + "…"
					}
					results[current].lines = append(results[current].lines, detail)
				}
				continue
			}
			if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "summary:") ||
				strings.HasPrefix(trimmed, "exit code:") {
				current = -1
			}
		}
	}
	sum.Total = len(results)
	for _, r := range results {
		switch r.status {
		case "OK":
			sum.OKCount++
		case "KNOWN-NOISE":
			sum.KnownNoise++
			sum.KnownNoiseChecks = append(sum.KnownNoiseChecks, r.path)
		case "FAIL":
			sum.FailCount++
			sum.Failures = append(sum.Failures, Failure{Check: r.path, Lines: r.lines})
		}
	}
	if m := summaryLineRe.FindStringSubmatch(output); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && sum.OKCount == 0 {
			sum.OKCount = n
		}
		if n, err := strconv.Atoi(m[2]); err == nil && sum.KnownNoise == 0 {
			sum.KnownNoise = n
		}
		if n, err := strconv.Atoi(m[3]); err == nil && sum.FailCount == 0 {
			sum.FailCount = n
		}
		if sum.Total == 0 {
			sum.Total = sum.OKCount + sum.KnownNoise + sum.FailCount
		}
	}
	sum.OK = exitCode == 0 && sum.FailCount == 0
	if !sum.OK && sum.FailCount == 0 {
		// run_all.py crashed before printing a structured summary.
		sum.FailCount = 1
		if sum.Total == 0 {
			sum.Total = 1
		}
		lines := strings.Split(strings.TrimSpace(output), "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		for i := range lines {
			if len(lines[i]) > 220 {
				lines[i] = lines[i][:220] + "…"
			}
		}
		sum.Failures = append(sum.Failures, Failure{Check: "run_all.py", Lines: lines})
	}
	return sum
}

// Run executes scripts/checks/run_all.py and returns the compact summary.
func Run(root string) (Summary, error) {
	py := project.Python(root)
	started := time.Now()
	cmd := exec.Command(py, "scripts/checks/run_all.py", "--no-log")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			return Summary{OK: false, ExitCode: -1}, err
		}
	}
	sum := ParseRunAll(string(out), exitCode)
	sum.DurationSec = float64(int64(time.Since(started).Seconds()*100)) / 100
	return sum, nil
}
