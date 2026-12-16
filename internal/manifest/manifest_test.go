package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func touch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRegisterScoreSnapshotOrder(t *testing.T) {
	m := &Manifest{SchemaVersion: 1, ScoreFiles: []string{"a.json", "b.json", "c.json"}}
	if changed := m.RegisterScoreSnapshot("new.json", "a.json"); !changed {
		t.Fatal("expected change")
	}
	want := []string{"a.json", "new.json", "b.json", "c.json"}
	if !reflect.DeepEqual(m.ScoreFiles, want) {
		t.Fatalf("order = %v want %v", m.ScoreFiles, want)
	}
	if changed := m.RegisterScoreSnapshot("new.json", "a.json"); changed {
		t.Fatal("duplicate register must be a no-op")
	}
	m.RegisterScoreSnapshot("end.json", "missing.json")
	if m.ScoreFiles[len(m.ScoreFiles)-1] != "end.json" {
		t.Fatalf("append failed: %v", m.ScoreFiles)
	}
}

func TestDiscoverListPriceFiles(t *testing.T) {
	dir := t.TempDir()
	m := &Manifest{
		SchemaVersion:         1,
		ListPriceFiles:        []string{"list-prices-old-round1-2026-10-01.json"},
		IgnoredListPriceFiles: []string{"list-prices-ignored-2026-11-01.json"},
	}
	for _, name := range []string{
		"list-prices-old-round1-2026-10-01.json",
		"list-prices-ignored-2026-11-01.json",
		"list-prices-new-round1-2026-12-17.json",
		"list-prices-newer-round1-2026-12-18.json",
		"scores-not-a-price.json",
	} {
		touch(t, dir, name)
	}
	added, err := m.DiscoverListPriceFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantAdded := []string{"list-prices-new-round1-2026-12-17.json", "list-prices-newer-round1-2026-12-18.json"}
	if !reflect.DeepEqual(added, wantAdded) {
		t.Fatalf("added = %v want %v", added, wantAdded)
	}
	wantList := []string{
		"list-prices-old-round1-2026-10-01.json",
		"list-prices-new-round1-2026-12-17.json",
		"list-prices-newer-round1-2026-12-18.json",
	}
	if !reflect.DeepEqual(m.ListPriceFiles, wantList) {
		t.Fatalf("list = %v want %v", m.ListPriceFiles, wantList)
	}
	again, _ := m.DiscoverListPriceFiles(dir)
	if len(again) != 0 {
		t.Fatalf("second discovery should add nothing, got %v", again)
	}
}

func TestDiscoverScoreFilesIgnoresKnownLeftovers(t *testing.T) {
	dir := t.TempDir()
	m := &Manifest{
		SchemaVersion:     1,
		ScoreFiles:        []string{"scores-ok.json"},
		IgnoredScoreFiles: []string{"scores-aa-round8-2026-12-02.json"},
	}
	for _, name := range []string{
		"scores-ok.json",
		"scores-aa-round8-2026-12-02.json",
		"scores-aa-round7-2026-12-17.json",
	} {
		touch(t, dir, name)
	}
	added, err := m.DiscoverScoreFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "scores-aa-round7-2026-12-17.json" {
		t.Fatalf("added = %v", added)
	}
	if len(m.ScoreFiles) != 2 {
		t.Fatalf("score files = %v", m.ScoreFiles)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "manifest.json")
	m := &Manifest{
		UpdatedAt: "2026-12-16", ScoreFiles: []string{"a.json"}, ListPriceFiles: []string{"b.json"},
		IgnoredScoreFiles: []string{"ignored.json"},
	}
	if err := m.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != SchemaVersion || got.UpdatedAt != "2026-12-16" ||
		!reflect.DeepEqual(got.ScoreFiles, m.ScoreFiles) || !reflect.DeepEqual(got.IgnoredScoreFiles, m.IgnoredScoreFiles) {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
}
