// Package singularity implements `realplan sync-singularity` (alias sync-eci).
package singularity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/FEI352/real-api-pricing/internal/checks"
	"github.com/FEI352/real-api-pricing/internal/pipeline"
	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	DataURL     = "https://singularityindex.xyz/data/index.json"
	RankingsURL = "https://singularityindex.xyz/api/v1/rankings.json"
	EffortsURL  = "https://singularityindex.xyz/data/efforts.json"
	SourceURL   = "https://singularityindex.xyz/#models"
	SlugMapRel  = "config/singularity-slug-map.json"
)

// Canonical reasoning-effort tiers published by singularityindex.xyz
// (data/efforts.json profiles; labels mirror the site's effortLabel map in
// pareto.js). "standard" is NOT an effort tier: it is the site's
// unspecified-effort "Reported SI" row from data/index.json, used only as a
// fallback when a model has no explicit effort profile.
var effortOrder = map[string]int{
	"none": 0, "minimal": 1, "low": 2, "medium": 3,
	"high": 4, "xhigh": 5, "max": 6, "persistent": 7,
}

var effortLabels = map[string]string{
	"none": "No reasoning", "minimal": "Minimal", "low": "Low",
	"medium": "Medium", "high": "High", "xhigh": "Extra high",
	"max": "Max", "persistent": "Persistent", "standard": "Reported SI",
}

var effortCanonicalOrder = []string{
	"none", "minimal", "low", "medium", "high", "xhigh", "max", "persistent",
}

type Options struct {
	Root        string
	Date        string
	SkipFetch   bool
	DryRun      bool
	Deploy      bool
	Force       bool
	DataURL     string
	RankingsURL string
	EffortsURL  string
	NoCharts    bool
	MaxDuration time.Duration
	SkipDeployIfUnchanged bool
}

// updatePipeline is overridable in tests to observe forwarded pipeline options.
var updatePipeline = func(root string, opts pipeline.Options) (map[string]any, error) {
	return pipeline.UpdateWithOptions(root, opts)
}

type indexModel struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Lab    string   `json:"lab"`
	Date   string   `json:"date"`
	N      *int     `json:"n"`
	SI     *float64 `json:"si"`
	SiLo   *float64 `json:"siLo"`
	SiHi   *float64 `json:"siHi"`
	Ranked bool     `json:"ranked"`
}

type indexDoc struct {
	Date      string       `json:"date"`
	Total     int          `json:"total"`
	SiOffset  float64      `json:"siOffset"`
	SiOffsetN int          `json:"siOffsetN"`
	Models    []indexModel `json:"models"`
}

type effortProfile struct {
	SI       *float64           `json:"si"`
	AECI     *float64           `json:"aeci"`
	Best     bool               `json:"best"`
	Delta    *float64           `json:"delta"`
	Basis    string             `json:"basis"`
	Observed []string           `json:"observed"`
	Values   map[string]float64 `json:"values"`
}

type effortModelInfo struct {
	Profiles map[string]effortProfile `json:"profiles"`
}

type effortsDoc struct {
	Date   string                     `json:"date"`
	Models map[string]effortModelInfo `json:"models"`
}

// sortedEffortTiers splits profile tiers into recognised tiers sorted by
// canonical rank (ascending) and unknown tiers sorted alphabetically.
// Unknown tiers are never guessed at: they are recorded for audit but are
// not eligible as the highest tier.
func sortedEffortTiers(profiles map[string]effortProfile) (known, unknown []string) {
	known = []string{}
	unknown = []string{}
	for tier := range profiles {
		if _, ok := effortOrder[tier]; ok {
			known = append(known, tier)
		} else {
			unknown = append(unknown, tier)
		}
	}
	sort.Slice(known, func(i, j int) bool { return effortOrder[known[i]] < effortOrder[known[j]] })
	sort.Strings(unknown)
	return known, unknown
}

// pickHighestEffort returns the highest canonical reasoning-effort tier
// present with a numeric SI. Selection is by tier rank, never by SI value:
// a sparse higher tier can score slightly below the upstream best=true
// tier, and that is the documented default-highest-effort rule.
func pickHighestEffort(profiles map[string]effortProfile) (string, effortProfile, bool) {
	known, _ := sortedEffortTiers(profiles)
	for i := len(known) - 1; i >= 0; i-- {
		if p := profiles[known[i]]; p.SI != nil {
			return known[i], p, true
		}
	}
	return "", effortProfile{}, false
}

// bestEffortTier returns the tier the upstream marks best=true (the
// strongest fitted effort, which receives the ECI anchor). Highest rank
// wins if several tiers were ever flagged.
func bestEffortTier(profiles map[string]effortProfile) (string, bool) {
	known, _ := sortedEffortTiers(profiles)
	best := ""
	for _, tier := range known {
		if profiles[tier].Best {
			best = tier
		}
	}
	return best, best != ""
}

type rankingsDoc struct {
	Date  string `json:"date"`
	Total int    `json:"total"`
	Items []struct {
		ID   string `json:"id"`
		Rank int    `json:"rank"`
	} `json:"items"`
}

type slugMapDoc struct {
	ModelMap map[string]string `json:"modelMap"`
}

type CatalogMappingWarning struct {
	OfficialID   string  `json:"officialId"`
	ProjectModel string  `json:"projectModel"`
	OfficialName string  `json:"officialName,omitempty"`
	Rank         int     `json:"rank,omitempty"`
	SI           float64 `json:"si,omitempty"`
}

func normalizeModelIdentity(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "aa-")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// loadActiveCatalogModels returns the project model ids that are currently
// represented by derived points (or, when points are unavailable, by the
// subscription catalog), excluding deprecated models. Used only for the
// mapping warning check; it never changes the synced score set.
func loadActiveCatalogModels(root string) map[string]bool {
	out := map[string]bool{}
	var points struct {
		Points []struct {
			Model string `json:"model"`
		} `json:"points"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "derived", "points.json")); err == nil {
		if json.Unmarshal(b, &points) == nil {
			for _, p := range points.Points {
				if p.Model != "" {
					out[p.Model] = true
				}
			}
		}
	}
	if len(out) == 0 {
		var subs struct {
			Rows []struct {
				ServedModel string `json:"served_model"`
				Model       string `json:"model"`
			} `json:"rows"`
		}
		for _, rel := range []string{"data/subscriptions.json", "data/extra_subscriptions.json"} {
			b, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				continue
			}
			if json.Unmarshal(b, &subs) != nil {
				continue
			}
			for _, r := range subs.Rows {
				if r.ServedModel != "" {
					out[r.ServedModel] = true
				} else if r.Model != "" {
					out[r.Model] = true
				}
			}
		}
	}
	var dep struct {
		Models map[string]string `json:"models"`
	}
	if b, err := os.ReadFile(filepath.Join(root, "config", "deprecated-models.json")); err == nil {
		if json.Unmarshal(b, &dep) == nil {
			for m := range dep.Models {
				delete(out, m)
			}
		}
	}
	return out
}

// catalogMappingWarnings lists ranked official SI models whose normalized id
// matches an active project catalog model but which are absent from the slug
// map. Without this check those models silently miss the Singularity Index
// board while sync-singularity still reports ok:true.
func catalogMappingWarnings(models []indexModel, modelMap map[string]string, active map[string]bool, rankByID map[string]int) []CatalogMappingWarning {
	byNorm := map[string]string{}
	for m := range active {
		if n := normalizeModelIdentity(m); n != "" {
			byNorm[n] = m
		}
	}
	var warnings []CatalogMappingWarning
	for _, m := range models {
		if m.SI == nil || !m.Ranked {
			continue
		}
		if proj := modelMap[m.ID]; proj != "" {
			continue
		}
		if proj, ok := byNorm[normalizeModelIdentity(m.ID)]; ok {
			warnings = append(warnings, CatalogMappingWarning{
				OfficialID: m.ID, ProjectModel: proj, OfficialName: m.Name,
				Rank: rankByID[m.ID], SI: *m.SI,
			})
		}
	}
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i].Rank != warnings[j].Rank {
			return warnings[i].Rank < warnings[j].Rank
		}
		return warnings[i].OfficialID < warnings[j].OfficialID
	})
	return warnings
}

type aaScore struct {
	BoardID      string         `json:"boardId"`
	Model        string         `json:"model"`
	VariantLabel string         `json:"variantLabel"`
	Score        float64        `json:"score"`
	Secondary    map[string]any `json:"secondary"`
}

type aaArchive struct {
	Scores     []aaScore `json:"scores"`
	RawRecords struct {
		AAIntelligence []map[string]any `json:"aa_intelligence_index"`
	} `json:"rawRecords"`
}

type scoreRecord struct {
	BoardID      string         `json:"boardId"`
	Model        string         `json:"model"`
	VariantLabel string         `json:"variantLabel"`
	Score        float64        `json:"score"`
	Secondary    map[string]any `json:"secondary"`
	Source       string         `json:"source"`
	CheckedAt    string         `json:"checkedAt"`
}

type snapshotDoc struct {
	CollectedAt string                      `json:"collectedAt"`
	Extraction  map[string]any              `json:"extraction"`
	Boards      []map[string]any            `json:"boards"`
	Scores      []scoreRecord               `json:"scores"`
	RawRecords  map[string][]map[string]any `json:"rawRecords"`
}

type deployInfo struct {
	Ran    bool            `json:"ran"`
	OK     bool            `json:"ok"`
	Checks *checks.Summary `json:"checks,omitempty"`
	Stages any             `json:"stages,omitempty"`
	Reason string          `json:"reason,omitempty"`
}

type Summary struct {
	OK                     bool                    `json:"ok"`
	Command                string                  `json:"command"`
	DryRun                 bool                    `json:"dryRun"`
	SyncDate               string                  `json:"syncDate"`
	SnapshotDate           string                  `json:"snapshotDate"`
	SnapshotFile           string                  `json:"snapshotFile"`
	Written                bool                    `json:"written"`
	RankedOfficial         int                     `json:"rankedOfficial"`
	MatchedProject         int                     `json:"matchedProjectModels"`
	UnmappedOfficial       int                     `json:"unmappedOfficialModels"`
	CostSpeedReused        int                     `json:"costSpeedReused"`
	WithExplicitEffort     int                     `json:"withExplicitEffort"`
	StandardFallback       int                     `json:"standardFallback"`
	EffortTierCounts       map[string]int          `json:"effortTierCounts,omitempty"`
	ManifestChanged        bool                    `json:"manifestChanged"`
	ConventionsBumped      bool                    `json:"conventionsBumped"`
	CatalogMappingWarnings []CatalogMappingWarning `json:"catalogMappingWarnings,omitempty"`
	ContentHash            string                  `json:"contentHash,omitempty"`
	Deploy                 *deployInfo             `json:"deploy,omitempty"`
}

func todaySG() string {
	loc, err := time.LoadLocation("Asia/Singapore")
	if err != nil {
		loc = time.FixedZone("SGT", 8*3600)
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func httpGetCtx(ctx context.Context, url string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client := &http.Client{Timeout: 45 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; realplan-sync-singularity/1.0)")
	req.Header.Set("Accept", "application/json,*/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func httpGet(url string) ([]byte, error) {
	return httpGetCtx(context.Background(), url)
}

// snapshotContentHash hashes snapshot content excluding volatile collection and
// per-row check timestamps so identical data yields an identical hash.
func snapshotContentHash(snap snapshotDoc) string {
	cp := snap
	cp.CollectedAt = ""
	cp.Scores = append([]scoreRecord(nil), snap.Scores...)
	for i := range cp.Scores {
		cp.Scores[i].CheckedAt = ""
	}
	b, _ := json.Marshal(cp)
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum)
}

func latestGlob(dir, pattern string, excludes ...string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return "", err
	}
	var keep []string
	for _, m := range matches {
		excluded := false
		for _, ex := range excludes {
			if ex != "" && strings.Contains(filepath.Base(m), ex) {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		keep = append(keep, m)
	}
	if len(keep) == 0 {
		return "", fmt.Errorf("no %s in %s", pattern, dir)
	}
	sort.Strings(keep)
	return keep[len(keep)-1], nil
}

func round4(x float64) float64 {
	if x >= 0 {
		return float64(int64(x*10000+0.5)) / 10000
	}
	return float64(int64(x*10000-0.5)) / 10000
}

func RunSync(opts Options) (Summary, error) {
	root := opts.Root
	summary := Summary{Command: "sync-singularity", DryRun: opts.DryRun}
	if root == "" {
		return summary, fmt.Errorf("root required")
	}
	ctx := context.Background()
	cancel := func() {}
	if opts.MaxDuration > 0 {
		ctx, cancel = context.WithTimeout(ctx, opts.MaxDuration)
	}
	defer cancel()
	syncDate := opts.Date
	if syncDate == "" {
		syncDate = todaySG()
	}
	dataURL, rankingsURL, effortsURL := opts.DataURL, opts.RankingsURL, opts.EffortsURL
	if dataURL == "" {
		dataURL = DataURL
	}
	if rankingsURL == "" {
		rankingsURL = RankingsURL
	}
	if effortsURL == "" {
		effortsURL = EffortsURL
	}
	research := filepath.Join(root, "data", "research")
	var rawIndex, rawRank, rawEfforts []byte
	var err error
	if opts.SkipFetch {
		idxPath, e1 := latestGlob(research, "singularity-index-*.json", "rankings", "efforts")
		rankPath, e2 := latestGlob(research, "singularity-index-rankings-*.json")
		effPath, e3 := latestGlob(research, "singularity-index-efforts-*.json")
		if e1 != nil || e2 != nil || e3 != nil {
			return summary, fmt.Errorf("skip-fetch: %v / %v / %v", e1, e2, e3)
		}
		rawIndex, err = os.ReadFile(idxPath)
		if err != nil {
			return summary, err
		}
		rawRank, err = os.ReadFile(rankPath)
		if err != nil {
			return summary, err
		}
		rawEfforts, err = os.ReadFile(effPath)
		if err != nil {
			return summary, err
		}
	} else {
		rawIndex, err = httpGetCtx(ctx, dataURL)
		if err != nil {
			return summary, err
		}
		rawRank, err = httpGetCtx(ctx, rankingsURL)
		if err != nil {
			return summary, err
		}
		rawEfforts, err = httpGetCtx(ctx, effortsURL)
		if err != nil {
			return summary, err
		}
	}
	var idx indexDoc
	if err := json.Unmarshal(rawIndex, &idx); err != nil {
		return summary, fmt.Errorf("parse index: %w", err)
	}
	if idx.Date == "" {
		return summary, fmt.Errorf("index date missing")
	}
	var eff effortsDoc
	if err := json.Unmarshal(rawEfforts, &eff); err != nil {
		return summary, fmt.Errorf("parse efforts: %w", err)
	}
	if eff.Date == "" {
		return summary, fmt.Errorf("efforts date missing")
	}
	if eff.Date != idx.Date {
		return summary, fmt.Errorf("efforts snapshot date %s != index date %s; refusing to mix snapshots", eff.Date, idx.Date)
	}
	if eff.Models == nil {
		eff.Models = map[string]effortModelInfo{}
	}
	var rk rankingsDoc
	_ = json.Unmarshal(rawRank, &rk)
	rankByID := map[string]int{}
	for _, it := range rk.Items {
		if it.ID != "" {
			rankByID[it.ID] = it.Rank
		}
	}
	var slugDoc slugMapDoc
	if b, err := os.ReadFile(filepath.Join(root, SlugMapRel)); err != nil {
		return summary, err
	} else if err := json.Unmarshal(b, &slugDoc); err != nil {
		return summary, err
	}
	if slugDoc.ModelMap == nil {
		slugDoc.ModelMap = map[string]string{}
	}
	catalogWarnings := catalogMappingWarnings(idx.Models, slugDoc.ModelMap, loadActiveCatalogModels(root), rankByID)
	type matched struct {
		project string
		model   indexModel
	}
	var mlist []matched
	seenProject := map[string]bool{}
	officialRanked, unmappedOfficial := 0, 0
	for _, m := range idx.Models {
		if m.SI == nil || !m.Ranked {
			continue
		}
		officialRanked++
		proj, ok := slugDoc.ModelMap[m.ID]
		if !ok || proj == "" {
			unmappedOfficial++
			continue
		}
		if seenProject[proj] {
			continue
		}
		seenProject[proj] = true
		mlist = append(mlist, matched{project: proj, model: m})
	}
	sort.Slice(mlist, func(i, j int) bool { return mlist[i].project < mlist[j].project })

	var man map[string]json.RawMessage
	manBytes, err := os.ReadFile(filepath.Join(research, "manifest.json"))
	if err != nil {
		return summary, err
	}
	if err := json.Unmarshal(manBytes, &man); err != nil {
		return summary, err
	}
	var scoreFiles []string
	if raw, ok := man["scoreFiles"]; ok {
		_ = json.Unmarshal(raw, &scoreFiles)
	}
	type aaPick struct {
		archive string
		rec     aaScore
		raw     map[string]any
	}
	aaPicks := map[string]aaPick{}
	wanted := map[string]bool{}
	for _, x := range mlist {
		wanted[x.project] = true
	}
	for i := len(scoreFiles) - 1; i >= 0; i-- {
		f := scoreFiles[i]
		b, err := os.ReadFile(filepath.Join(research, f))
		if err != nil {
			continue
		}
		var ar aaArchive
		if err := json.Unmarshal(b, &ar); err != nil {
			continue
		}
		if len(ar.RawRecords.AAIntelligence) == 0 {
			continue
		}
		rawBySlug := map[string]map[string]any{}
		for _, r := range ar.RawRecords.AAIntelligence {
			if s, _ := r["slug"].(string); s != "" {
				rawBySlug[s] = r
			}
		}
		byModel := map[string][]aaScore{}
		for _, s := range ar.Scores {
			if s.BoardID == "aa_intelligence_index" && wanted[s.Model] {
				byModel[s.Model] = append(byModel[s.Model], s)
			}
		}
		for model, arr := range byModel {
			if _, ok := aaPicks[model]; ok {
				continue
			}
			sort.SliceStable(arr, func(a, b int) bool { return arr[a].Score > arr[b].Score })
			rec := arr[0]
			slug, _ := rec.Secondary["slug"].(string)
			raw := rawBySlug[slug]
			if raw == nil {
				continue
			}
			aaPicks[model] = aaPick{archive: f, rec: rec, raw: raw}
		}
	}
	scores := make([]scoreRecord, 0, len(mlist))
	rawRowsBySlug := map[string]map[string]any{}
	withCost := 0
	withEffort, standardFallback := 0, 0
	tierCounts := map[string]int{}
	for _, x := range mlist {
		m := x.model
		sec := map[string]any{
			"officialId": m.ID, "officialName": m.Name, "lab": m.Lab,
			"releaseDate": m.Date, "ranked": true,
		}
		if m.N != nil {
			sec["results"] = *m.N
		}
		if r, ok := rankByID[m.ID]; ok {
			sec["rank"] = r
		} else {
			sec["rank"] = nil
		}
		// Reported SI (index.json, unspecified effort) is always retained
		// for audit, whatever tier ends up as the published score.
		sec["reportedSI"] = *m.SI
		if m.SiLo != nil {
			sec["reportedSiLo"] = *m.SiLo
		}
		if m.SiHi != nil {
			sec["reportedSiHi"] = *m.SiHi
		}
		score := *m.SI
		variantLabel := m.Name
		info, hasInfo := eff.Models[m.ID]
		var profiles map[string]effortProfile
		if hasInfo {
			profiles = info.Profiles
		}
		knownTiers, unknownTiers := sortedEffortTiers(profiles)
		if len(unknownTiers) > 0 {
			sec["unknownReasoningEfforts"] = unknownTiers
		}
		sec["availableReasoningEfforts"] = knownTiers
		if tier, prof, ok := pickHighestEffort(profiles); ok {
			score = *prof.SI
			variantLabel = fmt.Sprintf("%s (%s)", m.Name, effortLabels[tier])
			sec["reasoningEffort"] = tier
			sec["reasoningEffortLabel"] = effortLabels[tier]
			sec["effortsSource"] = effortsURL
			if prof.Basis != "" {
				sec["reasoningEffortBasis"] = prof.Basis
			}
			sec["reasoningEffortBest"] = prof.Best
			if prof.Delta != nil {
				sec["reasoningEffortDeltaVsBest"] = *prof.Delta
			}
			if bt, bok := bestEffortTier(profiles); bok {
				sec["bestReasoningEffort"] = bt
			}
			if prof.AECI != nil {
				sec["effortAeciEstimate"] = *prof.AECI
			}
			sec["effortObservedCount"] = len(prof.Observed)
			sec["effortValueCount"] = len(prof.Values)
			sec["effortEstimated"] = len(prof.Observed) < len(prof.Values)
			// The highest-effort profile publishes no bootstrap CI; the
			// reported-SI interval above must not be presented as the
			// interval of this different score, so siLo/siHi/ciMinus/
			// ciPlus stay unset for explicit-effort rows.
			sec["ciBasis"] = "not published for the highest-effort profile; reportedSiLo/reportedSiHi describe the standard (Reported SI) row only"
			withEffort++
			tierCounts[tier]++
		} else {
			sec["reasoningEffort"] = "standard"
			sec["reasoningEffortLabel"] = effortLabels["standard"]
			if m.SiLo != nil {
				sec["siLo"] = *m.SiLo
				sec["ciMinus"] = round4(*m.SI - *m.SiLo)
			}
			if m.SiHi != nil {
				sec["siHi"] = *m.SiHi
				sec["ciPlus"] = round4(*m.SiHi - *m.SI)
			}
			standardFallback++
		}
		if p, ok := aaPicks[x.project]; ok {
			if s, _ := p.rec.Secondary["slug"].(string); s != "" {
				sec["slug"] = s
			}
			for _, k := range []string{"meanCostUsdPerTask", "costPerTaskUsd", "medianCostPerTaskUsd", "price1mInputTokens", "price1mOutputTokens", "cacheHitPrice", "cacheWritePrice"} {
				if v, ok := p.rec.Secondary[k]; ok && v != nil {
					sec[k] = v
				}
			}
			sec["costSpeedReuse"] = map[string]any{
				"sourceBoard": "aa_intelligence_index", "archive": p.archive,
				"variantLabel": p.rec.VariantLabel, "score": p.rec.Score,
				"slug": p.rec.Secondary["slug"],
				"note": "Cost per task and task-time/speed values temporarily reused from the corresponding Artificial Analysis Intelligence configuration; no separate Singularity Index cost/speed dataset exists.",
			}
			if s, _ := p.rec.Secondary["slug"].(string); s != "" {
				rawRowsBySlug[s] = p.raw
			}
			if _, ok := sec["costPerTaskUsd"]; ok {
				withCost++
			} else if _, ok := sec["meanCostUsdPerTask"]; ok {
				withCost++
			}
		}
		scores = append(scores, scoreRecord{BoardID: "singularity_index", Model: x.project, VariantLabel: variantLabel, Score: score, Secondary: sec, Source: dataURL, CheckedAt: syncDate})
	}
	rawList := make([]map[string]any, 0, len(rawRowsBySlug))
	slugs := make([]string, 0, len(rawRowsBySlug))
	for s := range rawRowsBySlug {
		slugs = append(slugs, s)
	}
	sort.Strings(slugs)
	for _, s := range slugs {
		rawList = append(rawList, rawRowsBySlug[s])
	}
	board := map[string]any{
		"boardId": "singularity_index", "name": "Singularity Index (ECI-weighted)", "url": SourceURL,
		"metric": "Singularity Index", "snapshotDate": idx.Date,
		"note": "Singularity Index (SI) is an ECI-derived, IRT-style latent-variable capability index with balanced benchmark weights; ranked models require >=5 benchmark fits. Scores use each model's highest available reasoning-effort tier from data/efforts.json (see extraction.reasoningEffortSelection); the unspecified-effort Reported SI is retained per row as reportedSI. Cost per task and task-time/speed fields are temporarily reused per model from the newest matching Artificial Analysis Intelligence configuration; no other cost/speed dataset exists.",
	}
	extraction := map[string]any{
		"method":    "HTTP GET singularityindex.xyz data/index.json + api/v1/rankings.json + data/efforts.json; official id -> project model via config/singularity-slug-map.json; ranked models only (>=5 fits); score = highest canonical reasoning-effort tier per model (see reasoningEffortSelection).",
		"sourceUrl": SourceURL, "dataUrl": dataURL, "rankingsUrl": rankingsURL, "effortsUrl": effortsURL, "effortsDate": eff.Date,
		"reasoningEffortSelection": map[string]any{
			"rule":               "For each mapped ranked model, use the highest reasoning-effort tier present in data/efforts.json profiles under the canonical order none<minimal<low<medium<high<xhigh<max<persistent (No reasoning<Minimal<Low<Medium<High<Extra high<Max<Persistent). Selection is by tier rank, not by SI value. The index.json SI (standard / Reported SI, unspecified effort) is used only when a model has no explicit profile with a recognised tier, and is recorded as reasoningEffort=standard.",
			"canonicalOrder":     effortCanonicalOrder,
			"withExplicitEffort": withEffort,
			"standardFallback":   standardFallback,
			"tierCounts":         tierCounts,
			"note":               "Profile SI values may be partly estimated (observed < values; see per-row effortEstimated/effortObservedCount/effortValueCount). Reported SI, its 90% bootstrap interval (reportedSiLo/reportedSiHi) and the upstream best=true tier (bestReasoningEffort, the strongest fitted effort receiving the ECI anchor) are retained per row for audit; the highest tier can score slightly below best=true when the top tier is sparsely measured. Explicit-effort rows publish no CI (ciBasis).",
		},
		"snapshotDate": idx.Date, "siOffset": idx.SiOffset, "siOffsetN": idx.SiOffsetN,
		"totalObservations": idx.Total, "allModels": len(idx.Models), "rankedModels": officialRanked,
		"matchedProjectModels": len(mlist), "unmappedOfficialModels": unmappedOfficial,
		"costSpeedReuse": map[string]any{
			"rule":         "Newest manifest AA Intelligence snapshot containing the model; highest-scoring configuration; raw AA row copied into rawRecords.aa_intelligence_index.",
			"reusedModels": len(aaPicks), "withCost": withCost,
			"note": "Cost per task and speed temporarily sourced from Artificial Analysis.",
		},
	}
	if len(catalogWarnings) > 0 {
		extraction["catalogMappingWarnings"] = catalogWarnings
	}
	snap := snapshotDoc{CollectedAt: syncDate, Extraction: extraction, Boards: []map[string]any{board}, Scores: scores, RawRecords: map[string][]map[string]any{"aa_intelligence_index": rawList}}
	snapshotName := fmt.Sprintf("scores-singularity-index-%s.json", idx.Date)
	snapshotPath := filepath.Join(research, snapshotName)
	outBytes, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return summary, err
	}
	outBytes = append(outBytes, '\n')
	summary.SyncDate, summary.SnapshotDate, summary.SnapshotFile = syncDate, idx.Date, snapshotName
	summary.RankedOfficial, summary.MatchedProject, summary.UnmappedOfficial, summary.CostSpeedReused = officialRanked, len(mlist), unmappedOfficial, withCost
	summary.WithExplicitEffort, summary.StandardFallback, summary.EffortTierCounts = withEffort, standardFallback, tierCounts
	summary.CatalogMappingWarnings = catalogWarnings
	if opts.DryRun {
		summary.OK = true
		return summary, nil
	}
	rawIdxName := fmt.Sprintf("singularity-index-%s.json", idx.Date)
	rawRankName := fmt.Sprintf("singularity-index-rankings-%s.json", idx.Date)
	rawEffName := fmt.Sprintf("singularity-index-efforts-%s.json", idx.Date)
	if len(rawRank) == 0 {
		rawRank = []byte("{}")
	}
	writeIfChanged := func(path string, b []byte) error {
		if cur, err := os.ReadFile(path); err == nil && string(cur) == string(b) && !opts.Force {
			return nil
		}
		return os.WriteFile(path, b, 0o644)
	}
	if err := writeIfChanged(filepath.Join(research, rawIdxName), rawIndex); err != nil {
		return summary, err
	}
	if err := writeIfChanged(filepath.Join(research, rawRankName), rawRank); err != nil {
		return summary, err
	}
	if err := writeIfChanged(filepath.Join(research, rawEffName), rawEfforts); err != nil {
		return summary, err
	}
	old, _ := os.ReadFile(snapshotPath)
	if string(old) != string(outBytes) || opts.Force {
		if err := os.WriteFile(snapshotPath, outBytes, 0o644); err != nil {
			return summary, err
		}
		summary.Written = true
	}
	newFiles := make([]string, 0, len(scoreFiles)+1)
	for _, f := range scoreFiles {
		if f != snapshotName {
			newFiles = append(newFiles, f)
		}
	}
	newFiles = append(newFiles, snapshotName)
	baseRaw, _ := json.Marshal(newFiles)
	if string(baseRaw) != string(man["scoreFiles"]) || opts.Force {
		man["scoreFiles"] = baseRaw
		summary.ManifestChanged = true
	}
	man["updatedAt"], _ = json.Marshal(syncDate)
	manOut, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return summary, err
	}
	manOut = append(manOut, '\n')
	if err := os.WriteFile(filepath.Join(research, "manifest.json"), manOut, 0o644); err != nil {
		return summary, err
	}
	convPath := filepath.Join(root, "data", "conventions.json")
	conv, err := os.ReadFile(convPath)
	if err != nil {
		return summary, err
	}
	re := regexp.MustCompile(`"updatedAt"\s*:\s*"[^"]*"`)
	convNew := re.ReplaceAll(conv, []byte(fmt.Sprintf(`"updatedAt": "%s"`, syncDate)))
	if string(convNew) != string(conv) {
		if err := os.WriteFile(convPath, convNew, 0o644); err != nil {
			return summary, err
		}
		summary.ConventionsBumped = true
	}
	summary.ContentHash = snapshotContentHash(snap)
	hashPath := filepath.Join(research, "singularity-index-content.hash")
	if opts.Deploy && opts.SkipDeployIfUnchanged && !opts.Force {
		if prev, readErr := os.ReadFile(hashPath); readErr == nil && strings.TrimSpace(string(prev)) == summary.ContentHash {
			summary.Deploy = &deployInfo{Ran: false, OK: true, Reason: "unchanged"}
			summary.OK = true
			return summary, nil
		}
	}
	if opts.Deploy {
		if err := ctx.Err(); err != nil {
			summary.OK = false
			return summary, fmt.Errorf("sync-singularity before deploy: %w", err)
		}
		res, err := updatePipeline(root, pipeline.Options{NoCharts: opts.NoCharts, MaxDuration: opts.MaxDuration})
		info := &deployInfo{Ran: true}
		deployOK := res != nil
		if res != nil {
			info.Stages = res["stages"]
			if ok, present := res["ok"].(bool); present {
				deployOK = ok
			}
			if sum, ok := res["check"].(checks.Summary); ok {
				s := sum
				info.Checks = &s
				deployOK = deployOK && sum.OK
			}
		}
		info.OK = deployOK
		summary.Deploy = info
		if err != nil {
			summary.OK = false
			return summary, err
		}
	}
	if summary.ContentHash != "" {
		_ = project.WriteAtomic(hashPath, []byte(summary.ContentHash+"\n"), 0o644)
	}
	summary.OK = !opts.Deploy || (summary.Deploy != nil && summary.Deploy.OK)
	return summary, nil
}
