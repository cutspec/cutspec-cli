package schema

import (
	"bytes"
	"encoding/json"
	"strings"
)

// SchemaFeatures selects which optional capabilities FilterTimelineSchema
// keeps (mirrors config.FeatureFlags without importing config).
type SchemaFeatures struct {
	Avatar     bool
	LipSync    bool
	DubLipSync bool
}

const dubLipSyncSentence = " a lip_sync on that clip with no audio_source is driven by the dub track."

// FilterTimelineSchema returns the timeline JSON Schema with disabled
// capabilities removed:
//   - !Avatar: timeline[].avatar is removed.
//   - !LipSync && !DubLipSync: timeline[].lip_sync is removed.
//   - !LipSync && DubLipSync: lip_sync stays without audio_source and is
//     described as usable only on a dubbed clip with a verified
//     dub.translation_token.
//
// With every capability on, raw is returned unchanged.
func FilterTimelineSchema(raw []byte, f SchemaFeatures) ([]byte, error) {
	if f.Avatar && f.LipSync {
		return raw, nil
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	clipProps := nestedMap(root, "properties", "timeline", "items", "properties")
	if clipProps != nil {
		if !f.Avatar {
			delete(clipProps, "avatar")
		}
		if !f.LipSync {
			if !f.DubLipSync {
				delete(clipProps, "lip_sync")
			} else if ls, ok := clipProps["lip_sync"].(map[string]any); ok {
				if props, ok := ls["properties"].(map[string]any); ok {
					delete(props, "audio_source")
				}
				ls["description"] = "Lip-sync for video translation only: allowed on the clip dubbed by dub.source, driven by the dub voice track, " +
					"when dub.translation_token is the token plan_dub / POST /v1/media/dub-plan returned with translate=true and the segments are unchanged."
			}
		}
	}
	if !f.LipSync {
		if d := nestedMap(root, "properties", "dub"); d != nil {
			if desc, ok := d["description"].(string); ok {
				if f.DubLipSync {
					desc = strings.Replace(desc, dubLipSyncSentence,
						" lip_sync {\"enabled\": true} on that clip (driven by the dub track) requires dub.translation_token from a translate=true plan.", 1)
				} else {
					desc = strings.Replace(desc, ";"+dubLipSyncSentence, ".", 1)
				}
				d["description"] = desc
			}
		}
	}
	if desc, ok := root["description"].(string); ok && !f.LipSync {
		repl := "translation lip-sync, "
		if !f.DubLipSync {
			repl = ""
		}
		root["description"] = strings.Replace(desc, "lip-sync, ", repl, 1)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nestedMap(m map[string]any, path ...string) map[string]any {
	cur := m
	for _, k := range path {
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil
		}
		cur = next
	}
	return cur
}
