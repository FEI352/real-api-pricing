package aa

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/check"
	"github.com/FEI352/real-api-pricing/internal/labels"
	"github.com/FEI352/real-api-pricing/internal/manifest"
	"github.com/FEI352/real-api-pricing/internal/project"
)

// SyncOptions controls realplan sync-aa.
type SyncOptions struct {
	Root           string
	Date           string
	SkipFetch      bool
	DryRun         bool
	Deploy         bool
	Force          bool
	ModelsHTMLPath string
	AgentsHTMLPath string
	ModelsURL      string
	AgentsURL      string
}

// RecoveryInfo is the compact recovery section of the sync summary.
type RecoveryInfo struct {
	Vanished  int    `json:"vanished"`
	Recovered int    `json:"recovered"`
	Dead      int    `json:"dead"`
	Failed    int    `json:"failed"`
	Skipped   string `json:"skipped,omitempty"`
}

// ManifestInfo is the compact manifest section of the sync summary.
type ManifestInfo struct {
	ScoreFiles     int      `json:"scoreFiles"`
	ListPriceFiles int      `json:"listPriceFiles"`
	Added          []string `json:"added,omitempty"`
	Changed        bool     `json:"changed"`
}

// LabelInfo is the compact label-fix section of the sync summary.
type LabelInfo struct {
	SVGs    int  `json:"svgs"`
	Labels  int  `json:"labels"`
	Before  int  `json:"before"`
	After   int  `json:"after"`
	Updated bool `json:"updated"`
}

// DeployInfo is the compact deploy section of the sync summary.
type DeployInfo struct {
	Ran    bool           `json:"ran"`
	OK     bool           `json:"ok"`
	Checks *check.Summary `json:"checks,omitempty"`
}

// SyncSummary is the single compact JSON object printed by sync-aa.
type SyncSummary struct {
	OK                   bool           `json:"ok"`
	Command              string         `json:"command"`
	DryRun               bool           `json:"dryRun"`
	Date                 string         `json:"date"`
	Prior                string         `json:"prior"`
	Snapshot             string         `json:"snapshot"`
	SnapshotExists       bool           `json:"snapshotExists,omitempty"`
	Written              bool           `json:"written"`
	Fetch                string         `json:"fetch"`
	PayloadSha           string         `json:"payloadSha256,omitempty"`
	Boards               BoardVersions  `json:"boards"`
	Counts               map[string]int `json:"counts"`
	Recovery             RecoveryInfo   `json:"recovery"`
	Manifest             ManifestInfo   `json:"manifest"`
	ConventionsUpdatedAt string         `json:"conventionsUpdatedAt"`
	OrTasktime           string         `json:"orTasktime"`
	Labels               LabelInfo      `json:"labels"`
	Deploy               DeployInfo     `json:"deploy"`
	Warnings             []string       `json:"warnings,omitempty"`
	Errors               []string       `json:"errors,omitempty"`
}

var priorSnapRe = regexp.MustCompile(`^scores-aa-round([0-9]+)-([0-9]{4}-[0-9]{2}-[0-9]{2})\.json$`)

type priorInfo struct {
	Name  string
	Round int
	Date  string
	Path  string
}

func findLatestPrior(root string) (*priorInfo, error) {
	dir := filepath.Join(root, "data", "research")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var best *priorInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := priorSnapRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		round := 0
		_, _ = fmt.Sscanf(m[1], "%d", &round)
		cand := &priorInfo{Name: e.Name(), Round: round, Date: m[2], Path: filepath.Join(dir, e.Name())}
		if best == nil || cand.Date > best.Date || (cand.Date == best.Date && cand.Round > best.Round) {
			best = cand
		}
	}
	if best == nil {
		return nil, errors.New("no scores-aa-round<N>-<YYYY-MM-DD>.json snapshot found in data/research")
	}
	return best, nil
}

func readCacheOrFetch(path, url string, skipFetch bool) ([]byte, string, error) {
	if skipFetch && project.Exists(path) {
		b, err := os.ReadFile(path)
		if err == nil && len(b) > 0 {
			return b, "cache", nil
		}
	}
	body, status, err := HTTPSGet(url, 90*time.Second, 3)
	if err != nil {
		return nil, "network", err
	}
	if status != 200 || len(body) == 0 {
		return nil, "network", fmt.Errorf("GET %s returned HTTP %d (%d bytes)", url, status, len(body))
	}
	if path != "" {
		_ = project.WriteAtomic(path, body, 0o644)
	}
	return body, "network", nil
}

var conventionsUpdatedAtRe = regexp.MustCompile(`("updatedAt"\s*:\s*")([^"]*)(")`)

func updateConventionsUpdatedAt(path, date string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	loc := conventionsUpdatedAtRe.FindSubmatchIndex(raw)
	if loc == nil {
		return "", false, errors.New("data/conventions.json has no updatedAt field")
	}
	old := string(raw[loc[4]:loc[5]])
	if old == date {
		return old, false, nil
	}
	out := make([]byte, 0, len(raw)-len(old)+len(date))
	out = append(out, raw[:loc[4]]...)
	out = append(out, []byte(date)...)
	out = append(out, raw[loc[5]:]...)
	var probe map[string]any
	if err := json.Unmarshal(out, &probe); err != nil {
		return "", false, fmt.Errorf("updated conventions.json would be invalid JSON: %w", err)
	}
	if err := project.WriteAtomic(path, out, 0o644); err != nil {
		return "", false, err
	}
	return date, true, nil
}

func runStep(root, py string, args ...string) (string, error) {
	return project.Run(root, py, args...)
}

// RunSync implements the full realplan sync-aa pipeline.
func RunSync(opts SyncOptions) (SyncSummary, error) {
	root := opts.Root
	if root == "" {
		var err error
		root, err = project.FindRoot()
		if err != nil {
			return SyncSummary{OK: false, Command: "sync-aa", Errors: []string{err.Error()}}, err
		}
	}
	date := opts.Date
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return SyncSummary{OK: false, Command: "sync-aa", Date: date, Errors: []string{"invalid --date, expected YYYY-MM-DD"}}, err
	}
	modelsURL := opts.ModelsURL
	if modelsURL == "" {
		modelsURL = ModelsURL
	}
	agentsURL := opts.AgentsURL
	if agentsURL == "" {
		agentsURL = AgentsURL
	}
	modelsPath := opts.ModelsHTMLPath
	if modelsPath == "" {
		modelsPath = "/tmp/aa_models.html"
	}
	agentsPath := opts.AgentsHTMLPath
	if agentsPath == "" {
		agentsPath = "/tmp/aa_agents.html"
	}

	summary := SyncSummary{
		OK: true, Command: "sync-aa", DryRun: opts.DryRun, Date: date,
		Fetch: "cache", OrTasktime: "skipped", ConventionsUpdatedAt: date,
	}
	priorInfo, err := findLatestPrior(root)
	if err != nil {
		summary.OK = false
		summary.Errors = []string{err.Error()}
		return summary, err
	}
	summary.Prior = priorInfo.Name
	outName := fmt.Sprintf("scores-aa-round%d-%s.json", priorInfo.Round, date)
	summary.Snapshot = outName
	outPath := filepath.Join(root, "data", "research", outName)
	summary.SnapshotExists = project.Exists(outPath)
	if !opts.DryRun && summary.SnapshotExists && !opts.Force {
		err := fmt.Errorf("%s already exists; use --force to overwrite or pick a new --date", outName)
		summary.OK = false
		summary.Errors = []string{err.Error()}
		return summary, err
	}

	modelsHTML, fetchMode, err := readCacheOrFetch(modelsPath, modelsURL, opts.SkipFetch)
	if err != nil {
		summary.OK = false
		summary.Errors = []string{"models fetch: " + err.Error()}
		return summary, err
	}
	summary.Fetch = fetchMode
	agentsHTML, agentsMode, err := readCacheOrFetch(agentsPath, agentsURL, opts.SkipFetch)
	if err != nil {
		summary.OK = false
		summary.Errors = []string{"agents fetch: " + err.Error()}
		return summary, err
	}
	if agentsMode == "network" {
		summary.Fetch = "network"
	}
	if !strings.Contains(string(modelsHTML), "intelligenceIndex") {
		err := errors.New("models HTML missing intelligenceIndex marker")
		summary.OK = false
		summary.Errors = []string{err.Error()}
		return summary, err
	}
	if !strings.Contains(string(agentsHTML), "displayLabel") || !strings.Contains(string(agentsHTML), "indexScore") {
		err := errors.New("coding-agents HTML missing displayLabel/indexScore markers")
		summary.OK = false
		summary.Errors = []string{err.Error()}
		return summary, err
	}

	prior, err := LoadSnapshot(priorInfo.Path)
	if err != nil {
		summary.OK = false
		summary.Errors = []string{"load prior: " + err.Error()}
		return summary, err
	}
	slugMap, err := LoadSlugMap(filepath.Join(root, "config", "aa-slug-map.json"))
	if err != nil {
		summary.OK = false
		summary.Errors = []string{"load slug map: " + err.Error()}
		return summary, err
	}
	buildRes, err := BuildSnapshot(BuildOptions{
		Date: date, Round: priorInfo.Round, ModelsHTML: modelsHTML, AgentsHTML: agentsHTML,
		ModelsURL: modelsURL, AgentsURL: agentsURL, PriorFile: priorInfo.Name,
		Prior: prior, SlugMap: slugMap,
	})
	if err != nil {
		summary.OK = false
		summary.Errors = []string{"build snapshot: " + err.Error()}
		return summary, err
	}
	snap := buildRes.Snapshot
	summary.PayloadSha = buildRes.PayloadSha
	summary.Boards = buildRes.Versions
	counts := map[string]int{}
	for k, v := range buildRes.Counts {
		counts[k] = v
	}

	recRes, recErr := RecoverDeprecated(snap, prior, opts.DryRun)
	summary.Recovery = RecoveryInfo{
		Vanished: len(recRes.Vanished), Recovered: len(recRes.Recovered),
		Dead: len(recRes.Dead), Failed: len(recRes.Failed), Skipped: recRes.Skipped,
	}
	counts["vanished"] = len(recRes.Vanished)
	counts["recovered"] = recRes.Added
	counts["scores"] = len(snap.Scores)
	summary.Counts = counts
	if recErr != nil {
		summary.OK = false
		summary.Errors = append(summary.Errors, recErr.Error())
		if opts.DryRun {
			_ = recErr
		}
	}

	if !opts.DryRun {
		if summary.OK {
			b, err := snap.Marshal()
			if err != nil {
				summary.OK = false
				summary.Errors = append(summary.Errors, "marshal snapshot: "+err.Error())
			} else if err := project.WriteAtomic(outPath, b, 0o644); err != nil {
				summary.OK = false
				summary.Errors = append(summary.Errors, "write snapshot: "+err.Error())
			} else {
				summary.Written = true
			}
		}
		if _, _, err := updateConventionsUpdatedAt(filepath.Join(root, "data", "conventions.json"), date); err != nil {
			summary.Warnings = append(summary.Warnings, "conventions updatedAt: "+err.Error())
		}
	}

	// Manifest reconciliation (in-memory for dry-run, persisted otherwise).
	// Use the effective output name for manifest planning only when it is not a
	// same-day existing snapshot.
	mPath := manifest.FilePath(root)
	m, mErr := manifest.Load(mPath)
	if mErr != nil && !os.IsNotExist(mErr) {
		summary.OK = false
		summary.Errors = append(summary.Errors, "load manifest: "+mErr.Error())
	} else if m != nil {
		changed := false
		var added []string
		if outName != priorInfo.Name {
			if m.RegisterScoreSnapshot(outName, priorInfo.Name) {
				changed = true
				added = append(added, outName)
			}
		}
		if lpAdded, err := m.DiscoverListPriceFiles(filepath.Join(root, "data", "research")); err == nil && len(lpAdded) > 0 {
			changed = true
			added = append(added, lpAdded...)
		}
		if sfAdded, err := m.DiscoverScoreFiles(filepath.Join(root, "data", "research")); err == nil && len(sfAdded) > 0 {
			changed = true
			added = append(added, sfAdded...)
		}
		if changed {
			m.UpdatedAt = date
		}
		if changed && !opts.DryRun {
			if err := m.Save(mPath); err != nil {
				summary.OK = false
				summary.Errors = append(summary.Errors, "save manifest: "+err.Error())
			}
		}
		sort.Strings(added)
		summary.Manifest = ManifestInfo{
			ScoreFiles: len(m.ScoreFiles), ListPriceFiles: len(m.ListPriceFiles),
			Added: added, Changed: changed,
		}
	}

	// Refresh or-tasktime via the existing Python implementation (skipped in dry-run).
	if !opts.DryRun {
		py := project.Python(root)
		outArg := filepath.ToSlash(filepath.Join("data", "research", "or-tasktime-"+date+".json"))
		out, err := runStep(root, py, "scripts/or_tasktime.py", "--out", outArg)
		if err != nil {
			summary.Warnings = append(summary.Warnings, "or_tasktime failed: "+truncate(strings.TrimSpace(out), 120))
			summary.OrTasktime = "failed"
		} else {
			summary.OrTasktime = "updated"
		}
	} else {
		summary.OrTasktime = "skipped-dry-run"
	}

	// Label offsets: dry-run only checks; real runs solve and persist config.
	if opts.DryRun {
		lr, err := labels.Check(root)
		if err != nil {
			summary.Warnings = append(summary.Warnings, "labels check: "+err.Error())
		} else {
			summary.Labels = LabelInfo{SVGs: lr.SVGs, Labels: lr.Labels, Before: lr.Before, After: lr.After}
		}
	} else {
		lr, err := labels.Fix(root, date)
		if err != nil {
			summary.Warnings = append(summary.Warnings, "fix-labels: "+err.Error())
		} else {
			summary.Labels = LabelInfo{SVGs: lr.SVGs, Labels: lr.Labels, Before: lr.Before, After: lr.After, Updated: lr.Updated}
		}
	}

	if opts.Deploy && !opts.DryRun && summary.OK {
		dInfo, dErr := deployAndCheck(root, pyOf(root))
		summary.Deploy = dInfo
		if dErr != nil {
			summary.OK = false
			summary.Errors = append(summary.Errors, dErr.Error())
		}
	}

	if len(summary.Errors) > 0 {
		summary.OK = false
	}
	return summary, nil
}

func pyOf(root string) string { return project.Python(root) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// deployAndCheck re-renders charts so fix-labels sees the new frontier, then
// runs the full update/deploy and the complete check chain.
func deployAndCheck(root, py string) (DeployInfo, error) {
	info := DeployInfo{Ran: true}
	steps := [][]string{
		{"scripts/build_adopted.py"},
		{"scripts/compute.py"},
		{"scripts/plot_svg.py"},
		{"scripts/publish_charts.py"},
	}
	for _, args := range steps {
		if out, err := project.Run(root, py, args...); err != nil {
			info.OK = false
			return info, fmt.Errorf("%s failed: %s", strings.Join(args, " "), truncate(strings.TrimSpace(out), 200))
		}
	}
	if _, err := labels.Fix(root, time.Now().Format("2006-01-02")); err != nil {
		info.OK = false
		return info, fmt.Errorf("fix-labels after render failed: %w", err)
	}
	if out, err := project.Run(root, py, "scripts/cli.py", "update"); err != nil {
		info.OK = false
		return info, fmt.Errorf("cli update failed: %s", truncate(strings.TrimSpace(out), 240))
	}
	chk, err := check.Run(root)
	if err != nil {
		info.OK = false
		return info, fmt.Errorf("check failed to run: %w", err)
	}
	info.Checks = &chk
	info.OK = chk.OK
	if !chk.OK {
		return info, fmt.Errorf("checks failed: %d FAIL", chk.FailCount)
	}
	return info, nil
}
