// Package singularity implements `realplan sync-singularity` (alias sync-eci).
package singularity

import (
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
)

const (
	DataURL     = "https://singularityindex.xyz/data/index.json"
	RankingsURL = "https://singularityindex.xyz/api/v1/rankings.json"
	SourceURL   = "https://singularityindex.xyz/#models"
	SlugMapRel  = "config/singularity-slug-map.json"
)

type Options struct {
	Root        string
	Date        string
	SkipFetch   bool
	DryRun      bool
	Deploy      bool
	Force       bool
	DataURL     string
	RankingsURL string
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
}

type Summary struct {
	OK                bool        `json:"ok"`
	Command           string      `json:"command"`
	DryRun            bool        `json:"dryRun"`
	SyncDate          string      `json:"syncDate"`
	SnapshotDate      string      `json:"snapshotDate"`
	SnapshotFile      string      `json:"snapshotFile"`
	Written           bool        `json:"written"`
	RankedOfficial    int         `json:"rankedOfficial"`
	MatchedProject    int         `json:"matchedProjectModels"`
	UnmappedOfficial  int         `json:"unmappedOfficialModels"`
	CostSpeedReused   int         `json:"costSpeedReused"`
	ManifestChanged   bool        `json:"manifestChanged"`
	ConventionsBumped bool        `json:"conventionsBumped"`
	Deploy            *deployInfo `json:"deploy,omitempty"`
}

func todaySG() string {
	loc, err := time.LoadLocation("Asia/Singapore")
	if err != nil {
		loc = time.FixedZone("SGT", 8*3600)
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func httpGet(url string) ([]byte, error) {
	client := &http.Client{Timeout: 45 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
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

func latestGlob(dir, pattern string, exclude string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return "", err
	}
	var keep []string
	for _, m := range matches {
		if exclude != "" && strings.Contains(filepath.Base(m), exclude) {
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
	syncDate := opts.Date
	if syncDate == "" {
		syncDate = todaySG()
	}
	dataURL, rankingsURL := opts.DataURL, opts.RankingsURL
	if dataURL == "" {
		dataURL = DataURL
	}
	if rankingsURL == "" {
		rankingsURL = RankingsURL
	}
	research := filepath.Join(root, "data", "research")
	var rawIndex, rawRank []byte
	var err error
	if opts.SkipFetch {
		idxPath, e1 := latestGlob(research, "singularity-index-*.json", "rankings")
		rankPath, e2 := latestGlob(research, "singularity-index-rankings-*.json", "")
		if e1 != nil || e2 != nil {
			return summary, fmt.Errorf("skip-fetch: %v / %v", e1, e2)
		}
		rawIndex, err = os.ReadFile(idxPath)
		if err != nil {
			return summary, err
		}
		rawRank, err = os.ReadFile(rankPath)
		if err != nil {
			return summary, err
		}
	} else {
		rawIndex, err = httpGet(dataURL)
		if err != nil {
			return summary, err
		}
		rawRank, err = httpGet(rankingsURL)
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
		if m.SiLo != nil {
			sec["siLo"] = *m.SiLo
			sec["ciMinus"] = round4(*m.SI - *m.SiLo)
		}
		if m.SiHi != nil {
			sec["siHi"] = *m.SiHi
			sec["ciPlus"] = round4(*m.SiHi - *m.SI)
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
		scores = append(scores, scoreRecord{BoardID: "singularity_index", Model: x.project, VariantLabel: m.Name, Score: *m.SI, Secondary: sec, Source: dataURL, CheckedAt: syncDate})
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
		"note": "Singularity Index (SI) is an ECI-derived, IRT-style latent-variable capability index with balanced benchmark weights; ranked models require >=5 benchmark fits. Cost per task and task-time/speed fields are temporarily reused per model from the newest matching Artificial Analysis Intelligence configuration; no other cost/speed dataset exists.",
	}
	extraction := map[string]any{
		"method": "HTTP GET singularityindex.xyz data/index.json + api/v1/rankings.json; official id -> project model via config/singularity-slug-map.json; ranked models only (>=5 fits).",
		"sourceUrl": SourceURL, "dataUrl": dataURL, "rankingsUrl": rankingsURL,
		"snapshotDate": idx.Date, "siOffset": idx.SiOffset, "siOffsetN": idx.SiOffsetN,
		"totalObservations": idx.Total, "allModels": len(idx.Models), "rankedModels": officialRanked,
		"matchedProjectModels": len(mlist), "unmappedOfficialModels": unmappedOfficial,
		"costSpeedReuse": map[string]any{
			"rule": "Newest manifest AA Intelligence snapshot containing the model; highest-scoring configuration; raw AA row copied into rawRecords.aa_intelligence_index.",
			"reusedModels": len(aaPicks), "withCost": withCost,
			"note": "Cost per task and speed temporarily sourced from Artificial Analysis.",
		},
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
	if opts.DryRun {
		summary.OK = true
		return summary, nil
	}
	rawIdxName := fmt.Sprintf("singularity-index-%s.json", idx.Date)
	rawRankName := fmt.Sprintf("singularity-index-rankings-%s.json", idx.Date)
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
	if opts.Deploy {
		res, err := pipeline.Update(root)
		info := &deployInfo{Ran: true}
		if sum, ok := res["check"].(checks.Summary); ok {
			s := sum
			info.Checks = &s
			info.OK = sum.OK
		}
		if ok, _ := res["ok"].(bool); ok {
			info.OK = true
		}
		summary.Deploy = info
		if err != nil {
			return summary, err
		}
	}
	summary.OK = true
	return summary, nil
}
