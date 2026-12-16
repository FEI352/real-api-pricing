package compute

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Mix is a token workload mix.
type Mix struct {
	Cache  float64
	Input  float64
	Output float64
}

// Conventions mirrors the fields compute needs from data/conventions.json.
type Conventions struct {
	UpdatedAt  string
	USDPerCNY  float64
	MonthWeeks float64
	Standard   Mix
	Doc        map[string]any
}

// Models mirrors data/models.json.
type Models struct {
	Display               map[string]string `json:"display"`
	VendorPrefixes        [][]string        `json:"vendorPrefixes"`
	OpenDesignModels      map[string]string `json:"openDesignModels"`
	ServedModelAliases    map[string]string `json:"servedModelAliases"`
	TimeFallbacks         map[string]float64 `json:"timeFallbacks"`
	OpenCodeGoModels      [][]any           `json:"openCodeGoModels"`
	CommandCodeGoatModels [][]any           `json:"commandCodeGoatModels"`
}

// BoardsConfig mirrors config/boards.json.
type BoardsConfig struct {
	SchemaVersion int `json:"schemaVersion"`
	Boards        []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Metric   string `json:"metric"`
		URL      string `json:"url"`
		Snapshot string `json:"snapshot"`
	} `json:"boards"`
}

// BoardOrder is the canonical board ordering used by compute/charts.
var BoardOrder = []string{
	"aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code",
	"arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1",
}

var boardSet = func() map[string]bool {
	m := map[string]bool{}
	for _, b := range BoardOrder {
		m[b] = true
	}
	return m
}()

func decodeJSONFile(path string, out any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func loadConventions(root string) (*Conventions, error) {
	var doc map[string]any
	if err := decodeJSONFile(filepath.Join(root, "data", "conventions.json"), &doc); err != nil {
		return nil, err
	}
	c := &Conventions{Doc: doc}
	c.UpdatedAt, _ = doc["updatedAt"].(string)
	if n, ok := isNum(doc["usdPerCny"]); ok {
		c.USDPerCNY = n.Float64()
	}
	if n, ok := isNum(doc["monthWeeks"]); ok {
		c.MonthWeeks = n.Float64()
	}
	if mix, ok := doc["standardTokenMix"].(map[string]any); ok {
		if n, ok := isNum(mix["cache"]); ok { c.Standard.Cache = n.Float64() }
		if n, ok := isNum(mix["input"]); ok { c.Standard.Input = n.Float64() }
		if n, ok := isNum(mix["output"]); ok { c.Standard.Output = n.Float64() }
	}
	return c, nil
}

func loadModels(root string) (*Models, error) {
	var m Models
	b, err := os.ReadFile(filepath.Join(root, "data", "models.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("data/models.json: %w", err)
	}
	return &m, nil
}

func loadBoardsConfig(root string) (*BoardsConfig, error) {
	var b BoardsConfig
	raw, err := os.ReadFile(filepath.Join(root, "config", "boards.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("config/boards.json: %w", err)
	}
	return &b, nil
}

func (m *Models) vendorOf(model string) string {
	for _, pair := range m.VendorPrefixes {
		if len(pair) >= 2 && strings.HasPrefix(model, pair[0]) {
			return pair[1]
		}
	}
	return "other"
}

func (m *Models) displayOf(model string) string {
	if d, ok := m.Display[model]; ok {
		return d
	}
	return model
}

func (m *Models) aliasFor(served, board string) string {
	switch board {
	case "aa_intelligence_index", "terminal_bench_4", "aa_terminal_bench_4", "arena_code",
		"arena_agent_mode", "aa_coding_agent_index", "open_design_arena", "deepswe_1_1":
		if a, ok := m.ServedModelAliases[served]; ok {
			return a
		}
	}
	return ""
}

func isAgentBoard(board string) bool {
	switch board {
	case "arena_code", "arena_agent_mode", "aa_coding_agent_index", "open_design_arena",
		"terminal_bench_4", "aa_terminal_bench_4", "deepswe_1_1":
		return true
	}
	return false
}
