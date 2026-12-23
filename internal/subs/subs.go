// Package subs implements native Go subscription CRUD (add-sub / clone-sub)
// over the canonical data/subscriptions.json registry with channel/vendor preflight.
package subs

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/adopted"
	"github.com/FEI352/real-api-pricing/internal/i18n"
	"github.com/FEI352/real-api-pricing/internal/project"
)

// AddOptions mirrors scripts/add_subscription.py flags.
type AddOptions struct {
	Root         string
	PlanID       string
	PlanName     string
	PlanNameEn   string
	Confidence   string
	FullTier     bool
	InheritDate  string
	PriceUSD     float64
	Model        string
	MonthlyYi    *float64
	AllowanceUSD *float64
	CachedPrice  float64
	InputPrice   float64
	OutputPrice  float64
	Channel      string
	SourceZh     string
	SourceEn     string
	NoteZh       string
	NoteEn       string
	NoDeploy     bool
	Deploy       func() (any, error)
}

// CloneOptions mirrors scripts/clone_subscriptions.py flags.
type CloneOptions struct {
	Root         string
	AnchorModel  string
	TargetModel  string
	TargetName   string
	AnchorName   string
	PriceFile    string
	Ratio        float64
}

type conventions struct {
	USDPerCNY  float64
	MonthWeeks float64
}

func loadConventions(root string) conventions {
	var doc map[string]any
	b, _ := os.ReadFile(filepath.Join(root, "data", "conventions.json"))
	_ = json.Unmarshal(b, &doc)
	c := conventions{USDPerCNY: 6.7787, MonthWeeks: 4}
	if v, ok := doc["usdPerCny"].(float64); ok { c.USDPerCNY = v }
	if v, ok := doc["monthWeeks"].(float64); ok { c.MonthWeeks = v }
	return c
}

func pyFloatString(f float64) string {
	if f == 0 { return "0.0" }
	s := strconv.FormatFloat(f, 'g', -1, 64)
	// Python uses fixed notation for exponent in [-4,15]; approximate via Parse and rules
	// by leveraging strconv 'f' when exponent is moderate.
	if math.Abs(f) >= 1e-4 && math.Abs(f) < 1e15 {
		s = strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(s, ".") { s += ".0" }
	}
	return s
}

func sig8(v float64) string {
	s := strconv.FormatFloat(v, 'g', 8, 64)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil { return s }
	return pyFloatString(f)
}

func roundStr(v float64, nd int) string {
	s := strconv.FormatFloat(v, 'f', nd, 64)
	f, _ := strconv.ParseFloat(s, 64)
	return pyFloatString(f)
}

func roundInt(v float64) int64 {
	return int64(math.RoundToEven(v))
}

var urlPunctRe = regexp.MustCompile(`\(\s*(https?://[^\s)]+)\s*\):`)

// SanitizeURLPunct rewrites "(https://…):" to "— https://… —".
func SanitizeURLPunct(text string) string {
	return urlPunctRe.ReplaceAllString(text, "— $1 —")
}

func planGenOf(pid string) string {
	if strings.HasPrefix(pid, "glm_coding_") {
		if strings.Contains(pid, "_old_") { return "v2" }
		return "v3"
	}
	if strings.HasPrefix(pid, "kimi_") {
		switch pid {
		case "kimi_plus_cn", "kimi_pro_cn", "kimi_max_cn", "kimi_ultra_cn":
			return "v2"
		}
		return "v1"
	}
	return ""
}

var anthropicCacheWrite5M = map[string]bool{
	"claude-opus-5": true, "claude-opus-5.5": true, "claude-fable-5": true, "claude-fable-5.1": true,
	"claude-fable-5.2": true, "claude-sonnet-5": true, "claude-sonnet-5.5": true, "claude-haiku-5.5": true,
	"claude-opus-4.8": true,
}

var scenarioPlanIDs = map[string]bool{
	"claude_pro_over100k": true, "claude_pro_mix5050": true,
	"claude_max_20x_over100k": true, "claude_max_20x_mix5050": true,
}

func workloadOf(pid, billing, model string) string {
	if billing == "metered" {
		if anthropicCacheWrite5M[model] { return "anthropic" }
		return "standard"
	}
	if pid == "claude_pro" || (pid == "devin_max" && model == "claude-opus-5.5") || strings.HasPrefix(pid, "droid_") ||
		(pid == "devin_pro" && (model == "claude-sonnet-5.5" || model == "claude-haiku-5.5" || model == "claude-fable-5.1" || model == "claude-opus-5.5")) ||
		((pid == "claude_max_20x" || pid == "claude_max_5x") && model == "claude-opus-5.5") || scenarioPlanIDs[pid] {
		return "anthropic"
	}
	if strings.HasPrefix(pid, "stepfun_") && model == "step-5" { return "standard" }
	if strings.HasPrefix(pid, "google_") || strings.HasPrefix(pid, "stepfun_") { return "lowCache" }
	if pid == "supergrok" || pid == "supergrok_plus" || pid == "supergrok_heavy" { return "standard" }
	if pid == "devin_max" && model == "gpt-6-astra" { return "standard" }
	if (pid == "chatgpt_plus" && (model == "gpt-6-sol" || model == "gpt-6-luna" || model == "gpt-6.1-sol" || model == "gpt-6.2-sol" || model == "gpt-5.6-luna")) ||
		((pid == "chatgpt_pro_10x" || pid == "chatgpt_pro_20x") && model == "gpt-5.6-luna") {
		return "standard"
	}
	prefixes := []string{"opencode_", "command_code_", "ollama_", "glm_coding_", "mimo_token_", "opendesign_", "openkodo_", "qwen_token_", "tencent_token_"}
	for _, p := range prefixes { if strings.HasPrefix(pid, p) { return "standard" } }
	return "measured"
}

func blended(cached, inp, out float64, root string) float64 {
	var doc map[string]any
	b, _ := os.ReadFile(filepath.Join(root, "data", "conventions.json"))
	_ = json.Unmarshal(b, &doc)
	mix, _ := doc["standardTokenMix"].(map[string]any)
	c, _ := mix["cache"].(float64); i, _ := mix["input"].(float64); o, _ := mix["output"].(float64)
	return c*cached + i*inp + o*out
}

// preflightI18n validates Chinese source/note have English counterparts.
func preflightI18n(sourceZh, sourceEn, noteZh, noteEn string) error {
	if sourceZh != "" && i18n.HasCJK(sourceZh) && strings.TrimSpace(sourceEn) == "" {
		return fmt.Errorf("--source-zh contains Chinese but --source-en is missing")
	}
	if noteZh != "" && i18n.HasCJK(noteZh) && strings.TrimSpace(noteEn) == "" {
		return fmt.Errorf("--note-zh contains Chinese but --note-en is missing")
	}
	return nil
}

type channelColorsDoc struct {
	Comment  string            `json:"_comment,omitempty"`
	Colors   map[string]string `json:"colors"`
	Aliases  map[string]string `json:"aliases"`
	Channels [][]string        `json:"channels"`
	Fallback string            `json:"fallback"`
	Frontier string            `json:"frontier"`
}

func loadChannelColors(root string) (*channelColorsDoc, error) {
	var d channelColorsDoc
	b, err := os.ReadFile(filepath.Join(root, "config", "channel-colors.json"))
	if err != nil { return nil, err }
	if err := json.Unmarshal(b, &d); err != nil { return nil, err }
	return &d, nil
}

func saveChannelColors(root string, d *channelColorsDoc) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil { return err }
	b = append(b, '\n')
	return project.WriteAtomic(filepath.Join(root, "config", "channel-colors.json"), b, 0o644)
}

func channelOfID(d *channelColorsDoc, id string) (string, error) {
	for _, pair := range d.Channels {
		if len(pair) >= 2 && strings.HasPrefix(id, pair[0]) { return pair[1], nil }
	}
	return "", fmt.Errorf("no channel prefix for %q in config/channel-colors.json channels", id)
}

// applyChannelPreflight validates and mutates channel colors in memory only,
// returning whether d changed. No file is touched until saveChannelColors.
func applyChannelPreflight(d *channelColorsDoc, channelName, planID string) (bool, error) {
	if channelName == "" {
		return false, fmt.Errorf("channel is required")
	}
	for _, pair := range d.Channels {
		if len(pair) >= 2 && strings.TrimSpace(pair[0]) == "" {
			return false, fmt.Errorf("blank channel prefix %q swallows later channels; remove it first", pair[1])
		}
	}
	if d.Colors == nil {
		d.Colors = map[string]string{}
	}
	prefix := strings.SplitN(planID, "_", 2)[0]
	hasPrefix := false
	for _, pair := range d.Channels {
		if len(pair) >= 2 && pair[0] == prefix && pair[1] == channelName { hasPrefix = true }
	}
	changed := false
	if _, ok := d.Colors[channelName]; !ok {
		candidates := []string{"#800080", "#701A75", "#831843", "#047857", "#B45309", "#1E40AF", "#3730A3", "#581C87", "#9D174D", "#0F766E"}
		chosen := ""
		for _, c := range candidates {
			ok := true
			for _, v := range d.Colors {
				if colorDistance(c, v) < 15.0 { ok = false; break }
			}
			if ok { chosen = c; break }
		}
		if chosen == "" { chosen = "#701A75" }
		d.Colors[channelName] = chosen
		changed = true
	}
	if !hasPrefix {
		// replace existing same-prefix different channel? keep both; append new pair
		d.Channels = append(d.Channels, []string{prefix, channelName})
		changed = true
	}
	// loopback verification before persisting
	if got, err := channelOfID(d, prefix+"probe"); err != nil || got != channelName {
		return false, fmt.Errorf("channel prefix %q resolves to %q (want %q)", prefix, got, channelName)
	}
	return changed, nil
}

// PreflightChannel registers/validates channel prefixes and colors.
func PreflightChannel(root, channelName, planID string) error {
	d, err := loadChannelColors(root)
	if err != nil { return err }
	changed, err := applyChannelPreflight(d, channelName, planID)
	if err != nil { return err }
	if changed {
		return saveChannelColors(root, d)
	}
	return nil
}

func colorDistance(a, b string) float64 {
	// simplified RGB distance threshold; sufficient for auto color uniqueness
	pa := strings.TrimPrefix(a, "#"); pb := strings.TrimPrefix(b, "#")
	if len(pa) != 6 || len(pb) != 6 { return 100 }
	r1, _ := strconv.ParseInt(pa[0:2], 16, 64); g1, _ := strconv.ParseInt(pa[2:4], 16, 64); b1, _ := strconv.ParseInt(pa[4:6], 16, 64)
	r2, _ := strconv.ParseInt(pb[0:2], 16, 64); g2, _ := strconv.ParseInt(pb[2:4], 16, 64); b2, _ := strconv.ParseInt(pb[4:6], 16, 64)
	// crude perceptual weighting; conservative threshold equivalent-ish to dE 15
	dr, dg, db := float64(r1-r2), float64(g1-g2), float64(b1-b2)
	return math.Sqrt(2*dr*dr + 4*dg*dg + 3*db*db) / 2
}

var vendorChannelSet = map[string]bool{
	"OpenAI": true, "Anthropic": true, "Google": true, "SpaceXAI": true, "Kimi": true,
	"Zhipu": true, "MiniMax": true, "Alibaba": true, "Xiaomi": true, "StepFun": true,
	"DeepSeek": true, "Mistral": true,
}

func vendorOfModel(root, model string) string {
	var doc struct {
		VendorPrefixes [][]string `json:"vendorPrefixes"`
	}
	b, _ := os.ReadFile(filepath.Join(root, "data", "models.json"))
	_ = json.Unmarshal(b, &doc)
	for _, pair := range doc.VendorPrefixes {
		if len(pair) >= 2 && strings.HasPrefix(model, pair[0]) { return pair[1] }
	}
	return "other"
}

func loadAllow(r string) (map[string]bool, error) {
	path := filepath.Join(r, "config", "channel-vendor-allow.json")
	m := map[string]bool{}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) { return m, nil }
		return nil, err
	}
	var doc struct{ Exemptions []string `json:"exemptions"` }
	if err := json.Unmarshal(b, &doc); err != nil { return nil, err }
	for _, e := range doc.Exemptions { m[e] = true }
	return m, nil
}

func checkVendorDoc(root string, d *channelColorsDoc, planID, model string) error {
	ch, err := channelOfID(d, planID)
	if err != nil { return err }
	if !vendorChannelSet[ch] { return nil }
	vendor := vendorOfModel(root, model)
	if vendor == ch || !vendorChannelSet[vendor] { return nil }
	allow, err := loadAllow(root)
	if err != nil { return err }
	if allow[planID+"::"+model] || allow[planID] { return nil }
	return fmt.Errorf("%s::%s: channel %q carries %s model; add exemption in config/channel-vendor-allow.json if legitimate resale", planID, model, ch, vendor)
}

// CheckVendor enforces vendor-channel consistency for one added point.
func CheckVendor(root, planID, model string) error {
	d, err := loadChannelColors(root)
	if err != nil { return err }
	return checkVendorDoc(root, d, planID, model)
}

func loadSubsDoc(root string) (*adopted.Doc, error) {
	return adopted.Load(root)
}

func saveSubsDoc(root string, doc *adopted.Doc) error {
	if err := adopted.Validate(doc); err != nil { return err }
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil { return err }
	b = append(b, '\n')
	return project.WriteAtomic(filepath.Join(root, filepath.FromSlash(adopted.PathRel)), b, 0o644)
}

func inferDateAnchorFromRows(rows []adopted.Row, model string) (adopted.Row, bool) {
	var same []adopted.Row
	for _, r := range rows {
		if r.ServedModel == model && r.DataDate != "" { same = append(same, r) }
	}
	if len(same) == 0 { return adopted.Row{}, false }
	sort.SliceStable(same, func(i, j int) bool {
		ki := same[i].DataDateKind != "sample" && same[i].DataDateKind != "official"
		kj := same[j].DataDateKind != "sample" && same[j].DataDateKind != "official"
		if ki != kj { return !ki }
		return same[i].PlanID < same[j].PlanID
	})
	return same[0], true
}

func inferDateAnchor(root, model string) (adopted.Row, bool) {
	doc, err := loadSubsDoc(root)
	if err != nil { return adopted.Row{}, false }
	return inferDateAnchorFromRows(doc.Rows, model)
}

// buildRow builds one canonical subscription row using the exact rules of Add,
// resolving anchors from doc.Rows in memory without writing any file.
func buildRow(opts *AddOptions, doc *adopted.Doc) (adopted.Row, string, error) {
	opts.SourceZh = SanitizeURLPunct(opts.SourceZh)
	opts.SourceEn = SanitizeURLPunct(opts.SourceEn)
	opts.NoteZh = SanitizeURLPunct(opts.NoteZh)
	opts.NoteEn = SanitizeURLPunct(opts.NoteEn)
	if err := preflightI18n(opts.SourceZh, opts.SourceEn, opts.NoteZh, opts.NoteEn); err != nil { return adopted.Row{}, "", err }
	if opts.Confidence == "" { opts.Confidence = "medium" }
	if opts.Confidence != "high" && opts.Confidence != "medium" && opts.Confidence != "low" {
		return adopted.Row{}, "", fmt.Errorf("invalid confidence %q", opts.Confidence)
	}
	var yi float64
	if opts.MonthlyYi != nil {
		yi = *opts.MonthlyYi
	} else if opts.AllowanceUSD != nil {
		bp := blended(opts.CachedPrice, opts.InputPrice, opts.OutputPrice, opts.Root)
		yi = *opts.AllowanceUSD / bp / 100
	} else {
		return adopted.Row{}, "", fmt.Errorf("must specify --monthly-yi or --allowance-usd")
	}
	var anchor adopted.Row
	if opts.InheritDate != "" {
		parts := strings.SplitN(opts.InheritDate, ",", 2)
		if len(parts) != 2 { return adopted.Row{}, "", fmt.Errorf("--inherit-date must be plan_id,model") }
		anchorKey := strings.TrimSpace(parts[0]) + "::" + strings.TrimSpace(parts[1])
		found := false
		for _, r := range doc.Rows {
			if r.Key() == anchorKey { anchor = r; found = true; break }
		}
		if !found { return adopted.Row{}, "", fmt.Errorf("inherit-date anchor %s not found", anchorKey) }
	} else {
		a, ok := inferDateAnchorFromRows(doc.Rows, opts.Model)
		if !ok {
			return adopted.Row{}, "", fmt.Errorf("missing --inherit-date and no existing anchor row for model=%s", opts.Model)
		}
		anchor = a
	}
	conv := loadConventions(opts.Root)
	price := opts.PriceUSD
	priceUSD := price
	if false { // add-sub currently always USD; CNY preserved for future
		priceUSD = price / conv.USDPerCNY
	}
	monthlyYiRounded := math.Round(yi*1000) / 1000
	tokens := roundInt(monthlyYiRounded * 1e8)
	var realStr string
	if tokens > 0 {
		realStr = sig8(priceUSD / float64(tokens) * 1e6)
	} else {
		realStr = "0"
	}
	dataDate := anchor.DataDate
	dataFrom := anchor.DataDateFrom
	if anchor.DataDateKind != "derived" {
		dataFrom = anchor.PlanName + " · " + anchor.ServedModel
	}
	tier := "main"
	if opts.FullTier || opts.Model == "claude-haiku-5.5" { tier = "full" }
	row := adopted.Row{
		PlanID: opts.PlanID, PlanName: opts.PlanName, PlanNameEn: opts.PlanNameEn,
		Billing: "subscription", Price: pyFloatString(price), Currency: "USD",
		PriceUSD: roundStr(priceUSD, 2), ServedModel: opts.Model,
		MonthlyTokens: strconv.FormatInt(tokens, 10), MonthlyYi: roundStr(monthlyYiRounded, 3),
		RealUSDPerMTok: realStr, Unmetered: "", PromoUntil: "", Confidence: opts.Confidence,
		ChartTier: tier, Source: opts.SourceZh, DecisionNote: opts.NoteZh,
		PlanGen: planGenOf(opts.PlanID), Workload: workloadOf(opts.PlanID, "subscription", opts.Model),
		DataDate: dataDate, DataDateKind: "derived", DataDateFrom: dataFrom,
	}
	channel := opts.Channel
	if channel == "" {
		parts := strings.Fields(opts.PlanName)
		if len(parts) > 0 { channel = parts[0] }
	}
	return row, channel, nil
}

// Add performs add-sub: preflight, upsert canonical row, register channel/i18n,
// and optionally run the deploy pipeline.
func Add(opts AddOptions) (map[string]any, error) {
	doc, err := loadSubsDoc(opts.Root)
	if err != nil { return nil, err }
	row, channel, err := buildRow(&opts, doc)
	if err != nil { return nil, err }
	if err := PreflightChannel(opts.Root, channel, opts.PlanID); err != nil { return nil, err }
	if err := CheckVendor(opts.Root, opts.PlanID, opts.Model); err != nil { return nil, err }
	// upsert
	var rows []adopted.Row
	for _, r := range doc.Rows {
		if r.Key() == row.Key() { continue }
		rows = append(rows, r)
	}
	rows = append(rows, row)
	doc.Rows = rows
	if err := saveSubsDoc(opts.Root, doc); err != nil { return nil, err }
	// i18n registration
	if err := i18n.UpsertEntries(opts.Root, []i18n.Entry{
		{Zh: opts.SourceZh, En: opts.SourceEn}, {Zh: opts.NoteZh, En: opts.NoteEn},
	}); err != nil { return nil, err }
	if _, err := adopted.WriteCSV(opts.Root); err != nil { return nil, err }
	if !opts.NoDeploy && opts.Deploy != nil {
		if _, err := opts.Deploy(); err != nil { return nil, err }
	}
	frontiers := EvaluateFrontiers(opts.Root, opts.PlanID+"::"+opts.Model)
	return map[string]any{"ok": true, "point_id": opts.PlanID + "::" + opts.Model, "row": row, "frontiers": frontiers}, nil
}

// BatchItem is one entry of an upsert-models --file JSON array. Field names use
// snake_case to match data/subscriptions.json and add-sub flags.
type BatchItem struct {
	PlanID       string  `json:"plan_id"`
	PlanName     string  `json:"plan_name"`
	PlanNameEn   string  `json:"plan_name_en,omitempty"`
	Confidence   string  `json:"confidence,omitempty"`
	InheritDate  string  `json:"inherit_date,omitempty"`
	FullTier     bool    `json:"full_tier,omitempty"`
	PriceUSD     float64 `json:"price_usd"`
	MonthlyYi    float64 `json:"monthly_yi,omitempty"`
	AllowanceUSD float64 `json:"allowance_usd,omitempty"`
	CachedPrice  float64 `json:"cached_price,omitempty"`
	InputPrice   float64 `json:"input_price,omitempty"`
	OutputPrice  float64 `json:"output_price,omitempty"`
	Model        string  `json:"model"`
	Channel      string  `json:"channel,omitempty"`
	SourceZh     string  `json:"source_zh"`
	SourceEn     string  `json:"source_en,omitempty"`
	NoteZh       string  `json:"note_zh"`
	NoteEn       string  `json:"note_en,omitempty"`
}

// UnmarshalJSON also accepts served_model as an alias for model.
func (it *BatchItem) UnmarshalJSON(data []byte) error {
	type alias BatchItem
	var raw struct {
		alias
		ServedModel string `json:"served_model"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*it = BatchItem(raw.alias)
	if it.Model == "" {
		it.Model = raw.ServedModel
	}
	return nil
}

// BatchOptions configures an all-or-nothing batch upsert with at most one disk
// write set and at most one Deploy pipeline invocation.
type BatchOptions struct {
	Root     string
	Items    []BatchItem
	DryRun   bool
	NoDeploy bool
	Deploy   func() (any, error)
}

func rowHash(row adopted.Row) string {
	b, _ := json.Marshal(row)
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum)
}

func upsertRowInSlice(rows []adopted.Row, row adopted.Row) []adopted.Row {
	out := make([]adopted.Row, 0, len(rows)+1)
	replaced := false
	for _, r := range rows {
		if r.Key() == row.Key() {
			if !replaced {
				out = append(out, row)
				replaced = true
			}
			continue
		}
		out = append(out, r)
	}
	if !replaced {
		out = append(out, row)
	}
	return out
}

// UpsertBatch preflights all items (schema, i18n, confidence, channel, vendor,
// anchor) before touching any file, then writes subscriptions.json, i18n and
// adopted.csv once and optionally runs Deploy once. Identical batches are
// hash-idempotent: changed=0 skips all writes and deploy.
func UpsertBatch(opts BatchOptions) (map[string]any, error) {
	if opts.Root == "" {
		return nil, fmt.Errorf("root is required")
	}
	origDoc, err := loadSubsDoc(opts.Root)
	if err != nil {
		return nil, err
	}
	cd, err := loadChannelColors(opts.Root)
	if err != nil {
		return nil, err
	}
	cdCopy := *cd
	cdCopy.Channels = append([][]string(nil), cd.Channels...)
	cdCopy.Colors = make(map[string]string, len(cd.Colors))
	for k, v := range cd.Colors {
		cdCopy.Colors[k] = v
	}
	channelColorsChanged := false

	workDoc := *origDoc
	workDoc.Rows = append([]adopted.Row(nil), origDoc.Rows...)
	var allPairs []i18n.Entry

	for i, it := range opts.Items {
		if strings.TrimSpace(it.PlanID) == "" || strings.TrimSpace(it.PlanName) == "" ||
			it.PriceUSD == 0 || strings.TrimSpace(it.Model) == "" ||
			strings.TrimSpace(it.SourceZh) == "" || strings.TrimSpace(it.NoteZh) == "" {
			return nil, fmt.Errorf("items[%d]: missing required fields (plan_id, plan_name, price_usd, model, source_zh, note_zh)", i)
		}
		if it.MonthlyYi <= 0 && it.AllowanceUSD <= 0 {
			return nil, fmt.Errorf("items[%d] (%s): must specify positive monthly_yi or allowance_usd", i, it.PlanID)
		}
		cached, inp, outPrice := it.CachedPrice, it.InputPrice, it.OutputPrice
		if cached == 0 { cached = 0.003 }
		if inp == 0 { inp = 0.15 }
		if outPrice == 0 { outPrice = 0.60 }
		itemOpts := AddOptions{
			Root: opts.Root, PlanID: it.PlanID, PlanName: it.PlanName, PlanNameEn: it.PlanNameEn,
			Confidence: it.Confidence, FullTier: it.FullTier, InheritDate: it.InheritDate,
			PriceUSD: it.PriceUSD, Model: it.Model,
			CachedPrice: cached, InputPrice: inp, OutputPrice: outPrice,
			Channel: it.Channel, SourceZh: it.SourceZh, SourceEn: it.SourceEn, NoteZh: it.NoteZh, NoteEn: it.NoteEn,
		}
		if it.MonthlyYi != 0 { v := it.MonthlyYi; itemOpts.MonthlyYi = &v }
		if it.AllowanceUSD != 0 && it.MonthlyYi == 0 { v := it.AllowanceUSD; itemOpts.AllowanceUSD = &v }
		row, channel, err := buildRow(&itemOpts, &workDoc)
		if err != nil {
			return nil, fmt.Errorf("items[%d] (%s): %w", i, it.PlanID, err)
		}
		changedCh, err := applyChannelPreflight(&cdCopy, channel, itemOpts.PlanID)
		if err != nil {
			return nil, fmt.Errorf("items[%d] (%s) channel: %w", i, it.PlanID, err)
		}
		if changedCh {
			channelColorsChanged = true
		}
		if err := checkVendorDoc(opts.Root, &cdCopy, itemOpts.PlanID, itemOpts.Model); err != nil {
			return nil, fmt.Errorf("items[%d] (%s) vendor: %w", i, it.PlanID, err)
		}
		workDoc.Rows = upsertRowInSlice(workDoc.Rows, row)
		allPairs = append(allPairs,
			i18n.Entry{Zh: itemOpts.SourceZh, En: itemOpts.SourceEn},
			i18n.Entry{Zh: itemOpts.NoteZh, En: itemOpts.NoteEn},
		)
	}

	origByKey := make(map[string]adopted.Row, len(origDoc.Rows))
	for _, r := range origDoc.Rows {
		origByKey[r.Key()] = r
	}
	finalKeys := make(map[string]bool, len(workDoc.Rows))
	changedRows := make([]adopted.Row, 0)
	unchanged := 0
	for _, r := range workDoc.Rows {
		finalKeys[r.Key()] = true
		old, existed := origByKey[r.Key()]
		if !existed || rowHash(old) != rowHash(r) {
			changedRows = append(changedRows, r)
		} else {
			unchanged++
		}
	}
	removed := 0
	for k := range origByKey {
		if !finalKeys[k] {
			removed++
		}
	}
	added := 0
	updated := 0
	for _, r := range changedRows {
		if _, ok := origByKey[r.Key()]; ok {
			updated++
		} else {
			added++
		}
	}
	changed := len(changedRows)

	res := map[string]any{
		"ok":        true,
		"dryRun":    opts.DryRun,
		"added":     added,
		"updated":   updated,
		"removed":   removed,
		"unchanged": unchanged,
		"changed":   changed,
		"rows":      changedRows,
		"deployed":  false,
	}
	if opts.DryRun || changed == 0 {
		return res, nil
	}

	// Commit once after full preflight and final schema validation pass.
	if err := saveSubsDoc(opts.Root, &workDoc); err != nil {
		return nil, err
	}
	if channelColorsChanged {
		if err := saveChannelColors(opts.Root, &cdCopy); err != nil {
			return nil, err
		}
	}
	if len(allPairs) > 0 {
		if err := i18n.UpsertEntries(opts.Root, allPairs); err != nil {
			return nil, err
		}
	}
	if _, err := adopted.WriteCSV(opts.Root); err != nil {
		return nil, err
	}
	if !opts.NoDeploy && opts.Deploy != nil {
		deployRes, err := opts.Deploy()
		if err != nil {
			res["ok"] = false
			res["dataWritten"] = true
			res["deployError"] = err.Error()
			return res, fmt.Errorf("batch persisted (%d changed) but deploy failed: %w", changed, err)
		}
		res["deployed"] = true
		if deployRes != nil {
			res["deploy"] = deployRes
		}
	}
	return res, nil
}

// Clone clones all canonical rows serving anchorModel onto targetModel.
func Clone(opts CloneOptions) (map[string]any, error) {
	if opts.Ratio == 0 { opts.Ratio = 1.0 }
	if opts.TargetName == "" { opts.TargetName = titleModel(opts.TargetModel) }
	if opts.AnchorName == "" { opts.AnchorName = titleModel(opts.AnchorModel) }
	doc, err := loadSubsDoc(opts.Root)
	if err != nil { return nil, err }
	var anchorRows []adopted.Row
	for _, r := range doc.Rows {
		if r.ServedModel == opts.AnchorModel { anchorRows = append(anchorRows, r) }
	}
	if len(anchorRows) == 0 { return nil, fmt.Errorf("no rows for anchor_model=%q", opts.AnchorModel) }
	priceFileRe := regexp.MustCompile(`list-prices-[a-zA-Z0-9._-]+`)
	anchorPriceFile := ""
	for _, r := range anchorRows {
		if m := priceFileRe.FindString(r.Source); m != "" { anchorPriceFile = m; break }
	}
	type pair struct{ old, new string }
	var pairs []pair
	if anchorPriceFile != "" && opts.PriceFile != "" { pairs = append(pairs, pair{anchorPriceFile, opts.PriceFile}) }
	pairs = append(pairs, pair{opts.AnchorName, opts.TargetName}, pair{opts.AnchorModel, opts.TargetModel})
	replaceAll := func(s string) string {
		for _, p := range pairs { s = strings.ReplaceAll(s, p.old, p.new) }
		return s
	}
	conv := loadConventions(opts.Root)
	var cloned []adopted.Row
	for _, r := range anchorRows {
		nr := r
		nr.ServedModel = opts.TargetModel
		if opts.Ratio != 1.0 {
			yi := math.Round(parseF(r.MonthlyYi)*opts.Ratio*1000) / 1000
			nr.MonthlyYi = roundStr(yi, 3)
			nr.MonthlyTokens = strconv.FormatInt(roundInt(yi*1e8), 10)
			if tokens := roundInt(yi * 1e8); tokens > 0 {
				nr.RealUSDPerMTok = sig8(parseF(nr.PriceUSD) / float64(tokens) * 1e6)
			}
		}
		nr.Source = replaceAll(r.Source)
		nr.DecisionNote = replaceAll(r.DecisionNote)
		nr.DataDate = r.DataDate
		nr.DataDateKind = "derived"
		if r.DataDateKind == "derived" {
			nr.DataDateFrom = r.DataDateFrom
		} else {
			from := r.PlanName + " · " + r.ServedModel
			nr.DataDateFrom = replaceAll(from)
		}
		cloned = append(cloned, nr)
	}
	var rows []adopted.Row
	for _, r := range doc.Rows {
		if r.ServedModel == opts.TargetModel { continue }
		rows = append(rows, r)
	}
	rows = append(rows, cloned...)
	doc.Rows = rows
	if err := saveSubsDoc(opts.Root, doc); err != nil { return nil, err }
	// clone i18n entries for source/note
	i18nDoc, _ := i18n.LoadDoc(opts.Root)
	enByZh := map[string]string{}
	if i18nDoc != nil {
		for _, e := range i18nDoc.Entries { enByZh[e.Zh] = e.En }
	}
	var upds []i18n.Entry
	for i, r := range anchorRows {
		cr := cloned[i]
		for _, field := range []struct{ zhA, zhC string }{{r.Source, cr.Source}, {r.DecisionNote, cr.DecisionNote}} {
			if field.zhC == "" { continue }
			en := enByZh[field.zhA]
			if en == "" { en = enByZh[field.zhC] }
			en = replaceAll(en)
			if en != "" { upds = append(upds, i18n.Entry{Zh: field.zhC, En: en}) }
		}
	}
	if len(upds) > 0 { _ = i18n.UpsertEntries(opts.Root, upds) }
	if _, err := adopted.WriteCSV(opts.Root); err != nil { return nil, err }
	sum, err := i18n.Check(opts.Root)
	if err != nil { return nil, err }
	if !sum.OK {
		return nil, fmt.Errorf("i18n check failed after clone: %v", sum.Problems[:minInt(3, len(sum.Problems))])
	}
	_ = conv
	return map[string]any{"ok": true, "cloned": len(cloned), "target_model": opts.TargetModel}, nil
}

func minInt(a, b int) int { if a < b { return a }; return b }

func titleModel(model string) string {
	parts := strings.Split(strings.ReplaceAll(model, ".", "-"), "-")
	for i, p := range parts {
		if p == "" { continue }
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

func parseF(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// EvaluateFrontiers reports whether point participates in each board frontier.
func EvaluateFrontiers(root, pointID string) map[string]any {
	var doc struct {
		Points []map[string]any `json:"points"`
		Boards map[string]any   `json:"boards"`
	}
	b, err := os.ReadFile(filepath.Join(root, "derived", "points.json"))
	if err != nil || json.Unmarshal(b, &doc) != nil { return map[string]any{"error": "points.json unavailable"} }
	var target map[string]any
	for _, p := range doc.Points {
		if fmt.Sprint(p["id"]) == pointID { target = p; break }
	}
	if target == nil { return map[string]any{"error": "point " + pointID + " not found"} }
	out := map[string]any{}
	for board := range doc.Boards {
		key := board + "__score"
		ts, ok := target[key].(float64)
		if !ok { out[board] = map[string]any{"in_frontier": false, "reason": "unscored"}; continue }
		tp, _ := target["real_usd_per_mtok"].(float64)
		var doms []string
		for _, o := range doc.Points {
			if fmt.Sprint(o["id"]) == pointID { continue }
			os, ok := o[key].(float64); if !ok { continue }
			op, _ := o["real_usd_per_mtok"].(float64)
			if op <= tp && os >= ts && (op < tp || os > ts) {
				doms = append(doms, fmt.Sprint(o["id"]))
			}
		}
		res := map[string]any{"in_frontier": len(doms) == 0, "score": ts, "real_usd_per_mtok": tp}
		if len(doms) > 0 {
			if len(doms) > 3 { doms = doms[:3] }
			res["dominated_by"] = doms
		}
		out[board] = res
	}
	return out
}
