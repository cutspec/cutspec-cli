# CutSpec Timeline JSON Recipes

Production-verified recipes you can adapt directly. Replace `asset://ast_...` with actual asset URIs from `upload_media`, `create_upload_link`, or `/v1/uploads/init`.

## Table of Contents

1. [Short-Form Vertical Video (9:16 Blur-Pad + CJK/Emoji Captions + BGM Ducking + Widgets)](#1-short-form-vertical-video)
2. [Jump-Cut Talking Head (Silence Removal + Podcast Voice + Loudnorm)](#2-jump-cut-talking-head)
3. [Split-Screen Reaction / Comparison (WebM or MP4 + ASS Captions)](#3-split-screen-reaction)
4. [Image Slideshow with Ken Burns Motion & Transitions](#4-image-slideshow-ken-burns)
5. [Privacy Redaction + Speed Ramp + Reverse + Freeze Frame](#5-privacy-redaction-and-fx)
6. [GPU 60fps Frame Interpolation (RIFE v4.26)](#6-gpu-60fps-rife)
7. [GPU AI Lip-Sync (MuseTalk Fast / LatentSync Quality)](#7-gpu-lip-sync)
8. [Lightweight Animated GIF Export](#8-animated-gif)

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
