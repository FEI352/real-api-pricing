package charts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/FEI352/real-api-pricing/internal/project"
)

var interactiveColorOrder = []string{"OpenAI", "Anthropic", "SpaceXAI", "Kimi", "Zhipu", "MiniMax", "Alibaba", "DeepSeek",
	"Google", "Xiaomi", "Tencent", "Cursor", "OpenCode", "Command Code", "Ollama",
	"StepFun", "Devin", "Factory", "Vercel"}

// BuildHTML renders derived/points.json + benchmark-points.json into the
// interactive Plotly page _build/帕累托交互图.html using the embedded template.
func BuildHTML(root string) (int, error) {
	theme, err := LoadTheme(root)
	if err != nil { return 0, err }
	var ptsDoc map[string]any
	if err := readJSON(root, "derived/points.json", &ptsDoc); err != nil { return 0, err }
	dep := loadDeprecated(root)
	points := toSlice(ptsDoc["points"])
	var kept []map[string]any
	keptSet := map[string]bool{}
	for _, pv := range points {
		p := toMap(pv)
		if p == nil { continue }
		if _, isDep := dep[toS(p["model"])]; isDep { continue }
		ch, err := theme.ChannelOf(toS(p["id"]), nil)
		if err != nil {
			vendor := toS(p["vendor"])
			ch, err = theme.ChannelOf(toS(p["id"]), &vendor)
			if err != nil { ch = vendor }
		}
		p["channel"] = ch
		if strings.HasPrefix(toS(p["plan"]), "GLM ") {
			for _, field := range []string{"plan", "label"} {
				s := toS(p[field])
				s = strings.ReplaceAll(s, "老客", "v2")
				s = strings.ReplaceAll(s, "新客", "v3")
				p[field] = s
			}
		}
		kept = append(kept, p)
		keptSet[toS(p["id"])] = true
	}
	ptsDoc["points"] = kept
	var cps []any
	if b, err := os.ReadFile(filepath.Join(root, "derived", "benchmark-points.json")); err == nil {
		_ = json.Unmarshal(b, &cps)
	}
	var filtered []any
	for _, cv := range cps {
		c := toMap(cv)
		if c == nil { continue }
		if keptSet[toS(c["point_id"])] { filtered = append(filtered, c) }
	}
	ptsDoc["configuration_points"] = filtered

	colors := map[string]any{}
	seenColor := map[string]bool{}
	for _, name := range interactiveColorOrder { if !seenColor[name] { colors[name] = theme.ColorOf(name); seenColor[name] = true } }
	for _, pair := range theme.Channels {
		if len(pair) >= 2 && !seenColor[pair[1]] { colors[pair[1]] = theme.ColorOf(pair[1]); seenColor[pair[1]] = true }
	}
	colors["other"] = theme.Fallback

	var dataBuf bytes.Buffer
	enc := json.NewEncoder(&dataBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ptsDoc); err != nil { return 0, err }
	dataJSON := strings.TrimSuffix(dataBuf.String(), "\n")
	colorBuf, _ := json.Marshal(colors)

	tpl, err := os.ReadFile(filepath.Join(root, "config", "interactive-template.html"))
	if err != nil { return 0, err }
	out := strings.ReplaceAll(string(tpl), "__DATA__", dataJSON)
	out = strings.ReplaceAll(out, "__COLORS__", string(colorBuf))
	outPath := filepath.Join(root, "_build", "帕累托交互图.html")
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil { return 0, err }
	if err := project.WriteAtomic(outPath, []byte(out), 0o644); err != nil { return 0, err }
	return len(out), nil
}
