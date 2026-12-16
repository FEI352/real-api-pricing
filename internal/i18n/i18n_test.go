package i18n

import (
	"path/filepath"
	"testing"
)

func TestCheckGolden(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	sum, err := Check(root)
	if err != nil { t.Fatal(err) }
	if !sum.OK {
		t.Fatalf("i18n check failed: %v", sum.Problems)
	}
	if sum.ZhRequired != 228 && sum.ZhRequired < 200 {
		t.Logf("zhRequired=%d enRequired=%d entries=%d", sum.ZhRequired, sum.EnRequired, sum.Entries)
	}
}
