package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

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
}

type OutputSpec struct {
	Format             string                  `json:"format"`
	Resolution         string                  `json:"resolution"`
	FPS                int                     `json:"fps"`
	Color              *ColorSpec              `json:"color,omitempty"`
	FrameInterpolation *FrameInterpolationSpec `json:"frame_interpolation,omitempty"`
	Encoding           *EncodingSpec           `json:"encoding,omitempty"`
	Audio              *AudioOutputSpec        `json:"audio,omitempty"`
	Thumbnail          *ThumbnailSpec          `json:"thumbnail,omitempty"`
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

type ThumbnailSpec struct {
	Enabled   bool     `json:"enabled"`
	AtSeconds *float64 `json:"at_seconds,omitempty"`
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
	Provider        string  `json:"provider,omitempty"`         // auto | fish_audio | openai_compat
	Voice           string  `json:"voice,omitempty"`            // preset voice or Fish Audio reference_id
	Model           string  `json:"model,omitempty"`            // model override
	Speed           float64 `json:"speed,omitempty"`            // 0.5 - 2.0
	Instructions    string  `json:"instructions,omitempty"`     // optional delivery instructions (openai_compat)
	ReferenceSource string  `json:"reference_source,omitempty"` // optional source key for zero-shot voice cloning (fish_audio)
	ReferenceText   string  `json:"reference_text,omitempty"`   // optional transcript of reference_source
}

type AudioOverlay struct {
	Source      string        `json:"source,omitempty"`
	TTS         *AudioTTSSpec `json:"tts,omitempty"`
	Volume      *float64      `json:"volume,omitempty"`
	FitDuration string        `json:"fit_duration,omitempty"`
	Loop        bool          `json:"loop,omitempty"`
	StartAt     float64       `json:"start_at,omitempty"`
	FadeIn      float64       `json:"fade_in,omitempty"`
	FadeOut     float64       `json:"fade_out,omitempty"`
	Ducking     bool          `json:"ducking,omitempty"`
}

type CaptionsSpec struct {
	Enabled         bool          `json:"enabled"`
	Source          string        `json:"source,omitempty"`
	Preset          string        `json:"preset,omitempty"`
	Engine          string        `json:"engine,omitempty"`
	FontURL         *string       `json:"font_url,omitempty"`
	MaxWordsPerLine int           `json:"max_words_per_line,omitempty"`
	HighlightColor  string        `json:"highlight_color,omitempty"`
	Position        string        `json:"position,omitempty"`
	SafeZone        string        `json:"safe_zone,omitempty"`
	Words           []CaptionWord `json:"words,omitempty"`
}

type CaptionWord struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// ParseTimeline strictly decodes a declarative timeline JSON payload: unknown
// fields (e.g. a misspelled "audio_overlays") and trailing data are rejected,
// matching the schema's "additionalProperties": false, so callers get an error
// instead of a silently ignored setting.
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
