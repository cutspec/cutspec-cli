package schema

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/jsonpatch"
)

// ClipRangeToleranceSec is how far a clip's end may run past its source's
// probed duration (container durations are rounded). The render worker fails
// a job beyond it with CLIP_OUT_OF_RANGE.
const ClipRangeToleranceSec = 0.25

// SourceMedia is what validation knows about one source before the render
// downloads it, from the probe stored with an uploaded asset.
type SourceMedia struct {
	// DurationSec is 0 when unknown.
	DurationSec float64
	// Probed is true when the fields below come from ffprobe; without it only
	// DurationSec may be set (e.g. TTS assets record their length only).
	Probed   bool
	HasVideo bool
	HasAudio bool
	// Still is true for a single image, which has no meaningful duration.
	Still bool
}

// AssetIDFromURI returns the asset ID of an asset://ast_... URI.
func AssetIDFromURI(uri string) (string, bool) {
	m := assetURIPattern.FindStringSubmatch(strings.TrimSpace(uri))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// CheckSourceMedia checks the timeline against what is known about its
// sources (keyed by source name). Sources missing from media are skipped.
// It returns blocking errors (the render would fail on them after downloading
// the sources) and warnings (the render silently changes the result).
func CheckSourceMedia(spec *TimelineSpec, media map[string]SourceMedia) (errs, warnings []ValidationError) {
	if spec == nil || len(media) == 0 {
		return nil, nil
	}
	for i, clip := range spec.Timeline {
		m, ok := media[clip.Source]
		if !ok || !m.Probed || m.Still || m.DurationSec <= 0 {
			continue
		}
		if clip.End <= m.DurationSec+ClipRangeToleranceSec {
			continue
		}
		e := ValidationError{
			Field: fmt.Sprintf("timeline[%d].end", i),
			Code:  "CLIP_OUT_OF_RANGE",
			Message: fmt.Sprintf("Clip #%d end (%.2fs) exceeds source %q duration (%.2fs); set end <= %.2f",
				i+1, clip.End, clip.Source, m.DurationSec, m.DurationSec),
		}
		// Rounding may land a hair past the duration; that is well within
		// the tolerance, whereas flooring 8.04*100 gives 8.03.
		if end := math.Round(m.DurationSec*1000) / 1000; end > clip.Start {
			e.SuggestedPatch = replaceOp(fmt.Sprintf("/timeline/%d/end", i), end)
		}
		errs = append(errs, e)
	}

	for i, clip := range spec.Timeline {
		ls := clip.LipSync
		if ls == nil || !ls.Enabled {
			continue
		}
		alias := strings.TrimSpace(ls.AudioSource)
		m, ok := media[alias]
		if alias == "" || !ok || m.DurationSec <= 0 {
			continue
		}
		// The lip-sync stage keeps the declared length but never runs past the
		// lip-synced output, which is as long as the driving audio.
		dur := clip.End - clip.Start
		if dur <= 0 || m.DurationSec >= dur-ClipRangeToleranceSec {
			continue
		}
		w := ValidationError{
			Field: fmt.Sprintf("timeline[%d].end", i),
			Code:  "LIPSYNC_AUDIO_SHORTER",
			Message: fmt.Sprintf("Clip #%d is %.2fs long but its lip_sync.audio_source %q is only %.2fs; the lip-synced clip will be cut to %.2fs and everything after it moves earlier",
				i+1, dur, alias, m.DurationSec, m.DurationSec),
		}
		if end := clip.Start + math.Floor(m.DurationSec*100)/100; end > clip.Start {
			w.SuggestedPatch = replaceOp(fmt.Sprintf("/timeline/%d/end", i), math.Round(end*1000)/1000)
		}
		warnings = append(warnings, w)
	}

	return annotate(spec, errs, SeverityError, DefaultLimits()),
		annotate(spec, warnings, SeverityWarning, DefaultLimits())
}

// SourceAssetError reports an asset:// source that cannot be rendered.
// state is "missing", "expired" or the asset's status (e.g. "UPLOADING").
func SourceAssetError(alias, uri, state string) ValidationError {
	field := "sources." + alias
	e := ValidationError{Field: field}
	switch state {
	case "missing":
		e.Code = "ASSET_NOT_FOUND"
		e.Message = fmt.Sprintf("source %q: %s does not exist in this workspace; upload it again and use the returned asset:// URI", alias, uri)
	case "expired":
		e.Code = "ASSET_EXPIRED"
		e.Message = fmt.Sprintf("source %q: %s has expired; upload it again", alias, uri)
	default:
		e.Code = "ASSET_NOT_READY"
		e.Message = fmt.Sprintf("source %q: %s is in status %s (must be READY); finish the upload with complete_direct_upload or wait for it", alias, uri, state)
	}
	return Annotate(nil, []ValidationError{e})[0]
}

// SortedSourceNames returns spec.Sources keys in order, for stable output.
func SortedSourceNames(spec *TimelineSpec) []string {
	names := make([]string, 0, len(spec.Sources))
	for k := range spec.Sources {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func replaceOp(path string, value any) []jsonpatch.Operation {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return []jsonpatch.Operation{{Op: "replace", Path: path, Value: raw}}
}
