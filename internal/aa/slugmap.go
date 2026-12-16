package aa

import (
	"encoding/json"
	"errors"
	"os"
)

// SlugMap is loaded from config/aa-slug-map.json. It replaces the hardcoded
// --slug-map / --host-map CLI flags from the old Python sync scripts.
type SlugMap struct {
	IntelligenceSlug map[string]string `json:"intelligenceSlug"`
	CodingHost       map[string]string `json:"codingHost"`
}

// LoadSlugMap reads and validates config/aa-slug-map.json.
func LoadSlugMap(path string) (*SlugMap, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := &SlugMap{}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, err
	}
	if m.IntelligenceSlug == nil {
		m.IntelligenceSlug = map[string]string{}
	}
	if m.CodingHost == nil {
		m.CodingHost = map[string]string{}
	}
	for k, v := range m.IntelligenceSlug {
		if k == "" || v == "" {
			return nil, errors.New("config/aa-slug-map.json: empty intelligenceSlug key or value")
		}
	}
	for k, v := range m.CodingHost {
		if k == "" || v == "" {
			return nil, errors.New("config/aa-slug-map.json: empty codingHost key or value")
		}
	}
	return m, nil
}

// MergeInto merges prior inherited mappings with config overrides; config wins.
// It returns the additions introduced by the config over an inherited map.
func (m *SlugMap) MergeInto(slugMap, hostMap map[string]string) (addedSlug, addedHost map[string]string) {
	addedSlug = map[string]string{}
	addedHost = map[string]string{}
	for k, v := range m.IntelligenceSlug {
		if prev, ok := slugMap[k]; !ok || prev != v {
			addedSlug[k] = v
		}
		slugMap[k] = v
	}
	for k, v := range m.CodingHost {
		if prev, ok := hostMap[k]; !ok || prev != v {
			addedHost[k] = v
		}
		hostMap[k] = v
	}
	return addedSlug, addedHost
}
