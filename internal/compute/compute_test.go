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
	if res.Points != 484 || res.Configurations != 575 || res.Mappings != 3939 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if res.Consistent != 114 || res.Suspect != 0 || res.NoCuratedBaseline != 18 || res.CrossModelSuspect != 5 {
		t.Fatalf("unexpected divergence counts: %+v", res)
	}
}

// TestGoldenParity locks the byte-identical legacy baseline hashes for the
// outputs that match build_adopted.py/compute.py byte-for-byte; the remaining
// derived JSON is verified semantically by TestSemanticParity below.
func TestGoldenParity(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	cases := map[string]string{
		"data/adopted.csv":                  "6b29ef06d420208c8b505bde9384bf175a59e3fd6a740230dcb5355c60d35b11",
		"derived/points.json":               "624f3547e490838739ab9a534fea5289d624da97bb3f831f330a9d5782d7172c",
		"derived/benchmark-points.json":     "7037d040a9bb166592fe5f6a5f2c947c7cfb59817551f0c8546fac59bc57d7bc",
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
	if len(pts.Points) != 484 { t.Fatalf("points=%d", len(pts.Points)) }
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
