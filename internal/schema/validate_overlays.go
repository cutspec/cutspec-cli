package schema

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// validateSplitScreen checks split_screen, which must be set.
func validateSplitScreen(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	ss := spec.SplitScreen
	switch strings.ToLower(strings.TrimSpace(ss.Layout)) {
	case "vertical", "horizontal":
	default:
		errs = append(errs, ValidationError{
			Field:   "split_screen.layout",
			Code:    "INVALID_SPLIT_LAYOUT",
			Message: fmt.Sprintf("split_screen.layout %q must be vertical or horizontal", ss.Layout),
		})
	}
	if _, ok := spec.Sources[ss.SecondarySource]; !ok {
		errs = append(errs, ValidationError{
			Field:   "split_screen.secondary_source",
			Code:    "UNKNOWN_SOURCE",
			Message: fmt.Sprintf("split_screen.secondary_source %q is missing from sources", ss.SecondarySource),
		})
	}
	if !IsValidCropSpec(ss.SecondaryCrop) {
		errs = append(errs, ValidationError{
			Field:   "split_screen.secondary_crop",
			Code:    "INVALID_CROP",
			Message: fmt.Sprintf("split_screen.secondary_crop %q is invalid; %s", ss.SecondaryCrop, cropHint),
		})
	}
	if ss.SecondaryStart < 0 {
		errs = append(errs, ValidationError{
			Field:   "split_screen.secondary_start",
			Code:    "INVALID_SPLIT_START",
			Message: "split_screen.secondary_start must be >= 0",
		})
	}
	if ss.Ratio != nil && (*ss.Ratio < 0.2 || *ss.Ratio > 0.8) {
		errs = append(errs, ValidationError{
			Field:   "split_screen.ratio",
			Code:    "INVALID_SPLIT_RATIO",
			Message: fmt.Sprintf("split_screen.ratio %.2f must be between 0.2 and 0.8", *ss.Ratio),
		})
	}
	return errs
}

// validateOverlays checks the visual overlays (B-Roll / PiP / Logo).
func validateOverlays(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	outW, outH := 0, 0
	resMatch := resolutionPattern.FindStringSubmatch(spec.Output.Resolution)
	if resMatch != nil {
		outW, _ = strconv.Atoi(resMatch[1])
		outH, _ = strconv.Atoi(resMatch[2])
	}
	for i, ov := range spec.Overlays {
		errs = append(errs, validateOverlay(spec, i, ov, outW, outH)...)
	}
	return errs
}

// validateOverlay checks visual overlay i. outW and outH are 0 when the output
// resolution is invalid.
func validateOverlay(spec *TimelineSpec, i int, ov OverlaySpec, outW, outH int) []ValidationError {
	var errs []ValidationError
	if _, ok := spec.Sources[ov.Source]; !ok {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].source", i),
			Code:    "UNKNOWN_SOURCE",
			Message: fmt.Sprintf("overlays[%d] references unknown source %q", i, ov.Source),
		})
	}
	if ov.Start < 0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].start", i),
			Code:    "INVALID_OVERLAY_START",
			Message: fmt.Sprintf("overlays[%d].start (%.2fs) must be >= 0", i, ov.Start),
		})
	}
	if ov.End <= ov.Start {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].end", i),
			Code:    "INVALID_OVERLAY_RANGE",
			Message: fmt.Sprintf("overlays[%d].end (%.2fs) must be greater than start (%.2fs)", i, ov.End, ov.Start),
		})
	}
	switch strings.ToLower(strings.TrimSpace(ov.Position)) {
	case "", "top_left", "top_right", "bottom_left", "bottom_right", "center", "custom":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].position", i),
			Code:    "INVALID_OVERLAY_POSITION",
			Message: fmt.Sprintf("overlays[%d].position %q is unsupported", i, ov.Position),
		})
	}
	if strings.EqualFold(strings.TrimSpace(ov.Position), "custom") {
		if ov.X == nil || ov.Y == nil {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("overlays[%d]", i),
				Code:    "MISSING_OVERLAY_COORDS",
				Message: fmt.Sprintf("overlays[%d].position \"custom\" requires both x and y (pixels from the top-left corner)", i),
			})
		} else if outW > 0 && outH > 0 && (*ov.X < -outW || *ov.X > outW || *ov.Y < -outH || *ov.Y > outH) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("overlays[%d]", i),
				Code:    "INVALID_OVERLAY_COORDS",
				Message: fmt.Sprintf("overlays[%d] x=%d y=%d must be within -%d..%d and -%d..%d for a %dx%d output", i, *ov.X, *ov.Y, outW, outW, outH, outH, outW, outH),
			})
		}
	}
	if ov.Scale != nil && (*ov.Scale < 0.05 || *ov.Scale > 1.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].scale", i),
			Code:    "INVALID_OVERLAY_SCALE",
			Message: fmt.Sprintf("overlays[%d].scale %.2f must be between 0.05 and 1.0", i, *ov.Scale),
		})
	}
	if ov.Opacity != nil && (*ov.Opacity < 0 || *ov.Opacity > 1.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].opacity", i),
			Code:    "INVALID_OVERLAY_OPACITY",
			Message: fmt.Sprintf("overlays[%d].opacity %.2f must be between 0 and 1.0", i, *ov.Opacity),
		})
	}
	if ov.Margin != nil && (*ov.Margin < 0 || *ov.Margin > 400) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].margin", i),
			Code:    "INVALID_OVERLAY_MARGIN",
			Message: fmt.Sprintf("overlays[%d].margin %d must be between 0 and 400", i, *ov.Margin),
		})
	}
	if ov.SourceStart < 0 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].source_start", i),
			Code:    "INVALID_OVERLAY_SOURCE_START",
			Message: fmt.Sprintf("overlays[%d].source_start %.2f must be >= 0", i, ov.SourceStart),
		})
	}
	if ov.ChromaKey != nil {
		errs = append(errs, validateChromaKey(i, ov.ChromaKey)...)
	}
	errs = append(errs, validateOverlayStyle(i, ov)...)
	if ov.BackgroundRemoval != nil && ov.BackgroundRemoval.Enabled {
		bg := strings.ToLower(strings.TrimSpace(ov.BackgroundRemoval.Background))
		if bg != "" && bg != "transparent" && bg != "blur" && !(len(bg) == 7 && hexColorPattern.MatchString(bg)) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("overlays[%d].background_removal.background", i),
				Code:    "INVALID_BACKGROUND_REMOVAL",
				Message: fmt.Sprintf("overlays[%d].background_removal.background %q must be transparent, blur, or #RRGGBB", i, ov.BackgroundRemoval.Background),
			})
		}
	}
	return errs
}

// validateChromaKey checks the chroma_key of overlay i.
func validateChromaKey(i int, ck *ChromaKeySpec) []ValidationError {
	var errs []ValidationError
	if c := strings.TrimSpace(ck.Color); c != "" && (len(c) != 7 || !hexColorPattern.MatchString(c)) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].chroma_key.color", i),
			Code:    "INVALID_CHROMA_KEY",
			Message: fmt.Sprintf("overlays[%d].chroma_key.color %q must be #RRGGBB", i, ck.Color),
		})
	}
	if ck.Similarity != nil && (*ck.Similarity < 0.01 || *ck.Similarity > 1.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].chroma_key.similarity", i),
			Code:    "INVALID_CHROMA_KEY",
			Message: fmt.Sprintf("overlays[%d].chroma_key.similarity %.2f must be between 0.01 and 1.0", i, *ck.Similarity),
		})
	}
	if ck.Blend != nil && (*ck.Blend < 0 || *ck.Blend > 1.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].chroma_key.blend", i),
			Code:    "INVALID_CHROMA_KEY",
			Message: fmt.Sprintf("overlays[%d].chroma_key.blend %.2f must be between 0 and 1.0", i, *ck.Blend),
		})
	}
	return errs
}

// validateOverlayStyle checks the mask, fades, animation and blend mode of
// overlay i.
func validateOverlayStyle(i int, ov OverlaySpec) []ValidationError {
	var errs []ValidationError
	switch strings.ToLower(strings.TrimSpace(ov.Mask)) {
	case "", "none", "circle", "rounded":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].mask", i),
			Code:    "INVALID_OVERLAY_MASK",
			Message: fmt.Sprintf("overlays[%d].mask %q must be none, circle, or rounded", i, ov.Mask),
		})
	}
	if ov.CornerRadius != nil && (*ov.CornerRadius < 0 || *ov.CornerRadius > 500) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].corner_radius", i),
			Code:    "INVALID_OVERLAY_MASK",
			Message: fmt.Sprintf("overlays[%d].corner_radius %d must be between 0 and 500", i, *ov.CornerRadius),
		})
	}
	if ov.FadeIn < 0 || ov.FadeIn > 30 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].fade_in", i),
			Code:    "INVALID_OVERLAY_FADE",
			Message: fmt.Sprintf("overlays[%d].fade_in %.2fs must be between 0 and 30", i, ov.FadeIn),
		})
	}
	if ov.FadeOut < 0 || ov.FadeOut > 30 {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].fade_out", i),
			Code:    "INVALID_OVERLAY_FADE",
			Message: fmt.Sprintf("overlays[%d].fade_out %.2fs must be between 0 and 30", i, ov.FadeOut),
		})
	}
	switch strings.ToLower(strings.TrimSpace(ov.EnterAnimation)) {
	case "", "none", "slide_left", "slide_right", "slide_up", "slide_down":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].enter_animation", i),
			Code:    "INVALID_OVERLAY_ANIMATION",
			Message: fmt.Sprintf("overlays[%d].enter_animation %q is unsupported", i, ov.EnterAnimation),
		})
	}
	if ov.AnimationDuration != nil && (*ov.AnimationDuration < 0.05 || *ov.AnimationDuration > 5.0) {
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].animation_duration", i),
			Code:    "INVALID_OVERLAY_ANIMATION",
			Message: fmt.Sprintf("overlays[%d].animation_duration %.2fs must be between 0.05 and 5.0", i, *ov.AnimationDuration),
		})
	}
	switch strings.ToLower(strings.TrimSpace(ov.BlendMode)) {
	case "", "normal", "screen", "multiply", "overlay", "lighten", "darken":
	default:
		errs = append(errs, ValidationError{
			Field:   fmt.Sprintf("overlays[%d].blend_mode", i),
			Code:    "INVALID_OVERLAY_BLEND_MODE",
			Message: fmt.Sprintf("overlays[%d].blend_mode %q must be normal, screen, multiply, overlay, lighten, or darken", i, ov.BlendMode),
		})
	}
	return errs
}

// validateTextOverlays checks the text overlays (title cards / lower thirds /
// CTA banners).
func validateTextOverlays(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	for i, to := range spec.TextOverlays {
		if to.FadeIn < 0 || to.FadeIn > 30 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].fade_in", i),
				Code:    "INVALID_TEXT_FADE",
				Message: fmt.Sprintf("text_overlays[%d].fade_in %.2fs must be between 0 and 30", i, to.FadeIn),
			})
		}
		if to.FadeOut < 0 || to.FadeOut > 30 {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].fade_out", i),
				Code:    "INVALID_TEXT_FADE",
				Message: fmt.Sprintf("text_overlays[%d].fade_out %.2fs must be between 0 and 30", i, to.FadeOut),
			})
		}
		if strings.TrimSpace(to.Text) == "" {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].text", i),
				Code:    "EMPTY_TEXT",
				Message: fmt.Sprintf("text_overlays[%d].text must not be empty", i),
			})
		}
		for _, f := range [2][2]string{{"text", to.Text}, {"subtitle", to.Subtitle}} {
			field, val := f[0], f[1]
			if n := utf8.RuneCountInString(val); n > MaxTextOverlayLen {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("text_overlays[%d].%s", i, field),
					Code:    "TEXT_TOO_LONG",
					Message: fmt.Sprintf("text_overlays[%d].%s has %d characters; max %d", i, field, n, MaxTextOverlayLen),
				})
			}
		}
		if to.Start < 0 || to.End <= to.Start {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d]", i),
				Code:    "INVALID_TEXT_OVERLAY_RANGE",
				Message: fmt.Sprintf("text_overlays[%d] timing [%.2f, %.2f] is invalid", i, to.Start, to.End),
			})
		}
		if !validTextStyle(to.Style) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].style", i),
				Code:    "INVALID_TEXT_STYLE",
				Message: fmt.Sprintf("text_overlays[%d].style %q is unsupported", i, to.Style),
			})
		}
		if !validTextPosition(to.Position) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].position", i),
				Code:    "INVALID_TEXT_POSITION",
				Message: fmt.Sprintf("text_overlays[%d].position %q is unsupported", i, to.Position),
			})
		}
		if to.BgColor != "" && !hexColorPattern.MatchString(to.BgColor) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].bg_color", i),
				Code:    "INVALID_COLOR",
				Message: fmt.Sprintf("text_overlays[%d].bg_color %q must be hex #RRGGBB or #RRGGBBAA", i, to.BgColor),
			})
		}
		if to.TextColor != "" && !hexColorPattern.MatchString(to.TextColor) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].text_color", i),
				Code:    "INVALID_COLOR",
				Message: fmt.Sprintf("text_overlays[%d].text_color %q must be hex #RRGGBB or #RRGGBBAA", i, to.TextColor),
			})
		}
		if to.FontSize != 0 && (to.FontSize < 16 || to.FontSize > 160) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].font_size", i),
				Code:    "INVALID_FONT_SIZE",
				Message: fmt.Sprintf("text_overlays[%d].font_size %d must be between 16 and 160", i, to.FontSize),
			})
		}
	}
	return errs
}

// validateWidgets checks the widgets (progress_bar / audio_waveform).
func validateWidgets(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	for i, w := range spec.Widgets {
		switch strings.ToLower(strings.TrimSpace(w.Type)) {
		case "progress_bar", "audio_waveform":
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("widgets[%d].type", i),
				Code:    "INVALID_WIDGET_TYPE",
				Message: fmt.Sprintf("widgets[%d].type %q must be progress_bar or audio_waveform", i, w.Type),
			})
		}
		switch strings.ToLower(strings.TrimSpace(w.Position)) {
		case "", "top", "bottom":
		default:
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("widgets[%d].position", i),
				Code:    "INVALID_WIDGET_POSITION",
				Message: fmt.Sprintf("widgets[%d].position %q must be top or bottom", i, w.Position),
			})
		}
		if w.Color != "" && !hexColorPattern.MatchString(w.Color) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("widgets[%d].color", i),
				Code:    "INVALID_COLOR",
				Message: fmt.Sprintf("widgets[%d].color %q must be hex #RRGGBB", i, w.Color),
			})
		}
		if w.Height != 0 && (w.Height < 4 || w.Height > 300) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("widgets[%d].height", i),
				Code:    "INVALID_WIDGET_HEIGHT",
				Message: fmt.Sprintf("widgets[%d].height %d must be between 4 and 300", i, w.Height),
			})
		}
		if w.Opacity != nil && (*w.Opacity < 0 || *w.Opacity > 1.0) {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("widgets[%d].opacity", i),
				Code:    "INVALID_WIDGET_OPACITY",
				Message: fmt.Sprintf("widgets[%d].opacity %.2f must be between 0 and 1.0", i, *w.Opacity),
			})
		}
	}
	return errs
}
