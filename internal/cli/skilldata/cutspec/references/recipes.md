# CutSpec Timeline JSON Recipes

Production-verified recipes you can adapt directly. Replace `asset://ast_...` with actual asset URIs from `cutspec upload`, `upload_local_media`, `create_upload_link`, or `/v1/uploads/init`.

## Table of Contents

1. [Short-Form Vertical Video (9:16 Blur-Pad + CJK/Emoji Captions + BGM Ducking + Widgets)](#1-short-form-vertical-video)
2. [Jump-Cut Talking Head (Silence Removal + Podcast Voice + Loudnorm)](#2-jump-cut-talking-head)
3. [Split-Screen Reaction / Comparison (WebM or MP4 + ASS Captions)](#3-split-screen-reaction)
4. [Image Slideshow with Ken Burns Motion & Transitions](#4-image-slideshow-ken-burns)
5. [Privacy Redaction + Speed Ramp + Reverse + Freeze Frame](#5-privacy-redaction-and-fx)
6. [GPU 60fps Frame Interpolation (RIFE v4.26)](#6-gpu-60fps-rife)
7. [GPU AI Lip-Sync (MuseTalk Fast / LatentSync Quality)](#7-gpu-lip-sync)
8. [Lightweight Animated GIF Export](#8-animated-gif)
9. [GPU Single-Image Digital Human Avatar (MiniMax-H3 Ref2VA)](#9-gpu-single-image-digital-human-avatar)
10. [Inline TTS Voiceover & Fish Audio Zero-Shot Voice Cloning](#10-inline-tts-voiceover-and-voice-cloning)
11. [GPU AI Background Removal (No Green Screen)](#11-gpu-ai-background-removal)
12. [GPU AI Face-Tracking Auto-Reframe (9:16)](#12-gpu-ai-auto-reframe)
13. [Iterating: Revise Caption Style and Trim, Then Re-Render](#13-iterating-revise-and-re-render)
14. [Video Translation Dub (Sentence-Aligned Voice Clone + Lip-Sync)](#14-video-translation-dub-sentence-aligned-voice-clone--lip-sync)
15. [Caption Fonts & Styles (Bundled OFL Fonts, Brand font_url with Chinese Fallback)](#15-caption-fonts-and-styles)

---

## 1. Short-Form Vertical Video

Reframes landscape footage to 9:16 with blurred padding, adds a logo watermark, progress bar, BGM with auto-ducking, Route-B CJK + Emoji captions inside TikTok safe zone, and auto-generates a cover thumbnail.

```json
{
  "output": {
    "format": "mp4",
    "resolution": "1080x1920",
    "fps": 30,
    "audio": { "loudnorm": true, "target_lufs": -14 },
    "thumbnail": { "enabled": true, "at_seconds": 1.0 }
  },
  "sources": {
    "clip1": "asset://ast_main",
    "clip2": "asset://ast_broll",
    "logo": "asset://ast_logo",
    "bgm": "asset://ast_bgm"
  },
  "timeline": [
    {
      "source": "clip1",
      "start": 0,
      "end": 6.0,
      "crop": "blur_pad_9_16",
      "audio_effects": ["denoise", "podcast_voice"],
      "transition_out": { "type": "dissolve", "duration": 0.4 }
    },
    {
      "source": "clip2",
      "start": 2.0,
      "end": 7.0,
      "crop": "center_9_16",
      "color_grade": { "contrast": 1.08, "saturation": 1.12 }
    }
  ],
  "overlays": [
    { "source": "logo", "start": 0, "end": 10.6, "position": "top_right", "scale": 0.16, "opacity": 0.9, "margin": 40 }
  ],
  "text_overlays": [
    { "text": "3 个效率技巧", "subtitle": "CutSpec AI 剪辑", "start": 0.2, "end": 2.5, "style": "title_card", "position": "top_center" }
  ],
  "widgets": [
    { "type": "progress_bar", "position": "top", "color": "#22c55e", "height": 8 }
  ],
  "audio_overlay": [
    { "source": "bgm", "volume": 0.22, "loop": true, "ducking": true, "fade_in": 0.5, "fade_out": 1.0 }
  ],
  "captions": {
    "enabled": true,
    "source": "words",
    "engine": "skia",
    "preset": "pill_box_emoji",
    "position": "bottom_center",
    "safe_zone": "tiktok_9_16",
    "words": [
      { "word": "CutSpec", "start": 0.3, "end": 0.8 },
      { "word": "全自动剪辑", "start": 0.8, "end": 1.6 },
      { "word": "🚀", "start": 1.6, "end": 2.1 }
    ]
  }
}
```

---

## 2. Jump-Cut Talking Head

After running `detect_silences`, keep only the speaking intervals and polish voice audio:

```json
{
  "output": {
    "format": "mp4",
    "resolution": "1920x1080",
    "fps": 30,
    "audio": { "loudnorm": true, "target_lufs": -14 }
  },
  "sources": { "talk": "asset://ast_talk" },
  "timeline": [
    { "source": "talk", "start": 0.5, "end": 4.2, "audio_effects": ["denoise", "podcast_voice"] },
    { "source": "talk", "start": 5.8, "end": 11.4, "audio_effects": ["denoise", "podcast_voice"] },
    { "source": "talk", "start": 12.9, "end": 18.0, "audio_effects": ["denoise", "podcast_voice"] }
  ],
  "widgets": [
    { "type": "audio_waveform", "position": "bottom", "color": "#38bdf8", "height": 56, "opacity": 0.85 }
  ]
}
```

---

## 3. Split-Screen Reaction

Vertical 50/50 split-screen with ASS karaoke subtitles and WebM output:

```json
{
  "output": { "format": "webm", "resolution": "1080x1920", "fps": 30 },
  "sources": {
    "reactor": "asset://ast_reactor",
    "demo": "asset://ast_demo"
  },
  "timeline": [
    { "source": "reactor", "start": 0, "end": 15.0, "crop": "center" }
  ],
  "split_screen": {
    "layout": "vertical",
    "secondary_source": "demo",
    "secondary_start": 3.0,
    "secondary_crop": "center",
    "ratio": 0.5
  },
  "captions": {
    "enabled": true,
    "source": "words",
    "engine": "ass",
    "preset": "hormozi_pop",
    "position": "middle_center",
    "words": [
      { "word": "Watch", "start": 0.2, "end": 0.6 },
      { "word": "this!", "start": 0.6, "end": 1.1 }
    ]
  }
}
```

---

## 4. Image Slideshow (Ken Burns)

Turn still images into an animated promo video with smooth xfade transitions:

```json
{
  "output": { "format": "mp4", "resolution": "1920x1080", "fps": 30 },
  "sources": {
    "slide1": "asset://ast_img1",
    "slide2": "asset://ast_img2",
    "slide3": "asset://ast_img3",
    "bgm": "asset://ast_bgm"
  },
  "timeline": [
    { "source": "slide1", "start": 0, "end": 3.5, "motion": "zoom_in", "transition_out": { "type": "smoothleft", "duration": 0.5 } },
    { "source": "slide2", "start": 0, "end": 3.5, "motion": "pan_right", "transition_out": { "type": "fade", "duration": 0.5 } },
    { "source": "slide3", "start": 0, "end": 3.5, "motion": "zoom_out" }
  ],
  "audio_overlay": [
    { "source": "bgm", "volume": 0.4, "fade_in": 0.5, "fade_out": 1.0 }
  ]
}
```

---

## 5. Privacy Redaction and FX

Pixelate a license plate / face region, speed up, reverse, and freeze on the final frame:

```json
{
  "output": { "format": "mp4", "resolution": "1280x720", "fps": 30 },
  "sources": { "raw": "asset://ast_raw" },
  "timeline": [
    {
      "source": "raw",
      "start": 0,
      "end": 4.0,
      "speed": 1.5,
      "transform": { "flip_h": false, "rotate": 0 },
      "blur_regions": [
        { "x": 0.35, "y": 0.2, "width": 0.25, "height": 0.2, "mode": "pixelate", "strength": 20 }
      ],
      "freeze_end": 1.5
    }
  ]
}
```

---

## 6. GPU 60fps RIFE

Smooth 24fps or 30fps footage up to 60fps using Modal RIFE v4.26:

```json
{
  "output": {
    "format": "mp4",
    "resolution": "1920x1080",
    "fps": 60,
    "frame_interpolation": {
      "enabled": true,
      "model": "rife_v4.26",
      "scene_detection": true
    }
  },
  "sources": { "clip": "asset://ast_clip" },
  "timeline": [
    { "source": "clip", "start": 0, "end": 8.0 }
  ]
}
```

---

## 7. GPU Lip-Sync

Drive a talking-head video with a new dubbed or TTS audio track (`fast` = MuseTalk, `quality` = LatentSync):

```json
{
  "output": { "format": "mp4", "resolution": "1280x720", "fps": 25 },
  "sources": {
    "avatar": "asset://ast_avatar",
    "voiceover": "asset://ast_dub_audio"
  },
  "timeline": [
    {
      "source": "avatar",
      "start": 0,
      "end": 10.0,
      "lip_sync": {
        "enabled": true,
        "audio_source": "voiceover",
        "model": "fast",
        "only_talking_segments": true
      }
    }
  ]
}
```

---

## 8. Animated GIF

Two-pass palette-optimized GIF for docs, PRs, or social previews:

```json
{
  "output": { "format": "gif", "resolution": "480x270", "fps": 12 },
  "sources": { "demo": "asset://ast_demo" },
  "timeline": [
    { "source": "demo", "start": 1.0, "end": 4.0, "speed": 1.5 }
  ]
}
```

---

## 9. Single-Image Talking-Head Digital Human (MiniMax-H3 Ref2VA + Loudnorm + Captions)

Generate a native lip-synced Mandarin/English presenter clip directly from a single portrait photo on Modal L4, then normalize loudness and burn CJK pill-box captions in one job:

```json
{
  "output": {
    "format": "mp4",
    "resolution": "832x480",
    "fps": 24,
    "audio": { "loudnorm": true, "target_lufs": -16 },
    "thumbnail": { "enabled": true, "at_seconds": 2.0 }
  },
  "sources": {
    "anchor": "asset://ast_portrait_jpg"
  },
  "timeline": [
    {
      "source": "anchor",
      "start": 0,
      "end": 5.17,
      "avatar": {
        "enabled": true,
        "model": "minimax_h3",
        "speech": "大家好，欢迎来到CutSpec，现在一张照片就能直接云端生成口播数字人视频。",
        "voice_style": "Calm, authoritative middle-aged male Mandarin Chinese tech-host voice with close-mic broadcast clarity",
        "width": 832,
        "height": 480,
        "seed": 20261208
      }
    }
  ],
  "captions": {
    "enabled": true,
    "source": "auto_asr",
    "engine": "skia",
    "preset": "pill_box_emoji",
    "position": "bottom_center"
  }
}
```

---

## 9. GPU Single-Image Digital Human Avatar

Generate a 24fps lip-synced talking-head video with synchronized speech directly from one portrait image (`MiniMax-H3 Ref2VA` on Modal L4), then burn CJK captions on top:

```json
{
  "output": { "format": "mp4", "resolution": "832x480", "fps": 24 },
  "sources": { "portrait": "asset://ast_portrait_jpg" },
  "timeline": [
    {
      "source": "portrait",
      "start": 0,
      "end": 5.2,
      "avatar": {
        "enabled": true,
        "model": "minimax_h3",
        "speech": "大家好，欢迎来到 CutSpec！只需一张照片，就能生成口型同步的数字人播报视频。",
        "voice_style": "clear, warm, natural studio anchor"
      }
    }
  ],
  "captions": {
    "enabled": true,
    "source": "auto_asr",
    "engine": "skia",
    "preset": "pill_box_emoji",
    "position": "bottom_center"
  }
}
```

---

## 10. Inline TTS Voiceover and Voice Cloning

Synthesize expressive voiceover directly inside `audio_overlay[].tts` with Fish Audio `s3-pro` zero-shot voice cloning (`reference_source` + `reference_text`) and inline `[bracket]` / `<tag>` prosody cues:

```json
{
  "output": {
    "format": "mp4",
    "resolution": "1080x1920",
    "fps": 30,
    "audio": { "loudnorm": true, "target_lufs": -14 }
  },
  "sources": {
    "broll": "asset://ast_broll",
    "voice_ref": "asset://ast_voice_sample"
  },
  "timeline": [
    { "source": "broll", "start": 0, "end": 8.0, "crop": "blur_pad_9_16", "mute": true }
  ],
  "audio_overlay": [
    {
      "start_at": 0.2,
      "volume": 1.0,
      "tts": {
        "text": "[excited] 三步搞定自动化视频剪辑！<emphasis>完全不需要手写 FFmpeg 命令。</emphasis>",
        "provider": "fish_audio",
        "reference_source": "voice_ref",
        "reference_text": "参考音频里的逐字原文内容。"
      }
    }
  ]
}
```

---

## 11. GPU AI Background Removal

Remove a talking-head video's background without a green screen (`RobustVideoMatting`) and replace it with a studio solid color, bokeh `blur`, or `transparent` overlay:

```json
{
  "output": { "format": "mp4", "resolution": "1280x720", "fps": 24 },
  "sources": { "speaker": "asset://ast_speaker" },
  "timeline": [
    {
      "source": "speaker",
      "start": 0,
      "end": 6.0,
      "background_removal": {
        "enabled": true,
        "background": "#0F172A"
      }
    }
  ]
}
```

---

## 12. GPU AI Auto-Reframe

Automatically track the active speaker's face and reframe landscape footage to vertical 9:16:

```json
{
  "output": { "format": "mp4", "resolution": "1080x1920", "fps": 30 },
  "sources": { "interview": "asset://ast_landscape_interview" },
  "timeline": [
    {
      "source": "interview",
      "start": 0,
      "end": 10.0,
      "crop": "auto_reframe_9_16"
    }
  ]
}
```

---

## 13. Iterating: Revise and Re-Render

After a first render (say job `5f0c…` with TTS voiceover, `auto_asr` captions and `crop: "auto_reframe_9_16"`), the user asks for yellow highlights, a shorter second clip and a new title. Send only the changes:

```json
[
  { "op": "replace", "path": "/captions/highlight_color", "value": "#FFD400" },
  { "op": "replace", "path": "/timeline/1/end", "value": 8.5 },
  { "op": "replace", "path": "/text_overlays/0/text", "value": "3 Tips in 30s" },
  { "op": "add", "path": "/captions/max_words_per_line", "value": 2 }
]
```

- MCP: `revise_render({ "job_id": "5f0c…", "patch": [...] })`, then poll `get_render_status` on the new `job_id`.
- CLI: `cutspec revise 5f0c… patch.json --wait -o v2.mp4` (or `--set /captions/highlight_color=#FFD400 --set /timeline/1/end=8.5`).

The TTS audio and the reframed `timeline[0]` are reused and not charged (`cache_savings` shows it). `timeline[1]` changed its trim, so it is reframed again, and the captions are re-transcribed because the timeline audio changed. Add `"refresh": true` (CLI `--refresh`) only when you want new takes of everything.

---

## 14. Video Translation Dub (Sentence-Aligned Voice Clone + Lip-Sync)

Translate a talking-head video (e.g. Chinese → English) while keeping each speaker's voice, the original background music and matching mouth movement.

**Step 1 — plan.** MCP `plan_dub({ "source": "asset://ast_talk", "language": "zh", "target_lang": "en" })` (CLI: `cutspec dub-plan talk.mp4 --language zh > plan.json`, 0 credits) returns speaker-labelled sentences:

```json
{ "segments": [
  { "id": "s001", "speaker": 0, "start": 0.42, "end": 3.68, "slot_end": 4.40, "source_text": "大家好，今天聊聊我们踩过的坑。", "budget_syllables": 13, "pauses": [{ "at": 1.05, "resume": 1.38 }] },
  { "id": "s002", "speaker": 0, "start": 4.52, "end": 8.10, "slot_end": 8.95, "source_text": "这个功能我们做了三个月。", "budget_syllables": 15 }
] }
```

**Step 2 — translate.** Add a `text` to every segment, aiming for about `budget_syllables` English syllables (natural, slightly shorter is better than longer). Keep `id`, `speaker`, `start`, `end`, `slot_end`, `source_text`, `pauses` unchanged. A segment with `pauses` has that many mid-sentence pauses: where natural, put as many commas in the translation ("Hi all, today: the traps we hit.") and each phrase will start when the speaker resumes.

Or let the platform translate (managed mode, still 0 credits): `plan_dub({ ..., "translate": true, "glossary": { "剪映": "CapCut" } })` (CLI: `--translate [--glossary terms.json]`) returns every segment with a budget-fitted `text`. Review it, then render with `"fit": { "rewrite": true }` so any line that still does not fit is shortened automatically instead of spilling.

**Step 3 — render.** The dubbed video must be `timeline[0]` and appear only once; segment times are in source-video seconds.

```json
{
  "output": { "format": "mp4", "resolution": "1080x1920", "fps": 30 },
  "sources": { "talk": "asset://ast_talk" },
  "timeline": [
    { "source": "talk", "start": 0, "end": 62.5, "lip_sync": { "enabled": true, "model": "quality" } }
  ],
  "dub": {
    "source": "talk",
    "target_lang": "en",
    "segments": [
      { "id": "s001", "speaker": 0, "start": 0.42, "end": 3.68, "slot_end": 4.40, "source_text": "大家好，今天聊聊我们踩过的坑。", "text": "Hi all, today: the traps we hit.", "budget_syllables": 13, "pauses": [{ "at": 1.05, "resume": 1.38 }] },
      { "id": "s002", "speaker": 0, "start": 4.52, "end": 8.10, "slot_end": 8.95, "source_text": "这个功能我们做了三个月。", "text": "We spent three months building this feature.", "budget_syllables": 15 }
    ]
  },
  "captions": { "enabled": true, "source": "auto_asr" }
}
```

- Leave `lip_sync.audio_source` empty: the dub voice track drives it. Without `lip_sync` you get a voice-over dub with original mouths.
- `plan_dub` with `translate: true` also returns `translation_token`. Put it in `dub.translation_token` unchanged (with the `segments` as returned). Some servers (e.g. cutspec.dev) allow lip-sync only on platform-translated dubs and reject `lip_sync` without a valid token with `DUB_LIPSYNC_REQUIRES_VERIFIED_TRANSLATION`; editing a line, the source or `target_lang` invalidates it. Without lip-sync the token is not needed.
- `voice` defaults to `{ "mode": "clone" }` (each speaker cloned from their original speech; `preset` + `voice` uses one stock voice; in clone mode `voice` is the fallback for a speaker with under 3s of speech). Give one speaker a different voice with `"speakers": [{ "id": 1, "voice": { "mode": "preset", "voice": "<id>" } }]`. `keep_background` defaults to `true` (Demucs separation, 2 credits/sec). `fit: { "max_tempo": 1.15, "overflow": "spill", "rewrite": false }` are the defaults; `"overflow": "fail"` fails the job instead of letting a line run late; `"rewrite": true` shortens overflowing lines with the managed model first; `"overflow": "stretch_video"` (+ `"max_stretch": 1.25`) slows the video while a too-long sentence is spoken instead of pushing later lines (the clip gets longer, so use it on single-clip dubs without timed overlays); `"align_pauses": false` turns phrase-by-phrase voicing off.
- Several people: copy the plan's `dub_speakers` into `dub.speakers` unchanged, so lip-sync only changes the face of whoever is speaking, across shot cuts. Check the lines in `speaker_checks` against the portraits image (ask the user when unsure) and correct a wrong `speaker`; that does not void `translation_token`. If the plan has no `dub_speakers` (`speaker_source: "audio"`), add a `face` point per speaker yourself: `"speakers": [{ "id": 0, "face": { "x": 0.32, "y": 0.35 } }, { "id": 1, "face": { "x": 0.71, "y": 0.38 } }]`.
- With `captions.auto_asr` on a single dubbed clip, captions come straight from the dub lines and timings (no ASR).

**Step 4 — check and revise.** In `get_render_status`, the `DUBBING` stage `metrics.dub` lists each line's `text` and `fit` (`method`: `none` / `tempo` / `tts_speed` / `rewrite` / `spill`, `tempo`, `flags`: `overflow` / `pushed` / `underfill` / `truncated`; rewritten lines also carry `original_text`), `speakers` (`mode`, `reference_sec`, `similarity`, `flags`: `clone_fallback` / `weak_reference` / `clone_low_similarity`) and `measured_voice_rate`; `pause_aligned` lines also carry `phrase_starts`, stretched ones `video_stretch`. Shorten lines flagged `overflow` (or lengthen `underfill` ones) and revise only those:

```json
[ { "op": "replace", "path": "/dub/segments/1/text", "value": "Three months on this feature." } ]
```

Unchanged lines, the background separation and the lip-sync chunks away from the changed line are reused from the cache and not charged again. Pass `measured_voice_rate` as `voice_rate` to `plan_dub` next time for tighter budgets.

---

## 15. Caption Fonts and Styles

Landscape explainer with Chinese narration. The captions use the soft brush-like LXGW WenKai font, sentence-level, slightly larger than default. The `words` given here correct the ASR mistakes:

```json
"captions": {
  "enabled": true,
  "source": "words",
  "preset": "clean",
  "font": "lxgw_wenkai",
  "font_scale": 1.1,
  "words": [
    { "word": "今天聊聊", "start": 0.2, "end": 1.0 },
    { "word": "Claude", "start": 1.0, "end": 1.4 },
    { "word": "的新能力。", "start": 1.4, "end": 2.3 }
  ]
}
```

The renderer spaces mixed text itself, so this shows as `今天聊聊Claude的新能力。` with no stray spaces. Lines longer than the frame wrap onto 2 balanced lines.

Brand font with a Chinese fallback. Latin text uses the brand font; Chinese characters it lacks use Smiley Sans. The style is a punchy word-by-word pop:

```json
"captions": {
  "enabled": true,
  "source": "auto_asr",
  "preset": "hormozi_pop",
  "font_url": "https://cdn.example.com/fonts/BrandSans-Bold.ttf",
  "font": "smiley_sans",
  "highlight_color": "#00E0A4"
}
```

Picking a look:
- Talking-head / interview: `clean` with `noto_sans_sc`, or `noto_serif_sc` for documentaries.
- Bright or busy footage: `boxed`.
- Lyrics / language learning: `karaoke`.
- TikTok/Shorts energy: `hormozi_pop` with `bebas_neue`/`anton`/`montserrat`, or `smiley_sans` for Chinese. For emoji pills, use `pill_box_emoji` with `engine: "skia"`.
- Run `cutspec fonts` or MCP `list_caption_fonts` for the full catalog. A preview of every font and preset is in the docs (`/captions/font-<id>.png`, `/captions/preset-<preset>.png`).
