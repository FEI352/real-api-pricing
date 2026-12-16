package compute

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// KV is one ordered JSON object entry.
type KV struct {
	Key   string
	Value any
}

// OMap is an insertion-ordered JSON object (Python dict order parity).
type OMap []KV

func (m OMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range m {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(e.Key)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := encodeNoEscape(e.Value)
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func encodeNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (m OMap) Get(k string) (any, bool) {
	for _, e := range m {
		if e.Key == k {
			return e.Value, true
		}
	}
	return nil, false
}

// Num preserves the Python int/float distinction and float repr formatting.
type Num struct {
	IsInt bool
	I     int64
	F     float64
}

func Int(v int) Num       { return Num{IsInt: true, I: int64(v)} }
func I64(v int64) Num     { return Num{IsInt: true, I: v} }
func Float(v float64) Num { return Num{F: v} }

func (n Num) String() string {
	if n.IsInt {
		return strconv.FormatInt(n.I, 10)
	}
	return pyFloatString(n.F)
}

func (n Num) MarshalJSON() ([]byte, error) {
	return []byte(n.String()), nil
}

func (n Num) Float64() float64 {
	if n.IsInt {
		return float64(n.I)
	}
	return n.F
}

// numFromAny converts a UseNumber-decoded JSON value to Num.
func numFromAny(v any) (Num, bool) {
	switch x := v.(type) {
	case json.Number:
		return parseJSONNumber(string(x))
	case float64:
		return Float(x), true
	case float32:
		return Float(float64(x)), true
	case int:
		return Int(x), true
	case int64:
		return I64(x), true
	case Num:
		return x, true
	}
	return Num{}, false
}

func parseJSONNumber(s string) (Num, bool) {
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return I64(i), true
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return Num{}, false
	}
	return Float(f), true
}

func isNum(v any) (Num, bool) {
	if v == nil {
		return Num{}, false
	}
	if _, ok := v.(bool); ok {
		return Num{}, false
	}
	return numFromAny(v)
}

// pyFloatString formats a float like CPython repr/str (shortest round-trip,
// fixed for exponents -4..15, scientific otherwise with two exponent digits).
func pyFloatString(f float64) string {
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 1) {
		return "Infinity"
	}
	if math.IsInf(f, -1) {
		return "-Infinity"
	}
	neg := math.Signbit(f)
	if f == 0 {
		if neg {
			return "-0.0"
		}
		return "0.0"
	}
	s := strconv.FormatFloat(math.Abs(f), 'e', -1, 64)
	ei := strings.IndexByte(s, 'e')
	mant, expPart := s[:ei], s[ei+1:]
	exp, err := strconv.Atoi(expPart)
	if err != nil {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	digits := strings.ReplaceAll(mant, ".", "")
	var out string
	if exp >= -4 && exp < 16 {
		if exp < 0 {
			out = "0." + strings.Repeat("0", -exp-1) + digits
		} else if exp+1 >= len(digits) {
			out = digits + strings.Repeat("0", exp+1-len(digits))
		} else {
			out = digits[:exp+1] + "." + digits[exp+1:]
		}
		if !strings.Contains(out, ".") {
			out += ".0"
		}
	} else {
		if len(digits) == 1 {
			out = digits + "e" + fmt.Sprintf("%+03d", exp)
		} else {
			out = digits[:1] + "." + digits[1:] + "e" + fmt.Sprintf("%+03d", exp)
		}
	}
	if neg {
		return "-" + out
	}
	return out
}

// pyRound mimics Python's round(x, ndigits) for finite values.
func pyRound(x float64, nd int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	s := strconv.FormatFloat(x, 'f', nd, 64)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return x
	}
	return v
}

func toJSONNum(v any) any {
	if n, ok := isNum(v); ok {
		return n
	}
	return v
}

func numAdd(a, b Num) Num {
	if a.IsInt && b.IsInt {
		return I64(a.I + b.I)
	}
	return Float(a.Float64() + b.Float64())
}
func numSub(a, b Num) Num {
	if a.IsInt && b.IsInt {
		return I64(a.I - b.I)
	}
	return Float(a.Float64() - b.Float64())
}

// String renders an OMap like Python's repr(dict).
func (m OMap) String() string {
	parts := make([]string, 0, len(m))
	for _, e := range m {
		parts = append(parts, pyReprString(e.Key)+": "+pyRepr(e.Value))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func pyReprString(s string) string {
	q := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, "\"") {
		q = "\""
	}
	var b strings.Builder
	b.WriteString(q)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r == rune(q[0]) {
				b.WriteString(`\` + q)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteString(q)
	return b.String()
}

func pyRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x { return "True" }
		return "False"
	case string:
		return pyReprString(x)
	case Num:
		return x.String()
	case float64:
		return pyFloatString(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case OMap:
		return x.String()
	case []any:
		parts := make([]string, len(x))
		for i, e := range x { parts[i] = pyRepr(e) }
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		// not used in CSV cells
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}
