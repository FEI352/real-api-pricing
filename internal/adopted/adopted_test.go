package adopted

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGoldenParity(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Rows) != 543 {
		t.Fatalf("rows = %d, want 543", len(doc.Rows))
	}
	got, err := MarshalCSV(doc)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(root, "data", "adopted.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("generated adopted.csv differs from committed baseline (%d vs %d bytes)", len(got), len(want))
	}
}

func TestValidateRejectsBadRow(t *testing.T) {
	doc := &Doc{SchemaVersion: 1, Rows: []Row{{
		PlanID: "p", PlanName: "P", Billing: "subscription", Currency: "USD",
		ServedModel: "m", RealUSDPerMTok: "0.1", Confidence: "medium",
		ChartTier: "main", Source: "s", DecisionNote: "n",
		DataDate: "2026-01-01", DataDateKind: "derived",
	}}}
	if err := Validate(doc); err == nil {
		t.Fatal("expected validation error for derived row without data_date_from")
	}
}
