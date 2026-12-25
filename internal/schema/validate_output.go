package schema

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/apperr"
)

// maxWebhookURLLen bounds output.webhook_url, which is stored with the job and
// with each delivery.
const maxWebhookURLLen = 2048

// validateOutput checks the output block.
func validateOutput(ctx context.Context, spec *TimelineSpec, limits ValidationLimits, urlValidator func(context.Context, string) error) []ValidationError {
	var errs []ValidationError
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
		errs = append(errs, validateContactSheet(cs)...)
	}

	resErrs, is4K := validateResolution(spec)
	errs = append(errs, resErrs...)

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
		errs = append(errs, validateEncoding(spec, is4K, limits)...)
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

	if spec.Output.WebhookURL != nil && len(*spec.Output.WebhookURL) > maxWebhookURLLen {
		errs = append(errs, ValidationError{
			Field:   "output.webhook_url",
			Code:    "WEBHOOK_URL_TOO_LONG",
			Message: fmt.Sprintf("output.webhook_url is %d bytes long; at most %d are allowed", len(*spec.Output.WebhookURL), maxWebhookURLLen),
		})
	} else if spec.Output.WebhookURL != nil && strings.TrimSpace(*spec.Output.WebhookURL) != "" && urlValidator != nil {
		if err := urlValidator(ctx, *spec.Output.WebhookURL); err != nil {
			errs = append(errs, ValidationError{
				Field:   "output.webhook_url",
				Code:    "SSRF_BLOCKED",
				Message: "output.webhook_url failed safety check: " + apperr.PublicOr(err, urlNotAllowed),
			})
		}
	}
	return errs
}

// urlNotAllowed stands for a refusal that has no text for customers.
const urlNotAllowed = "the URL is not allowed"

// validateContactSheet checks an enabled output.contact_sheet.
func validateContactSheet(cs *ContactSheetSpec) []ValidationError {
	var errs []ValidationError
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
	return errs
}

// validateResolution checks output.resolution and reports whether the 4K bitrate
// cap applies.
func validateResolution(spec *TimelineSpec) ([]ValidationError, bool) {
	var errs []ValidationError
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
	return errs, is4K
}

// validateEncoding checks output.encoding, including the platform bitrate caps.
func validateEncoding(spec *TimelineSpec, is4K bool, limits ValidationLimits) []ValidationError {
	var errs []ValidationError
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
	return errs
}

// validateSources checks the sources map: asset URIs, and URLs against SSRF.
func validateSources(ctx context.Context, spec *TimelineSpec, urlValidator func(context.Context, string) error) []ValidationError {
	var errs []ValidationError
	if len(spec.Sources) == 0 {
		errs = append(errs, ValidationError{
			Field:   "sources",
			Code:    "MISSING_SOURCES",
			Message: "sources must contain at least one named media URI (asset://ast_... or https://...)",
		})
		return errs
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
					Message: fmt.Sprintf("source %q URL failed safety check: %s", k, apperr.PublicOr(err, urlNotAllowed)),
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
	return errs
}
