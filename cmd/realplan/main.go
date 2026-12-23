// Command realplan is the Go 1.24 engine for real-api-pricing: AA sync,
// adopted CSV generation, derived compute, task-time refresh, probes, i18n,
// subscription CRUD, native charts, publication, deploy and the check suite.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/aa"
	"github.com/FEI352/real-api-pricing/internal/adopted"
	"github.com/FEI352/real-api-pricing/internal/charts"
	"github.com/FEI352/real-api-pricing/internal/checks"
	"github.com/FEI352/real-api-pricing/internal/compute"
	"github.com/FEI352/real-api-pricing/internal/i18n"
	"github.com/FEI352/real-api-pricing/internal/labels"
	"github.com/FEI352/real-api-pricing/internal/pipeline"
	"github.com/FEI352/real-api-pricing/internal/probe"
	"github.com/FEI352/real-api-pricing/internal/project"
	"github.com/FEI352/real-api-pricing/internal/query"
	"github.com/FEI352/real-api-pricing/internal/report"
	"github.com/FEI352/real-api-pricing/internal/singularity"
	"github.com/FEI352/real-api-pricing/internal/subs"
	"github.com/FEI352/real-api-pricing/internal/tasktime"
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
  realplan sync-singularity [--date YYYY-MM-DD] [--skip-fetch] [--dry-run] [--deploy] [--force] [--no-charts] [--max-duration D] [--skip-deploy-if-unchanged]
  realplan fix-labels [--check]
  realplan build-adopted
  realplan compute
  realplan refresh-tasktime [--model ID] [--limit N] [--out PATH] [--no-latency] [--refresh-cache] [--show]
  realplan probe <model> [--aa-slug SLUG] [--openrouter-slug SLUG]
  realplan i18n-sync [--apply-json FILE]
  realplan add-sub --plan-id ID --plan-name NAME --price-usd N --model MODEL --monthly-yi N|--allowance-usd N --source-zh TEXT --note-zh TEXT [...] [--max-duration D]
  realplan upsert-models --file batch.json [--dry-run] [--no-deploy] [--no-charts] [--fast-checks] [--max-duration D]
  realplan clone-sub --anchor-model M --target-model M [--ratio 1.0] [--target-name NAME] [--price-file FILE]
  realplan plot
  realplan build-html
  realplan publish
  realplan update [--no-charts] [--fast-checks] [--max-duration D]
  realplan check
  realplan query <model> [--limit N]
  realplan diff
  realplan report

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
		if err != nil { fmt.Fprintln(os.Stderr, "realplan:", err); os.Exit(1) }
		root = abs
		os.Setenv("REALPLAN_ROOT", root)
	}
	resolveRoot := func() string {
		if root != "" { return root }
		r, err := project.FindRoot()
		if err != nil { fmt.Fprintln(os.Stderr, "realplan:", err); os.Exit(1) }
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
		sum, err := aa.RunSync(aa.SyncOptions{Root: resolveRoot(), Date: *date, SkipFetch: *skipFetch, DryRun: *dryRun, Deploy: *deploy, Force: *force, ModelsHTMLPath: *modelsHTML, AgentsHTMLPath: *agentsHTML})
		printJSON(sum, true)
		if err != nil || !sum.OK { os.Exit(1) }

	case "sync-singularity", "sync-eci":
		fs := flag.NewFlagSet("sync-singularity", flag.ExitOnError)
		date := fs.String("date", "", "sync date YYYY-MM-DD (default: today Asia/Singapore)")
		skipFetch := fs.Bool("skip-fetch", false, "reuse cached singularity raw archives")
		dryRun := fs.Bool("dry-run", false, "plan only; do not write data files")
		deploy := fs.Bool("deploy", false, "run full build + deploy + checks after syncing")
		force := fs.Bool("force", false, "overwrite existing snapshot/raw archives")
		noCharts := fs.Bool("no-charts", false, "skip chart plot/render/publish during deploy pipeline (implies fast checks)")
		maxDuration := fs.Duration("max-duration", 0, "total timeout for fetch and deploy pipeline (0 = no deadline)")
		skipUnchanged := fs.Bool("skip-deploy-if-unchanged", false, "skip deploy pipeline when snapshot content hash is unchanged")
		_ = fs.Parse(rest)
		sum, err := singularity.RunSync(singularity.Options{Root: resolveRoot(), Date: *date, SkipFetch: *skipFetch, DryRun: *dryRun, Deploy: *deploy, Force: *force, NoCharts: *noCharts, MaxDuration: *maxDuration, SkipDeployIfUnchanged: *skipUnchanged})
		printJSON(sum, true)
		if err != nil || !sum.OK {
			if err != nil { fmt.Fprintln(os.Stderr, "realplan sync-singularity:", err) }
			os.Exit(1)
		}

	case "fix-labels":
		fs := flag.NewFlagSet("fix-labels", flag.ExitOnError)
		checkOnly := fs.Bool("check", false, "verify rendered SVGs without writing config")
		_ = fs.Parse(rest)
		r := resolveRoot()
		var res labels.SolveResult
		var err error
		if *checkOnly { res, err = labels.Check(r) } else { res, err = labels.Fix(r, time.Now().Format("2006-01-02")) }
		printJSON(res, true)
		if err != nil || !res.OK {
			if err != nil { fmt.Fprintln(os.Stderr, "realplan fix-labels:", err) }
			os.Exit(1)
		}

	case "build-adopted":
		r := resolveRoot()
		n, err := adopted.WriteCSV(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan build-adopted:", err); os.Exit(1) }
		printJSON(map[string]any{"ok": true, "rows": n, "file": adopted.CSVRel}, true)

	case "compute":
		r := resolveRoot()
		res, err := compute.Run(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan compute:", err); os.Exit(1) }
		printJSON(res, true)
		if !res.OK { os.Exit(1) }

	case "refresh-tasktime":
		fs := flag.NewFlagSet("refresh-tasktime", flag.ExitOnError)
		model := fs.String("model", "", "refresh only matching project model id(s)")
		limit := fs.Int("limit", 0, "limit pairs (smoke test)")
		out := fs.String("out", "", "output path")
		noLatency := fs.Bool("no-latency", false, "disable latency term")
		noCache := fs.Bool("no-cache", false, "clear cache before fetching")
		refreshCache := fs.Bool("refresh-cache", false, "clear cache before fetching")
		show := fs.Bool("show", false, "print latest map")
		_ = fs.Parse(rest)
		r := resolveRoot()
		res, err := tasktime.Run(tasktime.Options{Root: r, Model: *model, Limit: *limit, Out: *out, NoLatency: *noLatency, NoCache: *noCache, RefreshCache: *refreshCache, Show: *show})
		if err != nil {
			if *show { fmt.Print("") }
			fmt.Fprintln(os.Stderr, "realplan refresh-tasktime:", err)
			os.Exit(1)
		}
		if !*show { printJSON(res, true) }

	case "probe":
		fs := flag.NewFlagSet("probe", flag.ExitOnError)
		aaSlug := fs.String("aa-slug", "", "optional AA slug/name filter")
		orSlug := fs.String("openrouter-slug", "", "optional OpenRouter slug")
		var positional []string
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--aa-slug" || a == "-aa-slug":
				if i+1 < len(rest) { *aaSlug = rest[i+1]; i++ }; continue
			case strings.HasPrefix(a, "--aa-slug="):
				*aaSlug = strings.TrimPrefix(a, "--aa-slug="); continue
			case a == "--openrouter-slug" || a == "-openrouter-slug":
				if i+1 < len(rest) { *orSlug = rest[i+1]; i++ }; continue
			case strings.HasPrefix(a, "--openrouter-slug="):
				*orSlug = strings.TrimPrefix(a, "--openrouter-slug="); continue
			}
			positional = append(positional, a)
		}
		if len(positional) == 0 { fmt.Fprintln(os.Stderr, "usage: realplan probe <model> [--aa-slug SLUG] [--openrouter-slug SLUG]"); os.Exit(2) }
		r := resolveRoot()
		res, err := probe.Run(r, positional[0], *orSlug, *aaSlug)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan probe:", err); os.Exit(1) }
		printJSON(res, true)

	case "i18n-sync":
		fs := flag.NewFlagSet("i18n-sync", flag.ExitOnError)
		applyPath := fs.String("apply-json", "", "JSON file with updates [{index|zh_prefix,en}]")
		applyInline := fs.String("updates", "", "inline JSON updates array")
		_ = fs.Parse(rest)
		r := resolveRoot()
		rawUpdate := *applyInline
		if *applyPath != "" {
			b, err := os.ReadFile(*applyPath)
			if err != nil { fmt.Fprintln(os.Stderr, "realplan i18n-sync:", err); os.Exit(1) }
			rawUpdate = string(b)
		}
		if strings.TrimSpace(rawUpdate) != "" {
			var updates []i18n.Update
			if err := json.Unmarshal([]byte(rawUpdate), &updates); err != nil {
				// allow {"updates":[...]} wrapper
				var wrap struct{ Updates []i18n.Update `json:"updates"` }
				if err2 := json.Unmarshal([]byte(rawUpdate), &wrap); err2 != nil {
					fmt.Fprintln(os.Stderr, "realplan i18n-sync: invalid updates JSON:", err); os.Exit(1)
				}
				updates = wrap.Updates
			}
			if err := i18n.ApplyUpdates(r, updates); err != nil { fmt.Fprintln(os.Stderr, "realplan i18n-sync:", err); os.Exit(1) }
		}
		var sum i18n.Summary
		var err error
		if strings.TrimSpace(rawUpdate) != "" { sum, err = i18n.Check(r) } else { sum, err = i18n.Sync(r) }
		if err != nil { fmt.Fprintln(os.Stderr, "realplan i18n-sync:", err); os.Exit(1) }
		printJSON(sum, true)
		if !sum.OK { os.Exit(1) }

	case "add-sub":
		fs := flag.NewFlagSet("add-sub", flag.ExitOnError)
		planID := fs.String("plan-id", "", "plan id")
		planName := fs.String("plan-name", "", "plan name")
		planNameEn := fs.String("plan-name-en", "", "English plan name")
		confidence := fs.String("confidence", "medium", "high|medium|low")
		fullTier := fs.Bool("full-tier", false, "full-tier only")
		inheritDate := fs.String("inherit-date", "", "plan_id,model date anchor")
		priceUSD := fs.Float64("price-usd", 0, "monthly USD price")
		model := fs.String("model", "", "served model id")
		monthlyYi := fs.Float64("monthly-yi", 0, "monthly quota (100M tokens)")
		allowanceUSD := fs.Float64("allowance-usd", 0, "monthly quota in USD")
		cachedPrice := fs.Float64("cached-price", 0.003, "cached input price $/MTok")
		inputPrice := fs.Float64("input-price", 0.15, "input price $/MTok")
		outputPrice := fs.Float64("output-price", 0.60, "output price $/MTok")
		channel := fs.String("channel", "", "channel name")
		sourceZh := fs.String("source-zh", "", "Chinese source note")
		sourceEn := fs.String("source-en", "", "English source note")
		noteZh := fs.String("note-zh", "", "Chinese decision note")
		noteEn := fs.String("note-en", "", "English decision note")
		noDeploy := fs.Bool("no-deploy", false, "only generate data, no deploy")
		maxDuration := fs.Duration("max-duration", 0, "total timeout for deploy pipeline (0 = no deadline)")
		_ = fs.Parse(rest)
		if *planID == "" || *planName == "" || *priceUSD == 0 || *model == "" || *sourceZh == "" || *noteZh == "" {
			fmt.Fprintln(os.Stderr, "realplan add-sub: missing required flags --plan-id --plan-name --price-usd --model --source-zh --note-zh")
			os.Exit(2)
		}
		opts := subs.AddOptions{Root: resolveRoot(), PlanID: *planID, PlanName: *planName, PlanNameEn: *planNameEn,
			Confidence: *confidence, FullTier: *fullTier, InheritDate: *inheritDate, PriceUSD: *priceUSD,
			Model: *model, CachedPrice: *cachedPrice, InputPrice: *inputPrice, OutputPrice: *outputPrice,
			Channel: *channel, SourceZh: *sourceZh, SourceEn: *sourceEn, NoteZh: *noteZh, NoteEn: *noteEn, NoDeploy: *noDeploy}
		if *monthlyYi != 0 { v := *monthlyYi; opts.MonthlyYi = &v }
		if *allowanceUSD != 0 { v := *allowanceUSD; opts.AllowanceUSD = &v }
		opts.Deploy = func() (any, error) { return pipeline.UpdateWithOptions(opts.Root, pipeline.Options{MaxDuration: *maxDuration}) }
		res, err := subs.Add(opts)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan add-sub:", err); os.Exit(1) }
		printJSON(res, false)

	case "upsert-models":
		fs := flag.NewFlagSet("upsert-models", flag.ExitOnError)
		filePath := fs.String("file", "", "JSON file containing an array of model/subscription items (required)")
		dryRun := fs.Bool("dry-run", false, "preflight and report planned changes only; write nothing and do not deploy")
		noDeploy := fs.Bool("no-deploy", false, "write canonical data once without running the deploy pipeline")
		noCharts := fs.Bool("no-charts", false, "skip chart stages during the single deploy pipeline (implies fast checks)")
		fastChecks := fs.Bool("fast-checks", false, "run only data/config checks during deploy")
		maxDuration := fs.Duration("max-duration", 0, "total timeout for deploy pipeline (0 = no deadline)")
		_ = fs.Parse(rest)
		if strings.TrimSpace(*filePath) == "" {
			fmt.Fprintln(os.Stderr, "realplan upsert-models: --file is required")
			os.Exit(2)
		}
		b, err := os.ReadFile(*filePath)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan upsert-models:", err); os.Exit(1) }
		var items []subs.BatchItem
		if err := json.Unmarshal(b, &items); err != nil {
			var wrap struct{ Items []subs.BatchItem `json:"items"` }
			if err2 := json.Unmarshal(b, &wrap); err2 != nil {
				fmt.Fprintln(os.Stderr, "realplan upsert-models: invalid JSON array:", err)
				os.Exit(1)
			}
			items = wrap.Items
		}
		if len(items) == 0 {
			fmt.Fprintln(os.Stderr, "realplan upsert-models: --file contains no items")
			os.Exit(2)
		}
		r := resolveRoot()
		opts := subs.BatchOptions{Root: r, Items: items, DryRun: *dryRun, NoDeploy: *noDeploy}
		opts.Deploy = func() (any, error) {
			return pipeline.UpdateWithOptions(r, pipeline.Options{NoCharts: *noCharts, FastChecks: *fastChecks, MaxDuration: *maxDuration})
		}
		res, err := subs.UpsertBatch(opts)
		if res != nil { printJSON(res, true) }
		if err != nil { fmt.Fprintln(os.Stderr, "realplan upsert-models:", err); os.Exit(1) }
		if ok, _ := res["ok"].(bool); !ok { os.Exit(1) }

	case "clone-sub", "clone-subscriptions":
		fs := flag.NewFlagSet("clone-sub", flag.ExitOnError)
		anchorModel := fs.String("anchor-model", "", "anchor model id")
		targetModel := fs.String("target-model", "", "target model id")
		targetName := fs.String("target-name", "", "target display name")
		anchorName := fs.String("anchor-name", "", "anchor display name")
		priceFile := fs.String("price-file", "", "new list price file name")
		ratio := fs.Float64("ratio", 1.0, "quota ratio")
		_ = fs.Parse(rest)
		if *anchorModel == "" || *targetModel == "" { fmt.Fprintln(os.Stderr, "realplan clone-sub: --anchor-model and --target-model required"); os.Exit(2) }
		res, err := subs.Clone(subs.CloneOptions{Root: resolveRoot(), AnchorModel: *anchorModel, TargetModel: *targetModel,
			TargetName: *targetName, AnchorName: *anchorName, PriceFile: *priceFile, Ratio: *ratio})
		if err != nil { fmt.Fprintln(os.Stderr, "realplan clone-sub:", err); os.Exit(1) }
		printJSON(res, true)

	case "plot":
		r := resolveRoot()
		res, err := charts.Plot(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan plot:", err); os.Exit(1) }
		printJSON(res, true)

	case "build-html":
		r := resolveRoot()
		n, err := charts.BuildHTML(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan build-html:", err); os.Exit(1) }
		printJSON(map[string]any{"ok": true, "bytes": n, "file": "_build/帕累托交互图.html"}, true)

	case "publish":
		r := resolveRoot()
		n, err := charts.PublishCharts(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan publish:", err); os.Exit(1) }
		printJSON(map[string]any{"ok": true, "files": n}, true)

	case "update":
		fs := flag.NewFlagSet("update", flag.ExitOnError)
		noCharts := fs.Bool("no-charts", false, "skip chart plot/render/publish stages (implies fast checks)")
		fastChecks := fs.Bool("fast-checks", false, "run only data/config checks (skip chart/HTML/deploy guards)")
		maxDuration := fs.Duration("max-duration", 0, "total pipeline timeout (0 = no deadline); aborts before deploy on expiry")
		_ = fs.Parse(rest)
		r := resolveRoot()
		res, err := pipeline.UpdateWithOptions(r, pipeline.Options{NoCharts: *noCharts, FastChecks: *fastChecks, MaxDuration: *maxDuration})
		if err != nil { fmt.Fprintln(os.Stderr, "realplan update:", err); printJSON(res, true); os.Exit(1) }
		printJSON(res, true)
		if ok, _ := res["ok"].(bool); !ok { os.Exit(1) }

	case "check":
		r := resolveRoot()
		sum, err := checks.Run(r)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan check:", err); os.Exit(1) }
		printJSON(sum, true)
		if !sum.OK { os.Exit(1) }

	case "query":
		var modell string
		limit := 0
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			if strings.HasPrefix(a, "--limit=") { limit, _ = strconv.Atoi(strings.TrimPrefix(a, "--limit=")); continue }
			if (a == "--limit" || a == "-limit") && i+1 < len(rest) { limit, _ = strconv.Atoi(rest[i+1]); i++; continue }
			if strings.HasPrefix(a, "-") { continue }
			if modell == "" { modell = a }
		}
		if modell == "" { fmt.Fprintln(os.Stderr, "usage: realplan query <model> [--limit N]"); os.Exit(2) }
		b, err := query.Run(resolveRoot(), modell, limit)
		if err != nil { fmt.Fprintln(os.Stderr, "realplan query:", err); os.Exit(1) }
		_, _ = os.Stdout.Write(append(b, '\n'))

	case "diff":
		d, _, err := report.DiffAgainstState(resolveRoot())
		if err != nil { fmt.Fprintln(os.Stderr, "realplan diff:", err); os.Exit(1) }
		printJSON(d, false)

	case "report":
		rep, err := report.Generate(resolveRoot())
		if err != nil { fmt.Fprintln(os.Stderr, "realplan report:", err); os.Exit(1) }
		printJSON(rep, true)

	default:
		usage()
		os.Exit(2)
	}
}
