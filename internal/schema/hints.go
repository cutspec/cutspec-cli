package schema

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	schemaRootOnce sync.Once
	schemaRootMap  map[string]any
)

func loadSchemaRoot() map[string]any {
	schemaRootOnce.Do(func() {
		_ = json.Unmarshal(RawTimelineSchema(), &schemaRootMap)
	})
	return schemaRootMap
}

// commonFieldAliases maps frequent LLM/human field name mistakes to the exact CutSpec field.
var commonFieldAliases = map[string]string{
	"color":           "text_color",
	"font_color":      "text_color",
	"background":      "bg_color",
	"transition":      "transition_out",
	"transition_in":   "transition_out",
	"timeline_offset": "start_at",
	"offset":          "start_at",
	"width":           "resolution (e.g. \"1080x1920\")",
	"height":          "resolution (e.g. \"1080x1920\")",
	"clips":           "timeline",
	"audio_overlays":  "audio_overlay",
	"subtitles":       "captions",
	"watermark":       "overlays",
	"reference_id":    "reference_source + reference_text (zero-shot voice cloning)",
	"reference_audio": "reference_source (key in sources map)",
}

// enrichDecodeError appends self-healing path, closest-field suggestion, and allowed keys
// when strict JSON decoding rejects an unknown field.
func enrichDecodeError(raw []byte, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	const prefix = `json: unknown field "`
	idx := strings.Index(msg, prefix)
	if idx < 0 {
		return fmt.Errorf("decode timeline json: %w", err)
	}
	rest := msg[idx+len(prefix):]
	endQuote := strings.IndexByte(rest, '"')
	if endQuote <= 0 {
		return fmt.Errorf("decode timeline json: %w", err)
	}
	unknownField := rest[:endQuote]

	var doc any
	if uErr := json.Unmarshal(raw, &doc); uErr != nil {
		return fmt.Errorf("decode timeline json: %w", err)
	}

	root := loadSchemaRoot()
	if root == nil {
		return fmt.Errorf("decode timeline json: %w", err)
	}

	path, allowed := findUnknownFieldContext(doc, root, root, unknownField, "")
	if len(allowed) == 0 {
		return fmt.Errorf("decode timeline json: %w", err)
	}

	sort.Strings(allowed)
	suggestion := suggestField(unknownField, allowed)
	var b strings.Builder
	fmt.Fprintf(&b, "decode timeline json: %s", msg)
	if path != "" {
		fmt.Fprintf(&b, " at %s", path)
	}
	if suggestion != "" {
		fmt.Fprintf(&b, "; did you mean %q?", suggestion)
	}
	fmt.Fprintf(&b, " (allowed fields: %s)", strings.Join(allowed, ", "))
	return fmt.Errorf("%s", b.String())
}

func findUnknownFieldContext(node any, schemaNode, root map[string]any, target, curPath string) (string, []string) {
	if schemaNode == nil {
		return "", nil
	}
	schemaNode = resolveSchemaRef(schemaNode, root)

	switch v := node.(type) {
	case map[string]any:
		props, _ := schemaNode["properties"].(map[string]any)
		if len(props) > 0 {
			if _, existsInDoc := v[target]; existsInDoc {
				if _, existsInSchema := props[target]; !existsInSchema {
					allowed := make([]string, 0, len(props))
					for k := range props {
						allowed = append(allowed, k)
					}
					fullPath := target
					if curPath != "" {
						fullPath = curPath + "." + target
					}
					return fullPath, allowed
				}
			}
			for k, child := range v {
				if childSchema, ok := props[k].(map[string]any); ok {
					nextPath := k
					if curPath != "" {
						nextPath = curPath + "." + k
					}
					if p, allowed := findUnknownFieldContext(child, childSchema, root, target, nextPath); len(allowed) > 0 {
						return p, allowed
					}
				}
			}
		}
	case []any:
		if itemSchema, ok := schemaNode["items"].(map[string]any); ok {
			for i, elem := range v {
				nextPath := fmt.Sprintf("%s[%d]", curPath, i)
				if p, allowed := findUnknownFieldContext(elem, itemSchema, root, target, nextPath); len(allowed) > 0 {
					return p, allowed
				}
			}
		}
	}
	return "", nil
}

func resolveSchemaRef(node, root map[string]any) map[string]any {
	ref, ok := node["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return node
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	cur := any(root)
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return node
		}
		cur = m[p]
	}
	if resolved, ok := cur.(map[string]any); ok {
		return resolved
	}
	return node
}

func suggestField(unknown string, allowed []string) string {
	lower := strings.ToLower(strings.TrimSpace(unknown))
	if alias, ok := commonFieldAliases[lower]; ok {
		// Return alias if its base field exists in allowed (or if it's an explanatory hint).
		base := strings.SplitN(alias, " ", 2)[0]
		for _, a := range allowed {
			if a == base {
				return alias
			}
		}
		if strings.Contains(alias, " ") {
			return alias
		}
	}
	if lower == "start" {
		for _, a := range allowed {
			if a == "start_at" {
				return "start_at"
			}
		}
	}

	if len(lower) > maxSuggestLen {
		return ""
	}
	best := ""
	bestDist := 4
	for _, cand := range allowed {
		d := levenshtein(lower, strings.ToLower(cand))
		if d < bestDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}
