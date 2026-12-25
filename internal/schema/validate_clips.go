package schema

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// validateClips checks every timeline clip on its own; validateClipTiming checks
// how they fit together.
func validateClips(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	if len(spec.Timeline) == 0 {
		errs = append(errs, ValidationError{
			Field:   "timeline",
			Code:    "EMPTY_TIMELINE",
			Message: "timeline must contain at least one clip",
		})
		return errs
	}
	for i := range spec.Timeline {
		errs = append(errs, validateClip(spec, i)...)
	}
	return errs
}

// validateClip checks timeline clip i.
func validateClip(spec *TimelineSpec, i int) []ValidationError {
	clip := spec.Timeline[i]
	clipNum := i + 1
	var errs []ValidationError
	if _, ok := spec.Sources[clip.Source]; !ok {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].source", i),
			Code:    "UNKNOWN_SOURCE",
			Message: fmt.Sprintf("Clip #%d references unknown source %q", clipNum, clip.Source),
		})
	}
	if clip.Start < 0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].start", i),
			Code:    "INVALID_CLIP_START",
			Message: fmt.Sprintf("Clip #%d start time (%.2fs) must be >= 0", clipNum, clip.Start),
		})
	}
	if clip.End <= clip.Start {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].end", i),
			Code:    "INVALID_CLIP_RANGE",
			Message: fmt.Sprintf("Clip #%d end time (%.2fs) must be greater than start time (%.2fs)", clipNum, clip.End, clip.Start),
		})
	}
	if !IsValidCropSpec(clip.Crop) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].crop", i),
			Code:    "INVALID_CROP",
			Message: fmt.Sprintf("Clip #%d crop %q is invalid; %s", clipNum, clip.Crop, cropHint),
		})
	}
	if clip.Speed != nil && (*clip.Speed < 0.25 || *clip.Speed > 4.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].speed", i),
			Code:    "INVALID_SPEED",
			Message: fmt.Sprintf("Clip #%d speed %.2f must be between 0.25 and 4.0", clipNum, *clip.Speed),
		})
	}
	if clip.Volume != nil && (*clip.Volume < 0 || *clip.Volume > 5.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].volume", i),
			Code:    "INVALID_VOLUME",
			Message: fmt.Sprintf("Clip #%d volume %.2f must be between 0 and 5.0", clipNum, *clip.Volume),
		})
	}
	if clip.FreezeEnd < 0 || clip.FreezeEnd > 15 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].freeze_end", i),
			Code:    "INVALID_FREEZE_END",
			Message: fmt.Sprintf("Clip #%d freeze_end %.2fs must be between 0 and 15", clipNum, clip.FreezeEnd),
		})
	}
	for j, fx := range clip.AudioEffects {
		switch strings.ToLower(strings.TrimSpace(fx)) {
		case "denoise", "telephone", "echo", "bass_boost", "podcast_voice":
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].audio_effects[%d]", i, j),
				Code:    "INVALID_AUDIO_EFFECT",
				Message: fmt.Sprintf("Clip #%d audio_effects[%d] %q is unsupported; allowed: denoise, telephone, echo, bass_boost, podcast_voice", clipNum, j, fx),
			})
		}
	}
	errs = append(errs, validateClipBlurRegions(i, clip)...)
	switch strings.ToLower(strings.TrimSpace(clip.Motion)) {
	case "", "none", "zoom_in", "zoom_out", "pan_left", "pan_right":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].motion", i),
			Code:    "INVALID_MOTION",
			Message: fmt.Sprintf("Clip #%d motion %q must be none, zoom_in, zoom_out, pan_left, or pan_right", clipNum, clip.Motion),
		})
	}
	if clip.Transform != nil {
		switch clip.Transform.Rotate {
		case 0, 90, 180, 270:
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].transform.rotate", i),
				Code:    "INVALID_ROTATE",
				Message: fmt.Sprintf("Clip #%d transform.rotate %d must be 0, 90, 180, or 270", clipNum, clip.Transform.Rotate),
			})
		}
	}
	if clip.ColorGrade != nil {
		errs = append(errs, validateClipColorGrade(spec, i, clip.ColorGrade)...)
	}
	if clip.AudioFadeIn < 0 || clip.AudioFadeIn > 30 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].audio_fade_in", i),
			Code:    "INVALID_AUDIO_FADE",
			Message: fmt.Sprintf("Clip #%d audio_fade_in %.2fs must be between 0 and 30", clipNum, clip.AudioFadeIn),
		})
	}
	if clip.AudioFadeOut < 0 || clip.AudioFadeOut > 30 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].audio_fade_out", i),
			Code:    "INVALID_AUDIO_FADE",
			Message: fmt.Sprintf("Clip #%d audio_fade_out %.2fs must be between 0 and 30", clipNum, clip.AudioFadeOut),
		})
	}
	if clip.AudioLeadIn < 0 || clip.AudioLeadIn > 10 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].audio_lead_in", i),
			Code:    "INVALID_AUDIO_CUT",
			Message: fmt.Sprintf("Clip #%d audio_lead_in %.2fs must be between 0 and 10", clipNum, clip.AudioLeadIn),
		})
	}
	if clip.AudioTailOut < 0 || clip.AudioTailOut > 10 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].audio_tail_out", i),
			Code:    "INVALID_AUDIO_CUT",
			Message: fmt.Sprintf("Clip #%d audio_tail_out %.2fs must be between 0 and 10", clipNum, clip.AudioTailOut),
		})
	}
	if clip.BackgroundRemoval != nil && clip.BackgroundRemoval.Enabled {
		bg := strings.ToLower(strings.TrimSpace(clip.BackgroundRemoval.Background))
		if bg != "" && bg != "transparent" && bg != "blur" && !(len(bg) == 7 && hexColorPattern.MatchString(bg)) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].background_removal.background", i),
				Code:    "INVALID_BACKGROUND_REMOVAL",
				Message: fmt.Sprintf("Clip #%d background_removal.background %q must be transparent, blur, or #RRGGBB", clipNum, clip.BackgroundRemoval.Background),
			})
		}
	}
	if clip.Avatar != nil && clip.Avatar.Enabled {
		errs = append(errs, validateClipAvatar(i, clip)...)
	}
	if clip.LipSync != nil && clip.LipSync.Enabled {
		errs = append(errs, validateClipLipSync(spec, i, clip.LipSync)...)
	}
	if clip.SubtitleRemoval != nil && clip.SubtitleRemoval.Enabled {
		errs = append(errs, validateClipSubtitleRemoval(i, clip.SubtitleRemoval)...)
	}
	if clip.TransitionOut != nil {
		errs = append(errs, validateClipTransition(spec, i)...)
	}
	return errs
}

// validateClipBlurRegions checks the blur_regions of clip i.
func validateClipBlurRegions(i int, clip ClipSpec) []ValidationError {
	clipNum := i + 1
	var errs []ValidationError
	for j, br := range clip.BlurRegions {
		if br.X < 0 || br.X > 1 || br.Y < 0 || br.Y > 1 || br.Width <= 0 || br.Width > 1 || br.Height <= 0 || br.Height > 1 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].blur_regions[%d]", i, j),
				Code:    "INVALID_BLUR_REGION",
				Message: fmt.Sprintf("Clip #%d blur_regions[%d] x/y must be in [0,1] and width/height in (0,1]", clipNum, j),
			})
		} else if br.X+br.Width > 1+1e-6 || br.Y+br.Height > 1+1e-6 {
			// Out-of-frame regions would be clipped to nothing and the
			// privacy area would silently stay unblurred.
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].blur_regions[%d]", i, j),
				Code:    "BLUR_REGION_OUT_OF_FRAME",
				Message: fmt.Sprintf("Clip #%d blur_regions[%d] must stay inside the frame: x+width (%.3f) and y+height (%.3f) must be <= 1", clipNum, j, br.X+br.Width, br.Y+br.Height),
			})
		}
		if br.Mode != "" {
			switch strings.ToLower(strings.TrimSpace(br.Mode)) {
			case "blur", "pixelate":
			default:
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("timeline[%d].blur_regions[%d].mode", i, j),
					Code:    "INVALID_BLUR_MODE",
					Message: fmt.Sprintf("Clip #%d blur_regions[%d].mode %q must be blur or pixelate", clipNum, j, br.Mode),
				})
			}
		}
		if br.Strength != 0 && (br.Strength < 2 || br.Strength > 40) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].blur_regions[%d].strength", i, j),
				Code:    "INVALID_BLUR_STRENGTH",
				Message: fmt.Sprintf("Clip #%d blur_regions[%d].strength %d must be between 2 and 40", clipNum, j, br.Strength),
			})
		}
	}
	return errs
}

// validateClipColorGrade checks the color_grade of clip i.
func validateClipColorGrade(spec *TimelineSpec, i int, cg *ColorGradeSpec) []ValidationError {
	clipNum := i + 1
	var errs []ValidationError
	if cg.Brightness != nil && (*cg.Brightness < -1.0 || *cg.Brightness > 1.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].color_grade.brightness", i),
			Code:    "INVALID_COLOR_GRADE",
			Message: fmt.Sprintf("Clip #%d color_grade.brightness %.2f must be between -1.0 and 1.0", clipNum, *cg.Brightness),
		})
	}
	if cg.Contrast != nil && (*cg.Contrast < 0 || *cg.Contrast > 3.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].color_grade.contrast", i),
			Code:    "INVALID_COLOR_GRADE",
			Message: fmt.Sprintf("Clip #%d color_grade.contrast %.2f must be between 0 and 3.0", clipNum, *cg.Contrast),
		})
	}
	if cg.Saturation != nil && (*cg.Saturation < 0 || *cg.Saturation > 3.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].color_grade.saturation", i),
			Code:    "INVALID_COLOR_GRADE",
			Message: fmt.Sprintf("Clip #%d color_grade.saturation %.2f must be between 0 and 3.0", clipNum, *cg.Saturation),
		})
	}
	if cg.Sharpen != nil && (*cg.Sharpen < 0 || *cg.Sharpen > 2.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].color_grade.sharpen", i),
			Code:    "INVALID_COLOR_GRADE",
			Message: fmt.Sprintf("Clip #%d color_grade.sharpen %.2f must be between 0 and 2.0", clipNum, *cg.Sharpen),
		})
	}
	if strings.TrimSpace(cg.LUTSource) != "" {
		if _, ok := spec.Sources[cg.LUTSource]; !ok {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].color_grade.lut_source", i),
				Code:    "UNKNOWN_SOURCE",
				Message: fmt.Sprintf("Clip #%d color_grade.lut_source %q is missing from sources", clipNum, cg.LUTSource),
			})
		}
	}
	return errs
}

// validateClipAvatar checks the enabled avatar of clip i.
func validateClipAvatar(i int, clip ClipSpec) []ValidationError {
	clipNum := i + 1
	var errs []ValidationError
	avModel := strings.ToLower(strings.TrimSpace(clip.Avatar.Model))
	if avModel != "" && avModel != "minimax_h3" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].avatar.model", i),
			Code:    "INVALID_AVATAR_MODEL",
			Message: fmt.Sprintf("Clip #%d avatar.model %q is unsupported (allowed: minimax_h3)", clipNum, clip.Avatar.Model),
		})
	}
	if strings.TrimSpace(clip.Avatar.Prompt) == "" && strings.TrimSpace(clip.Avatar.Speech) == "" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].avatar", i),
			Code:    "AVATAR_PROMPT_REQUIRED",
			Message: fmt.Sprintf("Clip #%d avatar requires either prompt or speech", clipNum),
		})
	}
	for _, f := range []struct {
		name, val string
		max       int
	}{
		{"prompt", clip.Avatar.Prompt, MaxAvatarPromptLen},
		{"speech", clip.Avatar.Speech, MaxAvatarSpeechLen},
		{"voice_style", clip.Avatar.VoiceStyle, MaxAvatarVoiceStyleLen},
	} {
		if n := utf8.RuneCountInString(f.val); n > f.max {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].avatar.%s", i, f.name),
				Code:    "AVATAR_TEXT_TOO_LONG",
				Message: fmt.Sprintf("Clip #%d avatar.%s is %d characters; the limit is %d", clipNum, f.name, n, f.max),
			})
		}
	}
	if clip.End-clip.Start > 12.0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].end", i),
			Code:    "AVATAR_DURATION_EXCEEDED",
			Message: fmt.Sprintf("Clip #%d avatar duration %.2fs exceeds MiniMax-H3 single-clip limit of 12.0s (split into multiple clips)", clipNum, clip.End-clip.Start),
		})
	}
	if clip.Avatar.Width != 0 && (clip.Avatar.Width < 320 || clip.Avatar.Width > 1280) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].avatar.width", i),
			Code:    "INVALID_AVATAR_DIMENSIONS",
			Message: fmt.Sprintf("Clip #%d avatar.width must be between 320 and 1280", clipNum),
		})
	}
	if clip.Avatar.Height != 0 && (clip.Avatar.Height < 320 || clip.Avatar.Height > 1280) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].avatar.height", i),
			Code:    "INVALID_AVATAR_DIMENSIONS",
			Message: fmt.Sprintf("Clip #%d avatar.height must be between 320 and 1280", clipNum),
		})
	}
	return errs
}

// validateClipLipSync checks the enabled lip_sync of clip i.
func validateClipLipSync(spec *TimelineSpec, i int, ls *LipSyncSpec) []ValidationError {
	clipNum := i + 1
	var errs []ValidationError
	if strings.TrimSpace(ls.AudioSource) == "" && i == DubClipIndex(spec) {
		// The dubbed clip's lip-sync is driven by the dub voice track.
	} else if strings.TrimSpace(ls.AudioSource) == "" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].lip_sync.audio_source", i),
			Code:    "MISSING_AUDIO_SOURCE",
			Message: fmt.Sprintf("Clip #%d lip_sync.audio_source is required when lip_sync is enabled (name of the driving audio in sources)", clipNum),
		})
	} else if _, ok := spec.Sources[ls.AudioSource]; !ok {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].lip_sync.audio_source", i),
			Code:    "UNKNOWN_AUDIO_SOURCE",
			Message: fmt.Sprintf("Clip #%d lip_sync.audio_source %q is missing from sources", clipNum, ls.AudioSource),
		})
	}
	// The dubbed clip is lip-synced in short chunks, so its length does not matter.
	if ls.Model == "studio" && i != DubClipIndex(spec) {
		if d := spec.Timeline[i].End - spec.Timeline[i].Start; d > MaxStudioLipSyncSec {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].end", i),
				Code:    "LIPSYNC_DURATION_EXCEEDED",
				Message: fmt.Sprintf("Clip #%d is %.2fs long; lip_sync.model \"studio\" handles clips up to %.0fs (split it into multiple clips)", clipNum, d, MaxStudioLipSyncSec),
			})
		}
	}
	switch ls.Model {
	case "", "fast", "quality", "studio":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].lip_sync.model", i),
			Code:    "INVALID_LIPSYNC_MODEL",
			Message: fmt.Sprintf("Clip #%d lip_sync.model %q must be fast, quality, or studio", clipNum, ls.Model),
		})
	}
	return errs
}

// validateClipSubtitleRemoval checks the enabled subtitle_removal of clip i.
func validateClipSubtitleRemoval(i int, sr *SubtitleRemovalSpec) []ValidationError {
	clipNum := i + 1
	var errs []ValidationError
	detect := strings.ToLower(strings.TrimSpace(sr.Detect))
	if detect != "" && detect != "auto" && detect != "regions" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].subtitle_removal.detect", i),
			Code:    "INVALID_SUBTITLE_REMOVAL_DETECT",
			Message: fmt.Sprintf("Clip #%d subtitle_removal.detect %q must be auto or regions", clipNum, sr.Detect),
		})
	}
	band := strings.ToLower(strings.TrimSpace(sr.Band))
	if band != "" && band != "lower" && band != "upper" && band != "full" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].subtitle_removal.band", i),
			Code:    "INVALID_SUBTITLE_REMOVAL_BAND",
			Message: fmt.Sprintf("Clip #%d subtitle_removal.band %q must be lower, upper, or full", clipNum, sr.Band),
		})
	}
	if sr.DilatePx != nil && (*sr.DilatePx < 0 || *sr.DilatePx > 40) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].subtitle_removal.dilate_px", i),
			Code:    "INVALID_SUBTITLE_REMOVAL_DILATE",
			Message: fmt.Sprintf("Clip #%d subtitle_removal.dilate_px %d must be between 0 and 40", clipNum, *sr.DilatePx),
		})
	}
	if detect == "regions" && len(sr.Regions) == 0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions", i),
			Code:    "MISSING_SUBTITLE_REMOVAL_REGIONS",
			Message: fmt.Sprintf("Clip #%d subtitle_removal.regions is required when detect is \"regions\"", clipNum),
		})
	}
	for ri, reg := range sr.Regions {
		if reg.X < 0 || reg.X >= 1 || reg.Y < 0 || reg.Y >= 1 || reg.Width <= 0 || reg.Height <= 0 || reg.X+reg.Width > 1.001 || reg.Y+reg.Height > 1.001 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions[%d]", i, ri),
				Code:    "INVALID_SUBTITLE_REMOVAL_REGION",
				Message: fmt.Sprintf("Clip #%d subtitle_removal.regions[%d] must have normalized coordinates within [0,1]", clipNum, ri),
			})
		}
		if reg.Start != nil && *reg.Start < 0 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions[%d].start", i, ri),
				Code:    "INVALID_SUBTITLE_REMOVAL_TIME",
				Message: fmt.Sprintf("Clip #%d subtitle_removal.regions[%d].start must be >= 0", clipNum, ri),
			})
		}
		if reg.End != nil {
			st := 0.0
			if reg.Start != nil {
				st = *reg.Start
			}
			if *reg.End <= st {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions[%d].end", i, ri),
					Code:    "INVALID_SUBTITLE_REMOVAL_TIME",
					Message: fmt.Sprintf("Clip #%d subtitle_removal.regions[%d].end must be greater than start", clipNum, ri),
				})
			}
		}
	}
	return errs
}

// validateClipTransition checks the transition_out of clip i.
func validateClipTransition(spec *TimelineSpec, i int) []ValidationError {
	clip := spec.Timeline[i]
	clipNum := i + 1
	var errs []ValidationError
	if !IsValidTransitionType(clip.TransitionOut.Type) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].transition_out.type", i),
			Code:    "INVALID_TRANSITION_TYPE",
			Message: fmt.Sprintf("Clip #%d transition_out.type %q is unsupported", clipNum, clip.TransitionOut.Type),
		})
	}
	if clip.TransitionOut.Duration < 0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("timeline[%d].transition_out.duration", i),
			Code:    "INVALID_TRANSITION_DURATION",
			Message: fmt.Sprintf("Clip #%d transition_out.duration must be >= 0", clipNum),
		})
	} else if clip.TransitionOut.Duration > 0 && i < len(spec.Timeline)-1 {
		curDur := ClipEffectiveDuration(clip)
		nextDur := ClipEffectiveDuration(spec.Timeline[i+1])
		if curDur > 0 && nextDur > 0 && (clip.TransitionOut.Duration >= curDur || clip.TransitionOut.Duration >= nextDur) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].transition_out.duration", i),
				Code:    "TRANSITION_TOO_LONG",
				Message: fmt.Sprintf("Clip #%d transition_out.duration (%.2fs) must be shorter than both clip #%d (%.2fs) and clip #%d (%.2fs)", clipNum, clip.TransitionOut.Duration, clipNum, curDur, clipNum+1, nextDur),
			})
		}
	}
	return errs
}

// validateClipTiming checks the timing between clips: stacked transitions and the
// total duration.
func validateClipTiming(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	// Adjacent transitions overlap the same clip from both sides: the
	// incoming and outgoing xfade together must fit inside each middle clip.
	for i := 1; i < len(spec.Timeline)-1; i++ {
		prev, cur := spec.Timeline[i-1], spec.Timeline[i]
		if prev.TransitionOut == nil || cur.TransitionOut == nil {
			continue
		}
		in, out := prev.TransitionOut.Duration, cur.TransitionOut.Duration
		curDur := ClipEffectiveDuration(cur)
		if in > 0 && out > 0 && curDur > 0 && in+out >= curDur {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].transition_out.duration", i),
				Code:    "TRANSITIONS_OVERLAP",
				Message: fmt.Sprintf("Clip #%d (%.2fs) is consumed by its incoming (%.2fs) and outgoing (%.2fs) transitions; their sum must be shorter than the clip", i+1, curDur, in, out),
			})
		}
	}
	if total := TotalDurationSeconds(spec); total > MaxTotalDurationSec {
		errs = append(errs, ValidationError{
			Field:   "timeline",
			Code:    "DURATION_LIMIT_EXCEEDED",
			Message: fmt.Sprintf("total rendered duration %.1fs exceeds the %.0fs limit; split the edit into several renders", total, MaxTotalDurationSec),
		})
	}
	return errs
}
