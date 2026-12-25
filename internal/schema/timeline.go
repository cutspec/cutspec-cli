package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/cutspec/cutspec-cli/schemas"
)

// RawTimelineSchema returns the canonical embedded JSON Schema bytes.
func RawTimelineSchema() []byte {
	return schemas.TimelineSchemaJSON
}

// TimelineSpec represents the declarative CutSpec video rendering specification.
type TimelineSpec struct {
	Output       OutputSpec        `json:"output"`
	Sources      map[string]string `json:"sources"`
	Timeline     []ClipSpec        `json:"timeline"`
	SplitScreen  *SplitScreenSpec  `json:"split_screen,omitempty"`
	Overlays     []OverlaySpec     `json:"overlays,omitempty"`
	TextOverlays []TextOverlaySpec `json:"text_overlays,omitempty"`
	Widgets      []WidgetSpec      `json:"widgets,omitempty"`
	AudioOverlay []AudioOverlay    `json:"audio_overlay,omitempty"`
	Captions     *CaptionsSpec     `json:"captions,omitempty"`
	Dub          *DubSpec          `json:"dub,omitempty"`
}

// DubSpec replaces the speech of one timeline clip with translated, voice-cloned
// lines aligned sentence by sentence to the original speaking times
// (docs/DUBBING_ALIGNMENT.md). Segments normally come from POST /v1/media/dub-plan
// (MCP plan_dub) with "text" filled in by the caller.
type DubSpec struct {
	// Source is the sources alias of the speech video; exactly one timeline clip uses it.
	Source     string       `json:"source"`
	TargetLang string       `json:"target_lang,omitempty"`
	Segments   []DubSegment `json:"segments"`
	Voice      *DubVoice    `json:"voice,omitempty"`
	Speakers   []DubSpeaker `json:"speakers,omitempty"`
	Fit        *DubFit      `json:"fit,omitempty"`
	// KeepBackground separates the original music/ambience from the voice
	// (Demucs on GPU) and mixes it back under the dub. Default true.
	KeepBackground *bool `json:"keep_background,omitempty"`
	// TranslationToken is the dub plan's translation_token. Where lip-sync is
	// only offered for platform translations it must match the segments.
	// It is not part of any render cache key.
	TranslationToken string `json:"translation_token,omitempty"`
}

// KeepsBackground reports whether the original background track is kept (default true).
func (d *DubSpec) KeepsBackground() bool {
	return d != nil && (d.KeepBackground == nil || *d.KeepBackground)
}

// DubSegment is one translated line, timed in source-media seconds.
type DubSegment struct {
	ID      string  `json:"id"`
	Speaker int     `json:"speaker,omitempty"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	// SlotEnd is the latest time the dubbed line may end (from the plan); 0
	// means "computed from the following segment".
	SlotEnd    float64 `json:"slot_end,omitempty"`
	Text       string  `json:"text"`
	SourceText string  `json:"source_text,omitempty"`
	// BudgetSyllables is informational (from the plan); it is not enforced.
	BudgetSyllables int `json:"budget_syllables,omitempty"`
	// Pauses are silent gaps inside the original sentence (from the plan). With
	// fit.align_pauses the phrase of the translation after a matching clause
	// break starts when the original speaker resumes.
	Pauses []DubPause `json:"pauses,omitempty"`
}

// DubPause is a silent gap inside an original sentence, in source seconds.
type DubPause struct {
	At     float64 `json:"at"`
	Resume float64 `json:"resume"`
}

// DubVoice selects how the dub is voiced.
type DubVoice struct {
	// Mode is "clone" (default: each speaker's own voice, cloned from the
	// original speech) or "preset" (a fixed voice).
	Mode     string `json:"mode,omitempty"`
	Provider string `json:"provider,omitempty"`
	// Voice is the preset voice (mode preset), or in clone mode the fallback
	// preset used for a speaker with too little original speech to clone.
	Voice string `json:"voice,omitempty"`
	Model string `json:"model,omitempty"`
}

// DubSpeaker sets the voice of one speaker and where they are in the frame.
type DubSpeaker struct {
	ID    int       `json:"id"`
	Voice *DubVoice `json:"voice,omitempty"`
	// Face locates the speaker in the frame when several people are visible:
	// lip-sync then only changes the face nearest this point during their lines.
	Face *DubFace `json:"face,omitempty"`
	// Faces follow the speaker's face over time (plan_dub's dub_speakers).
	// Outside every span the speaker is not visible and nobody's mouth is
	// changed for them. Used instead of Face.
	Faces []DubFaceSpan `json:"faces,omitempty"`
	// OffScreen marks a speaker who is never seen: their lines are dubbed
	// without changing any mouth.
	OffScreen bool `json:"off_screen,omitempty"`
}

// DubFaceSpan is where a speaker's face is during [Start, End), in source
// seconds: its center, and how far from there it may be (R, default 0.25), as
// fractions of the frame.
type DubFaceSpan struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	R     float64 `json:"r,omitempty"`
}

// DubFace is a point on a speaker's face, as fractions of the frame (0-1).
type DubFace struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// DubFit tunes how lines are fitted into their time windows.
type DubFit struct {
	// MaxTempo is the largest pitch-preserving speed-up applied (1.0-1.3, default 1.15).
	MaxTempo *float64 `json:"max_tempo,omitempty"`
	// Overflow is what happens when a line is still too long: "spill" (default,
	// run into the following pause and push later lines), "stretch_video" (slow
	// the video down while the sentence is spoken, then spill any remainder) or
	// "fail".
	Overflow string `json:"overflow,omitempty"`
	// MaxStretch is the most the video is slowed with stretch_video (1.0-1.5,
	// default 1.25: the sentence lasts at most 25% longer).
	MaxStretch *float64 `json:"max_stretch,omitempty"`
	// Rewrite lets the render shorten lines that are still too long after
	// speeding up, with the managed translation model (at most two rounds).
	// Rewritten lines are reported in the DUBBING stage metrics.
	Rewrite bool `json:"rewrite,omitempty"`
	// AlignPauses voices the phrases of a line separately so each starts after
	// the matching pause of the original sentence (default true; needs pauses).
	AlignPauses *bool `json:"align_pauses,omitempty"`
}

// AlignsPauses reports whether phrase/pause alignment is on (default true).
func (f *DubFit) AlignsPauses() bool {
	return f == nil || f.AlignPauses == nil || *f.AlignPauses
}

type OutputSpec struct {
	Format     string `json:"format"`
	Resolution string `json:"resolution"`
	FPS        int    `json:"fps"`
	// Quality controls the render fidelity vs speed/cost trade-off:
	// "final" (default) renders at full output.resolution; "draft" downscales
	// proportionally to max 540p with ultrafast encoding and 50% off base_cpu
	// credits so agents can preview and visually inspect before revising to final.
	Quality            string                  `json:"quality,omitempty"`
	Color              *ColorSpec              `json:"color,omitempty"`
	FrameInterpolation *FrameInterpolationSpec `json:"frame_interpolation,omitempty"`
	Encoding           *EncodingSpec           `json:"encoding,omitempty"`
	Audio              *AudioOutputSpec        `json:"audio,omitempty"`
	Thumbnail          *ThumbnailSpec          `json:"thumbnail,omitempty"`
	ContactSheet       *ContactSheetSpec       `json:"contact_sheet,omitempty"`
	WebhookURL         *string                 `json:"webhook_url,omitempty"`
	// Cache controls reuse of unchanged intermediate results (TTS, ASR, GPU
	// stages) from earlier renders: "auto" (default) or "refresh" (recompute
	// everything and overwrite the cached results).
	Cache string `json:"cache,omitempty"`
}

// CacheRefresh reports whether the spec asks to recompute cached stages.
func (o OutputSpec) CacheRefresh() bool {
	return o.Cache == "refresh"
}

// IsDraft reports whether the spec requests low-cost fast draft/preview mode.
func (o OutputSpec) IsDraft() bool {
	return strings.EqualFold(strings.TrimSpace(o.Quality), "draft")
}

// EncodesTwice reports whether the final encode runs two passes: with two_pass,
// and with target_size_mb, whose bitrate needs them too. GIFs and drafts are
// always encoded once.
func (o OutputSpec) EncodesTwice() bool {
	e := o.Encoding
	if e == nil || o.IsDraft() || o.Format == "gif" {
		return false
	}
	return e.TwoPass || (e.TargetSizeMB != nil && *e.TargetSizeMB > 0)
}

// EffectiveDimensions returns the actual pixel width and height used for video,
// captions, and text overlays. In "draft" mode, resolutions above 540p on the
// short edge (or 960px on the long edge) are scaled down proportionally to even
// dimensions so aspect ratio, safe zones, and caption layout match "final".
func (o OutputSpec) EffectiveDimensions() (int, int) {
	w, h := 1080, 1920
	if wStr, hStr, ok := strings.Cut(strings.TrimSpace(o.Resolution), "x"); ok {
		if pw, err1 := strconv.Atoi(wStr); err1 == nil && pw > 0 {
			if ph, err2 := strconv.Atoi(hStr); err2 == nil && ph > 0 {
				w, h = pw, ph
			}
		}
	}
	if !o.IsDraft() {
		return w, h
	}
	shortEdge := min(w, h)
	longEdge := max(w, h)
	scale := 1.0
	if shortEdge > 540 {
		scale = math.Min(scale, 540.0/float64(shortEdge))
	}
	if longEdge > 960 {
		scale = math.Min(scale, 960.0/float64(longEdge))
	}
	if scale >= 1.0 {
		return w, h
	}
	even := func(v float64) int {
		n := int(math.Round(v/2.0)) * 2
		if n < 16 {
			n = 16
		}
		return n
	}
	return even(float64(w) * scale), even(float64(h) * scale)
}

type ThumbnailSpec struct {
	Enabled   bool     `json:"enabled"`
	AtSeconds *float64 `json:"at_seconds,omitempty"`
}

// ContactSheetSpec enables automatic generation of a tiled JPEG contact sheet
// of the rendered output video (returned as contact_sheet_url) so multimodal
// agents can visually inspect framing, captions, and safe zones before revising.
type ContactSheetSpec struct {
	Enabled     bool    `json:"enabled"`
	Columns     int     `json:"columns,omitempty"`
	Rows        int     `json:"rows,omitempty"`
	IntervalSec float64 `json:"interval_sec,omitempty"`
}

type AudioOutputSpec struct {
	Loudnorm   bool     `json:"loudnorm,omitempty"`
	TargetLUFS *float64 `json:"target_lufs,omitempty"`
}

type ColorSpec struct {
	TargetSpace      string `json:"target_space,omitempty"`
	ToneMapping      string `json:"tone_mapping,omitempty"`
	AutoNormalizeHDR *bool  `json:"auto_normalize_hdr,omitempty"`
}

type FrameInterpolationSpec struct {
	Enabled        bool   `json:"enabled"`
	Model          string `json:"model,omitempty"`
	SceneDetection *bool  `json:"scene_detection,omitempty"`
}

type EncodingSpec struct {
	Codec        string   `json:"codec,omitempty"`
	RateControl  string   `json:"rate_control,omitempty"`
	VideoBitrate *string  `json:"video_bitrate,omitempty"`
	MaxBitrate   *string  `json:"max_bitrate,omitempty"`
	AudioBitrate *string  `json:"audio_bitrate,omitempty"`
	TargetSizeMB *float64 `json:"target_size_mb,omitempty"`
	TwoPass      bool     `json:"two_pass,omitempty"`
	PixelFormat  string   `json:"pixel_format,omitempty"`
}

type ClipSpec struct {
	Source            string                 `json:"source"`
	Start             float64                `json:"start"`
	End               float64                `json:"end"`
	Crop              string                 `json:"crop,omitempty"`
	Speed             *float64               `json:"speed,omitempty"`
	Volume            *float64               `json:"volume,omitempty"`
	Mute              bool                   `json:"mute,omitempty"`
	Motion            string                 `json:"motion,omitempty"`
	Transform         *TransformSpec         `json:"transform,omitempty"`
	ColorGrade        *ColorGradeSpec        `json:"color_grade,omitempty"`
	Reverse           bool                   `json:"reverse,omitempty"`
	FreezeEnd         float64                `json:"freeze_end,omitempty"`
	AudioFadeIn       float64                `json:"audio_fade_in,omitempty"`
	AudioFadeOut      float64                `json:"audio_fade_out,omitempty"`
	AudioLeadIn       float64                `json:"audio_lead_in,omitempty"`
	AudioTailOut      float64                `json:"audio_tail_out,omitempty"`
	AudioEffects      []string               `json:"audio_effects,omitempty"`
	BlurRegions       []BlurRegionSpec       `json:"blur_regions,omitempty"`
	SubtitleRemoval   *SubtitleRemovalSpec   `json:"subtitle_removal,omitempty"`
	BackgroundRemoval *BackgroundRemovalSpec `json:"background_removal,omitempty"`
	Avatar            *AvatarSpec            `json:"avatar,omitempty"`
	LipSync           *LipSyncSpec           `json:"lip_sync,omitempty"`
	TransitionOut     *TransitionSpec        `json:"transition_out,omitempty"`
}

type BlurRegionSpec struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Mode     string  `json:"mode,omitempty"`
	Strength int     `json:"strength,omitempty"`
}

type TransformSpec struct {
	Rotate int  `json:"rotate,omitempty"`
	FlipH  bool `json:"flip_h,omitempty"`
	FlipV  bool `json:"flip_v,omitempty"`
}

type ColorGradeSpec struct {
	Brightness *float64 `json:"brightness,omitempty"`
	Contrast   *float64 `json:"contrast,omitempty"`
	Saturation *float64 `json:"saturation,omitempty"`
	Sharpen    *float64 `json:"sharpen,omitempty"`
	LUTSource  string   `json:"lut_source,omitempty"`
}

type SplitScreenSpec struct {
	Layout          string   `json:"layout"`
	SecondarySource string   `json:"secondary_source"`
	SecondaryStart  float64  `json:"secondary_start,omitempty"`
	SecondaryCrop   string   `json:"secondary_crop,omitempty"`
	Ratio           *float64 `json:"ratio,omitempty"`
}

type TextOverlaySpec struct {
	Text      string  `json:"text"`
	Subtitle  string  `json:"subtitle,omitempty"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	Style     string  `json:"style,omitempty"`
	Position  string  `json:"position,omitempty"`
	BgColor   string  `json:"bg_color,omitempty"`
	TextColor string  `json:"text_color,omitempty"`
	FontSize  int     `json:"font_size,omitempty"`
	FadeIn    float64 `json:"fade_in,omitempty"`
	FadeOut   float64 `json:"fade_out,omitempty"`
}

type WidgetSpec struct {
	Type     string   `json:"type"`
	Position string   `json:"position,omitempty"`
	Color    string   `json:"color,omitempty"`
	Height   int      `json:"height,omitempty"`
	Opacity  *float64 `json:"opacity,omitempty"`
}

type BackgroundRemovalSpec struct {
	Enabled    bool   `json:"enabled"`
	Background string `json:"background,omitempty"`
}

// SubtitleRegionSpec defines a normalized 0..1 box (and optional clip-relative
// time range) for burned-in subtitle / hard-text erasure.
type SubtitleRegionSpec struct {
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`
	Start  *float64 `json:"start,omitempty"`
	End    *float64 `json:"end,omitempty"`
}

// SubtitleRemovalSpec configures AI hard-subtitle erasure (RapidOCR + LaMa ROI
// inpainting on Modal GPU) before reframing, lip-sync, and new captions.
type SubtitleRemovalSpec struct {
	Enabled  bool                 `json:"enabled"`
	Detect   string               `json:"detect,omitempty"`    // "auto" (default) | "regions"
	Band     string               `json:"band,omitempty"`      // "lower" (default) | "upper" | "full"
	Regions  []SubtitleRegionSpec `json:"regions,omitempty"`   // optional normalized 0..1 boxes (max 16)
	DilatePx *int                 `json:"dilate_px,omitempty"` // 0..40 (default 14)
}

// AvatarSpec configures single-image audio+video talking-head digital human generation
// via Modal Serverless GPU (MiniMax-H3 Ref2VA).
type AvatarSpec struct {
	Enabled    bool   `json:"enabled"`
	Model      string `json:"model,omitempty"`       // default: "minimax_h3"
	Prompt     string `json:"prompt,omitempty"`      // full multimodal prompt (optional if speech is provided)
	Speech     string `json:"speech,omitempty"`      // spoken lines for auto-constructed Ref2VA prompt
	VoiceStyle string `json:"voice_style,omitempty"` // optional voice description when using speech
	Width      int    `json:"width,omitempty"`       // default: 832
	Height     int    `json:"height,omitempty"`      // default: 480
	Seed       int64  `json:"seed,omitempty"`        // optional deterministic seed
}

type ChromaKeySpec struct {
	Color      string   `json:"color,omitempty"`
	Similarity *float64 `json:"similarity,omitempty"`
	Blend      *float64 `json:"blend,omitempty"`
}

type OverlaySpec struct {
	Source            string                 `json:"source"`
	Start             float64                `json:"start"`
	End               float64                `json:"end"`
	Position          string                 `json:"position,omitempty"`
	X                 *int                   `json:"x,omitempty"`
	Y                 *int                   `json:"y,omitempty"`
	Scale             *float64               `json:"scale,omitempty"`
	Opacity           *float64               `json:"opacity,omitempty"`
	Margin            *int                   `json:"margin,omitempty"`
	SourceStart       float64                `json:"source_start,omitempty"`
	ChromaKey         *ChromaKeySpec         `json:"chroma_key,omitempty"`
	Mask              string                 `json:"mask,omitempty"`
	CornerRadius      *int                   `json:"corner_radius,omitempty"`
	FadeIn            float64                `json:"fade_in,omitempty"`
	FadeOut           float64                `json:"fade_out,omitempty"`
	EnterAnimation    string                 `json:"enter_animation,omitempty"`
	AnimationDuration *float64               `json:"animation_duration,omitempty"`
	BlendMode         string                 `json:"blend_mode,omitempty"`
	BackgroundRemoval *BackgroundRemovalSpec `json:"background_removal,omitempty"`
}

type LipSyncSpec struct {
	Enabled             bool   `json:"enabled"`
	AudioSource         string `json:"audio_source,omitempty"`
	Model               string `json:"model,omitempty"`
	OnlyTalkingSegments *bool  `json:"only_talking_segments,omitempty"`
}

type TransitionSpec struct {
	Type     string  `json:"type"`
	Duration float64 `json:"duration"`
}

type AudioTTSSpec struct {
	Text            string  `json:"text"`
	Provider        string  `json:"provider,omitempty"`         // auto | fish_audio | openai_compat | dashscope
	Voice           string  `json:"voice,omitempty"`            // preset voice or Fish Audio reference_id
	Model           string  `json:"model,omitempty"`            // model override
	Speed           float64 `json:"speed,omitempty"`            // 0.5 - 2.0
	Instructions    string  `json:"instructions,omitempty"`     // optional delivery instructions (openai_compat)
	ReferenceSource string  `json:"reference_source,omitempty"` // optional source key for voice cloning (fish_audio, dashscope)
	ReferenceText   string  `json:"reference_text,omitempty"`   // optional transcript of reference_source
}

type AudioOverlay struct {
	Source string        `json:"source,omitempty"`
	TTS    *AudioTTSSpec `json:"tts,omitempty"`
	// Role disambiguates speech tracks from background music for auto-captions:
	// "voiceover" always mixes this track into ASR transcription (including
	// pre-generated /v1/media/tts asset:// files); "bgm" always excludes it;
	// empty (default) auto-includes inline tts tracks and excludes file tracks.
	Role        string   `json:"role,omitempty"`
	Volume      *float64 `json:"volume,omitempty"`
	FitDuration string   `json:"fit_duration,omitempty"`
	Loop        bool     `json:"loop,omitempty"`
	StartAt     float64  `json:"start_at,omitempty"`
	FadeIn      float64  `json:"fade_in,omitempty"`
	FadeOut     float64  `json:"fade_out,omitempty"`
	Ducking     bool     `json:"ducking,omitempty"`
}

type CaptionsSpec struct {
	Enabled         bool          `json:"enabled"`
	Source          string        `json:"source,omitempty"`
	Preset          string        `json:"preset,omitempty"`
	Engine          string        `json:"engine,omitempty"`
	FontURL         *string       `json:"font_url,omitempty"`
	Font            string        `json:"font,omitempty"`
	FontScale       float64       `json:"font_scale,omitempty"`
	MaxWordsPerLine int           `json:"max_words_per_line,omitempty"`
	HighlightColor  string        `json:"highlight_color,omitempty"`
	Position        string        `json:"position,omitempty"`
	SafeZone        string        `json:"safe_zone,omitempty"`
	Words           []CaptionWord `json:"words,omitempty"`
}

// UsesOverlayEngine reports whether these captions render on the RGBA overlay
// engine (Route B, Pillow) rather than libass, assuming libass is available.
// The renderer and billing both use it, so the engine that runs is the engine
// that is charged.
func (c *CaptionsSpec) UsesOverlayEngine() bool {
	if c == nil || !c.Enabled {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(c.Engine)) {
	case "skia":
		return true
	case "", "auto":
		switch strings.ToLower(strings.TrimSpace(c.Preset)) {
		case "pill_box_emoji", "gradient_pop", "brand_pill":
			return true
		}
	}
	return false
}

type CaptionWord struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// ParseTimeline strictly decodes a declarative timeline JSON payload: unknown
// fields (e.g. a misspelled "audio_overlays"), field names in the wrong case,
// repeated fields and trailing data are rejected, matching the schema's
// "additionalProperties": false, so callers get an error instead of a silently
// ignored setting, and the stored payload decodes to the same spec.
func ParseTimeline(raw []byte) (*TimelineSpec, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var spec TimelineSpec
	if err := dec.Decode(&spec); err != nil {
		return nil, enrichDecodeError(raw, err)
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("decode timeline json: unexpected data after the top-level object")
	}
	if err := checkExactKeys(raw, reflect.TypeFor[TimelineSpec]()); err != nil {
		return nil, fmt.Errorf("decode timeline json: %w", err)
	}
	return &spec, nil
}

// ParseTimelineLenient decodes a timeline without rejecting unknown fields.
// Workers use it for payloads that were already accepted (possibly by an older
// API version), so a stricter parser never strands queued jobs.
func ParseTimelineLenient(raw []byte) (*TimelineSpec, error) {
	var spec TimelineSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("decode timeline json: %w", err)
	}
	return &spec, nil
}
