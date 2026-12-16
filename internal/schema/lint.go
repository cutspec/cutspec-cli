package schema

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/jsonpatch"
)

// LintTimeline reports problems that do not block a render but that the
// renderer handles silently, so the result is most likely not what the caller
// intended: an item that starts after the video ends, a thumbnail moved to the
// middle, a text card drawn on top of the captions. Every entry has severity
// "warning" and, when the fix is certain, a suggested_patch.
//
// It needs no media metadata and is cheap enough to run on every validation.
func LintTimeline(spec *TimelineSpec) []ValidationError {
	if spec == nil {
		return nil
	}
	var ws []ValidationError
	total := TotalDurationSeconds(spec)
	if total > 0 {
		ws = append(ws, lintAfterEnd(spec, total)...)
	}
	ws = append(ws, lintCaptionTextOverlap(spec, total)...)
	return annotate(spec, ws, SeverityWarning, DefaultLimits())
}

func lintAfterEnd(spec *TimelineSpec, total float64) []ValidationError {
	var ws []ValidationError
	// The compiler drops an audio overlay with 50 ms or less left to play.
	for i, ao := range spec.AudioOverlay {
		if ao.StartAt > 0 && total-ao.StartAt <= 0.05 {
			ws = append(ws, ValidationError{
				Field:   fmt.Sprintf("audio_overlay[%d].start_at", i),
				Code:    "AUDIO_OVERLAY_AFTER_END",
				Message: fmt.Sprintf("audio_overlay #%d starts at %.2fs but the video ends at %.2fs, so it will not be heard; move start_at earlier or remove it", i+1, ao.StartAt, total),
			})
		}
	}
	for i, ov := range spec.Overlays {
		if ov.Start >= total {
			ws = append(ws, ValidationError{
				Field:   fmt.Sprintf("overlays[%d].start", i),
				Code:    "OVERLAY_AFTER_END",
				Message: fmt.Sprintf("overlays[%d] starts at %.2fs but the video ends at %.2fs, so it will never be visible", i, ov.Start, total),
			})
		}
	}
	for i, to := range spec.TextOverlays {
		if to.Start >= total {
			ws = append(ws, ValidationError{
				Field:   fmt.Sprintf("text_overlays[%d].start", i),
				Code:    "TEXT_OVERLAY_AFTER_END",
				Message: fmt.Sprintf("text_overlays[%d] starts at %.2fs but the video ends at %.2fs, so it will never be visible", i, to.Start, total),
			})
		}
	}
	// The worker moves such a thumbnail to the middle of the video.
	if th := spec.Output.Thumbnail; th != nil && th.Enabled && th.AtSeconds != nil && total > 0.2 && *th.AtSeconds >= total {
		mid := math.Round(total/2*100) / 100
		w := ValidationError{
			Field:   "output.thumbnail.at_seconds",
			Code:    "THUMBNAIL_AFTER_END",
			Message: fmt.Sprintf("output.thumbnail.at_seconds %.2fs is past the end of the %.2fs video; the thumbnail will be taken at %.2fs instead", *th.AtSeconds, total, total/2),
		}
		if raw, err := json.Marshal(mid); err == nil {
			w.SuggestedPatch = []jsonpatch.Operation{{Op: "replace", Path: "/output/thumbnail/at_seconds", Value: raw}}
		}
		ws = append(ws, w)
	}
	return ws
}

// lintCaptionTextOverlap warns when a text card sits in the same vertical
// band as the burned-in captions while both are on screen.
func lintCaptionTextOverlap(spec *TimelineSpec, total float64) []ValidationError {
	cap := spec.Captions
	// An invalid position already has its error; guessing where it would
	// land and suggesting a move from there would only mislead.
	if cap == nil || !cap.Enabled || len(spec.TextOverlays) == 0 || !validCaptionPosition(cap.Position) {
		return nil
	}
	capBand := captionBand(cap.Position)
	capStart, capEnd := 0.0, total
	if strings.TrimSpace(cap.Source) == "words" && len(cap.Words) > 0 {
		capStart, capEnd = math.Inf(1), math.Inf(-1)
		for _, w := range cap.Words {
			capStart = math.Min(capStart, w.Start)
			capEnd = math.Max(capEnd, w.End)
		}
	}
	if capEnd <= capStart {
		return nil
	}

	var ws []ValidationError
	for i, to := range spec.TextOverlays {
		// Invalid values (and inverted timings) already have their errors.
		if !validTextPosition(to.Position) || !validTextStyle(to.Style) || to.End <= to.Start {
			continue
		}
		pos := TextCardPosition(to.Style, to.Position)
		if textCardBand(pos) != capBand || to.End <= capStart || to.Start >= capEnd {
			continue
		}
		w := ValidationError{
			Field: fmt.Sprintf("text_overlays[%d].position", i),
			Code:  "CAPTION_TEXT_OVERLAP",
			Message: fmt.Sprintf("text_overlays[%d] (%s, %.2f-%.2fs) is drawn in the same %s area as the captions while they are on screen, so the two will likely overlap; move the card or change captions.position",
				i, pos, to.Start, to.End, capBand),
		}
		if moved, ok := flipBand[pos]; ok {
			op := "replace"
			if strings.TrimSpace(to.Position) == "" {
				op = "add"
			}
			if raw, err := json.Marshal(moved); err == nil {
				w.SuggestedPatch = []jsonpatch.Operation{{Op: op, Path: fmt.Sprintf("/text_overlays/%d/position", i), Value: raw}}
			}
		}
		ws = append(ws, w)
	}
	return ws
}

// TextCardPosition returns where a text card is drawn: its position, or the
// default for its style when position is empty or unknown. The text card
// renderer (captions.textCardPositionExpr) places cards with it.
func TextCardPosition(style, position string) string {
	p := strings.ToLower(strings.TrimSpace(position))
	if p == "" {
		switch strings.ToLower(strings.TrimSpace(style)) {
		case "title_card":
			return "center"
		case "cta_banner":
			return "bottom_center"
		case "pill_badge":
			return "top_left"
		default:
			return "bottom_left"
		}
	}
	switch p {
	case "top_left", "top_center", "top_right", "center", "bottom_center", "bottom_right":
		return p
	}
	return "bottom_left"
}

func textCardBand(pos string) string {
	switch {
	case strings.HasPrefix(pos, "top_"):
		return "top"
	case pos == "center":
		return "middle"
	}
	return "bottom"
}

func captionBand(position string) string {
	switch strings.ToLower(strings.TrimSpace(position)) {
	case "top_center":
		return "top"
	case "middle_center":
		return "middle"
	}
	return "bottom"
}

var flipBand = map[string]string{
	"top_left":      "bottom_left",
	"top_center":    "bottom_center",
	"top_right":     "bottom_right",
	"bottom_left":   "top_left",
	"bottom_center": "top_center",
	"bottom_right":  "top_right",
}
