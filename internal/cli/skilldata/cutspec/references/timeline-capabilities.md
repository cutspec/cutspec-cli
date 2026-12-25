# CutSpec Timeline Capabilities Reference

Complete field-by-field reference for CutSpec Timeline JSON (`schemas/timeline.schema.json`). Every object enforces `additionalProperties: false`.

## Table of Contents

1. [Top-Level Structure](#1-top-level-structure)
2. [`output` — Format, Color, Encoding, Audio, Thumbnail, RIFE, Webhook](#2-output)
3. [`sources` — Media & LUT Registry](#3-sources)
4. [`timeline[]` — Clip Editing, FX, Blur, Lip-Sync, Transitions](#4-timeline)
5. [`split_screen` — Dual-View Layouts](#5-split_screen)
6. [`overlays[]` — Picture-in-Picture & Logo Overlays](#6-overlays)
7. [`text_overlays[]` — Title Cards, Lower Thirds & CTA Banners](#7-text_overlays)
8. [`widgets[]` — Progress Bar & Audio Waveform](#8-widgets)
9. [`audio_overlay[]` — BGM, SFX & Auto-Ducking](#9-audio_overlay)
10. [`captions` — ASS & Route-B (CJK/Emoji) Dynamic Subtitles](#10-captions)
11. [`timeline[].avatar` — Single-Image Digital Human (MiniMax-H3 Ref2VA)](#11-timelineavatar-modal-gpu--minimax-h3-ref2va)
12. [TTS Voiceover & Fish Audio `s3-pro` Emotion / Scoped Tags](#12-tts-voiceover--fish-audio-s3-pro-emotion--scoped-tags)
13. [`dub` — Video Translation (Modal GPU Stage `DUBBING`)](#13-dub--video-translation-modal-gpu-stage-dubbing)

---

## 1. Top-Level Structure

Required keys: `output`, `sources`, `timeline`.
Optional keys: `split_screen`, `overlays`, `text_overlays`, `widgets`, `audio_overlay`, `captions`.

---

## 2. `output`

| Field | Type | Required | Values / Range | Default | Notes |
| :--- | :--- | :---: | :--- | :--- | :--- |
| `format` | string | Yes | `mp4`, `mov`, `webm`, `gif` | — | `gif` uses 2-pass `palettegen`+`paletteuse` (no audio) |
| `resolution` | string | Yes | `^\d+x\d+$` (e.g. `1080x1920`) | — | Width x Height in pixels |
| `fps` | integer | Yes | `1` – `120` | — | Target output frame rate |
| `webhook_url` | string\|null | No | Public `https://` URL | `null` | Signed with `X-Signature-256` HMAC-SHA256 |
| `cache` | string | No | `auto`, `refresh` | `auto` | `auto` reuses unchanged TTS / transcripts / GPU stage results from earlier renders in the workspace at no charge; `refresh` recomputes them and replaces the cached results |

### `output.color`
- `target_space`: `sdr_bt709`, `hdr_bt2020_pq`, `hdr_bt2020_hlg`
- `tone_mapping`: `bt2390`, `hable`, `reinhard`, `mobius`
- `auto_normalize_hdr`: boolean (default `true`) — automatically tone-maps HDR sources to SDR when `target_space` is SDR.

### `output.frame_interpolation` (Modal GPU Stage)
- `enabled`: boolean
- `model`: `rife_v4.25`, `rife_v4.26` (recommended)
- `scene_detection`: boolean (default `true`) — avoids ghosting across hard scene cuts.
- Use when `output.fps` is higher than source fps (e.g. 24/30 -> 60fps).

### `output.encoding`
- `codec`: `h264`, `h265`, `vp9`, `av1`
- `rate_control`: `crf`, `capped_vbr`, `abr`, `cbr`
- `video_bitrate`, `max_bitrate`, `audio_bitrate`: string (e.g. `"8M"`, `"192k"`) or `null`
- `target_size_mb`: number or `null` (auto-computes bitrate to fit file size budget)
- `two_pass`: boolean (default `false`)
- `pixel_format`: `yuv420p` (default), `yuv420p10le`, `yuv422p`, `yuv422p10le`, `yuv444p`, `yuv444p10le`

### `output.audio`
- `loudnorm`: boolean (default `false`) — EBU R128 loudness normalization
- `target_lufs`: number `-24` to `-9` (default `-14`, standard for YouTube/TikTok/Podcasts)

### `output.quality`
- `final` (default): renders at full `output.resolution`.
- `draft`: downscales proportionally to `<= 540p` (even dimensions, overlays/widgets/captions/text cards scaled proportionally), encodes with `ultrafast` single-pass at **50% off `base_cpu` credits**, and skips RIFE frame interpolation (0 RIFE credits in draft). Revise `/output/quality` to `"final"` to produce full resolution while reusing cached TTS/ASR/Avatar/Reframe/Matting/Lip-Sync outputs automatically.

### `output.thumbnail`
- `enabled`: boolean (default `false`) — extracts a JPEG thumbnail and returns `thumbnail_url` alongside `output_url`
- `at_seconds`: number `>= 0` — timestamp in the final timeline to capture

### `output.contact_sheet`
- `enabled`: boolean (default `false`) — exports a tiled JPEG contact sheet of the rendered output (`contact_sheet_url`, 0 extra credits, non-fatal if extraction fails) so multimodal agents can visually verify framing, captions, and safe zones before revising to `final`
- `columns`: integer `1`–`8` (default `3`)
- `rows`: integer `1`–`8` (default `2`)
- `interval_sec`: number `>= 0.25` (omit to evenly span the full output duration)

---

## 3. `sources`

Map of short alias -> URI string (`asset://ast_...` or public `https://...`).
Can hold video clips, still images (PNG/JPEG/WebP), audio tracks (MP3/WAV/AAC/M4A), and 3D LUT files (`.cube`).

```json
"sources": {
  "main": "asset://ast_01abc...",
  "broll": "asset://ast_02def...",
  "logo": "asset://ast_03ghi...",
  "bgm": "asset://ast_04jkl...",
  "cinema_lut": "https://cdn.example.com/film.cube"
}
```

---

## 4. `timeline[]`

Ordered array of clips concatenated sequentially.

| Field | Type | Required | Values / Range | Default | Notes |
| :--- | :--- | :---: | :--- | :--- | :--- |
| `source` | string | Yes | Key in `sources` | — | Video or still image |
| `start` | number | Yes | `>= 0` | — | Source in-point (seconds); `0` for still images |
| `end` | number | Yes | `> start` | — | Source out-point (seconds); defines display duration for still images |
| `crop` | string | No | `center*`, `blur_pad*`, `auto_reframe`, `auto_reframe_9_16`, `auto_reframe_16_9`, `auto_reframe_1_1`, or `w:h[:x:y]` | — | `blur_pad*` fills with blurred source; `auto_reframe*` runs GPU face-tracking crop |
| `speed` | number | No | `0.25` – `4.0` | `1.0` | Scales both video PTS and audio `atempo` |
| `volume` | number | No | `0` – `5.0` | `1.0` | Linear gain multiplier |
| `mute` | boolean | No | `true` / `false` | `false` | Silences clip audio |
| `motion` | string | No | `none`, `zoom_in`, `zoom_out`, `pan_left`, `pan_right` | `none` | Ken Burns motion for still image sources |
| `reverse` | boolean | No | `true` / `false` | `false` | Reverses video + audio. All reversed clips together: about 23s at 1080p30, less at a higher resolution/fps (`REVERSE_TOO_LONG`) |
| `freeze_end` | number | No | `0` – `15` | `0` | Holds final frame for N seconds (with silence) |
| `audio_fade_in` | number | No | `0` – `30` | `0` | Per-clip audio fade-in duration (seconds) |
| `audio_fade_out` | number | No | `0` – `30` | `0` | Per-clip audio fade-out duration (seconds) |
| `audio_lead_in` | number | No | `0` – `10` | `0` | **J-Cut**: starts clip audio N seconds before its video cut |
| `audio_tail_out` | number | No | `0` – `10` | `0` | **L-Cut**: extends clip audio N seconds past its video cut |
| `audio_effects` | string[] | No | `denoise`, `telephone`, `echo`, `bass_boost`, `podcast_voice` (max 8) | `[]` | Applied in order |

### `timeline[].transform`
- `rotate`: integer `0`, `90`, `180`, `270` (default `0`, clockwise degrees)
- `flip_h`: boolean (default `false`, horizontal mirror)
- `flip_v`: boolean (default `false`, vertical flip)

### `timeline[].color_grade`
- `brightness`: `-1.0` to `1.0` (default `0`)
- `contrast`: `0` to `3.0` (default `1.0`)
- `saturation`: `0` to `3.0` (default `1.0`)
- `sharpen`: `0` to `2.0` (default `0`)
- `lut_source`: key in `sources` pointing to a `.cube` 3D LUT file

### `timeline[].blur_regions[]` (Privacy Masking)
Array of normalized rectangles (`0.0` to `1.0` relative to frame width/height):
- `x`*, `y`* (`0`–`1`), `width`*, `height`* (`>0`–`1`)
- `mode`: `blur` (default) or `pixelate`
- `strength`: integer `2`–`40` (default `16`)

### `timeline[].transition_out` (15 xfade Transitions)
- `type`*: `fade`, `dissolve`, `fadeblack`, `fadewhite`, `wipeleft`, `wiperight`, `wipeup`, `wipedown`, `slideleft`, `slideright`, `smoothleft`, `smoothright`, `zoomin`, `circleopen`, `circleclose`
- `duration`*: seconds (`> 0`, must be shorter than both adjacent clips)

### `timeline[].background_removal` & `overlays[].background_removal` (Modal GPU Stage)
Green-screen-free temporally-consistent video matting via RobustVideoMatting:
- `enabled`*: boolean
- `background`: `transparent` (alpha WebM — default for `overlays[]`), `blur` (portrait bokeh — default for `timeline[]`), or `#RRGGBB` solid studio backdrop

### `timeline[].lip_sync` (Modal GPU Stage)
- `enabled`*: boolean
- `audio_source`: key in `sources` (required when `enabled: true`)
- `model`: `fast` (MuseTalk — fastest/cheapest), `quality` (LatentSync — highest fidelity), `studio` (clips up to 300s; no limit on the dubbed clip)
- `only_talking_segments`: boolean (default `true`) — active speaker detection skips non-talking frames

---

## 5. `split_screen`

Composites a secondary video alongside the main `timeline`:
- `layout`*: `vertical` (top/bottom) or `horizontal` (left/right)
- `secondary_source`*: key in `sources`
- `secondary_start`: number `>= 0` (default `0`)
- `secondary_crop`: same presets/syntax as `timeline[].crop`
- `ratio`: number `0.2`–`0.8` (default `0.5`, main video share)

---

## 6. `overlays[]` (Max 20)

Picture-in-picture B-roll video or image/logo watermark over the timeline:
- `source`*: key in `sources`
- `start`*, `end`*: timeline timestamps in seconds (`end > start`)
- `position`: `top_left`, `top_right` (default), `bottom_left`, `bottom_right`, `center`, `custom`
- `x`, `y`: integers in pixels (required when `position: "custom"`)
- `scale`: `0.05`–`1.0` (default `0.25`, relative to output width)
- `opacity`: `0`–`1.0` (default `1.0`)
- `margin`: `0`–`400` px (default `32`)
- `source_start`: `>= 0` s (default `0`, in-point for video overlays)
- `chroma_key`: `{ "color": "#00FF00", "similarity": 0.3, "blend": 0.1 }` — green/blue-screen keying
- `mask`: `none` (default), `circle` (circular talking-head PiP), `rounded` (rounded card with `corner_radius`: `0`–`500`, default `24`)
- `fade_in`, `fade_out`: `0`–`30` s alpha fades (works on both video and static PNG overlays)
- `enter_animation`: `none` (default), `slide_left`, `slide_right`, `slide_up`, `slide_down` (with `animation_duration`: `0.05`–`5.0`, default `0.35` s)
- `blend_mode`: `normal` (default), `screen`, `multiply`, `overlay`, `lighten`, `darken` (full-canvas RGB blend for light leaks, grain, flares)

---

## 7. `text_overlays[]`

Static or timed styled text cards (full CJK + Latin support via Noto fonts):
- `text`* (1–200 chars), `subtitle` (optional, max 200 chars)
- `start`*, `end`*: timeline timestamps in seconds
- `style`: `title_card`, `lower_third` (default), `cta_banner`, `pill_badge`
- `position`: `top_left`, `top_center`, `top_right`, `center`, `bottom_left`, `bottom_center`, `bottom_right`
- `bg_color`, `text_color`: hex strings (e.g. `"#111827"`, `"#FFFFFF"`)
- `font_size`: integer `16`–`160`
- `fade_in`, `fade_out`: `0`–`30` s alpha fades on the text card

---

## 8. `widgets[]` (Max 4)

Data-driven visual HUD overlays:
- `type`*: `progress_bar` or `audio_waveform`
- `position`: `top` or `bottom`
- `color`: `#RRGGBB`
- `height`: integer `4`–`300` px
- `opacity`: `0`–`1.0` (default `0.9`)

---

## 9. `audio_overlay[]` (Max 8)

Background music, sound effects, or inline TTS voiceover mixed under the main audio (provide either `source` or `tts`):
- `source`: key in `sources` (required unless `tts` is provided)
- `role`: optional `voiceover` or `bgm` — `voiceover` mixes this track into `auto_asr` caption transcription (useful when passing a pre-generated `/v1/media/tts` `asset://` file); `bgm` explicitly excludes it from ASR. Omit for default auto behavior (inline `tts` included, file tracks excluded).
- `volume`: `0`–`5` (recommended `0.15`–`0.30` for BGM under speech)
- `fit_duration`: `stretch_audio`, `trim`, `none`
- `loop`: boolean (default `false`)
- `start_at`: number `>= 0` (timeline start time in seconds)
- `fade_in`, `fade_out`: seconds (`>= 0`)
- `ducking`: boolean (default `false`) — automatically lowers this track when speech is active on the main track or on any `role: "voiceover"` overlay (TTS narration, dub track)
- `tts`: optional inline TTS voiceover object (when provided, `source` may be omitted): `{ "text": "...", "provider": "auto|fish_audio|openai_compat", "voice": "...", "model": "...", "speed": 1.0, "instructions": "...", "reference_source": "<source alias>", "reference_text": "..." }`. With `fish_audio` (`s3-pro` default), `text` supports open-domain `[bracket]` cues (`[excited]`, `[chuckle]`, `[sigh]`, `[whispering]`, `[emphasis]`) and scoped `<tag>...</tag>` wrappers (`<whisper>...</whisper>`, `<emphasis>...</emphasis>`).

---

## 10. `captions`

Burned-in subtitles. Chinese and Latin text are spaced and wrapped correctly: no spaces between Chinese characters, ASR fragments rejoined ("T"+"erm"+"inal" → Terminal), at most 2 balanced lines. Captions hold through short pauses and fade only at real gaps.

- `enabled`: boolean
- `source`: `auto_asr` (transcribe main audio automatically) or `words` (explicit word timings; use this to fix ASR mistakes)
- `preset`: caption style. Every engine draws every preset.
  - `clean` (default): sentence captions, white bold text with a soft outline and shadow. Best for explainers, interviews, Chinese content.
  - `boxed`: white text on a translucent dark box. Best for busy or bright footage.
  - `karaoke`: words turn `highlight_color` as they are spoken.
  - `hormozi_pop`: short-video bursts of about 3 words. The spoken word pops and turns `highlight_color`; Latin is uppercased.
  - `pill_box_emoji` / `gradient_pop` / `brand_pill`: rounded pill backdrops with color emoji and a highlight pill on the spoken word (RGBA overlay engine; on `engine: "ass"` they render as `boxed`).
  - Legacy aliases: `clean_bold` = `clean`, `minimal_karaoke` = `karaoke`.
- `font`: bundled caption font (default `noto_sans_sc`). All are open source (SIL OFL 1.1) and free for commercial videos. List them with `cutspec fonts`, MCP `list_caption_fonts` or `GET /v1/fonts`.

  | `font` | Font | Script | Good for |
  | :-- | :-- | :-- | :-- |
  | `noto_sans_sc` (default) | 思源黑体 Noto Sans SC | Chinese + Latin | general captions, narration |
  | `noto_serif_sc` | 思源宋体 Noto Serif SC | Chinese + Latin | documentary, interviews, literary |
  | `lxgw_wenkai` | 霞鹜文楷 LXGW WenKai | Chinese + Latin | warm lifestyle, reading, vlogs |
  | `smiley_sans` | 得意黑 Smiley Sans | Chinese + Latin | trendy tech / youth titles |
  | `zcool_kuaile` | 站酷快乐体 ZCOOL KuaiLe | Chinese + Latin | playful, variety-show |
  | `zcool_qingke_huangyou` | 站酷庆科黄油体 | Chinese + Latin | bold headline lettering |
  | `ma_shan_zheng` | 马善政毛笔楷书 Ma Shan Zheng | Chinese + Latin | brush calligraphy, 国风 |
  | `inter` | Inter | Latin only | neutral, highly legible |
  | `montserrat` | Montserrat | Latin only | geometric social captions |
  | `poppins` | Poppins | Latin only | friendly rounded geometric |
  | `bebas_neue` | Bebas Neue | Latin only | all-caps headlines |
  | `anton` | Anton | Latin only | heavy condensed impact |

  Latin-only fonts draw any Chinese characters with `noto_sans_sc`.
- `font_url`: optional custom font, a public `https://` `.ttf`/`.otf`/`.ttc` (max 15 MB). Licensing is the caller's responsibility. It takes precedence over `font`. If it has no Chinese glyphs, Chinese characters and full-width punctuation fall back to `font` (`noto_sans_sc` if `font` is Latin-only); other missing glyphs are not substituted. A `.ttc` uses its Simplified Chinese face when it has one. For example, `{"font_url": "https://…/Brand.ttf", "font": "lxgw_wenkai"}` renders Latin in Brand and Chinese in LXGW WenKai.
- `font_scale`: `0.5`–`2.0` (default `1.0` = 5.2% of the frame's shorter side, e.g. 56 px at 1080p; `hormozi_pop` is 15% larger)
- `engine`: `auto` (default; libass for `clean`/`boxed`/`karaoke`/`hormozi_pop`, RGBA overlay for the pill presets), `ass` (libass), `skia` (Pillow RGBA overlay; color emoji)
- `position`: `top_center`, `middle_center`, `bottom_center`
- `safe_zone`: `none`, `tiktok_9_16`, `reels_9_16`, `shorts_9_16` (keeps captions clear of platform UI chrome). Default: `tiktok_9_16` for portrait output, `none` for landscape/square, where captions sit 7.5% above the bottom edge.
- `max_words_per_line`: integer `1`–`20`. This is the words per caption. Default: 3 for `hormozi_pop` and pill presets, 7 otherwise; Chinese groups to about 10 characters.
- `highlight_color`: `#RRGGBB` or `#RRGGBBAA` (`karaoke`, `hormozi_pop`, pill presets)
- `words`: required when `source: "words"` — array of `{ "word": "...", "start": 0.1, "end": 0.5 }` (max 20,000). Chinese can be given as phrases or single characters.

Example:

```json
"captions": {
  "enabled": true,
  "source": "auto_asr",
  "preset": "clean",
  "font": "lxgw_wenkai",
  "font_scale": 1.1
}
```

---

## 11. `timeline[].avatar` (Modal GPU — MiniMax-H3 Ref2VA)

Generate a native lip-synced 24fps talking-head video **with synchronized speech audio** directly from a single reference portrait image (`clip.source`):
- `enabled`: boolean
- `model`: `minimax_h3` (default; 6-step INT8/NVFP4 Ref2VA on Modal L4 with FP32 Audio VAE)
- `speech`: spoken dialogue lines (max 1,000 chars; auto-wrapped into a studio talking-head `integrated_multimodal_description` prompt when `prompt` is omitted)
- `prompt`: optional full MiniMax-H3 `integrated_multimodal_description` prompt (max 4,000 chars; overrides `speech` template when provided)
- `voice_style`: optional voice timbre/delivery description (max 400 chars, used with `speech`)
- `width`, `height`: integers `320`–`1280` (default `832×480`, snapped to multiples of 16)
- `seed`: optional non-negative integer for deterministic generation
- **Duration & billing**: up to `12.0s` per clip (automatically snapped to MiniMax-H3 valid frame lengths `n % 17 == 5`, `39`–`243` frames at `24 fps`, e.g., `5.17s = 124f`, `8.0s = 192f`, `10.1s = 243f`); billed at **25 credits/sec** + base render.
- **Composability**: runs before `auto_reframe`, `background_removal`, `frame_interpolation` (RIFE), `captions`, `overlays`, `audio_overlay` (BGM ducking), and `loudnorm`, so a generated digital human can be matted onto slides, reframed to 9:16, interpolated to 60fps, and captioned in a single Timeline JSON.

---

## 12. TTS Voiceover & Fish Audio `s3-pro` Emotion / Scoped Tags

Available via `POST /v1/media/tts`, CLI `cutspec tts`, MCP `generate_tts`, or inline `audio_overlay[].tts`:
- **Pricing**: **20 credits / 1,000 UTF-8 bytes** (minimum 1 credit; ~60 credits per 1,000 CJK chars / ~13 credits per 1-min Mandarin voiceover). A synthesis that fails is not charged. Text is limited to 5,000 characters (instructions and reference_text 1,000 each).
- **Providers**:
  - `fish_audio` (default model: **`s3-pro`**) — multilingual (ZH/EN/JA/KO+), supports zero-shot voice cloning (`reference_audio` / `reference_source`) and inline emotion/prosody direction.
  - `openai_compat` — standard `POST /audio/speech` (works with GateMux `qwen-audio-3.0-tts-plus`, OpenAI `gpt-4o-mini-tts`, DashScope, etc.; supports `instructions`).
  - `auto` (default) — picks `TTS_DEFAULT_PROVIDER`, then `fish_audio`, then `openai_compat`.

### Available Voices (`voice` parameter)

| Provider | How `voice` Works | Built-in / Common Options |
| :--- | :--- | :--- |
| **`fish_audio`** (`s3-pro`) | Accepts any 32-char Fish Audio `reference_id` from [fish.audio/discovery](https://fish.audio/discovery), or omit to use server default `FISH_AUDIO_VOICE_ID`. For custom voices, pass `reference_audio` (10s sample) for zero-shot cloning. | Server default (`""`), any Fish Audio `reference_id`, or zero-shot `reference_audio` |
| **`openai_compat`** (OpenAI `gpt-4o-mini-tts` / `tts-1`) | Standard OpenAI voice name (omit to use server default `TTS_VOICE`). | `alloy` (default), `ash`, `ballad`, `coral`, `echo`, `fable`, `onyx`, `nova`, `sage`, `shimmer`, `verse`, `marin`, `cedar` |
| **`openai_compat`** (Qwen3-TTS / CosyVoice via GateMux or DashScope) | Provider voice ID (omit to use server default `TTS_VOICE`). | e.g. `longyuejinxiu`, `longxiaochun`, `longwan`, `longcheng`, `longshu`, `Cherry`, `Ethan`, `Serena`, `Chelsie` |

### Fish Audio `s3-pro` Inline Direction Syntax (embedded in `text`)

> Do **not** use legacy `s1` parentheses like `(happy)` — `s3-pro` uses **square brackets `[...]`** and **scoped `<tag>...</tag>`** pairs.

| Category | Syntax | Examples |
| :--- | :--- | :--- |
| **Emotions (open-domain `[...]`)** | Place before sentence or word where shift begins | `[happy]`, `[sad]`, `[angry]`, `[excited]`, `[calm]`, `[confident]`, `[nervous]`, `[surprised]`, `[curious]`, `[sarcastic]` |
| **Tone & Delivery (`[...]`)** | Natural-language acting direction | `[whispering]`, `[soft voice]`, `[emphasis]`, `[professional broadcast tone]`, `[choked up, crying quietly]`, `[laughing nervously while trying to keep composure]` |
| **Paralinguistic / Sound Cues (`[...]`)** | Mid-sentence reactions & breath effects | `[chuckle]`, `[laugh]`, `[sigh]`, `[voice breaking]`, `[audience laughing]` |
| **Scoped Wrappers (`<tag>...</tag>`)** | `s3-pro` / `drama-3` only — restricts effect strictly to wrapped words | `<whisper>Go on without me.</whisper>`, `<emphasis>只激活 3.8B 参数</emphasis>就能扛住 100 万上下文` |

- **Placement tip**: Inline `[...]` cues shift delivery from that exact point onward (supporting mid-sentence pivots like `"The food scene is unreal. [sigh] But the rent..."`). Use `<whisper>...</whisper>` or `<emphasis>...</emphasis>` when you want the effect to stop cleanly right after the target phrase.

---

## 13. `dub` — Video Translation (Modal GPU Stage `DUBBING`)

Replaces the speech of one clip with translated lines, each voiced and fitted to the original speaking time. Get segments from `plan_dub` / `POST /v1/media/dub-plan` / `cutspec dub-plan`, then fill in `text`.
- `source` (required): sources alias of the dubbed video. Exactly one timeline clip may use it and it must be `timeline[0]`; that clip cannot use `speed`, `reverse`, `freeze_end`, `avatar`, or a `lip_sync.audio_source` (leave it empty, the dub drives lip-sync).
- `target_lang`: e.g. `en`.
- `segments[]` (required, 1–2000, sorted by `start`): `id` (unique), `speaker` (0–15), `start`, `end` (source-video seconds), `slot_end` (latest end; default = up to 1s into the following pause, 0.12s before the next line), `text` (required, ≤1000 chars), `source_text`, `budget_syllables` (informational), `pauses` (≤20 `{at, resume}`, from the plan: silent gaps inside the sentence; keep them unchanged).
- `voice`: `mode` `clone` (default, per-speaker clone from the original speech; needs `fish_audio`/`auto`) or `preset` (+ `voice`, any provider); `provider`, `model`. In clone mode `voice` is the fallback preset (e.g. a Fish Audio reference_id) for a speaker with under 3s of original speech; without it such a speaker is still cloned and flagged `weak_reference`.
- `speakers[]` (optional, ≤16): `{ "id": <speaker>, "voice": { ... }, "faces": [{ "start", "end", "x", "y", "r" }] }`, each with a `voice`, a position (`faces`, `face` or `off_screen: true`) or both. Pass `plan_dub`'s `dub_speakers` here unchanged: `faces` follows that speaker across shots (source seconds) and `off_screen` marks a narrator, whose lines change no mouth. `voice` gives one speaker its own voice (same fields as `voice`), e.g. clone the host and use a preset for a guest. `face` (`{"x", "y"}`) is the by-hand alternative for someone who stays in place: a point on that speaker's face (fractions of the frame from the top-left): with several people in frame, lip-sync then changes only the face nearest that point while the speaker's lines play, and leaves other faces as filmed (if no face is found near it, that part stays as filmed and is not billed). Give every speaker a position to keep lip-sync away from talking that is not in the dub. `face` and `faces` cannot be combined with `crop: "auto_reframe…"` on the dubbed clip, and lip_sync model `studio` (Sync.so) ignores them and changes the whole frame.
- `fit`: `max_tempo` 1.0–1.3 (default 1.15, pitch-preserving speed-up), `overflow` `spill` (default: run into the next pause and push later lines), `stretch_video` (slow the video while that sentence is spoken, up to `max_stretch`, then spill the rest) or `fail`; `max_stretch` 1.0–1.5 (default 1.25); `rewrite` (default `false`): before spilling or stretching, shorten lines that still do not fit with the managed translation model (up to two rounds; the shortened text is not billed again and is reported as `text` with `original_text`); `align_pauses` (default `true`): a line with `pauses` whose translation has as many clause breaks (commas) is voiced phrase by phrase, each phrase starting when the original speaker resumes (flag `pause_aligned`; falls back to the whole line when the phrases do not fit).
- `keep_background` (default `true`): separate and keep the original music/ambience under the dub.
- **Fitting tiers per line**: fits as is → `atempo` ≤ `max_tempo` → re-voiced at TTS speed ≤ 1.3 → shortened (`fit.rewrite`, method `rewrite`) → video slowed (`stretch_video`, per-line `video_stretch`) → spill (flag `overflow`). Lines are loudness-matched to the original speech.
- **`stretch_video` caveat**: the dubbed clip gets longer by `metrics.video_stretch.added_sec`; overlays, captions and other timings after a stretched sentence are not moved, so prefer it for a single-clip dub without timed overlays.
- **Clone check**: each cloned speaker gets a `similarity` score (speaker-embedding cosine of the dub vs. the original voice) in `metrics.dub.speakers[]`; below 0.4 it is flagged `clone_low_similarity` (try a longer/cleaner source or a preset voice). Never fails the render.
- **Lip-sync on a dub**: the dubbed clip is lip-synced in chunks cut at speech pauses; each chunk is cached on its own, so a revise that changes one line re-renders (and bills) only the chunks around it (with `stretch_video`, a change that moves the stretched video re-renders every chunk) (`LIPSYNC` metrics `dub_chunks`: `cached_chunks`, `rendered_chunks`, `silent_chunks`).
- **Billing**: each line at the TTS rate (20 credits / 1,000 UTF-8 bytes, min 1 per line) + 2 credits/sec separation (`credits_breakdown.dub`); lip-sync and render as usual. Cached lines and separation are free on revise.
- **Result**: the clip is muted and two `audio_overlay` tracks are added (`_dub_bgm` role `bgm`, `_dub_voice` role `voiceover`). With `captions.auto_asr`, when the dubbed clip is the only clip and no other voiceover/TTS track is mixed in, captions are built directly from the dub lines and their final timings (no ASR; `metrics.captions_source: "dub"`); otherwise ASR transcribes the dubbed speech.

---

## 14. `timeline[].subtitle_removal` — Hard-Subtitle Erasure (Modal GPU Stage `REMOVING_SUBTITLES`)

Erases burned-in subtitles (e.g. Chinese hard captions before English dubbing + new English `captions`) using Apache-2.0 RapidOCR + Big-LaMa ROI inpainting (3 credits/sec, cached per source+range+settings). Runs before `auto_reframe`, `background_removal`, `lip_sync`, and `captions`:
- `enabled` (required): `true`
- `detect`: `"auto"` (default: 4 Hz RapidOCR text detection inside `band` or inside `regions[]` if provided) | `"regions"` (erases explicit `regions[]` boxes directly without OCR — ideal for stylized graphic titles or fixed banners). Prefer `"auto"` with `regions[]` for captions: it erases only the text lines, while `"regions"` repaints the whole box and smears moving objects behind it. In `auto`, a detected line is erased whole when at least half of it lies in a region and left whole otherwise, and a solid background plate (pill / box) goes with its text, even where either reaches past the region In `auto`, text that clearly moves together with the picture (labels on a product in someone's hand) is left alone; use `"regions"` to erase such text.
- `band`: `"lower"` (default: `y=0.50..0.97`), `"upper"` (`y=0.03..0.46`), or `"full"` (`y=0.03..0.97`, auto-filters static top-corner channel logos)
- `regions[]` (optional, max 16): normalized `0..1` boxes `{ "x", "y", "width", "height", "start", "end" }` (optional clip-relative `start`/`end` seconds)
- `dilate_px`: integer `0..40` (default `14` at 720p scale) to consume thick subtitle outlines and shadows
