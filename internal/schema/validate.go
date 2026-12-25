package schema

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/jsonpatch"
)

// Size guardrails. They bound the work one spec can trigger (downloads,
// filtergraph size, FFmpeg/Python memory) before it reaches a worker.
const (
	MaxSources             = 32
	MaxClips               = 100
	MaxOverlays            = 20
	MaxTextOverlays        = 50
	MaxWidgets             = 4
	MaxAudioOverlays       = 8
	MaxBlurRegionsPerClip  = 8
	MaxAudioEffectsPerClip = 8
	MaxCaptionWords        = 20000
	MaxCaptionWordLen      = 64
	MaxTextOverlayLen      = 200 // characters, text and subtitle each
	MaxTotalDurationSec    = 3600.0
	MaxStudioLipSyncSec    = 300.0 // per clip; STUDIO_MAX_SEC in workers/gpu/lipsync/engine.py
	MinAudioBitrateKbps    = 32
	MaxAudioBitrateKbps    = 512

	MaxSubtitleRegionsPerClip = 16
)

const (
	codeTooManyItems           = "TOO_MANY_ITEMS"
	codeTooManySubtitleRegions = "TOO_MANY_SUBTITLE_REMOVAL_REGIONS"
)

// AllowedPixelFormats lists output pixel formats accepted for encoding.pixel_format.
var AllowedPixelFormats = []string{"yuv420p", "yuv420p10le", "yuv422p", "yuv422p10le", "yuv444p", "yuv444p10le"}

var (
	resolutionPattern = regexp.MustCompile(`^(\d+)x(\d+)$`)
	assetURIPattern   = regexp.MustCompile(`^asset://(ast_[a-zA-Z0-9_-]+)$`)
	hexColorPattern   = regexp.MustCompile(`^#[0-9A-Fa-f]{6}([0-9A-Fa-f]{2})?$`)
	// At most 9 digits: rules out int overflow in parseBitrateKbps (e.g. "9223372036854775M").
	bitratePattern    = regexp.MustCompile(`^(\d{1,9})([kKmM]?)$`)
	customCropPattern = regexp.MustCompile(`^\d{1,5}:\d{1,5}(:\d{1,5}:\d{1,5})?$`)
)

// IsValidCropSpec reports whether crop is a supported preset or a strictly
// numeric "w:h" / "w:h:x:y" spec (no expressions, commas or semicolons).
func IsValidCropSpec(crop string) bool {
	c := strings.TrimSpace(crop)
	switch c {
	case "", "center", "center_9_16", "center_16_9", "center_1_1",
		"blur_pad", "blur_pad_9_16", "blur_pad_16_9", "blur_pad_1_1",
		"auto_reframe", "auto_reframe_9_16", "auto_reframe_16_9", "auto_reframe_1_1":
		return true
	}
	if !customCropPattern.MatchString(c) {
		return false
	}
	parts := strings.Split(c, ":")
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	return w > 0 && h > 0
}

const cropHint = "allowed: center (fill output aspect), center_9_16, center_16_9, center_1_1, blur_pad, blur_pad_9_16, blur_pad_16_9, blur_pad_1_1, or numeric w:h[:x:y] (e.g. 1080:1920:420:0)"

// ValidationLimits specifies platform-enforced bitrate caps.
type ValidationLimits struct {
	MaxBitrate1080pKbps int
	MaxBitrate4KKbps    int
}

// DefaultLimits returns the production hard-cap defaults from api_mcp.md.
func DefaultLimits() ValidationLimits {
	return ValidationLimits{
		MaxBitrate1080pKbps: 25000,
		MaxBitrate4KKbps:    60000,
	}
}

// ValidationError describes a specific semantic or guardrail error in a TimelineSpec,
// phrased to help LLM callers self-correct on retry.
//
// Path, Severity and SuggestedPatch are filled in by Annotate (see
// diagnostics.go): Path is the RFC 6901 pointer of Field, and SuggestedPatch is
// an RFC 6902 patch that fixes the problem, given only when the fix is certain.
type ValidationError struct {
	Field          string                `json:"field"`
	Code           string                `json:"code"`
	Message        string                `json:"message"`
	Path           string                `json:"path,omitempty"`
	Severity       string                `json:"severity,omitempty"`
	SuggestedPatch []jsonpatch.Operation `json:"suggested_patch,omitempty"`
}

// validTextStyle, validTextPosition and validCaptionPosition are the
// accepted values, shared with LintTimeline so it skips invalid ones.
func validTextStyle(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "title_card", "lower_third", "cta_banner", "pill_badge":
		return true
	}
	return false
}

func validTextPosition(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "top_left", "top_center", "top_right", "center", "bottom_left", "bottom_center", "bottom_right":
		return true
	}
	return false
}

func validCaptionPosition(s string) bool {
	switch s {
	case "", "top_center", "middle_center", "bottom_center":
		return true
	}
	return false
}

// resolutionInRange reports whether w x h is within the supported output
// size, 16x16..7680x4320.
func resolutionInRange(w, h int) bool {
	return w >= 16 && w <= 7680 && h >= 16 && h <= 4320
}

func (e ValidationError) Error() string {
	return e.Message
}

// ValidateTimeline performs structural, cross-reference, bitrate-cap, and URL SSRF
// validation on a TimelineSpec.
func ValidateTimeline(
	ctx context.Context,
	spec *TimelineSpec,
	limits ValidationLimits,
	urlValidator func(context.Context, string) error,
) []ValidationError {
	if limits.MaxBitrate1080pKbps <= 0 {
		limits.MaxBitrate1080pKbps = 25000
	}
	if limits.MaxBitrate4KKbps <= 0 {
		limits.MaxBitrate4KKbps = 60000
	}

	if spec == nil {
		return []ValidationError{{Field: "root", Code: "INVALID_JSON", Message: "timeline payload is empty"}}
	}

	// The checks below look at every item and report each problem, so an
	// oversized spec stops here.
	if errs := checkCounts(spec); len(errs) > 0 {
		return annotate(spec, errs, SeverityError, limits)
	}

	errs := validateOutput(ctx, spec, limits, urlValidator)
	errs = append(errs, validateSources(ctx, spec, urlValidator)...)
	errs = append(errs, validateClips(spec)...)
	errs = append(errs, validateClipTiming(spec)...)
	errs = append(errs, validateReverse(spec)...)
	if spec.SplitScreen != nil {
		errs = append(errs, validateSplitScreen(spec)...)
	}
	errs = append(errs, validateOverlays(spec)...)
	errs = append(errs, validateTextOverlays(spec)...)
	errs = append(errs, validateWidgets(spec)...)
	errs = append(errs, validateAudioOverlays(spec)...)
	if spec.Captions != nil {
		errs = append(errs, validateCaptions(ctx, spec.Captions, urlValidator)...)
	}
	errs = append(errs, validateDub(spec)...)

	return annotate(spec, errs, SeverityError, limits)
}

// checkCounts reports the lists of spec that hold more items than allowed.
func checkCounts(spec *TimelineSpec) []ValidationError {
	var errs []ValidationError
	check := func(field string, got, max int) {
		if got > max {
			errs = append(errs, tooMany(field, got, max))
		}
	}
	check("sources", len(spec.Sources), MaxSources)
	check("timeline", len(spec.Timeline), MaxClips)
	check("overlays", len(spec.Overlays), MaxOverlays)
	check("text_overlays", len(spec.TextOverlays), MaxTextOverlays)
	check("widgets", len(spec.Widgets), MaxWidgets)
	check("audio_overlay", len(spec.AudioOverlay), MaxAudioOverlays)
	if spec.Captions != nil {
		check("captions.words", len(spec.Captions.Words), MaxCaptionWords)
	}
	if spec.Dub != nil {
		check("dub.segments", len(spec.Dub.Segments), MaxDubSegments)
		check("dub.speakers", len(spec.Dub.Speakers), MaxDubSpeakers)
	}
	if len(spec.Timeline) > MaxClips {
		return errs
	}
	for i, clip := range spec.Timeline {
		check(fmt.Sprintf("timeline[%d].audio_effects", i), len(clip.AudioEffects), MaxAudioEffectsPerClip)
		check(fmt.Sprintf("timeline[%d].blur_regions", i), len(clip.BlurRegions), MaxBlurRegionsPerClip)
		if sr := clip.SubtitleRemoval; sr != nil && sr.Enabled && len(sr.Regions) > MaxSubtitleRegionsPerClip {
			errs = append(errs, ValidationError{
				Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions", i),
				Code:    codeTooManySubtitleRegions,
				Message: fmt.Sprintf("Clip #%d supports at most %d subtitle_removal.regions", i+1, MaxSubtitleRegionsPerClip),
			})
		}
	}
	return errs
}

// IsOversized reports whether errs, from ValidateTimeline, say that a list is
// too long. Callers must not run further per-item checks on such a spec.
func IsOversized(errs []ValidationError) bool {
	for _, e := range errs {
		if e.Code == codeTooManyItems || e.Code == codeTooManySubtitleRegions {
			return true
		}
	}
	return false
}

func tooMany(field string, got, max int) ValidationError {
	return ValidationError{
		Field:   field,
		Code:    codeTooManyItems,
		Message: fmt.Sprintf("%s has %d items; at most %d are allowed", field, got, max),
	}
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func parseBitrateKbps(raw string) (int, error) {
	m := bitratePattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, fmt.Errorf("invalid bitrate %q", raw)
	}
	val, err := strconv.Atoi(m[1])
	if err != nil || val <= 0 {
		return 0, fmt.Errorf("invalid bitrate %q", raw)
	}
	switch strings.ToLower(m[2]) {
	case "m":
		return val * 1000, nil
	case "k":
		return val, nil
	default:
		// Raw bps -> round up to kbps
		return (val + 999) / 1000, nil
	}
}

// HasGPUStage reports whether the timeline requires Serverless GPU execution.
func HasGPUStage(spec *TimelineSpec) bool {
	if spec == nil {
		return false
	}
	if !spec.Output.IsDraft() && spec.Output.FrameInterpolation != nil && spec.Output.FrameInterpolation.Enabled {
		return true
	}
	// Dubbing runs as a GPU-queue stage: Demucs separation runs on the GPU, and
	// the stage waits on TTS for every line.
	if HasDub(spec) {
		return true
	}
	for _, clip := range spec.Timeline {
		if clip.LipSync != nil && clip.LipSync.Enabled {
			return true
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(clip.Crop)), "auto_reframe") {
			return true
		}
		if clip.SubtitleRemoval != nil && clip.SubtitleRemoval.Enabled {
			return true
		}
		if clip.BackgroundRemoval != nil && clip.BackgroundRemoval.Enabled {
			return true
		}
		if clip.Avatar != nil && clip.Avatar.Enabled {
			return true
		}
	}
	for _, ov := range spec.Overlays {
		if ov.BackgroundRemoval != nil && ov.BackgroundRemoval.Enabled {
			return true
		}
	}
	return false
}

// IsValidTransitionType checks whether t is a supported FFmpeg xfade / fade transition.
func IsValidTransitionType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "fade", "dissolve", "fadeblack", "fadewhite",
		"wipeleft", "wiperight", "wipeup", "wipedown",
		"slideleft", "slideright", "smoothleft", "smoothright",
		"zoomin", "circleopen", "circleclose":
		return true
	default:
		return false
	}
}

// ClipEffectiveDuration returns a clip's rendered duration after applying speed and freeze_end.
func ClipEffectiveDuration(clip ClipSpec) float64 {
	if clip.End <= clip.Start {
		return 0
	}
	dur := clip.End - clip.Start
	if clip.Speed != nil && *clip.Speed > 0 {
		dur /= *clip.Speed
	}
	if clip.FreezeEnd > 0 {
		dur += clip.FreezeEnd
	}
	return dur
}

// TotalDurationSeconds computes total rendered timeline duration after clip speeds
// and overlapping inter-clip xfade transitions.
func TotalDurationSeconds(spec *TimelineSpec) float64 {
	if spec == nil {
		return 0
	}
	var total float64
	for i, clip := range spec.Timeline {
		dur := ClipEffectiveDuration(clip)
		if dur <= 0 {
			continue
		}
		total += dur
		if i < len(spec.Timeline)-1 && clip.TransitionOut != nil && clip.TransitionOut.Duration > 0 {
			nextDur := ClipEffectiveDuration(spec.Timeline[i+1])
			overlap := clip.TransitionOut.Duration
			if overlap >= dur {
				overlap = dur - 0.05
			}
			if nextDur > 0 && overlap >= nextDur {
				overlap = nextDur - 0.05
			}
			if overlap > 0 {
				total -= overlap
			}
		}
	}
	return total
}

// ExtractAssetIDs returns deduplicated asset IDs (ast_...) referenced in spec.Sources.
func ExtractAssetIDs(spec *TimelineSpec) []string {
	if spec == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var ids []string
	for _, uri := range spec.Sources {
		if m := assetURIPattern.FindStringSubmatch(strings.TrimSpace(uri)); m != nil {
			if _, ok := seen[m[1]]; !ok {
				seen[m[1]] = struct{}{}
				ids = append(ids, m[1])
			}
		}
	}
	sort.Strings(ids)
	return ids
}
