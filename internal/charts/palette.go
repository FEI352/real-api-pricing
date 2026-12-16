// Package charts implements native Go chart rendering (Pareto SVGs, quota
// overviews/tables, interactive HTML) and chart publishing in pure Go + Node sharp.
package charts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Theme mirrors config/channel-colors.json.
type Theme struct {
	Colors   map[string]string `json:"colors"`
	Aliases  map[string]string `json:"aliases"`
	Channels [][]string        `json:"channels"`
	Fallback string            `json:"fallback"`
	Frontier string            `json:"frontier"`
}

func LoadTheme(root string) (*Theme, error) {
	var t Theme
	b, err := os.ReadFile(filepath.Join(root, "config", "channel-colors.json"))
	if err != nil { return nil, err }
	if err := json.Unmarshal(b, &t); err != nil { return nil, err }
	return &t, nil
}

// ChannelOf resolves a point/plan id prefix, optionally falling back to vendor.
func (t *Theme) ChannelOf(id string, vendor *string) (string, error) {
	for _, pair := range t.Channels {
		if len(pair) >= 2 && strings.HasPrefix(id, pair[0]) {
			return pair[1], nil
		}
	}
	if vendor != nil {
		return *vendor, nil
	}
	return "", fmt.Errorf("no channel prefix for %q; add it to config/channel-colors.json channels", id)
}

func (t *Theme) ColorOf(name string) string {
	if a, ok := t.Aliases[name]; ok { name = a }
	if c, ok := t.Colors[name]; ok { return c }
	return t.Fallback
}

func (t *Theme) Palette(names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names { out[n] = t.ColorOf(n) }
	return out
}

func loadDeprecated(root string) map[string]string {
	var doc struct{ Models map[string]string `json:"models"` }
	b, err := os.ReadFile(filepath.Join(root, "config", "deprecated-models.json"))
	if err != nil { return map[string]string{} }
	_ = json.Unmarshal(b, &doc)
	if doc.Models == nil { doc.Models = map[string]string{} }
	return doc.Models
}

func loadFeeBands(root string) ([]map[string]any, error) {
	var bands []map[string]any
	b, err := os.ReadFile(filepath.Join(root, "config", "allowance-fee-bands.json"))
	if err != nil { return nil, err }
	if err := json.Unmarshal(b, &bands); err != nil { return nil, err }
	return bands, nil
}

func toF(v any) float64 {
	switch x := v.(type) {
	case float64: return x
	case int: return float64(x)
	case json.Number: f, _ := x.Float64(); return f
	case string: f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64); return f
	}
	return 0
}
func toS(v any) string {
	if s, ok := v.(string); ok { return s }
	return ""
}
func toMap(v any) map[string]any { if m, ok := v.(map[string]any); ok { return m }; return nil }
func toSlice(v any) []any { if s, ok := v.([]any); ok { return s }; return nil }

func readJSON(root, rel string, out any) error {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil { return err }
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	return dec.Decode(out)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m { keys = append(keys, k) }
	sort.Strings(keys)
	return keys
}
