package schema

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cutspec/cutspec-cli/internal/apperr"
	"github.com/cutspec/cutspec-cli/internal/fontlib"
)

// validateAudioOverlays checks the audio_overlay tracks.
func validateAudioOverlays(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	for i, ao := range spec.AudioOverlay {
		if ao.TTS != nil {
			errs = append(errs, validateInlineTTS(spec, i, ao.TTS)...)
		} else if _, ok := spec.Sources[ao.Source]; !ok {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].source", i),
				Code:    "UNKNOWN_SOURCE",
				Message: fmt.Sprintf("audio_overlay #%d references unknown source %q", i+1, ao.Source),
			})
		}
		switch strings.ToLower(strings.TrimSpace(ao.Role)) {
		case "", "voiceover", "bgm":
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].role", i),
				Code:    "INVALID_AUDIO_ROLE",
				Message: fmt.Sprintf("audio_overlay #%d role %q must be voiceover or bgm", i+1, ao.Role),
			})
		}
		if ao.Volume != nil && (*ao.Volume < 0 || *ao.Volume > 5) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].volume", i),
				Code:    "INVALID_VOLUME",
				Message: fmt.Sprintf("audio_overlay #%d volume %.2f must be between 0 and 5", i+1, *ao.Volume),
			})
		}
		if ao.StartAt < 0 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].start_at", i),
				Code:    "INVALID_START_AT",
				Message: fmt.Sprintf("audio_overlay #%d start_at %.2f must be >= 0", i+1, ao.StartAt),
			})
		}
		switch ao.FitDuration {
		case "", "stretch_audio", "trim", "none":
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].fit_duration", i),
				Code:    "INVALID_FIT_DURATION",
				Message: fmt.Sprintf("audio_overlay #%d fit_duration %q must be stretch_audio, trim, or none", i+1, ao.FitDuration),
			})
		}
		if ao.FadeIn < 0 || ao.FadeOut < 0 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].fade_in", i),
				Code:    "INVALID_FADE",
				Message: fmt.Sprintf("audio_overlay #%d fade_in/fade_out must be >= 0", i+1),
			})
		}
	}
	return errs
}

// validateInlineTTS checks the tts block of audio_overlay track i.
func validateInlineTTS(spec *TimelineSpec, i int, tts *AudioTTSSpec) []ValidationError {
	var errs []ValidationError
	if strings.TrimSpace(tts.Text) == "" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("audio_overlay[%d].tts.text", i),
			Code:    "TTS_TEXT_REQUIRED",
			Message: fmt.Sprintf("audio_overlay #%d tts.text must not be empty", i+1),
		})
	}
	if msg := TTSInputsTooLong(tts.Text, tts.Instructions, tts.ReferenceText); msg != "" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("audio_overlay[%d].tts", i),
			Code:    "TTS_TEXT_TOO_LONG",
			Message: fmt.Sprintf("audio_overlay #%d tts: %s", i+1, msg),
		})
	}
	prov := strings.ToLower(strings.TrimSpace(tts.Provider))
	if prov != "" && prov != "auto" && prov != "fish_audio" && prov != "openai_compat" && prov != "dashscope" {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("audio_overlay[%d].tts.provider", i),
			Code:    "INVALID_TTS_PROVIDER",
			Message: fmt.Sprintf("audio_overlay #%d tts.provider %q must be auto, fish_audio, openai_compat, or dashscope", i+1, tts.Provider),
		})
	}
	if tts.Speed != 0 && (tts.Speed < 0.5 || tts.Speed > 2.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("audio_overlay[%d].tts.speed", i),
			Code:    "INVALID_TTS_SPEED",
			Message: fmt.Sprintf("audio_overlay #%d tts.speed %.2f must be between 0.5 and 2.0", i+1, tts.Speed),
		})
	}
	if ref := strings.TrimSpace(tts.ReferenceSource); ref != "" {
		if _, ok := spec.Sources[ref]; !ok {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].tts.reference_source", i),
				Code:    "UNKNOWN_SOURCE",
				Message: fmt.Sprintf("audio_overlay #%d tts.reference_source references unknown source %q", i+1, ref),
			})
		}
	}
	return errs
}

// validateCaptions checks captions, whether or not they are enabled.
func validateCaptions(ctx context.Context, cap *CaptionsSpec, urlValidator func(context.Context, string) error) []ValidationError {
	var errs []ValidationError
	// Enum values are matched like the renderer reads them: case- and
	// space-insensitive (captions.font is looked up the same way).
	switch strings.ToLower(strings.TrimSpace(cap.Engine)) {
	case "", "auto", "ass", "skia":
	default:
		errs = append(errs, ValidationError{
			Field:   "captions.engine",
			Code:    "INVALID_CAPTION_ENGINE",
			Message: fmt.Sprintf("captions.engine %q must be auto, ass, or skia", cap.Engine),
		})
	}
	if strings.TrimSpace(cap.Font) != "" {
		if _, ok := fontlib.Lookup(cap.Font); !ok {
			errs = append(errs, ValidationError{
				Field:   "captions.font",
				Code:    "UNKNOWN_CAPTION_FONT",
				Message: fmt.Sprintf("captions.font %q is not a bundled font; use one of %s, or pass your own font with captions.font_url", cap.Font, strings.Join(fontlib.IDs(), ", ")),
			})
		}
	}
	if cap.FontScale != 0 && (cap.FontScale < 0.5 || cap.FontScale > 2) {
		errs = append(errs, ValidationError{
			Field:   "captions.font_scale",
			Code:    "INVALID_FONT_SCALE",
			Message: fmt.Sprintf("captions.font_scale %g must be between 0.5 and 2.0", cap.FontScale),
		})
	}
	switch strings.ToLower(strings.TrimSpace(cap.Preset)) {
	case "", "clean", "boxed", "karaoke", "hormozi_pop", "minimal_karaoke", "clean_bold", "pill_box_emoji", "gradient_pop", "brand_pill":
	default:
		errs = append(errs, ValidationError{
			Field:   "captions.preset",
			Code:    "INVALID_CAPTION_PRESET",
			Message: fmt.Sprintf("captions.preset %q must be one of clean, boxed, karaoke, hormozi_pop, minimal_karaoke, clean_bold, pill_box_emoji, gradient_pop, brand_pill", cap.Preset),
		})
	}
	if cap.FontURL != nil && strings.TrimSpace(*cap.FontURL) != "" && urlValidator != nil {
		if err := urlValidator(ctx, *cap.FontURL); err != nil {
			errs = append(errs, ValidationError{
				Field:   "captions.font_url",
				Code:    "SSRF_BLOCKED",
				Message: "captions.font_url failed safety check: " + apperr.PublicOr(err, urlNotAllowed),
			})
		}
	}
	switch cap.Source {
	case "", "auto_asr", "words":
	default:
		errs = append(errs, ValidationError{
			Field:   "captions.source",
			Code:    "INVALID_CAPTION_SOURCE",
			Message: fmt.Sprintf("captions.source %q must be auto_asr or words", cap.Source),
		})
	}
	if cap.Enabled && cap.Source == "words" && len(cap.Words) == 0 {
		errs = append(errs, ValidationError{
			Field:   "captions.words",
			Code:    "EMPTY_CAPTION_WORDS",
			Message: "captions.source is \"words\" but captions.words is empty; provide word timings or use source \"auto_asr\"",
		})
	}
	if !validCaptionPosition(cap.Position) {
		errs = append(errs, ValidationError{
			Field:   "captions.position",
			Code:    "INVALID_CAPTION_POSITION",
			Message: fmt.Sprintf("captions.position %q must be top_center, middle_center, or bottom_center", cap.Position),
		})
	}
	switch cap.SafeZone {
	case "", "none", "tiktok_9_16", "reels_9_16", "shorts_9_16":
	default:
		errs = append(errs, ValidationError{
			Field:   "captions.safe_zone",
			Code:    "INVALID_SAFE_ZONE",
			Message: fmt.Sprintf("captions.safe_zone %q must be none, tiktok_9_16, reels_9_16, or shorts_9_16", cap.SafeZone),
		})
	}
	if cap.MaxWordsPerLine != 0 && (cap.MaxWordsPerLine < 1 || cap.MaxWordsPerLine > 20) {
		errs = append(errs, ValidationError{
			Field:   "captions.max_words_per_line",
			Code:    "INVALID_MAX_WORDS_PER_LINE",
			Message: fmt.Sprintf("captions.max_words_per_line %d must be between 1 and 20", cap.MaxWordsPerLine),
		})
	}
	if cap.HighlightColor != "" && !hexColorPattern.MatchString(cap.HighlightColor) {
		errs = append(errs, ValidationError{
			Field:   "captions.highlight_color",
			Code:    "INVALID_COLOR",
			Message: fmt.Sprintf("captions.highlight_color %q must be hex #RRGGBB or #RRGGBBAA", cap.HighlightColor),
		})
	}
	errs = append(errs, validateCaptionWords(cap.Words)...)
	return errs
}

// validateCaptionWords checks the caption word timings.
func validateCaptionWords(words []CaptionWord) []ValidationError {
	var errs []ValidationError
	for i, w := range words {
		if utf8.RuneCountInString(w.Word) > MaxCaptionWordLen {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("captions.words[%d].word", i),
				Code:    "TEXT_TOO_LONG",
				Message: fmt.Sprintf("captions.words[%d].word exceeds %d characters", i, MaxCaptionWordLen),
			})
		}
		if w.Start < 0 || w.End < w.Start {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("captions.words[%d]", i),
				Code:    "INVALID_WORD_TIMING",
				Message: fmt.Sprintf("captions.words[%d] (%q) has invalid timing [%.2f, %.2f]", i, w.Word, w.Start, w.End),
			})
		}
	}
	return errs
}
