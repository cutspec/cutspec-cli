package schema

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ExtractSchemaEnums walks a JSON Schema tree and collects all fields with "enum" constraints.
func ExtractSchemaEnums(schemaBytes []byte) (map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(schemaBytes, &root); err != nil {
		return nil, err
	}
	enums := map[string]any{}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		m, ok := node.(map[string]any)
		if !ok {
			return
		}
		if e, ok := m["enum"]; ok && path != "" {
			enums[path] = e
		}
		if props, ok := m["properties"].(map[string]any); ok {
			for k, v := range props {
				next := k
				if path != "" {
					next = path + "." + k
				}
				walk(v, next)
			}
		}
		if items, ok := m["items"]; ok {
			walk(items, path+"[]")
		}
		for _, defKey := range []string{"$defs", "definitions"} {
			if defs, ok := m[defKey].(map[string]any); ok {
				for k, v := range defs {
					walk(v, defKey+"."+k)
				}
			}
		}
		for _, comb := range []string{"oneOf", "anyOf", "allOf"} {
			if arr, ok := m[comb].([]any); ok {
				for _, item := range arr {
					walk(item, path)
				}
			}
		}
	}
	walk(root, "")
	return enums, nil
}

// ExtractSchemaSection returns a top-level property or $def matching section (case-insensitive).
// When there is none, the error lists the top-level sections after availableLabel.
func ExtractSchemaSection(schemaBytes []byte, section, availableLabel string) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(schemaBytes, &root); err != nil {
		return nil, err
	}
	target := strings.ToLower(strings.TrimSpace(section))
	if props, ok := root["properties"].(map[string]any); ok {
		for k, v := range props {
			if strings.ToLower(k) == target {
				return json.MarshalIndent(map[string]any{k: v}, "", "  ")
			}
		}
	}
	for _, defKey := range []string{"$defs", "definitions"} {
		if defs, ok := root[defKey].(map[string]any); ok {
			for k, v := range defs {
				if strings.ToLower(k) == target {
					return json.MarshalIndent(map[string]any{k: v}, "", "  ")
				}
			}
		}
	}
	// List available top-level properties to help the user/agent self-correct.
	var available []string
	if props, ok := root["properties"].(map[string]any); ok {
		for k := range props {
			available = append(available, k)
		}
	}
	return nil, fmt.Errorf("schema section %q not found (%s: %s)", section, availableLabel, strings.Join(available, ", "))
}
