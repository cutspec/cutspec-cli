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
	MaxDubTextLen        = 200000 // all segments; an hour of speech is about 60k characters
	MaxDubSpeakers       = 16
	MinDubMaxTempo       = 1.0
	MaxDubMaxTempo       = 1.3
	MaxDubMaxStretch     = 1.5
	MaxDubPauses         = 20
	MaxDubFaceSpans      = 2000 // per speaker
	MaxDubFaceReach      = 0.25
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

	if len(d.Segments) == 0 {
		add("dub.segments", "EMPTY_DUB_SEGMENTS", "dub.segments is empty; get segments from plan_dub (POST /v1/media/dub-plan) and fill in each text")
	}
	if n := utf8.RuneCountInString(DubText(d)); n > MaxDubTextLen {
		add("dub.segments", "TEXT_TOO_LONG", "dub.segments have %d characters of text in total; at most %d are allowed", n, MaxDubTextLen)
	}
	seen := map[string]bool{}
	prevStart := -1.0
	for i, s := range d.Segments {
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
		if len(s.Pauses) > MaxDubPauses {
			errs = append(errs, tooMany(f+".pauses", len(s.Pauses), MaxDubPauses))
		}
		prevPause := s.Start
		for j, p := range s.Pauses {
			if p.At < prevPause || p.Resume <= p.At || p.Resume > s.End {
				add(fmt.Sprintf("%s.pauses[%d]", f, j), "INVALID_DUB_PAUSE", "%s.pauses[%d] [%.3f, %.3f] must be sorted, inside the segment and have resume > at", f, j, p.At, p.Resume)
				break
			}
			prevPause = p.Resume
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

	if d.Voice != nil {
		errs = append(errs, validateDubVoice("dub.voice", d.Voice)...)
	}
	seenSpk := map[int]bool{}
	for i, sp := range d.Speakers {
		f := fmt.Sprintf("dub.speakers[%d]", i)
		if sp.ID < 0 || sp.ID >= MaxDubSpeakers {
			add(f+".id", "INVALID_DUB_SPEAKER", "%s.id must be between 0 and %d", f, MaxDubSpeakers-1)
		} else if seenSpk[sp.ID] {
			add(f+".id", "DUPLICATE_DUB_SPEAKER", "%s.id %d is listed twice", f, sp.ID)
		}
		seenSpk[sp.ID] = true
		if sp.Voice == nil && sp.Face == nil && len(sp.Faces) == 0 && !sp.OffScreen {
			add(f, "EMPTY_DUB_SPEAKER", "%s needs a voice, faces, a face or off_screen", f)
		}
		if sp.OffScreen && (sp.Face != nil || len(sp.Faces) > 0) {
			add(f+".off_screen", "DUB_OFF_SCREEN_WITH_FACE", "%s is off_screen and has a face: keep one of them", f)
		}
		if len(sp.Faces) > MaxDubFaceSpans {
			errs = append(errs, tooMany(f+".faces", len(sp.Faces), MaxDubFaceSpans))
		}
		for j, fs := range sp.Faces {
			if fs.Start < 0 || fs.End <= fs.Start || fs.X < 0 || fs.X > 1 || fs.Y < 0 || fs.Y > 1 || fs.R < 0 || fs.R > MaxDubFaceReach {
				add(fmt.Sprintf("%s.faces[%d]", f, j), "INVALID_DUB_FACE", "%s.faces[%d] needs 0 <= start < end (source seconds), x and y between 0 and 1 and r at most %.2f", f, j, MaxDubFaceReach)
				break
			}
		}
		if sp.Voice != nil {
			errs = append(errs, validateDubVoice(f+".voice", sp.Voice)...)
		}
		if fc := sp.Face; fc != nil && (fc.X < 0 || fc.X > 1 || fc.Y < 0 || fc.Y > 1) {
			add(f+".face", "INVALID_DUB_FACE", "%s.face x and y are fractions of the frame between 0 and 1", f)
		}
		if (sp.Face != nil || len(sp.Faces) > 0) && clipIdx >= 0 &&
			spec.Timeline[clipIdx].LipSync != nil && spec.Timeline[clipIdx].LipSync.Enabled &&
			strings.HasPrefix(strings.ToLower(strings.TrimSpace(spec.Timeline[clipIdx].Crop)), "auto_reframe") {
			// Reframing crops the frame before lip-sync, so face points would
			// no longer match the picture.
			add(f+".face", "DUB_FACE_WITH_REFRAME", "%s: face and faces cannot be used when the dubbed clip uses auto_reframe crop with lip_sync", f)
		}
	}

	if ft := d.Fit; ft != nil {
		if ft.MaxTempo != nil && (*ft.MaxTempo < MinDubMaxTempo || *ft.MaxTempo > MaxDubMaxTempo) {
			add("dub.fit.max_tempo", "INVALID_DUB_MAX_TEMPO", "dub.fit.max_tempo %.2f must be between %.1f and %.1f", *ft.MaxTempo, MinDubMaxTempo, MaxDubMaxTempo)
		}
		switch ft.Overflow {
		case "", "spill", "fail", "stretch_video":
		default:
			add("dub.fit.overflow", "INVALID_DUB_OVERFLOW", "dub.fit.overflow %q must be spill, stretch_video or fail", ft.Overflow)
		}
		if ft.MaxStretch != nil && (*ft.MaxStretch < 1 || *ft.MaxStretch > MaxDubMaxStretch) {
			add("dub.fit.max_stretch", "INVALID_DUB_MAX_STRETCH", "dub.fit.max_stretch %.2f must be between 1.0 and %.1f", *ft.MaxStretch, MaxDubMaxStretch)
		}
	}
	return errs
}

func validateDubVoice(field string, v *DubVoice) []ValidationError {
	var errs []ValidationError
	add := func(f, code, msg string, args ...any) {
		errs = append(errs, ValidationError{Field: f, Code: code, Message: fmt.Sprintf(msg, args...)})
	}
	mode := strings.ToLower(strings.TrimSpace(v.Mode))
	switch mode {
	case "", "clone", "preset":
	default:
		add(field+".mode", "INVALID_DUB_VOICE_MODE", "%s.mode %q must be clone or preset", field, v.Mode)
	}
	switch v.Provider {
	case "", "auto", "fish_audio", "openai_compat", "dashscope":
	default:
		add(field+".provider", "INVALID_TTS_PROVIDER", "%s.provider %q must be auto, fish_audio, openai_compat or dashscope", field, v.Provider)
	}
	if mode != "preset" && v.Provider == "openai_compat" {
		add(field+".provider", "DUB_CLONE_UNSUPPORTED", "voice cloning needs fish_audio or dashscope; use %s.mode \"preset\" with openai_compat", field)
	}
	return errs
}
