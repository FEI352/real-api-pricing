package compute

import (
	"testing"
	"path/filepath"
)

func TestRun(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil { t.Fatal(err) }
	res, err := Run(root)
	if err != nil { t.Fatal(err) }
	t.Logf("result: %+v", res)
	if res.Points != 506 { t.Fatalf("points = %d", res.Points) }
}
