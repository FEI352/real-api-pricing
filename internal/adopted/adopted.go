// Package adopted loads the canonical schema-validated subscription rows from
// data/subscriptions.json and generates data/adopted.csv with deterministic
// byte/value parity against the legacy scripts/build_adopted.py output.
package adopted

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/project"
)

const (
	PathRel          = "data/subscriptions.json"
	CSVRel           = "data/adopted.csv"
	SchemaVersion    = 1
	CSVBOM           = "\ufeff"
)

// Fields is the exact CSV column order emitted by data/adopted.csv.
var Fields = []string{
	"plan_id", "plan_name", "plan_name_en", "billing", "price", "currency",
	"price_usd", "served_model", "monthly_tokens", "monthly_yi", "real_usd_per_mtok",
	"unmetered", "promo_until", "confidence", "chart_tier", "source", "decision_note",
	"plan_gen", "workload", "data_date", "data_date_kind", "data_date_from",
	"quota_window", "quota_window_en",
}

// Row mirrors one adopted subscription/served-model row. Numeric fields are kept
// as strings so generation preserves the exact canonical representation.
type Row struct {
	PlanID        string `json:"plan_id"`
	PlanName      string `json:"plan_name"`
	PlanNameEn    string `json:"plan_name_en"`
	Billing       string `json:"billing"`
	Price         string `json:"price"`
	Currency      string `json:"currency"`
	PriceUSD      string `json:"price_usd"`
	ServedModel   string `json:"served_model"`
	MonthlyTokens string `json:"monthly_tokens"`
	MonthlyYi     string `json:"monthly_yi"`
	RealUSDPerMTok string `json:"real_usd_per_mtok"`
	Unmetered     string `json:"unmetered"`
	PromoUntil    string `json:"promo_until"`
	Confidence    string `json:"confidence"`
	ChartTier     string `json:"chart_tier"`
	Source        string `json:"source"`
	DecisionNote  string `json:"decision_note"`
	PlanGen       string `json:"plan_gen"`
	Workload      string `json:"workload"`
	DataDate      string `json:"data_date"`
	DataDateKind  string `json:"data_date_kind"`
	DataDateFrom  string `json:"data_date_from"`
	QuotaWindow   string `json:"quota_window"`
	QuotaWindowEn string `json:"quota_window_en"`
}

// Doc is data/subscriptions.json.
type Doc struct {
	SchemaVersion        int      `json:"schemaVersion"`
	Note                 string   `json:"note,omitempty"`
	Fields               []string `json:"fields,omitempty"`
	ConventionsUpdatedAt string   `json:"conventionsUpdatedAt,omitempty"`
	Rows                 []Row    `json:"rows"`
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}(-\d{2})?(~\d{4}-\d{2}(-\d{2})?)?$`)

// Key returns the unique point identifier plan_id::served_model.
func (r Row) Key() string { return r.PlanID + "::" + r.ServedModel }

// Values returns the row in CSV column order.
func (r Row) Values() []string {
	return []string{
		r.PlanID, r.PlanName, r.PlanNameEn, r.Billing, r.Price, r.Currency,
		r.PriceUSD, r.ServedModel, r.MonthlyTokens, r.MonthlyYi, r.RealUSDPerMTok,
		r.Unmetered, r.PromoUntil, r.Confidence, r.ChartTier, r.Source, r.DecisionNote,
		r.PlanGen, r.Workload, r.DataDate, r.DataDateKind, r.DataDateFrom,
		r.QuotaWindow, r.QuotaWindowEn,
	}
}

// Load reads and schema-validates data/subscriptions.json under root.
func Load(root string) (*Doc, error) {
	path := filepath.Join(root, filepath.FromSlash(PathRel))
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc Doc
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%s: %w", PathRel, err)
	}
	if err := Validate(&doc); err != nil {
		return nil, fmt.Errorf("%s: %w", PathRel, err)
	}
	return &doc, nil
}

// Validate enforces the adopted-row schema and cross-field invariants.
func Validate(doc *Doc) error {
	if doc.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schemaVersion %d", doc.SchemaVersion)
	}
	if len(doc.Rows) == 0 {
		return fmt.Errorf("rows is empty")
	}
	if len(doc.Fields) > 0 && strings.Join(doc.Fields, ",") != strings.Join(Fields, ",") {
		return fmt.Errorf("fields do not match canonical adopted.csv columns")
	}
	seen := make(map[string]bool, len(doc.Rows))
	for i, r := range doc.Rows {
		where := fmt.Sprintf("rows[%d]", i)
		if r.PlanID == "" || r.PlanName == "" || r.Billing == "" || r.ServedModel == "" ||
			r.Currency == "" || r.Confidence == "" || r.ChartTier == "" || r.Source == "" || r.DecisionNote == "" {
			return fmt.Errorf("%s: missing required field", where)
		}
		if r.Billing != "subscription" && r.Billing != "metered" {
			return fmt.Errorf("%s: invalid billing %q", where, r.Billing)
		}
		if r.ChartTier != "main" && r.ChartTier != "full" {
			return fmt.Errorf("%s: invalid chart_tier %q", where, r.ChartTier)
		}
		if r.Confidence != "high" && r.Confidence != "medium" && r.Confidence != "low" {
			return fmt.Errorf("%s: invalid confidence %q", where, r.Confidence)
		}
		if r.Unmetered != "" && r.Unmetered != "true" {
			return fmt.Errorf("%s: invalid unmetered %q", where, r.Unmetered)
		}
		if !dateRe.MatchString(r.DataDate) {
			return fmt.Errorf("%s: invalid data_date %q", where, r.DataDate)
		}
		switch r.DataDateKind {
		case "sample", "official", "derived":
		default:
			return fmt.Errorf("%s: invalid data_date_kind %q", where, r.DataDateKind)
		}
		if (r.DataDateKind == "derived") != (r.DataDateFrom != "") {
			return fmt.Errorf("%s: data_date_from must be set iff data_date_kind is derived", where)
		}
		if r.RealUSDPerMTok != "" {
			if _, err := strconv.ParseFloat(r.RealUSDPerMTok, 64); err != nil {
				return fmt.Errorf("%s: invalid real_usd_per_mtok %q", where, r.RealUSDPerMTok)
			}
		}
		if r.Billing == "subscription" && r.Price == "" {
			return fmt.Errorf("%s: subscription row missing price", where)
		}
		if r.Billing == "metered" && r.RealUSDPerMTok == "" {
			return fmt.Errorf("%s: metered row missing real_usd_per_mtok", where)
		}
		key := r.Key()
		if seen[key] {
			return fmt.Errorf("%s: duplicate point %s", where, key)
		}
		seen[key] = true
	}
	return nil
}

// MarshalCSV renders UTF-8 BOM + CRLF CSV identical to the legacy generator.
func MarshalCSV(doc *Doc) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(CSVBOM)
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(Fields); err != nil {
		return nil, err
	}
	for _, r := range doc.Rows {
		if err := w.Write(r.Values()); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteCSV atomically writes data/adopted.csv from the canonical JSON rows.
func WriteCSV(root string) (int, error) {
	doc, err := Load(root)
	if err != nil {
		return 0, err
	}
	b, err := MarshalCSV(doc)
	if err != nil {
		return 0, err
	}
	if err := project.WriteAtomic(filepath.Join(root, filepath.FromSlash(CSVRel)), b, 0o644); err != nil {
		return 0, err
	}
	return len(doc.Rows), nil
}
