// Command realplan is the Go engine for real-api-pricing.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/aa"
	"github.com/FEI352/real-api-pricing/internal/check"
	"github.com/FEI352/real-api-pricing/internal/labels"
	"github.com/FEI352/real-api-pricing/internal/project"
	"github.com/FEI352/real-api-pricing/internal/query"
)

func printJSON(v any, compact bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if !compact {
		enc.SetIndent("", "  ")
	}
	_ = enc.Encode(v)
	_, _ = os.Stdout.Write(buf.Bytes())
}

func usage() {
	fmt.Fprintf(os.Stderr, `realplan — real-api-pricing Go engine

Usage:
  realplan sync-aa [--date YYYY-MM-DD] [--skip-fetch] [--dry-run] [--deploy] [--force]
  realplan fix-labels [--check]
  realplan check
  realplan query <model> [--limit N]

Global:
  --repo <path>   override repository root (default: auto-detect)
`)
}

func main() {
	args := os.Args[1:]
	rootOverride := ""
	for len(args) >= 2 && args[0] == "--repo" {
		rootOverride = args[1]
		args = args[2:]
	}
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	root := rootOverride
	if root != "" {
		abs, err := filepath.Abs(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "realplan:", err)
			os.Exit(1)
		}
		root = abs
		os.Setenv("REALPLAN_ROOT", root)
	}
	resolveRoot := func() string {
		if root != "" {
			return root
		}
		r, err := project.FindRoot()
		if err != nil {
			fmt.Fprintln(os.Stderr, "realplan:", err)
			os.Exit(1)
		}
		return r
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "sync-aa":
		fs := flag.NewFlagSet("sync-aa", flag.ExitOnError)
		date := fs.String("date", "", "collection date YYYY-MM-DD (default: today)")
		skipFetch := fs.Bool("skip-fetch", false, "reuse /tmp/aa_models.html and /tmp/aa_agents.html")
		dryRun := fs.Bool("dry-run", false, "plan only; do not write data files or run network recovery")
		deploy := fs.Bool("deploy", false, "run full build + deploy + checks after syncing")
		force := fs.Bool("force", false, "overwrite an existing same-day snapshot")
		modelsHTML := fs.String("models-html", "", "override models HTML cache path")
		agentsHTML := fs.String("agents-html", "", "override coding-agents HTML cache path")
		_ = fs.Parse(rest)
		r := resolveRoot()
		sum, err := aa.RunSync(aa.SyncOptions{
			Root: r, Date: *date, SkipFetch: *skipFetch, DryRun: *dryRun,
			Deploy: *deploy, Force: *force, ModelsHTMLPath: *modelsHTML, AgentsHTMLPath: *agentsHTML,
		})
		printJSON(sum, true)
		if err != nil || !sum.OK {
			os.Exit(1)
		}

	case "fix-labels":
		fs := flag.NewFlagSet("fix-labels", flag.ExitOnError)
		checkOnly := fs.Bool("check", false, "verify rendered SVGs without writing config")
		_ = fs.Parse(rest)
		r := resolveRoot()
		var (
			res labels.SolveResult
			err error
		)
		if *checkOnly {
			res, err = labels.Check(r)
		} else {
			res, err = labels.Fix(r, time.Now().Format("2006-01-02"))
		}
		printJSON(res, true)
		if err != nil || !res.OK {
			if err != nil {
				fmt.Fprintln(os.Stderr, "realplan fix-labels:", err)
			}
			os.Exit(1)
		}

	case "check":
		r := resolveRoot()
		sum, err := check.Run(r)
		if err != nil {
			fmt.Fprintln(os.Stderr, "realplan check:", err)
			os.Exit(1)
		}
		printJSON(sum, true)
		if !sum.OK {
			os.Exit(1)
		}

	case "query":
		fs := flag.NewFlagSet("query", flag.ExitOnError)
		limit := fs.Int("limit", 0, "maximum rows to show (default: auto-fit within 1900 bytes)")
		// Allow flags before or after the positional model argument.
		var positional []string
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			if strings.HasPrefix(a, "-") {
				if a == "--limit" || a == "-limit" {
					if i+1 >= len(rest) {
						fmt.Fprintln(os.Stderr, "realplan query: --limit needs a value")
						os.Exit(2)
					}
					_, _ = fmt.Sscanf(rest[i+1], "%d", limit)
					i++
					continue
				}
				if strings.HasPrefix(a, "--limit=") {
					_, _ = fmt.Sscanf(strings.TrimPrefix(a, "--limit="), "%d", limit)
					continue
				}
			}
			positional = append(positional, a)
		}
		if len(positional) == 0 {
			fmt.Fprintln(os.Stderr, "usage: realplan query <model> [--limit N]")
			os.Exit(2)
		}
		r := resolveRoot()
		b, err := query.Run(r, positional[0], *limit)
		if err != nil {
			fmt.Fprintln(os.Stderr, "realplan query:", err)
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(append(b, '\n'))

	default:
		usage()
		os.Exit(2)
	}
}
