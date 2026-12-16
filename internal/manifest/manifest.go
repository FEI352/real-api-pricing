// Package manifest maintains data/research/manifest.json, the data-driven
// registry of score snapshots and list-price files consumed by compute.py.
package manifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	PathRel       = "data/research/manifest.json"
	SchemaVersion = 1
)

// Manifest mirrors the JSON file read by scripts/compute.py.
type Manifest struct {
	SchemaVersion         int      `json:"schemaVersion"`
	Note                  string   `json:"note,omitempty"`
	UpdatedAt             string   `json:"updatedAt"`
	ScoreFiles            []string `json:"scoreFiles"`
	ListPriceFiles        []string `json:"listPriceFiles"`
	IgnoredScoreFiles     []string `json:"ignoredScoreFiles,omitempty"`
	IgnoredListPriceFiles []string `json:"ignoredListPriceFiles,omitempty"`
}

var dateRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`)

// Default creates an empty manifest skeleton.
func Default() *Manifest {
	return &Manifest{SchemaVersion: SchemaVersion}
}

// Load reads manifest.json. Missing file returns an empty manifest plus os.ErrNotExist.
func Load(path string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Default(), err
	}
	m := Default()
	if err := json.Unmarshal(b, m); err != nil {
		return nil, err
	}
	if m.SchemaVersion == 0 {
		m.SchemaVersion = SchemaVersion
	}
	return m, nil
}

// Marshal renders deterministic indented JSON with a trailing newline.
func (m *Manifest) Marshal() ([]byte, error) {
	m.SchemaVersion = SchemaVersion
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Save writes the manifest atomically.
func (m *Manifest) Save(path string) error {
	b, err := m.Marshal()
	if err != nil {
		return err
	}
	return project.WriteAtomic(path, b, 0o644)
}

func contains(list []string, name string) bool {
	for _, v := range list {
		if v == name {
			return true
		}
	}
	return false
}

func addUnique(list []string, name string) []string {
	if contains(list, name) {
		return list
	}
	return append(list, name)
}

// RegisterScoreSnapshot inserts name immediately after afterName (or appends if
// afterName is absent). Returns true when the manifest changed.
func (m *Manifest) RegisterScoreSnapshot(name, afterName string) bool {
	if contains(m.ScoreFiles, name) {
		return false
	}
	idx := -1
	if afterName != "" {
		for i, v := range m.ScoreFiles {
			if v == afterName {
				idx = i
				break
			}
		}
	}
	if idx >= 0 {
		out := make([]string, 0, len(m.ScoreFiles)+1)
		out = append(out, m.ScoreFiles[:idx+1]...)
		out = append(out, name)
		out = append(out, m.ScoreFiles[idx+1:]...)
		m.ScoreFiles = out
		return true
	}
	m.ScoreFiles = append(m.ScoreFiles, name)
	return true
}

// DiscoverListPriceFiles appends newly appearing list-prices-*.json files that
// are neither listed nor explicitly ignored. New files are ordered by the date
// embedded in their filename (then by name) so newer prices override older ones.
func (m *Manifest) DiscoverListPriceFiles(researchDir string) ([]string, error) {
	entries, err := os.ReadDir(researchDir)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "list-prices-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if contains(m.ListPriceFiles, name) || contains(m.IgnoredListPriceFiles, name) {
			continue
		}
		candidates = append(candidates, name)
	}
	sort.Slice(candidates, func(i, j int) bool {
		di, dj := fileDate(candidates[i]), fileDate(candidates[j])
		if di != dj {
			return di < dj
		}
		return candidates[i] < candidates[j]
	})
	for _, name := range candidates {
		m.ListPriceFiles = append(m.ListPriceFiles, name)
	}
	return candidates, nil
}

// DiscoverScoreFiles appends any previously unseen scores-*.json files that are
// not explicitly ignored. Callers that know the semantic insertion point should
// use RegisterScoreSnapshot instead.
func (m *Manifest) DiscoverScoreFiles(researchDir string) ([]string, error) {
	entries, err := os.ReadDir(researchDir)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "scores-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if contains(m.ScoreFiles, name) || contains(m.IgnoredScoreFiles, name) {
			continue
		}
		candidates = append(candidates, name)
	}
	sort.Strings(candidates)
	for _, name := range candidates {
		m.ScoreFiles = append(m.ScoreFiles, name)
	}
	return candidates, nil
}

func fileDate(name string) string {
	if m := dateRe.FindString(name); m != "" {
		return m
	}
	return ""
}

// FilePath returns the absolute manifest path for a repository root.
func FilePath(root string) string {
	return filepath.Join(root, filepath.FromSlash(PathRel))
}
