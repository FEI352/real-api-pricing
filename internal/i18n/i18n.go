// Package i18n ports scripts/checks/verify_i18n.py: it builds the bilingual
// adopted.en.json registry (<-> sync) and validates URLs, filenames and unit-
// tagged numbers inside translations.
package i18n

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/FEI352/real-api-pricing/internal/project"
)

const PathRel = "data/i18n/adopted.en.json"

// Entry is one zh<->en pair.
type Entry struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}

// Doc is data/i18n/adopted.en.json.
type Doc struct {
	Doc     string   `json:"_doc"`
	KeepCJK []string `json:"keepCJK"`
	Entries []Entry  `json:"entries"`
}

// Summary is the compact result of Check/Sync.
type Summary struct {
	OK          bool     `json:"ok"`
	ZhRequired  int      `json:"zhRequired"`
	EnRequired  int      `json:"enRequired"`
	Entries     int      `json:"entries"`
	KeepCJK     int      `json:"keepCJK"`
	Synced      bool     `json:"synced,omitempty"`
	EmptySides  int      `json:"emptySides,omitempty"`
	Problems    []string `json:"problems,omitempty"`
}

var (
	cjkRe     = regexp.MustCompile(`[\x{3400}-\x{9fff}]`)
	enBadRe   = regexp.MustCompile(`[\x{3400}-\x{9fff}\x{3000}-\x{303f}\x{ff00}-\x{ffef}]`)
	urlRe     = regexp.MustCompile(`https?://[^\s<>"'\x{3000}-\x{9fff}\x{ff00}-\x{ffef}]+`)
	urlTailRe = regexp.MustCompile(`[;,.]+$`)
	fileRe    = regexp.MustCompile(`[A-Za-z0-9_.-]+\.(?:json|png|jpe?g|webp|csv|md|txt)`)
	numRe     = regexp.MustCompile(`[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?`)
	numUnitRe = regexp.MustCompile(`^\s*([BKM])(?:$|[^A-Za-z0-9_])`)
	runRe     = regexp.MustCompile(`[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?(?:\s*[~～–\-→、/，和与至]\s*[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?)*\s*([亿万])`)
)

func LoadDoc(root string) (*Doc, error) {
	path := filepath.Join(root, filepath.FromSlash(PathRel))
	b, err := os.ReadFile(path)
	if err != nil {
		return &Doc{Entries: []Entry{}}, err
	}
	var doc Doc
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if doc.Entries == nil { doc.Entries = []Entry{} }
	if doc.KeepCJK == nil { doc.KeepCJK = []string{} }
	return &doc, nil
}

func SaveDoc(root string, doc *Doc) error {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil { return err }
	b = append(b, '\n')
	return project.WriteAtomic(filepath.Join(root, filepath.FromSlash(PathRel)), b, 0o644)
}

// RequiredStrings returns de-duplicated ordered required zh->en and en->zh strings.
func RequiredStrings(root string) ([]string, []string, error) {
	zhReq := []string{}
	enReq := []string{}
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && cjkRe.MatchString(s) && !seen[s] {
			seen[s] = true
			zhReq = append(zhReq, s)
		}
	}
	f, err := os.Open(filepath.Join(root, "data", "adopted.csv"))
	if err != nil { return nil, nil, err }
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil { return nil, nil, err }
	recs[0][0] = strings.TrimPrefix(recs[0][0], "\ufeff")
	fields := recs[0]
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, k := range fields { if i < len(rec) { row[k] = rec[i] } }
		add(row["source"])
		add(row["decision_note"])
	}
	// configurations
	var configs []map[string]any
	if b, err := os.ReadFile(filepath.Join(root, "derived", "benchmark-configurations.json")); err == nil {
		if err := json.Unmarshal(b, &configs); err != nil { return nil, nil, err }
	}
	for _, c := range configs {
		if s, ok := c["source"].(string); ok { add(s) }
	}
	// benchmark-points
	var points []map[string]any
	if b, err := os.ReadFile(filepath.Join(root, "derived", "benchmark-points.json")); err == nil {
		if err := json.Unmarshal(b, &points); err != nil { return nil, nil, err }
	}
	for _, p := range points {
		if s, ok := p["source"].(string); ok { add(s) }
	}
	for _, c := range configs {
		raw, _ := c["raw_record"].(map[string]any)
		if raw == nil { continue }
		note, _ := raw["note"].(string)
		if note != "" && !seen[note] {
			seen[note] = true
			if cjkRe.MatchString(note) {
				zhReq = append(zhReq, note)
			} else {
				enReq = append(enReq, note)
			}
		}
	}
	return zhReq, enReq, nil
}

// Sync rewrites data/i18n/adopted.en.json adding missing entries, preserving
// existing translations and dropping orphans.
func Sync(root string) (Summary, error) {
	zhReq, enReq, err := RequiredStrings(root)
	if err != nil { return Summary{}, err }
	doc, _ := LoadDoc(root)
	if doc == nil { doc = &Doc{} }
	entries := make([]Entry, 0, len(zhReq)+len(enReq))
	for _, z := range zhReq {
		en := ""
		for _, e := range doc.Entries {
			if e.Zh == z { en = e.En; break }
		}
		entries = append(entries, Entry{Zh: z, En: en})
	}
	for _, n := range enReq {
		zh := ""
		for _, e := range doc.Entries {
			if e.En == n && cjkRe.MatchString(e.Zh) { zh = e.Zh; break }
		}
		entries = append(entries, Entry{Zh: zh, En: n})
	}
	doc.Entries = entries
	if err := SaveDoc(root, doc); err != nil { return Summary{}, err }
	sum, err := Check(root)
	sum.Synced = true
	return sum, err
}

// UpsertEntries adds or updates exact zh keys (used by subscription CRUD/i18n-sync).
func UpsertEntries(root string, pairs []Entry) error {
	doc, err := LoadDoc(root)
	if err != nil { return err }
	if doc == nil { doc = &Doc{Entries: []Entry{}} }
	idx := map[string]int{}
	for i, e := range doc.Entries { idx[e.Zh] = i }
	for _, p := range pairs {
		if p.Zh == "" { continue }
		if i, ok := idx[p.Zh]; ok {
			if p.En != "" { doc.Entries[i].En = p.En }
		} else {
			doc.Entries = append(doc.Entries, Entry{Zh: p.Zh, En: p.En})
			idx[p.Zh] = len(doc.Entries) - 1
		}
	}
	return SaveDoc(root, doc)
}

// Update describes one --apply-json update.
type Update struct {
	Index    *int   `json:"index,omitempty"`
	ZhPrefix string `json:"zh_prefix,omitempty"`
	En       string `json:"en"`
}

// ApplyUpdates applies an updates JSON array (index or unique zh_prefix).
func ApplyUpdates(root string, updates []Update) error {
	doc, err := LoadDoc(root)
	if err != nil { return err }
	for i, u := range updates {
		pos := -1
		if u.Index != nil {
			if *u.Index < 0 || *u.Index >= len(doc.Entries) {
				return fmt.Errorf("update[%d]: index %d out of range", i, *u.Index)
			}
			pos = *u.Index
		} else if u.ZhPrefix != "" {
			for j, e := range doc.Entries {
				if strings.HasPrefix(e.Zh, u.ZhPrefix) {
					if pos != -1 { return fmt.Errorf("update[%d]: zh_prefix %q is not unique", i, u.ZhPrefix) }
					pos = j
				}
			}
			if pos == -1 { return fmt.Errorf("update[%d]: no entry matches zh_prefix %q", i, u.ZhPrefix) }
		} else {
			return fmt.Errorf("update[%d]: requires index or zh_prefix", i)
		}
		doc.Entries[pos].En = u.En
	}
	return SaveDoc(root, doc)
}

func urlsOf(text string) []string {
	var out []string
	for _, m := range urlRe.FindAllString(text, -1) {
		out = append(out, urlTailRe.ReplaceAllString(m, ""))
	}
	sort.Strings(out)
	return out
}
func filesOf(text string) []string {
	out := fileRe.FindAllString(text, -1)
	sort.Strings(out)
	return out
}

type numItem struct {
	val *big.Rat
	tag string
}

func numItemsZh(text string) []numItem {
	stripped := urlRe.ReplaceAllString(text, " ")
	stripped = fileRe.ReplaceAllString(stripped, " ")
	type span struct{ a, b int; tag string }
	var runs []span
	for _, loc := range runRe.FindAllStringSubmatchIndex(stripped, -1) {
		tag := "wan"
		if strings.Contains(stripped[loc[2]:loc[3]], "亿") { tag = "yi" }
		runs = append(runs, span{loc[0], loc[1], tag})
	}
	var out []numItem
	for _, loc := range numRe.FindAllStringIndex(stripped, -1) {
		tag := ""
		for _, r := range runs {
			if r.a <= loc[0] && loc[0] < r.b { tag = r.tag; break }
		}
		r := new(big.Rat)
		if _, ok := r.SetString(strings.ReplaceAll(stripped[loc[0]:loc[1]], ",", "")); !ok { continue }
		out = append(out, numItem{r, tag})
	}
	return out
}

func checkNumbers(zh, en string) []string {
	zhVals := numItemsZh(zh)
	strippedEn := urlRe.ReplaceAllString(en, " ")
	strippedEn = fileRe.ReplaceAllString(strippedEn, " ")
	type enItem struct{ raw string; val *big.Rat; unit string }
	var items []enItem
	for _, loc := range numRe.FindAllStringIndex(strippedEn, -1) {
		raw := strippedEn[loc[0]:loc[1]]
		r := new(big.Rat)
		r.SetString(strings.ReplaceAll(raw, ",", ""))
		unit := ""
		if m := numUnitRe.FindStringSubmatch(strippedEn[loc[1]:]); m != nil { unit = m[1] }
		items = append(items, enItem{raw, r, unit})
	}
	adj := make([][]int, len(items))
	for i, it := range items {
		seen := map[int]bool{}
		for j, zv := range zhVals {
			ok := false
			if zv.tag == "" {
				ok = it.val.Cmp(zv.val) == 0
			} else if zv.tag == "yi" {
				tenth := new(big.Rat).Quo(zv.val, big.NewRat(10, 1))
				centuple := new(big.Rat).Mul(zv.val, big.NewRat(100, 1))
				if it.unit == "B" && it.val.Cmp(tenth) == 0 { ok = true }
				if it.unit == "M" && it.val.Cmp(centuple) == 0 { ok = true }
			} else if zv.tag == "wan" {
				if it.unit == "K" {
					x := new(big.Rat).Mul(zv.val, big.NewRat(10, 1))
					if it.val.Cmp(x) == 0 { ok = true }
				}
			}
			if ok && !seen[j] { adj[i] = append(adj[i], j); seen[j] = true }
		}
	}
	match := make([]int, len(zhVals))
	for i := range match { match[i] = -1 }
	var aug func(i int, vis []bool) bool
	aug = func(i int, vis []bool) bool {
		for _, j := range adj[i] {
			if vis[j] { continue }
			vis[j] = true
			if match[j] == -1 || aug(match[j], vis) {
				match[j] = i
				return true
			}
		}
		return false
	}
	order := make([]int, len(items))
	for i := range order { order[i] = i }
	sort.Slice(order, func(a, b int) bool { return len(adj[order[a]]) < len(adj[order[b]]) })
	matched := 0
	for _, i := range order {
		if aug(i, make([]bool, len(zhVals))) { matched++ }
	}
	if matched == len(items) && len(zhVals) == len(items) { return nil }
	return []string{fmt.Sprintf("zh nums %v vs en %v", len(zhVals), len(items))}
}

func selftest() []string {
	cases := []struct{ zh, en string; ok bool }{
		{"0.62亿", "62M", true}, {"0.62亿", "0.62M", false}, {"0.62亿", "0.062B", true},
		{"301.7亿", "30.17B", true}, {"301.7亿", "301.7B", false},
		{"8.43~8.99亿", "843M~899M", true}, {"5万", "50K", true}, {"45.69M", "45.69M", true},
	}
	var out []string
	for _, c := range cases {
		bad := len(checkNumbers(c.zh, c.en)) > 0
		if bad == c.ok { out = append(out, fmt.Sprintf("%q vs %q", c.zh, c.en)) }
	}
	return out
}

// Check validates data/i18n/adopted.en.json against required strings.
func Check(root string) (Summary, error) {
	if st := selftest(); len(st) > 0 {
		return Summary{OK: false, Problems: []string{"SELFTEST FAIL: " + strings.Join(st, "; ")}}, nil
	}
	zhReq, enReq, err := RequiredStrings(root)
	if err != nil { return Summary{}, err }
	doc, err := LoadDoc(root)
	if err != nil { return Summary{}, err }
	sum := Summary{ZhRequired: len(zhReq), EnRequired: len(enReq), Entries: len(doc.Entries), KeepCJK: len(doc.KeepCJK)}
	problems := []string{}
	reqZhSet := map[string]bool{}
	for _, z := range zhReq { reqZhSet[z] = true }
	reqEnSet := map[string]bool{}
	for _, n := range enReq { reqEnSet[n] = true }
	byZh := map[string][]Entry{}
	byEn := map[string][]Entry{}
	for _, e := range doc.Entries {
		byZh[e.Zh] = append(byZh[e.Zh], e)
		byEn[e.En] = append(byEn[e.En], e)
	}
	for _, z := range zhReq {
		es := byZh[z]
		if len(es) == 0 { problems = append(problems, "missing entry: "+trunc(z)) } else if len(es) > 1 {
			problems = append(problems, fmt.Sprintf("duplicate entry (%dx): %s", len(es), trunc(z)))
		} else if es[0].En == "" { problems = append(problems, "empty en: "+trunc(z)) }
	}
	for _, n := range enReq {
		es := byEn[n]
		if len(es) == 0 { problems = append(problems, "missing en->zh entry: "+trunc(n)) } else if len(es) > 1 {
			problems = append(problems, fmt.Sprintf("duplicate en entry (%dx): %s", len(es), trunc(n)))
		} else if es[0].Zh == "" { problems = append(problems, "empty zh: "+trunc(n)) } else if !cjkRe.MatchString(es[0].Zh) {
			problems = append(problems, "zh has no CJK (en->zh entry): "+trunc(n))
		}
	}
	for _, e := range doc.Entries {
		if !reqZhSet[e.Zh] && !reqEnSet[e.En] { problems = append(problems, "orphan entry: "+trunc(e.Zh)) }
	}
	for _, e := range doc.Entries {
		z, en := e.Zh, e.En
		zhDir := reqZhSet[z]
		if !zhDir && !reqEnSet[en] { continue }
		if zhDir {
			if en == "" { continue }
			enStripped := en
			for _, k := range doc.KeepCJK {
				if strings.Contains(enStripped, k) {
					if !strings.Contains(z, k) {
						problems = append(problems, fmt.Sprintf("keepCJK %q used in en but absent from zh: %s", k, trunc(z)))
					}
					enStripped = strings.ReplaceAll(enStripped, k, "")
				}
			}
			if bad := enBadRe.FindString(enStripped); bad != "" {
				problems = append(problems, fmt.Sprintf("CJK/fullwidth %q in en: %s", bad, trunc(z)))
			}
		} else if z == "" { continue }
		uz, ue := urlsOf(z), urlsOf(en)
		if strings.Join(uz, "\x00") != strings.Join(ue, "\x00") {
			problems = append(problems, fmt.Sprintf("URL mismatch: %s\n    zh=%v\n    en=%v", trunc(z), uz, ue))
		}
		fz, fe := filesOf(z), filesOf(en)
		if strings.Join(fz, "\x00") != strings.Join(fe, "\x00") {
			problems = append(problems, fmt.Sprintf("filename mismatch: %s\n    zh=%v\n    en=%v", trunc(z), fz, fe))
		}
		for _, p := range checkNumbers(z, en) {
			problems = append(problems, fmt.Sprintf("number mismatch: %s: %s", trunc(z), p))
		}
	}
	sum.Problems = problems
	sum.OK = len(problems) == 0
	return sum, nil
}

func trunc(s string) string {
	r := []rune(s)
	if len(r) <= 80 { return s }
	return string(r[:80])
}

// HasCJK reports whether a string contains any CJK character.
func HasCJK(s string) bool { return cjkRe.MatchString(s) }

// IsBadEN checks a candidate English string for CJK/fullwidth characters.
func IsBadEN(s string) bool { return enBadRe.MatchString(s) }

// KeepCJK returns the keepCJK list.
func (d *Doc) KeepList() []string { return d.KeepCJK }

var _ = unicode.IsLetter
