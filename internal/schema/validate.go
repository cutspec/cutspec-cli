package schema

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cutspec/cutspec-cli/internal/fontlib"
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
	MinAudioBitrateKbps    = 32
	MaxAudioBitrateKbps    = 512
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

	var errs []ValidationError
	if spec == nil {
		return []ValidationError{{Field: "root", Code: "INVALID_JSON", Message: "timeline payload is empty"}}
	}

	// 1. Validate output block.
	switch spec.Output.Format {
	case "mp4", "mov", "webm", "gif":
	default:
		errs = append(errs, ValidationError{
			Field:   "output.format",
			Code:    "INVALID_FORMAT",
			Message: fmt.Sprintf("output.format %q is unsupported; allowed values: mp4, mov, webm, gif", spec.Output.Format),
		})
	}

	switch spec.Output.Cache {
	case "", "auto", "refresh":
	default:
		errs = append(errs, ValidationError{
			Field:   "output.cache",
			Code:    "INVALID_CACHE_MODE",
			Message: fmt.Sprintf("output.cache %q is unsupported; allowed values: auto, refresh", spec.Output.Cache),
		})
	}

	switch strings.ToLower(strings.TrimSpace(spec.Output.Quality)) {
	case "", "final", "draft":
	default:
		errs = append(errs, ValidationError{
			Field:   "output.quality",
			Code:    "INVALID_QUALITY",
			Message: fmt.Sprintf("output.quality %q is unsupported; allowed values: final, draft", spec.Output.Quality),
		})
	}

	if cs := spec.Output.ContactSheet; cs != nil && cs.Enabled {
		if cs.Columns != 0 && (cs.Columns < 1 || cs.Columns > 8) {
			errs = append(errs, ValidationError{
				Field:   "output.contact_sheet.columns",
				Code:    "INVALID_CONTACT_SHEET",
				Message: fmt.Sprintf("output.contact_sheet.columns %d must be between 1 and 8", cs.Columns),
			})
		}
		if cs.Rows != 0 && (cs.Rows < 1 || cs.Rows > 8) {
			errs = append(errs, ValidationError{
				Field:   "output.contact_sheet.rows",
				Code:    "INVALID_CONTACT_SHEET",
				Message: fmt.Sprintf("output.contact_sheet.rows %d must be between 1 and 8", cs.Rows),
			})
		}
		if cs.IntervalSec != 0 && cs.IntervalSec < 0.25 {
			errs = append(errs, ValidationError{
				Field:   "output.contact_sheet.interval_sec",
				Code:    "INVALID_CONTACT_SHEET",
				Message: fmt.Sprintf("output.contact_sheet.interval_sec %.2f must be >= 0.25", cs.IntervalSec),
			})
		}
	}

	is4K := false
	resMatch := resolutionPattern.FindStringSubmatch(spec.Output.Resolution)
	if resMatch == nil {
		errs = append(errs, ValidationError{
			Field:   "output.resolution",
			Code:    "INVALID_RESOLUTION",
			Message: fmt.Sprintf("output.resolution %q must match WxH (e.g. 1080x1920)", spec.Output.Resolution),
		})
	} else {
		w, _ := strconv.Atoi(resMatch[1])
		h, _ := strconv.Atoi(resMatch[2])
		if !resolutionInRange(w, h) {
			errs = append(errs, ValidationError{
				Field:   "output.resolution",
				Code:    "RESOLUTION_OUT_OF_RANGE",
				Message: fmt.Sprintf("output.resolution %dx%d must be within 16x16..7680x4320", w, h),
			})
		}
		if w > 1920 || h > 1920 {
			is4K = true
		}
		if spec.Output.Format != "gif" && (w%2 != 0 || h%2 != 0) {
			errs = append(errs, ValidationError{
				Field:   "output.resolution",
				Code:    "ODD_RESOLUTION",
				Message: fmt.Sprintf("output.resolution %dx%d must use even width and height (required by yuv420p encoders)", w, h),
			})
		}
	}

	if spec.Output.FPS < 1 || spec.Output.FPS > 120 {
		errs = append(errs, ValidationError{
			Field:   "output.fps",
			Code:    "INVALID_FPS",
			Message: fmt.Sprintf("output.fps %d must be between 1 and 120", spec.Output.FPS),
		})
	}

	if spec.Output.Color != nil {
		switch spec.Output.Color.TargetSpace {
		case "", "sdr_bt709", "hdr_bt2020_pq", "hdr_bt2020_hlg":
		default:
			errs = append(errs, ValidationError{
				Field:   "output.color.target_space",
				Code:    "INVALID_COLOR_SPACE",
				Message: fmt.Sprintf("output.color.target_space %q is unsupported", spec.Output.Color.TargetSpace),
			})
		}
		switch spec.Output.Color.ToneMapping {
		case "", "bt2390", "hable", "reinhard", "mobius":
		default:
			errs = append(errs, ValidationError{
				Field:   "output.color.tone_mapping",
				Code:    "INVALID_TONE_MAPPING",
				Message: fmt.Sprintf("output.color.tone_mapping %q is unsupported", spec.Output.Color.ToneMapping),
			})
		}
	}

	if spec.Output.FrameInterpolation != nil && spec.Output.FrameInterpolation.Enabled {
		switch spec.Output.FrameInterpolation.Model {
		case "", "rife_v4.25", "rife_v4.26":
		default:
			errs = append(errs, ValidationError{
				Field:   "output.frame_interpolation.model",
				Code:    "INVALID_RIFE_MODEL",
				Message: fmt.Sprintf("frame_interpolation.model %q must be rife_v4.25 or rife_v4.26", spec.Output.FrameInterpolation.Model),
			})
		}
	}

	if spec.Output.Encoding != nil {
		enc := spec.Output.Encoding
		switch enc.Codec {
		case "", "h264", "h265", "vp9", "av1":
		default:
			errs = append(errs, ValidationError{
				Field:   "output.encoding.codec",
				Code:    "INVALID_CODEC",
				Message: fmt.Sprintf("encoding.codec %q is unsupported", enc.Codec),
			})
		}
		if spec.Output.Format == "webm" && (enc.Codec == "h264" || enc.Codec == "h265") {
			errs = append(errs, ValidationError{
				Field:   "output.encoding.codec",
				Code:    "CODEC_CONTAINER_MISMATCH",
				Message: fmt.Sprintf("encoding.codec %q cannot be muxed into webm; use vp9 or av1 (or omit codec to default to vp9)", enc.Codec),
			})
		}
		switch enc.RateControl {
		case "", "crf", "capped_vbr", "abr", "cbr":
		default:
			errs = append(errs, ValidationError{
				Field:   "output.encoding.rate_control",
				Code:    "INVALID_RATE_CONTROL",
				Message: fmt.Sprintf("encoding.rate_control %q must be crf, capped_vbr, abr, or cbr", enc.RateControl),
			})
		}
		if enc.PixelFormat != "" && !containsString(AllowedPixelFormats, enc.PixelFormat) {
			errs = append(errs, ValidationError{
				Field:   "output.encoding.pixel_format",
				Code:    "INVALID_PIXEL_FORMAT",
				Message: fmt.Sprintf("encoding.pixel_format %q is unsupported; allowed: %s", enc.PixelFormat, strings.Join(AllowedPixelFormats, ", ")),
			})
		}
		if enc.AudioBitrate != nil && strings.TrimSpace(*enc.AudioBitrate) != "" {
			kbps, err := parseBitrateKbps(*enc.AudioBitrate)
			if err != nil || kbps < MinAudioBitrateKbps || kbps > MaxAudioBitrateKbps {
				errs = append(errs, ValidationError{
					Field:   "output.encoding.audio_bitrate",
					Code:    "INVALID_AUDIO_BITRATE",
					Message: fmt.Sprintf("audio_bitrate %q must be between %dk and %dk (e.g. 192k)", *enc.AudioBitrate, MinAudioBitrateKbps, MaxAudioBitrateKbps),
				})
			}
		}
		if enc.TargetSizeMB != nil && *enc.TargetSizeMB <= 0 {
			errs = append(errs, ValidationError{
				Field:   "output.encoding.target_size_mb",
				Code:    "INVALID_TARGET_SIZE",
				Message: "output.encoding.target_size_mb must be greater than 0",
			})
		}

		capKbps := limits.MaxBitrate1080pKbps
		capLabel := fmt.Sprintf("1080p limit (%dM)", limits.MaxBitrate1080pKbps/1000)
		if is4K {
			capKbps = limits.MaxBitrate4KKbps
			capLabel = fmt.Sprintf("4K limit (%dM)", limits.MaxBitrate4KKbps/1000)
		}

		if enc.VideoBitrate != nil && strings.TrimSpace(*enc.VideoBitrate) != "" {
			kbps, err := parseBitrateKbps(*enc.VideoBitrate)
			if err != nil {
				errs = append(errs, ValidationError{
					Field:   "output.encoding.video_bitrate",
					Code:    "INVALID_BITRATE",
					Message: fmt.Sprintf("video_bitrate %q is invalid (expected e.g. 8000k or 12M)", *enc.VideoBitrate),
				})
			} else if kbps > capKbps {
				errs = append(errs, ValidationError{
					Field:   "output.encoding.video_bitrate",
					Code:    "BITRATE_CAP_EXCEEDED",
					Message: fmt.Sprintf("video_bitrate %s exceeds %s", *enc.VideoBitrate, capLabel),
				})
			}
		}
		if enc.MaxBitrate != nil && strings.TrimSpace(*enc.MaxBitrate) != "" {
			kbps, err := parseBitrateKbps(*enc.MaxBitrate)
			if err != nil {
				errs = append(errs, ValidationError{
					Field:   "output.encoding.max_bitrate",
					Code:    "INVALID_BITRATE",
					Message: fmt.Sprintf("max_bitrate %q is invalid (expected e.g. 12000k or 20M)", *enc.MaxBitrate),
				})
			} else if kbps > capKbps {
				errs = append(errs, ValidationError{
					Field:   "output.encoding.max_bitrate",
					Code:    "BITRATE_CAP_EXCEEDED",
					Message: fmt.Sprintf("max_bitrate %s exceeds %s", *enc.MaxBitrate, capLabel),
				})
			}
		}
	}

	if spec.Output.Audio != nil && spec.Output.Audio.TargetLUFS != nil {
		lufs := *spec.Output.Audio.TargetLUFS
		if lufs < -24 || lufs > -9 {
			errs = append(errs, ValidationError{
				Field:   "output.audio.target_lufs",
				Code:    "INVALID_TARGET_LUFS",
				Message: fmt.Sprintf("output.audio.target_lufs %.1f must be between -24 and -9", lufs),
			})
		}
	}

	if spec.Output.Thumbnail != nil && spec.Output.Thumbnail.AtSeconds != nil && *spec.Output.Thumbnail.AtSeconds < 0 {
		errs = append(errs, ValidationError{
			Field:   "output.thumbnail.at_seconds",
			Code:    "INVALID_THUMBNAIL_TIME",
			Message: fmt.Sprintf("output.thumbnail.at_seconds %.2f must be >= 0", *spec.Output.Thumbnail.AtSeconds),
		})
	}

	if spec.Output.WebhookURL != nil && strings.TrimSpace(*spec.Output.WebhookURL) != "" && urlValidator != nil {
		if err := urlValidator(ctx, *spec.Output.WebhookURL); err != nil {
			errs = append(errs, ValidationError{
				Field:   "output.webhook_url",
				Code:    "SSRF_BLOCKED",
				Message: fmt.Sprintf("output.webhook_url failed safety check: %v", err),
			})
		}
	}

	// 2. Validate sources map.
	if len(spec.Sources) == 0 {
		errs = append(errs, ValidationError{
			Field:   "sources",
			Code:    "MISSING_SOURCES",
			Message: "sources must contain at least one named media URI (asset://ast_... or https://...)",
		})
	} else {
		if len(spec.Sources) > MaxSources {
			errs = append(errs, tooMany("sources", len(spec.Sources), MaxSources))
		}
		keys := make([]string, 0, len(spec.Sources))
		for k := range spec.Sources {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			val := strings.TrimSpace(spec.Sources[k])
			if assetURIPattern.MatchString(val) {
				continue
			}
			if strings.HasPrefix(strings.ToLower(val), "asset://") {
				// Malformed asset URI: a caller mistake, not an SSRF attempt.
				errs = append(errs, ValidationError{
					Field:   "sources." + k,
					Code:    "INVALID_SOURCE_URI",
					Message: fmt.Sprintf("source %q asset URI %q is malformed; expected asset://ast_<id> as returned by the upload API", k, val),
				})
				continue
			}
			if urlValidator != nil {
				if err := urlValidator(ctx, val); err != nil {
					errs = append(errs, ValidationError{
						Field:   "sources." + k,
						Code:    "SSRF_BLOCKED",
						Message: fmt.Sprintf("source %q URL failed safety check: %v", k, err),
					})
				}
			} else if !strings.HasPrefix(val, "http://") && !strings.HasPrefix(val, "https://") {
				errs = append(errs, ValidationError{
					Field:   "sources." + k,
					Code:    "INVALID_SOURCE_URI",
					Message: fmt.Sprintf("source %q must be an asset:// URI or http(s):// URL", k),
				})
			}
		}
	}

	// 3. Validate timeline clips.
	if len(spec.Timeline) == 0 {
		errs = append(errs, ValidationError{
			Field:   "timeline",
			Code:    "EMPTY_TIMELINE",
			Message: "timeline must contain at least one clip",
		})
	} else {
		if len(spec.Timeline) > MaxClips {
			errs = append(errs, tooMany("timeline", len(spec.Timeline), MaxClips))
		}
		for i, clip := range spec.Timeline {
			clipNum := i + 1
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
			if len(clip.AudioEffects) > MaxAudioEffectsPerClip {
				errs = append(errs, tooMany(fmt.Sprintf("timeline[%d].audio_effects", i), len(clip.AudioEffects), MaxAudioEffectsPerClip))
			}
			if len(clip.BlurRegions) > MaxBlurRegionsPerClip {
				errs = append(errs, tooMany(fmt.Sprintf("timeline[%d].blur_regions", i), len(clip.BlurRegions), MaxBlurRegionsPerClip))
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
				cg := clip.ColorGrade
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
			}
			if clip.LipSync != nil && clip.LipSync.Enabled {
				if strings.TrimSpace(clip.LipSync.AudioSource) == "" && i == DubClipIndex(spec) {
					// The dubbed clip's lip-sync is driven by the dub voice track.
				} else if strings.TrimSpace(clip.LipSync.AudioSource) == "" {
					errs = append(errs, ValidationError{
						Field:   fmt.Sprintf("timeline[%d].lip_sync.audio_source", i),
						Code:    "MISSING_AUDIO_SOURCE",
						Message: fmt.Sprintf("Clip #%d lip_sync.audio_source is required when lip_sync is enabled (name of the driving audio in sources)", clipNum),
					})
				} else if _, ok := spec.Sources[clip.LipSync.AudioSource]; !ok {
					errs = append(errs, ValidationError{
						Field:   fmt.Sprintf("timeline[%d].lip_sync.audio_source", i),
						Code:    "UNKNOWN_AUDIO_SOURCE",
						Message: fmt.Sprintf("Clip #%d lip_sync.audio_source %q is missing from sources", clipNum, clip.LipSync.AudioSource),
					})
				}
				switch clip.LipSync.Model {
				case "", "fast", "quality", "studio":
				default:
					errs = append(errs, ValidationError{
						Field:   fmt.Sprintf("timeline[%d].lip_sync.model", i),
						Code:    "INVALID_LIPSYNC_MODEL",
						Message: fmt.Sprintf("Clip #%d lip_sync.model %q must be fast, quality, or studio", clipNum, clip.LipSync.Model),
					})
				}
			}
			if clip.SubtitleRemoval != nil && clip.SubtitleRemoval.Enabled {
				sr := clip.SubtitleRemoval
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
				if len(sr.Regions) > 16 {
					errs = append(errs, ValidationError{
						Field:   fmt.Sprintf("timeline[%d].subtitle_removal.regions", i),
						Code:    "TOO_MANY_SUBTITLE_REMOVAL_REGIONS",
						Message: fmt.Sprintf("Clip #%d supports at most 16 subtitle_removal.regions", clipNum),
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
			}
			if clip.TransitionOut != nil {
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
			}
		}
	}

	// 3-bis. Adjacent transitions overlap the same clip from both sides: the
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

	// 3a. Validate split_screen.
	if spec.SplitScreen != nil {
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
	}

	// 3b. Validate visual overlays (B-Roll / PiP / Logo).
	if len(spec.Overlays) > MaxOverlays {
		errs = append(errs, tooMany("overlays", len(spec.Overlays), MaxOverlays))
	}
	outW, outH := 0, 0
	if resMatch != nil {
		outW, _ = strconv.Atoi(resMatch[1])
		outH, _ = strconv.Atoi(resMatch[2])
	}
	for i, ov := range spec.Overlays {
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
			ck := ov.ChromaKey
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
		}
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
	}

	// 3c. Validate text overlays (title cards / lower thirds / CTA banners).
	if len(spec.TextOverlays) > MaxTextOverlays {
		errs = append(errs, tooMany("text_overlays", len(spec.TextOverlays), MaxTextOverlays))
	}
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

	// 3d. Validate widgets (progress_bar / audio_waveform).
	if len(spec.Widgets) > MaxWidgets {
		errs = append(errs, tooMany("widgets", len(spec.Widgets), MaxWidgets))
	}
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

	// 4. Validate audio overlays.
	if len(spec.AudioOverlay) > MaxAudioOverlays {
		errs = append(errs, tooMany("audio_overlay", len(spec.AudioOverlay), MaxAudioOverlays))
	}
	for i, ao := range spec.AudioOverlay {
		if ao.TTS != nil {
			if strings.TrimSpace(ao.TTS.Text) == "" {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("audio_overlay[%d].tts.text", i),
					Code:    "TTS_TEXT_REQUIRED",
					Message: fmt.Sprintf("audio_overlay #%d tts.text must not be empty", i+1),
				})
			}
			if msg := TTSInputsTooLong(ao.TTS.Text, ao.TTS.Instructions, ao.TTS.ReferenceText); msg != "" {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("audio_overlay[%d].tts", i),
					Code:    "TTS_TEXT_TOO_LONG",
					Message: fmt.Sprintf("audio_overlay #%d tts: %s", i+1, msg),
				})
			}
			prov := strings.ToLower(strings.TrimSpace(ao.TTS.Provider))
			if prov != "" && prov != "auto" && prov != "fish_audio" && prov != "openai_compat" && prov != "dashscope" {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("audio_overlay[%d].tts.provider", i),
					Code:    "INVALID_TTS_PROVIDER",
					Message: fmt.Sprintf("audio_overlay #%d tts.provider %q must be auto, fish_audio, openai_compat, or dashscope", i+1, ao.TTS.Provider),
				})
			}
			if ao.TTS.Speed != 0 && (ao.TTS.Speed < 0.5 || ao.TTS.Speed > 2.0) {
				errs = append(errs, ValidationError{
					Field:   fmt.Sprintf("audio_overlay[%d].tts.speed", i),
					Code:    "INVALID_TTS_SPEED",
					Message: fmt.Sprintf("audio_overlay #%d tts.speed %.2f must be between 0.5 and 2.0", i+1, ao.TTS.Speed),
				})
			}
			if ref := strings.TrimSpace(ao.TTS.ReferenceSource); ref != "" {
				if _, ok := spec.Sources[ref]; !ok {
					errs = append(errs, ValidationError{
						Field:   fmt.Sprintf("audio_overlay[%d].tts.reference_source", i),
						Code:    "UNKNOWN_SOURCE",
						Message: fmt.Sprintf("audio_overlay #%d tts.reference_source references unknown source %q", i+1, ref),
					})
				}
			}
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

	// 5. Validate captions.
	if spec.Captions != nil {
		cap := spec.Captions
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
					Message: fmt.Sprintf("captions.font_url failed safety check: %v", err),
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
		if len(cap.Words) > MaxCaptionWords {
			errs = append(errs, tooMany("captions.words", len(cap.Words), MaxCaptionWords))
		}
		if cap.HighlightColor != "" && !hexColorPattern.MatchString(cap.HighlightColor) {
			errs = append(errs, ValidationError{
				Field:   "captions.highlight_color",
				Code:    "INVALID_COLOR",
				Message: fmt.Sprintf("captions.highlight_color %q must be hex #RRGGBB or #RRGGBBAA", cap.HighlightColor),
			})
		}
		for i, w := range cap.Words {
			if i >= MaxCaptionWords {
				break
			}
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
	}

	// 6. Validate dub (video translation dubbing).
	errs = append(errs, validateDub(spec)...)

	return annotate(spec, errs, SeverityError, limits)
}

func tooMany(field string, got, max int) ValidationError {
	return ValidationError{
		Field:   field,
		Code:    "TOO_MANY_ITEMS",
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
