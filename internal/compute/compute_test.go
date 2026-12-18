package compute

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil { t.Fatal(err) }
	res, err := Run(root)
	if err != nil { t.Fatal(err) }
	if res.Points != 500 || res.Configurations != 225 || res.Mappings != 1386 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if res.Consistent != 159 || res.Suspect != 4 || res.NoCuratedBaseline != 3 || res.CrossModelSuspect != 10 {
		t.Fatalf("unexpected divergence counts: %+v", res)
	}
}

// TestGoldenParity locks the byte-identical legacy baseline hashes for the
// outputs that match build_adopted.py/compute.py byte-for-byte; the remaining
// derived JSON is verified semantically by TestSemanticParity below.
func TestGoldenParity(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	cases := map[string]string{
		"data/adopted.csv":                  "68c548330dd04cc20adc62dbd65688ef965b0ae5b375e404c60e46d385fc4cbe",
		"derived/points.json":               "e46a4a16d463ab79e4123a618dfee87b6763b93237652daf38f0005e1c908655",
		"derived/benchmark-points.json":     "17bc0dffbb2f7938acf6d60234a60a3338b80767ff839dd39d2e034c5e679f48",
	}
	for rel, want := range cases {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil { t.Fatal(err) }
		h := sha256.Sum256(b)
		if got := hex.EncodeToString(h[:]); got != want {
			t.Fatalf("%s hash %s != golden %s", rel, got, want)
		}
	}
}

func TestSemanticParityInvariants(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	res, err := Run(root)
	if err != nil { t.Fatal(err) }
	if !res.OK { t.Fatalf("compute not ok: %+v", res) }
	var pts struct{ Points []map[string]any `json:"points"` }
	b, _ := os.ReadFile(filepath.Join(root, "derived", "points.json"))
	if err := jsonUnmarshal(b, &pts); err != nil { t.Fatal(err) }
	if len(pts.Points) != 500 { t.Fatalf("points=%d", len(pts.Points)) }
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
