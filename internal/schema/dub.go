package schema

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Dub limits (docs/DUBBING_ALIGNMENT.md).
const (
	MaxDubSegments       = 2000
	MaxDubSegmentTextLen = 1000
	MaxDubSpeakers       = 16
	MinDubMaxTempo       = 1.0
	MaxDubMaxTempo       = 1.3
)

// DubClipIndex returns the index of the timeline clip dubbed by spec.Dub, or -1.
func DubClipIndex(spec *TimelineSpec) int {
	if spec == nil || spec.Dub == nil {
		return -1
	}
	for i, c := range spec.Timeline {
		if c.Source == spec.Dub.Source {
			return i
		}
	}
	return -1
}

// HasDub reports whether spec dubs a clip.
func HasDub(spec *TimelineSpec) bool {
	return spec != nil && spec.Dub != nil && len(spec.Dub.Segments) > 0
}

// DubText returns every dub line's text joined by newlines (for safety scans and billing).
func DubText(d *DubSpec) string {
	if d == nil {
		return ""
	}
	parts := make([]string, 0, len(d.Segments))
	for _, s := range d.Segments {
		if t := strings.TrimSpace(s.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

func validateDub(spec *TimelineSpec) []ValidationError {
	d := spec.Dub
	if d == nil {
		return nil
	}
	var errs []ValidationError
	add := func(field, code, msg string, args ...any) {
		errs = append(errs, ValidationError{Field: field, Code: code, Message: fmt.Sprintf(msg, args...)})
	}

	src := strings.TrimSpace(d.Source)
	clipIdx := -1
	switch {
	case src == "":
		add("dub.source", "MISSING_DUB_SOURCE", "dub.source is required: the sources alias of the speech video to dub")
	case spec.Sources[src] == "":
		add("dub.source", "UNKNOWN_SOURCE", "dub.source references unknown source %q", src)
	default:
		var uses []int
		for i, c := range spec.Timeline {
			if c.Source == src {
				uses = append(uses, i)
			}
		}
		switch {
		case len(uses) == 0:
			add("dub.source", "DUB_CLIP_NOT_FOUND", "no timeline clip uses dub.source %q; add one clip with source %q", src, src)
		case len(uses) > 1:
			add("dub.source", "DUB_MULTIPLE_CLIPS", "dub.source %q is used by %d timeline clips; dubbing supports exactly one clip per source (use one clip covering the whole speech)", src, len(uses))
		case uses[0] != 0:
			add("dub.source", "DUB_CLIP_NOT_FIRST", "the dubbed clip (timeline[%d]) must be the first timeline clip", uses[0])
		default:
			clipIdx = uses[0]
		}
	}

	if clipIdx >= 0 {
		c := spec.Timeline[clipIdx]
		f := fmt.Sprintf("timeline[%d]", clipIdx)
		if c.Speed != nil && *c.Speed != 1 {
			add(f+".speed", "DUB_CLIP_UNSUPPORTED", "the dubbed clip cannot change speed; remove speed")
		}
		if c.Reverse {
			add(f+".reverse", "DUB_CLIP_UNSUPPORTED", "the dubbed clip cannot be reversed")
		}
		if c.FreezeEnd > 0 {
			add(f+".freeze_end", "DUB_CLIP_UNSUPPORTED", "the dubbed clip cannot use freeze_end")
		}
		if c.Avatar != nil && c.Avatar.Enabled {
			add(f+".avatar", "DUB_CLIP_UNSUPPORTED", "the dubbed clip cannot be an avatar clip")
		}
		if c.LipSync != nil && c.LipSync.Enabled && strings.TrimSpace(c.LipSync.AudioSource) != "" && c.LipSync.AudioSource != c.Source {
			add(f+".lip_sync.audio_source", "DUB_LIPSYNC_AUDIO", "leave lip_sync.audio_source empty on the dubbed clip: the dub track drives the lip-sync")
		}
	}

	if utf8.RuneCountInString(d.TargetLang) > 16 {
		add("dub.target_lang", "INVALID_DUB_TARGET_LANG", "dub.target_lang must be a short language code such as en")
	}

	n := len(d.Segments)
	switch {
	case n == 0:
		add("dub.segments", "EMPTY_DUB_SEGMENTS", "dub.segments is empty; get segments from plan_dub (POST /v1/media/dub-plan) and fill in each text")
	case n > MaxDubSegments:
		errs = append(errs, tooMany("dub.segments", n, MaxDubSegments))
	}
	seen := map[string]bool{}
	prevStart := -1.0
	for i, s := range d.Segments {
		if i >= MaxDubSegments {
			break
		}
		f := fmt.Sprintf("dub.segments[%d]", i)
		id := strings.TrimSpace(s.ID)
		if id == "" {
			add(f+".id", "MISSING_DUB_SEGMENT_ID", "%s.id is required", f)
		} else if seen[id] {
			add(f+".id", "DUPLICATE_DUB_SEGMENT_ID", "%s.id %q is used twice", f, id)
		}
		seen[id] = true
		text := strings.TrimSpace(s.Text)
		if text == "" {
			add(f+".text", "EMPTY_DUB_TEXT", "%s (%s) has no text; fill in the translation", f, id)
		} else if utf8.RuneCountInString(text) > MaxDubSegmentTextLen {
			add(f+".text", "TEXT_TOO_LONG", "%s.text exceeds %d characters", f, MaxDubSegmentTextLen)
		}
		if utf8.RuneCountInString(s.SourceText) > MaxDubSegmentTextLen*2 {
			add(f+".source_text", "TEXT_TOO_LONG", "%s.source_text exceeds %d characters", f, MaxDubSegmentTextLen*2)
		}
		if s.Start < 0 || s.End <= s.Start {
			add(f, "INVALID_DUB_TIMING", "%s (%s) timing [%.3f, %.3f] must satisfy 0 <= start < end", f, id, s.Start, s.End)
		}
		if s.Start < prevStart {
			add(f+".start", "DUB_SEGMENTS_UNSORTED", "dub.segments must be sorted by start (%s starts before the previous segment)", id)
		}
		prevStart = s.Start
		if s.SlotEnd != 0 && s.SlotEnd < s.End {
			add(f+".slot_end", "INVALID_DUB_SLOT", "%s.slot_end %.3f must be >= end %.3f", f, s.SlotEnd, s.End)
		}
		if s.Speaker < 0 || s.Speaker >= MaxDubSpeakers {
			add(f+".speaker", "INVALID_DUB_SPEAKER", "%s.speaker must be between 0 and %d", f, MaxDubSpeakers-1)
		}
		if clipIdx >= 0 {
			c := spec.Timeline[clipIdx]
			if s.Start < c.Start-0.05 || s.Start >= c.End {
				add(f, "DUB_SEGMENT_OUTSIDE_CLIP", "%s (%s) starts at %.3fs, outside the dubbed clip [%.3f, %.3f]; segment times are in source-video seconds", f, id, s.Start, c.Start, c.End)
			}
		}
	}

	if v := d.Voice; v != nil {
		mode := strings.ToLower(strings.TrimSpace(v.Mode))
		switch mode {
		case "", "clone", "preset":
		default:
			add("dub.voice.mode", "INVALID_DUB_VOICE_MODE", "dub.voice.mode %q must be clone or preset", v.Mode)
		}
		switch v.Provider {
		case "", "auto", "fish_audio", "openai_compat":
		default:
			add("dub.voice.provider", "INVALID_TTS_PROVIDER", "dub.voice.provider %q must be auto, fish_audio or openai_compat", v.Provider)
		}
		if mode != "preset" && v.Provider == "openai_compat" {
			add("dub.voice.provider", "DUB_CLONE_UNSUPPORTED", "voice cloning needs fish_audio; use voice.mode \"preset\" with openai_compat")
		}
		if mode != "preset" && strings.TrimSpace(v.Voice) != "" {
			add("dub.voice.voice", "DUB_VOICE_IGNORED", "dub.voice.voice is only used with voice.mode \"preset\"")
		}
	}

	if ft := d.Fit; ft != nil {
		if ft.MaxTempo != nil && (*ft.MaxTempo < MinDubMaxTempo || *ft.MaxTempo > MaxDubMaxTempo) {
			add("dub.fit.max_tempo", "INVALID_DUB_MAX_TEMPO", "dub.fit.max_tempo %.2f must be between %.1f and %.1f", *ft.MaxTempo, MinDubMaxTempo, MaxDubMaxTempo)
		}
		switch ft.Overflow {
		case "", "spill", "fail":
		default:
			add("dub.fit.overflow", "INVALID_DUB_OVERFLOW", "dub.fit.overflow %q must be spill or fail", ft.Overflow)
		}
	}
	return errs
}
