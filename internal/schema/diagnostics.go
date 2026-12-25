package schema

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/cutspec/cutspec-cli/internal/fontlib"
	"github.com/cutspec/cutspec-cli/internal/jsonpatch"
)

// Diagnostic severities. An error blocks the render; a warning does not, but
// the result is most likely not what the caller intended.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Annotate fills Path, Severity ("error") and SuggestedPatch on errors produced
// outside ValidateTimeline, such as the render feature policy. Fields that are
// already set are kept, so annotating twice is harmless.
func Annotate(spec *TimelineSpec, errs []ValidationError) []ValidationError {
	return annotate(spec, errs, SeverityError, DefaultLimits())
}

func annotate(spec *TimelineSpec, errs []ValidationError, severity string, limits ValidationLimits) []ValidationError {
	if len(errs) == 0 {
		return errs
	}
	d := &diagnoser{spec: spec, limits: limits}
	for i := range errs {
		e := &errs[i]
		if e.Path == "" {
			e.Path = FieldPointer(e.Field)
		}
		if e.Severity == "" {
			e.Severity = severity
		}
		if e.SuggestedPatch == nil && spec != nil {
			e.SuggestedPatch = d.fix(*e)
		}
	}
	return errs
}

// FieldPointer converts a ValidationError.Field such as
// "timeline[2].transition_out.duration" into the RFC 6901 JSON Pointer
// "/timeline/2/transition_out/duration". "root" maps to "" (the whole
// document). It returns "" for a field it cannot parse.
func FieldPointer(field string) string {
	toks, ok := fieldTokens(field)
	if !ok || len(toks) == 0 {
		return ""
	}
	return pointerOf(toks)
}

func fieldTokens(field string) ([]string, bool) {
	f := strings.TrimSpace(field)
	if f == "" || f == "root" {
		return nil, true
	}
	// Source names are free-form and may contain dots or brackets.
	if rest, ok := strings.CutPrefix(f, "sources."); ok {
		return []string{"sources", rest}, true
	}
	var toks []string
	for _, part := range strings.Split(f, ".") {
		base, rest, _ := strings.Cut(part, "[")
		if base != "" {
			toks = append(toks, base)
		}
		for rest != "" {
			idx, after, ok := strings.Cut(rest, "]")
			if !ok {
				return nil, false
			}
			if _, err := strconv.Atoi(idx); err != nil {
				return nil, false
			}
			toks = append(toks, idx)
			rest = strings.TrimPrefix(after, "[")
		}
	}
	return toks, true
}

func pointerOf(toks []string) string {
	var b strings.Builder
	esc := strings.NewReplacer("~", "~0", "/", "~1")
	for _, t := range toks {
		b.WriteByte('/')
		b.WriteString(esc.Replace(t))
	}
	return b.String()
}

// lastName returns the last non-index token: "audio_effects" for
// timeline[0].audio_effects[1].
func lastName(toks []string) string {
	for i := len(toks) - 1; i >= 0; i-- {
		if _, err := strconv.Atoi(toks[i]); err != nil {
			return toks[i]
		}
	}
	return ""
}

type diagnoser struct {
	spec   *TimelineSpec
	limits ValidationLimits
	doc    any
	docErr bool
}

// value returns the JSON value at toks in the spec as re-encoded JSON.
func (d *diagnoser) value(toks []string) (any, bool) {
	if d.doc == nil && !d.docErr {
		raw, err := json.Marshal(d.spec)
		if err == nil {
			err = json.Unmarshal(raw, &d.doc)
		}
		if err != nil {
			d.docErr = true
		}
	}
	if d.docErr {
		return nil, false
	}
	node := d.doc
	for _, t := range toks {
		switch n := node.(type) {
		case map[string]any:
			v, ok := n[t]
			if !ok {
				return nil, false
			}
			node = v
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(n) {
				return nil, false
			}
			node = n[i]
		default:
			return nil, false
		}
	}
	return node, true
}

func (d *diagnoser) number(toks []string) (float64, bool) {
	v, ok := d.value(toks)
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

func (d *diagnoser) str(toks []string) string {
	v, _ := d.value(toks)
	s, _ := v.(string)
	return s
}

// set builds a one-operation patch writing value at toks. An array element or
// a member that already holds a non-zero value is replaced; otherwise the
// member is added (RFC 6902 "add" also overwrites an existing member, so it
// is safe when the zero value was written explicitly).
func (d *diagnoser) set(toks []string, value any) []jsonpatch.Operation {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	op := "add"
	if _, err := strconv.Atoi(toks[len(toks)-1]); err == nil {
		op = "replace"
	} else if cur, ok := d.value(toks); ok && !isZeroJSON(cur) {
		op = "replace"
	}
	return []jsonpatch.Operation{{Op: op, Path: pointerOf(toks), Value: raw}}
}

func isZeroJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case float64:
		return x == 0
	case string:
		return x == ""
	case bool:
		return !x
	}
	return false
}

// fix returns a patch that resolves e, or nil when there is no certain fix.
func (d *diagnoser) fix(e ValidationError) []jsonpatch.Operation {
	toks, ok := fieldTokens(e.Field)
	if !ok || len(toks) == 0 {
		return nil
	}
	switch e.Code {
	case "TRANSITION_TOO_LONG", "TRANSITIONS_OVERLAP":
		return d.fitTransition(clipIndex(toks))
	case "AVATAR_DURATION_EXCEEDED":
		return d.fitAvatar(clipIndex(toks))
	case "ODD_RESOLUTION":
		w, h, ok := parseResolution(d.spec.Output.Resolution)
		// Only when the even size is valid: rounding a 1 px side down gives 0,
		// and an oversized one stays out of range.
		if !ok || !resolutionInRange(w&^1, h&^1) {
			return nil
		}
		return d.set(toks, fmt.Sprintf("%dx%d", w&^1, h&^1))
	case "INVALID_FPS":
		// fps has no omitempty, so a missing value reads back as 0: that is
		// "not set", not "below 1", and the usual default is 30.
		cur, _ := d.number(toks)
		switch {
		case cur < 1:
			return d.set(toks, 30)
		case cur > 120:
			return d.set(toks, 120)
		}
		return nil
	case "BITRATE_CAP_EXCEEDED":
		capKbps := d.limits.MaxBitrate1080pKbps
		if w, h, ok := parseResolution(d.spec.Output.Resolution); ok && (w > 1920 || h > 1920) {
			capKbps = d.limits.MaxBitrate4KKbps
		}
		if capKbps <= 0 {
			return nil
		}
		return d.set(toks, fmt.Sprintf("%dk", capKbps))
	case "CODEC_CONTAINER_MISMATCH":
		return d.set(toks, "vp9")
	case "UNKNOWN_SOURCE", "UNKNOWN_AUDIO_SOURCE":
		keys := make([]string, 0, len(d.spec.Sources))
		for k := range d.spec.Sources {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if best := nearestValue(d.str(toks), keys); best != "" {
			return d.set(toks, best)
		}
		return nil
	case "UNKNOWN_CAPTION_FONT":
		if best := nearestValue(d.str(toks), fontlib.IDs()); best != "" {
			return d.set(toks, best)
		}
		return nil
	}

	key := e.Code + ":" + lastName(toks)
	if r, ok := numericRanges[key]; ok {
		cur, ok := d.number(toks)
		if !ok {
			return nil
		}
		v := math.Min(math.Max(cur, r.min), r.max)
		if r.integer {
			if v != math.Trunc(v) {
				// Round toward the inside of the range.
				if cur < r.min {
					v = math.Ceil(v)
				} else {
					v = math.Floor(v)
				}
			}
			if v == cur {
				return nil
			}
			return d.set(toks, int(v))
		}
		if v == cur {
			return nil
		}
		return d.set(toks, v)
	}
	if allowed, ok := enumValues[key]; ok {
		if best := nearestValue(d.str(toks), allowed); best != "" {
			return d.set(toks, best)
		}
	}
	return nil
}

// clipIndex returns n for a field under timeline[n], or -1.
func clipIndex(toks []string) int {
	if len(toks) < 2 || toks[0] != "timeline" {
		return -1
	}
	i, err := strconv.Atoi(toks[1])
	if err != nil {
		return -1
	}
	return i
}

// fitTransition shortens clip i's transition_out so it fits both clips it
// joins and leaves room for their other transitions. When nothing fits, the
// duration becomes 0 (a hard cut), which is valid and keeps the type.
func (d *diagnoser) fitTransition(i int) []jsonpatch.Operation {
	tl := d.spec.Timeline
	if i < 0 || i >= len(tl)-1 || tl[i].TransitionOut == nil {
		return nil
	}
	cur, next := ClipEffectiveDuration(tl[i]), ClipEffectiveDuration(tl[i+1])
	if cur <= 0 || next <= 0 {
		return nil
	}
	limit := math.Min(cur, next) / 2
	if i > 0 {
		if in := tl[i-1].TransitionOut; in != nil && in.Duration > 0 {
			limit = math.Min(limit, cur-in.Duration-0.05)
		}
	}
	if i+1 < len(tl)-1 {
		if out := tl[i+1].TransitionOut; out != nil && out.Duration > 0 {
			limit = math.Min(limit, next-out.Duration-0.05)
		}
	}
	dur := math.Floor(limit*100) / 100
	if dur < 0.05 {
		dur = 0
	}
	if dur == tl[i].TransitionOut.Duration {
		return nil
	}
	return d.set([]string{"timeline", strconv.Itoa(i), "transition_out", "duration"}, dur)
}

// fitAvatar trims an avatar clip to the 12 s MiniMax-H3 limit.
func (d *diagnoser) fitAvatar(i int) []jsonpatch.Operation {
	if i < 0 || i >= len(d.spec.Timeline) {
		return nil
	}
	start := d.spec.Timeline[i].Start
	end := math.Floor((start+12)*1000) / 1000
	if end-start > 12 {
		end -= 0.001 // float rounding left it just over the limit
	}
	// For a very large start, float64 steps are wider than 1 ms and no end fits.
	if end <= start || end-start > 12 {
		return nil
	}
	return d.set([]string{"timeline", strconv.Itoa(i), "end"}, math.Round(end*1000)/1000)
}

func parseResolution(res string) (int, int, bool) {
	m := resolutionPattern.FindStringSubmatch(res)
	if m == nil {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(m[1])
	h, err2 := strconv.Atoi(m[2])
	return w, h, err1 == nil && err2 == nil
}

// maxSuggestLen is the longest name, in bytes, that suggestions are computed
// for. The edit distance of two names costs the product of their lengths.
const maxSuggestLen = 256

// nearestValue returns the allowed value closest to cur (case, "-" and " "
// ignored), or "" when none is close enough or two are equally close.
func nearestValue(cur string, allowed []string) string {
	norm := strings.NewReplacer("-", "_", " ", "_")
	c := norm.Replace(strings.ToLower(strings.TrimSpace(cur)))
	if c == "" || len(c) > maxSuggestLen {
		return ""
	}
	best, bestDist, tie := "", 4, false
	for _, a := range allowed {
		if len(a) > maxSuggestLen {
			continue
		}
		dist := levenshtein(c, norm.Replace(strings.ToLower(a)))
		switch {
		case dist < bestDist:
			best, bestDist, tie = a, dist, false
		case dist == bestDist && best != "":
			tie = true
		}
	}
	if best == "" || tie || best == cur {
		return ""
	}
	// A short value that differs in most of its letters is a guess, not a typo.
	if bestDist > 0 && bestDist*2 > len([]rune(c)) {
		return ""
	}
	return best
}

type numRange struct {
	min, max float64
	integer  bool
}

// numericRanges mirrors the range checks in ValidateTimeline, keyed by
// "<code>:<field name>". Bounds are inclusive there, so clamping fixes them.
var numericRanges = map[string]numRange{
	"INVALID_SPEED:speed":                           {0.25, 4, false},
	"INVALID_VOLUME:volume":                         {0, 5, false},
	"INVALID_TARGET_LUFS:target_lufs":               {-24, -9, false},
	"INVALID_FONT_SCALE:font_scale":                 {0.5, 2, false},
	"INVALID_FREEZE_END:freeze_end":                 {0, 15, false},
	"INVALID_AUDIO_FADE:audio_fade_in":              {0, 30, false},
	"INVALID_AUDIO_FADE:audio_fade_out":             {0, 30, false},
	"INVALID_AUDIO_CUT:audio_lead_in":               {0, 10, false},
	"INVALID_AUDIO_CUT:audio_tail_out":              {0, 10, false},
	"INVALID_OVERLAY_SCALE:scale":                   {0.05, 1, false},
	"INVALID_OVERLAY_OPACITY:opacity":               {0, 1, false},
	"INVALID_OVERLAY_MARGIN:margin":                 {0, 400, true},
	"INVALID_OVERLAY_FADE:fade_in":                  {0, 30, false},
	"INVALID_OVERLAY_FADE:fade_out":                 {0, 30, false},
	"INVALID_OVERLAY_ANIMATION:animation_duration":  {0.05, 5, false},
	"INVALID_OVERLAY_SOURCE_START:source_start":     {0, math.Inf(1), false},
	"INVALID_TEXT_FADE:fade_in":                     {0, 30, false},
	"INVALID_TEXT_FADE:fade_out":                    {0, 30, false},
	"INVALID_FONT_SIZE:font_size":                   {16, 160, true},
	"INVALID_WIDGET_HEIGHT:height":                  {4, 300, true},
	"INVALID_WIDGET_OPACITY:opacity":                {0, 1, false},
	"INVALID_TTS_SPEED:speed":                       {0.5, 2, false},
	"INVALID_SPLIT_RATIO:ratio":                     {0.2, 0.8, false},
	"INVALID_COLOR_GRADE:brightness":                {-1, 1, false},
	"INVALID_COLOR_GRADE:contrast":                  {0, 3, false},
	"INVALID_COLOR_GRADE:saturation":                {0, 3, false},
	"INVALID_COLOR_GRADE:sharpen":                   {0, 2, false},
	"INVALID_MAX_WORDS_PER_LINE:max_words_per_line": {1, 20, true},
	"INVALID_AVATAR_DIMENSIONS:width":               {320, 1280, true},
	"INVALID_AVATAR_DIMENSIONS:height":              {320, 1280, true},
	"INVALID_BLUR_STRENGTH:strength":                {2, 40, true},
	"INVALID_SUBTITLE_REMOVAL_DILATE:dilate_px":     {0, 40, true},
	"INVALID_CONTACT_SHEET:columns":                 {1, 8, true},
	"INVALID_CONTACT_SHEET:rows":                    {1, 8, true},
	"INVALID_CONTACT_SHEET:interval_sec":            {0.25, math.Inf(1), false},
	"INVALID_START_AT:start_at":                     {0, math.Inf(1), false},
	"INVALID_THUMBNAIL_TIME:at_seconds":             {0, math.Inf(1), false},
	"INVALID_CLIP_START:start":                      {0, math.Inf(1), false},
	"INVALID_OVERLAY_START:start":                   {0, math.Inf(1), false},
	"INVALID_SPLIT_START:secondary_start":           {0, math.Inf(1), false},
}

// enumValues mirrors the enum checks in ValidateTimeline, keyed by
// "<code>:<field name>". Keep it in sync when an enum gains a value.
var enumValues = map[string][]string{
	"INVALID_FORMAT:format":                  {"mp4", "mov", "webm", "gif"},
	"INVALID_CACHE_MODE:cache":               {"auto", "refresh"},
	"INVALID_QUALITY:quality":                {"final", "draft"},
	"INVALID_COLOR_SPACE:target_space":       {"sdr_bt709", "hdr_bt2020_pq", "hdr_bt2020_hlg"},
	"INVALID_TONE_MAPPING:tone_mapping":      {"bt2390", "hable", "reinhard", "mobius"},
	"INVALID_RIFE_MODEL:model":               {"rife_v4.25", "rife_v4.26"},
	"INVALID_CODEC:codec":                    {"h264", "h265", "vp9", "av1"},
	"INVALID_RATE_CONTROL:rate_control":      {"crf", "capped_vbr", "abr", "cbr"},
	"INVALID_PIXEL_FORMAT:pixel_format":      AllowedPixelFormats,
	"INVALID_AUDIO_EFFECT:audio_effects":     {"denoise", "telephone", "echo", "bass_boost", "podcast_voice"},
	"INVALID_BLUR_MODE:mode":                 {"blur", "pixelate"},
	"INVALID_MOTION:motion":                  {"none", "zoom_in", "zoom_out", "pan_left", "pan_right"},
	"INVALID_LIPSYNC_MODEL:model":            {"fast", "quality", "studio"},
	"INVALID_AVATAR_MODEL:model":             {"minimax_h3"},
	"INVALID_SUBTITLE_REMOVAL_DETECT:detect": {"auto", "regions"},
	"INVALID_SUBTITLE_REMOVAL_BAND:band":     {"lower", "upper", "full"},
	"INVALID_TRANSITION_TYPE:type": {"fade", "dissolve", "fadeblack", "fadewhite",
		"wipeleft", "wiperight", "wipeup", "wipedown",
		"slideleft", "slideright", "smoothleft", "smoothright",
		"zoomin", "circleopen", "circleclose"},
	"INVALID_SPLIT_LAYOUT:layout":               {"vertical", "horizontal"},
	"INVALID_OVERLAY_POSITION:position":         {"top_left", "top_right", "bottom_left", "bottom_right", "center", "custom"},
	"INVALID_OVERLAY_MASK:mask":                 {"none", "circle", "rounded"},
	"INVALID_OVERLAY_ANIMATION:enter_animation": {"none", "slide_left", "slide_right", "slide_up", "slide_down"},
	"INVALID_OVERLAY_BLEND_MODE:blend_mode":     {"normal", "screen", "multiply", "overlay", "lighten", "darken"},
	"INVALID_TEXT_STYLE:style":                  {"title_card", "lower_third", "cta_banner", "pill_badge"},
	"INVALID_TEXT_POSITION:position":            {"top_left", "top_center", "top_right", "center", "bottom_left", "bottom_center", "bottom_right"},
	"INVALID_WIDGET_TYPE:type":                  {"progress_bar", "audio_waveform"},
	"INVALID_WIDGET_POSITION:position":          {"top", "bottom"},
	"INVALID_TTS_PROVIDER:provider":             {"auto", "fish_audio", "openai_compat", "dashscope"},
	"INVALID_AUDIO_ROLE:role":                   {"voiceover", "bgm"},
	"INVALID_FIT_DURATION:fit_duration":         {"stretch_audio", "trim", "none"},
	"INVALID_CAPTION_ENGINE:engine":             {"auto", "ass", "skia"},
	"INVALID_CAPTION_PRESET:preset":             {"clean", "boxed", "karaoke", "hormozi_pop", "minimal_karaoke", "clean_bold", "pill_box_emoji", "gradient_pop", "brand_pill"},
	"INVALID_CAPTION_SOURCE:source":             {"auto_asr", "words"},
	"INVALID_CAPTION_POSITION:position":         {"top_center", "middle_center", "bottom_center"},
	"INVALID_SAFE_ZONE:safe_zone":               {"none", "tiktok_9_16", "reels_9_16", "shorts_9_16"},
}
