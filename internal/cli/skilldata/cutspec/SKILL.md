---
name: cutspec
description: AI-native declarative video editing using CutSpec (CLI, MCP, or HTTP REST API). Use whenever the user asks to edit, trim, cut silences, reframe (9:16/16:9/1:1 blur-pad or AI face-tracking auto-reframe), add transitions, speed up/slow down, color grade, apply 3D LUTs, add dynamic captions (ASS or CJK/Emoji pill-box), transcribe speech (Groq Whisper ASR), synthesize TTS voiceover or zero-shot voice cloning (Fish Audio s3-pro / OpenAI-compatible), generate single-image digital human talking-head avatars (MiniMax-H3 Ref2VA), remove video backgrounds without green screen (AI matting), add text cards, PiP/logo overlays, split-screen, progress bar or audio waveform widgets, BGM with auto-ducking, privacy blur/pixelate, reverse/freeze frames, Ken Burns image motion, export MP4/MOV/WebM/GIF with thumbnails, or run AI GPU frame interpolation (RIFE) and lip-sync (MuseTalk/LatentSync) via CutSpec.
---

# CutSpec — AI-Native Declarative Video Editing

CutSpec renders videos from a **declarative Timeline JSON** specification via the **`cutspec` CLI**, **MCP** (`https://api.cutspec.dev/mcp` or local stdio `@cutspec/mcp`), or **HTTP REST** (`https://api.cutspec.dev`). You never write raw FFmpeg filtergraphs—you inspect media first, compose a validated Timeline JSON, submit an async render job, and return the signed output URL (or downloaded local file).

## Standard 5-Step Editing Workflow

Follow this sequence for every editing request:

1. **Ingest media (`asset://ast_...` or public `https://` URL)**
   - **CLI (`cutspec`)**: Check connectivity + key in one step with `cutspec auth status --verify`. Run `cutspec upload raw.mp4 --json` (SHA-256 instant dedupe + Direct-to-R2). `silences`/`contact-sheet`/`transcript` (and `inspect --remote`) auto-upload local files and include `asset_uri` in JSON output so you never need to upload the same file twice.
   - **Local stdio MCP (`@cutspec/mcp`)**: Call `upload_local_media` with local file paths (SHA-256 instant dedupe + Direct-to-R2).
   - **Remote HTTP MCP (`https://api.cutspec.dev/mcp`, supports OAuth 2.1 & API Key)**: Never pass local disk paths to media tools. If you have local shell/`curl` access, call `init_direct_upload(filename, size_bytes, sha256, content_type)` -> run the returned `curl -X PUT` to R2 (skipped when `instant_hit: true`) -> call `complete_direct_upload(asset_id)` for zero-human upload. For web-only clients without shell access, call `create_upload_link` and poll `get_upload_status`.
   - **HTTP REST**: `POST /v1/uploads/init` -> `PUT` presigned R2 URL -> `POST /v1/uploads/{asset_id}/complete`.
2. **Perceive before editing (0 Credits)**
   - Call `inspect_media` (CLI: `cutspec inspect <src> --json`) on every source first to learn exact `duration_sec`, `width`/`height`, `fps`, `has_audio`, and `is_hdr`. On local files, CLI `inspect` runs local `ffprobe` by default (0 upload, 0 dirty assets; if `ffprobe` is missing it fails instead of uploading; pass `--remote` to upload the file and probe it in the cloud). Never guess clip `end` timestamps beyond source duration.
   - Call `detect_silences` (CLI: `cutspec silences <src> --json`) when removing dead air / jump-cutting talking heads.
   - Call `extract_contact_sheet` (CLI: `cutspec contact-sheet <src> -o sheet.jpg --json`) when you need to visually inspect scenes, pick thumbnails, or place `blur_regions` / `overlays`.
   - Call `precheck_face` (REST: `POST /v1/media/precheck-face`; no CLI command) before paid lip-sync or avatar renders. `block` = no usable face, pick another source; `warn` = only part of the video is usable or the face is borderline.
   - Call `get_transcript` (CLI: `cutspec transcript <src> --json`) when cutting by spoken words or generating word-level captions.
   - **One-step video localization**: For standard translate + dub + captions (+ optional `erase_subtitles` and `lip_sync`), call MCP `localize_video` (CLI: `cutspec localize --target-lang en [--target-langs en,es,ja] [--glossary-id <uuid>] [--erase-subtitles] [--lip-sync quality] [--quality draft] [--dry-run] [--wait -o out.mp4 --srt-out out.srt] <src>`; REST: `POST /v1/workflows/localize` or `/batch`). It plans, translates, compiles, and submits in one call, automatically creates a cloud localization project, and returns `project_id` + `studio_url` so the user can open the Web Studio for A/B review and line edits (or tweak lines via `revise_render` on `/dub/segments/<i>/text`).
   - For manual/custom video translation & dubbing, call `plan_dub` (CLI: `cutspec dub-plan <src> --language zh`), translate each segment's `source_text` into `text` close to its `budget_syllables` (or pass `translate: true` / `--translate` to get platform translations and render with `dub.fit.rewrite: true`), and render with `timeline.dub` (dubbed video as `timeline[0]`, plus `lip_sync: {"enabled": true}` without `audio_source` for matching mouths; with `translate: true` copy the plan's `translation_token` into `dub.translation_token` unchanged, because servers that allow lip-sync only on platform-verified translations reject it otherwise — `get_timeline_schema` shows which fields this server accepts). Keep each segment's `pauses` and use as many commas in the translation so phrases start when the speaker resumes; with several people in frame give each `dub.speakers[]` entry a `face` point. Read the `DUBBING` stage `metrics.dub` and shorten lines flagged `overflow` via `revise_render`, or set `dub.fit.overflow: "stretch_video"` to slow the video instead (see recipes.md §14).
3. **Compose Declarative Timeline JSON**
   - Call `get_timeline_schema` (CLI: `cutspec schema --enums` for a compact enum map, `cutspec schema --section <name>` for a single section, or `cutspec schema` for the full schema; REST: `GET /v1/schema`) whenever you need to verify exact field names.
   - Prefer pure-CPU primitives (fast, low credits). Enable Modal GPU stages (`frame_interpolation`, `lip_sync`, `auto_reframe*`, `subtitle_removal`, `background_removal`, `avatar`, `dub`) only when explicitly needed.
4. **Validate & Submit (Charge-Safe)**
   - Pre-flight with `cutspec validate timeline.json --remote` (CLI: runs fast offline validation with enum hints first and only calls `POST /v1/renders/validate` for `estimated_credits` once offline checks pass) or MCP `validate_timeline` (both Remote HTTP and Local stdio MCP).
   - Use the remote check whenever the timeline uses `asset://` sources: only it looks up the uploaded media and reports `ASSET_NOT_FOUND` / `ASSET_NOT_READY` / `ASSET_EXPIRED` and `CLIP_OUT_OF_RANGE` (a clip ending past its source's duration) before any credits are reserved.
   - Every entry in `errors` (blocks the render) and `warnings` (renders, but most likely not what you meant, e.g. a text card over the captions or an item starting after the video ends) has a `path` (RFC 6901 JSON Pointer) and, when the fix is certain, a `suggested_patch` (RFC 6902 ops). Apply the `suggested_patch` ops to the timeline as given instead of guessing a fix, then validate again; fix entries without one yourself.
   - Always pass an `Idempotency-Key` (CLI `cutspec render` auto-generates one; pass `idempotency_key` in MCP `render_video`) so retries never double-charge.
5. **Poll & Deliver**
   - **CLI**: `cutspec render timeline.json --wait -o out.mp4 --thumb cover.jpg` handles submit, polling, downloading, and prints `job_id`, `actual_credits`, per-stage timings, and local output media specs in one step (no need to follow up with `jobs`, `status`, or `inspect`).
   - **MCP / REST**: Poll `get_render_status` or `GET /v1/renders/{id}` until `COMPLETED` or `FAILED`.
   - Return `output_url` (and `thumbnail_url` if enabled) or the downloaded local file. If a job `FAILED`, credits settle automatically: platform faults refund 100%; other failures charge only processing already completed (paid results are reused free on resubmission)—read `error_code`/`error_message`, fix the spec, and resubmit with a **new** `Idempotency-Key`.
   - A `COMPLETED` job carries `quality_report`, a machine-readable check of the output: `integrated_lufs`, `true_peak_dbtp`, `black_segments`, `frozen_segments`, `silent_segments` and `warnings` (`BLACK_SEGMENT`, `SILENT_OUTPUT`, `LONG_SILENCE`, `TRUE_PEAK_HIGH`, `LOUDNESS_OFF_TARGET`, each with a message and, for time ranges, `start`/`end`). Read the warnings before delivering and fix real problems with `revise`. Frozen segments alone are expected for stills and `freeze_end`; silence warnings are only raised when the timeline has sound sources. The report may be absent (very long outputs, or the check failed); that never fails the job.

## Iterating on a Render (send only the changes)

After the first render, apply every follow-up change ("make the captions yellow", "trim the last clip", "swap the BGM") as a **JSON Patch (RFC 6902) against the previous job** instead of re-sending the whole Timeline JSON:

- **MCP**: `revise_render` with `job_id` (the previous job) and `patch`, e.g. `[{"op": "replace", "path": "/captions/highlight_color", "value": "#FFD400"}]`.
- **CLI**: `cutspec revise <job_id> --set /captions/highlight_color=#FFD400 --wait -o out.mp4` (or pass a patch file / `-`).
- **REST**: `POST /v1/renders/{job_id}/revise` with `{"patch": [...]}`.

Rules:
- Paths are JSON Pointers into the timeline (`/timeline/2/end`, `/text_overlays/0/text`, `/timeline/-` appends). `replace` needs the field to exist; use `add` to set a field the previous timeline did not have.
- Use `dry_run: true` (CLI `--dry-run`) to see the full revised timeline and `estimated_credits` before submitting. A failing operation returns `422 invalid_patch` naming its index.
- Stages whose inputs did not change are **reused from the render cache and not charged**: inline TTS, `auto_asr` caption transcripts, `auto_reframe*`, `background_removal`, `avatar`, `lip_sync`, and the RIFE base + interpolation (captions, text cards, widgets and audio overlays are layered after RIFE, so editing them keeps it). `get_render_status` reports the saving in `cache_savings`. This also applies to `render_video` with a full timeline and to `retry_render`.
- To regenerate on purpose (e.g. a different take of the TTS or an unseeded avatar), set `refresh: true` (CLI `--refresh`, or `output.cache: "refresh"` in a full timeline). A revision does not inherit the previous job's `output.cache`.
- **Recommended Draft -> Visual Self-Check -> Final loop**: Start with `"quality": "draft"` (<=540p ultrafast encode at **50% off `base_cpu` credits**) and `"contact_sheet": { "enabled": true }` (0 extra credits). Check `quality_report.warnings` first (black frames, silence, loudness; no vision needed), inspect the returned `contact_sheet_url` to verify framing, caption readability, and safe zones, then call `revise` with `[{"op": "replace", "path": "/output/quality", "value": "final"}]` (plus any tweaks) to render the full-res output while reusing cached TTS/ASR/GPU stages automatically.
- **Pre-generated TTS asset + auto-captions**: When passing a `/v1/media/tts` `asset://` in `audio_overlay[]`, set `"role": "voiceover"` so `auto_asr` mixes it into speech transcription (use `"role": "bgm"` to explicitly exclude background music).

## Platform Capability Matrix

| Category | Capabilities | Timeline JSON Location |
| :--- | :--- | :--- |
| **Output & Delivery** | `mp4`, `mov`, `webm`, `gif`; custom `WxH` resolution; `quality` (`final` / `draft` 540p ultrafast 50% CPU cost); `fps` 1–120; codecs `h264`/`h265`/`vp9`/`av1`; rate control (`crf`, `capped_vbr`, `abr`, `cbr`, `target_size_mb`, `two_pass`); `loudnorm` (-24 to -9 LUFS); auto JPEG `thumbnail` & visual self-check `contact_sheet` (`contact_sheet_url`); `webhook_url` | `output.*` |
| **HDR & Color** | Auto HDR->SDR tone mapping (`bt2390`, `hable`, `reinhard`, `mobius`); target spaces `sdr_bt709`, `hdr_bt2020_pq`, `hdr_bt2020_hlg` | `output.color` |
| **Trim, Reframe & Motion** | Multi-clip concat; `start`/`end` trim; `crop` (`center*`, `blur_pad*`, or `w:h[:x:y]`); `speed` (0.25–4.0x); `volume` (0–5.0) & `mute`; static-image Ken Burns `motion` (`zoom_in`, `zoom_out`, `pan_left`, `pan_right`); 15 `xfade` transitions (`transition_out`) | `timeline[]` |
| **Visual & Audio FX** | `transform` (`rotate` 0/90/180/270, `flip_h`, `flip_v`); `color_grade` (`brightness`, `contrast`, `saturation`, `sharpen`, `.cube` `lut_source`); `reverse`; `freeze_end` (0–15s); `audio_effects` (`denoise`, `telephone`, `echo`, `bass_boost`, `podcast_voice`); `blur_regions` (`blur`/`pixelate` privacy masking) | `timeline[]` |
| **Multi-Track Layout** | `split_screen` (`vertical`/`horizontal`, ratio 0.2–0.8); `overlays` (PiP video/image/logo with scale/opacity/position/mask/chroma_key/blend_mode); `text_overlays` (CJK/Latin `title_card`, `lower_third`, `cta_banner`, `pill_badge`); `widgets` (`progress_bar`, `audio_waveform`); `audio_overlay` (BGM/SFX or inline `tts` voiceover via Fish Audio / OpenAI-compatible TTS with `loop`, `fade_in`/`fade_out`, `ducking`) | Top-level keys |
| **Dynamic Captions** | Subtitles from `auto_asr` or explicit `words`, with correct CJK/Latin spacing and 2-line wrapping. Presets: `clean` (default), `boxed`, `karaoke`, `hormozi_pop`, `pill_box_emoji`, `gradient_pop`, `brand_pill`. 12 bundled open-source (OFL) fonts via `font` (`noto_sans_sc` default, `noto_serif_sc`, `lxgw_wenkai`, `smiley_sans`, `zcool_kuaile`, `zcool_qingke_huangyou`, `ma_shan_zheng`, `inter`, `montserrat`, `poppins`, `bebas_neue`, `anton`). Your own font via `font_url`; when it has no Chinese glyphs, Chinese falls back to `font`. Size via `font_scale`. Platform `safe_zone` (`tiktok_9_16`, `reels_9_16`, `shorts_9_16`) | `captions` |
| **AI GPU Stages (Modal)** | Frame interpolation (`rife_v4.25`, `rife_v4.26`, `scene_detection`); Lip-Sync (`fast` MuseTalk, `quality` LatentSync, `studio`, `only_talking_segments`); **Auto-Reframe** (`crop: "auto_reframe*"` face-tracking); **AI Background Removal** (`background_removal`: `transparent` alpha WebM, `blur` portrait bokeh, `#RRGGBB`); **Digital Human Avatar** (`avatar`: single-image MiniMax-H3 Ref2VA 24fps native audio+video talking head from portrait + `speech`/`prompt`) | `output.frame_interpolation`, `timeline[].lip_sync`, `timeline[].crop`, `timeline[]/overlays[].background_removal`, `timeline[].avatar` |

## Decision Rules & Common Pitfalls

The Timeline JSON schema enforces `additionalProperties: false` everywhere. Avoid these common mistakes:

- **Top-level shape**: Always `{ "output": {...}, "sources": {...}, "timeline": [...] }`. Do **not** wrap in `{"timeline": ...}` on REST `/v1/renders`, and do **not** use `width`/`height` inside `output`—use `"resolution": "1080x1920"`.
- **MCP `render_video` parameter**: Pass the timeline object under `"timeline_json"` (not `"timeline"`).
- **Audio effects**: `timeline[].audio_effects` is a **string array** (e.g., `["denoise", "podcast_voice"]`), not an object.
- **Exact field names (strict JSON decoding)**:
  - `timeline[]` transitions use **`transition_out`** on the outgoing clip (never `transition` or `transition_in`).
  - `text_overlays[]` text color uses **`text_color`** (never `color`).
  - `audio_overlay[]` timeline offset uses **`start_at`** (never `start` or `timeline_offset`).
  - `timeline[].blur_regions[]` uses **normalized `0.0–1.0`** coordinates (`x`, `y`, `width`, `height`), not pixels.
- **TTS & zero-shot voice cloning**:
  - `fish_audio` (`s3-pro`) zero-shot cloning uses `reference_source` (inline timeline) / `reference_audio` (REST/CLI/MCP) + `reference_text` (exact transcript of the reference clip; accepts MP3/WAV/M4A/MP4, auto-trimmed to ≤25s mono MP3). Do **not** pass `reference_id` in `audio_overlay[].tts`, and do **not** put a Fish display name in `voice`.
  - `openai_compat` (e.g. GateMux `gatemux/qwen-audio-3.0-tts-plus`) does **not** support zero-shot reference audio cloning; voice IDs on GateMux require the full model prefix (e.g. `qwen-audio-3.0-tts-plus-longyuejinxiu`).
- **Positions**:
  - `text_overlays[].position`: `top_left`, `top_center`, `top_right`, `center`, `bottom_left`, `bottom_center`, `bottom_right` (never `"bottom"`).
  - `captions.position`: `top_center`, `middle_center`, `bottom_center`.
  - `overlays[].position`: `top_left`, `top_right`, `bottom_left`, `bottom_right`, `center`, `custom` (requires `x`, `y`).
  - `widgets[].position`: `top`, `bottom`.
- **Caption style & fonts**:
  - Every preset renders Chinese correctly; `engine: "skia"` is needed only for color emoji.
  - Default is `preset: "clean"` + `font: "noto_sans_sc"`.
  - Pick a font to suit the content: `noto_serif_sc` for documentaries, `lxgw_wenkai` for warm vlogs, `smiley_sans` for tech/trendy, `zcool_kuaile` for playful, `ma_shan_zheng` for 国风, `inter`/`montserrat`/`poppins`/`bebas_neue`/`anton` for English.
  - `captions.font` accepts only these ids; run `cutspec fonts` or MCP `list_caption_fonts` for details.
  - For a brand font, set `font_url` (https `.ttf`/`.otf`/`.ttc`); if the brand font has no Chinese glyphs, `font` draws the Chinese.
  - Fix ASR typos by passing corrected `words` with `source: "words"`.
- **Reframing landscape -> vertical (9:16)**: Use `crop: "blur_pad_9_16"` to preserve the full frame with a blurred background, or `crop: "center_9_16"` for a clean center crop.
- **Sources map**: Every `source`, `secondary_source`, `audio_source`, `lut_source`, `overlays[].source`, and `audio_overlay[].source` must reference a key declared in top-level `sources` (which maps alias -> `asset://ast_...` or `https://...`).

## Reference Documentation

Load these references on demand when constructing complex timelines or calling REST/MCP endpoints:

- **[references/timeline-capabilities.md](references/timeline-capabilities.md)** — Complete field-by-field reference of all P0/P1/P2 CPU and GPU options, enums, value ranges, and defaults.
- **[references/recipes.md](references/recipes.md)** — Ready-to-use Timeline JSON recipes (TikTok/Shorts 9:16 with CJK+Emoji captions, Jump-Cut Podcast, Split-Screen Reaction, Static Image Slideshow with Ken Burns, Privacy Blur + Speed Ramp, RIFE 60fps, MuseTalk Lip-Sync, GIF/WebM).
- **[references/api-and-mcp.md](references/api-and-mcp.md)** — `cutspec` CLI commands, remote HTTP MCP, local stdio MCP (`@cutspec/mcp`), HTTP REST API endpoints, Direct-to-R2 upload flow, credits/billing rules, webhooks, and error handling.
