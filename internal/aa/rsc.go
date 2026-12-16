// Package aa implements the Artificial Analysis RSC payload parser, snapshot
// builder, deprecated-model recovery and sync orchestration in pure Go.
package aa

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
)

const (
	ModelsURL   = "https://artificialanalysis.ai/leaderboards/models"
	AgentsURL   = "https://artificialanalysis.ai/agents/coding-agents"
	ModelURLFmt = "https://artificialanalysis.ai/models/%s"
)

var arrayObjectRe = regexp.MustCompile(`\[\s*\{`)

// DecodeRSC concatenates every self.__next_f.push([1,"..."]) string literal,
// mirroring scripts/aa_fetch_parse.py::decode_rsc.
func DecodeRSC(html string) string {
	var b strings.Builder
	const marker = "self.__next_f.push([1,"
	i := 0
	for i < len(html) {
		rel := strings.Index(html[i:], marker)
		if rel < 0 {
			break
		}
		j := i + rel + len(marker)
		for j < len(html) && (html[j] == ' ' || html[j] == '\t' || html[j] == '\n' || html[j] == '\r') {
			j++
		}
		if j >= len(html) || html[j] != '"' {
			i = j
			continue
		}
		chunk, end, ok := scanJSONString(html, j)
		if !ok {
			i = j + 1
			continue
		}
		b.WriteString(chunk)
		i = end
	}
	return b.String()
}

func scanJSONString(s string, start int) (string, int, bool) {
	if start >= len(s) || s[start] != '"' {
		return "", 0, false
	}
	i := start + 1
	escaped := false
	for i < len(s) {
		c := s[i]
		if escaped {
			escaped = false
			i++
			continue
		}
		if c == '\\' {
			escaped = true
			i++
			continue
		}
		if c == '"' {
			var out string
			if err := json.Unmarshal([]byte(s[start:i+1]), &out); err != nil {
				return "", 0, false
			}
			return out, i + 1, true
		}
		i++
	}
	return "", 0, false
}

// ParseModelsHTML decodes the models leaderboard HTML, extracts the biggest
// array of model rows, fills missing slugs and backfills terminalBench40.
func ParseModelsHTML(html string, priorNameSlug map[string]string) ([]map[string]any, error) {
	decoded := DecodeRSC(html)
	var best []map[string]any
	offset := 0
	for {
		loc := arrayObjectRe.FindStringIndex(decoded[offset:])
		if loc == nil {
			break
		}
		start := offset + loc[0]
		dec := json.NewDecoder(strings.NewReader(decoded[start:]))
		var arr []map[string]any
		if err := dec.Decode(&arr); err == nil && len(arr) > 0 && arr[0] != nil {
			first := arr[0]
			_, hasName := first["name"]
			_, hasIndex := first["intelligenceIndex"]
			_, hasSlug := first["slug"]
			_, hasRelease := first["release"]
			if hasName && hasIndex && (hasSlug || hasRelease) && len(arr) > len(best) {
				best = arr
			}
		}
		offset = start + 1
	}
	if len(best) == 0 {
		return nil, errors.New("models HTML has no payload array with name/slug/intelligenceIndex")
	}
	for _, row := range best {
		if str(row["slug"]) == "" {
			name := str(row["name"])
			slug := ""
			if s, ok := priorNameSlug[name]; ok && s != "" {
				slug = s
			} else {
				rel := ""
				if rm := asMap(row["release"]); rm != nil {
					rel = str(rm["slug"])
				}
				suf := cleanSuffix(str(row["suffix"]))
				switch {
				case rel != "" && suf != "":
					slug = rel + "-" + suf
				case suf != "":
					slug = suf
				default:
					slug = rel
				}
			}
			row["slug"] = slug
		}
		if row["terminalBench40"] == nil {
			if scores := asMap(row["scores"]); scores != nil {
				if v, ok := scores["terminalbench-4-0"]; ok {
					row["terminalBench40"] = v
				}
			}
		}
	}
	return best, nil
}

var nonAlnumRe = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func cleanSuffix(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonAlnumRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// ParseCodingHTML extracts the coding-agents configuration objects from the
// raw agents page HTML, preserving first-seen order and last object per id.
func ParseCodingHTML(html string) ([]map[string]any, error) {
	decoded := DecodeRSC(html)
	order := []string{}
	byID := map[string]map[string]any{}
	offset := 0
	const marker = `{"id":"`
	for {
		rel := strings.Index(decoded[offset:], marker)
		if rel < 0 {
			break
		}
		start := offset + rel
		dec := json.NewDecoder(strings.NewReader(decoded[start:]))
		var obj map[string]any
		if err := dec.Decode(&obj); err == nil && obj != nil {
			_, hasLabel := obj["displayLabel"]
			_, hasScore := obj["indexScore"]
			if hasLabel && hasScore {
				id := str(obj["id"])
				if id != "" {
					if _, exists := byID[id]; !exists {
						order = append(order, id)
					}
					byID[id] = obj
				}
			}
		}
		offset = start + 1
	}
	if len(order) == 0 {
		return nil, errors.New("coding-agents HTML has no displayLabel/indexScore objects")
	}
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, nil
}

// --- generic JSON helpers ---------------------------------------------------

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func round4(v float64) float64 {
	return math.Round(v*1e4) / 1e4
}

var effortTokenRe = regexp.MustCompile(`(?i)(xhigh|high|medium|low|max|none|thinking)`)

// effortOf mirrors aa_build_snapshot.effort_of.
func effortOf(label string) any {
	locs := effortTokenRe.FindAllStringSubmatchIndex(label, -1)
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		beforeOK := start == 0 || !isLowerAlnum(label[start-1])
		afterOK := end == len(label) || !isLowerAlnum(label[end])
		if beforeOK && afterOK {
			return strings.ToLower(label[start:end])
		}
	}
	return nil
}

func isLowerAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%s", b)
}
