# CutSpec CLI, MCP & HTTP REST Reference

## Table of Contents

1. [Endpoints & Authentication](#1-endpoints--authentication)
2. [`cutspec` CLI Quick Reference](#2-cutspec-cli-quick-reference)
3. [MCP Tools (Remote HTTP vs Local stdio)](#3-mcp-tools)
4. [HTTP REST API Reference](#4-http-rest-api-reference)
5. [Direct-to-R2 Upload Flow](#5-direct-to-r2-upload-flow)
6. [Job Lifecycle, Credits & Error Handling](#6-job-lifecycle-credits--error-handling)
7. [Webhooks](#7-webhooks)

---

## 1. Endpoints & Authentication

- **Web & Docs**: `https://cutspec.dev` (Markdown docs at `https://cutspec.dev/docs/http-api.md`)
- **HTTP REST API**: `https://api.cutspec.dev`
- **Remote Streamable HTTP MCP**: `https://api.cutspec.dev/mcp`
- **Public Schema**: `GET https://api.cutspec.dev/v1/schema` (no auth required)
- **Caption Fonts**: `GET https://api.cutspec.dev/v1/fonts` (no auth required) — bundled fonts accepted by `captions.font`
- **API Key Auth** (either header works):
  - `Authorization: Bearer cs_live_...`
  - `X-API-Key: cs_live_...`
- **Local stdio MCP (`@cutspec/mcp`)**:
  - Env vars: `CUTSPEC_API_KEY=cs_live_...`, optional `CUTSPEC_API_URL=https://api.cutspec.dev`

---

## 2. `cutspec` CLI Quick Reference

Single static Go binary (`cmd/cutspec`, build via `make build-cli` -> `bin/cutspec`). All commands support `--json` for machine-readable output and accept flags before or after positional arguments.

```bash
# Auth (or set CUTSPEC_API_KEY env var). Never put the key in the command line:
# it stays in the shell history and shows in the process list.
cutspec auth set-key [--api-url https://api.cutspec.dev]   # the user types the key when asked
cutspec auth set-key - < key.txt                           # or read it from stdin
cutspec auth status [--verify] [--json]

# Upload & Assets (SHA-256 instant dedupe + Direct-to-R2 multipart)
cutspec upload clip.mp4 bgm.mp3 --json
cutspec assets --limit 20 --json

# 0-Credit Perception (inspect uses local ffprobe and uploads a local file only with --remote)
# silences/contact-sheet/transcript (and inspect --remote) inject asset_uri when auto-uploading local files
cutspec inspect clip.mp4 [--remote] --json
cutspec silences clip.mp4 --noise-db -35 --min-duration 0.5 --json
cutspec contact-sheet clip.mp4 --interval 2 --columns 4 --rows 3 -o sheet.jpg --json
cutspec transcript clip.mp4 --language en --json
cutspec dub-plan talk.mp4 --language zh --target-lang en [--voice-rate 4.2] [--translate [--glossary terms.json]] > plan.json   # video translation plan (always JSON)
cutspec localize --target-lang en [--source-lang zh] [--erase-subtitles] [--lip-sync off|fast|quality] [--quality draft|final] [--dry-run] [--wait -o out.mp4] talk.mp4   # one-step localization workflow

# TTS Voiceover Synthesis (Fish Audio s3-pro + OpenAI-compatible /audio/speech) -> asset://...
cutspec tts "Hello from CutSpec" [--provider auto|fish_audio|openai_compat] [--voice ...] [--speed 1.0] [--ref-audio sample.wav --ref-text "Exact transcript"] [-o voice.mp3] --json

# Schema & Validation (validate --remote always runs fast offline check with enum hints first;
# only --remote checks asset:// sources against the uploaded media)
cutspec schema [--enums | --section <name>]
cutspec fonts [--json]                     # bundled caption fonts for captions.font (OFL, free for commercial use)
cutspec validate timeline.json --json
cutspec validate timeline.json --remote

# Render & Jobs (auto Idempotency-Key; --wait prints job_id, credits, stage timings & local output stats)
cutspec render timeline.json --wait -o out.mp4 --thumb cover.jpg
cutspec status <job_id> --wait -o out.mp4 --json
cutspec jobs --limit 20 --json
cutspec cancel <job_id>
cutspec retry <job_id> --wait -o out.mp4 [--refresh]

# Iterate: new render = previous job's timeline + only the changes (unchanged stages reused, not charged)
cutspec revise <job_id> --set /captions/highlight_color=#FFD400 --set /timeline/2/end=12.5 --wait -o out.mp4
cutspec revise <job_id> patch.json --dry-run          # print revised timeline + estimated credits
echo '[{"op":"remove","path":"/overlays/0"}]' | cutspec revise <job_id> - --wait
cutspec render timeline.json --refresh --wait         # recompute every stage instead of reusing cached results
cutspec assets delete <asset_id>
```

---

## 3. MCP Tools

### Remote HTTP MCP (`https://api.cutspec.dev/mcp`, OAuth 2.1 + API Key) — 20 Tools
1. `init_direct_upload` — Initialize a zero-human Direct-to-R2 upload (`filename`, `size_bytes`, `sha256`, `content_type`) for shell-capable agents; returns `instant_hit: true` or a presigned R2 `PUT` URL + ready-to-run `curl_command`.
2. `complete_direct_upload` — Finalize `init_direct_upload` (`asset_id`, optional `parts`) to verify R2 object and activate `asset://ast_...`.
3. `create_upload_link` — Mint a 15-minute browser upload URL (`/u/:token`) for web-only users without local shell access.
4. `get_upload_status` — Poll browser upload session by `token` to retrieve `asset_uri` (`asset://ast_...`).
5. `inspect_media` — Probe video/image/audio metadata (`source`). 0 credits.
6. `detect_silences` — Detect silent spans (`source`, `noise_db`, `min_duration`). 0 credits.
7. `extract_contact_sheet` — Generate tiled JPEG contact sheet (`source`, `interval_sec`, `columns`, `rows`). 0 credits.
8. `precheck_face` — Check whether an image or video has a clear, lip-sync/avatar-suitable face before a paid render (`source`, optional `media_type` `image`|`video`, `samples` 1–12) -> `status` `pass`/`warn`/`block`, `reason`, `warnings`; per-frame `samples` for video. 0 credits.
9. `get_transcript` — Word-level ASR transcript (`source`, optional `language`). 0 credits.
10. `plan_dub` — Video translation step 1: diarized transcript split into dub segments with `start`/`end`/`slot_end` (source seconds), `budget_syllables` and mid-sentence `pauses` (`source`, optional `language`, `target_lang`, `voice_rate`, `translate`, `glossary`). Translate each `source_text` into `text` near its budget (or pass `translate: true` for platform translations already fitted to the budgets), then `render_video` with `timeline.dub`. 0 credits. Speakers are identified from the picture and the voices (any number of people): pass `dub_speakers` unchanged as `dub.speakers`, use the portraits image to tell who each id is, and confirm the lines in `speaker_checks` with the user, correcting `speaker` where it is wrong.
11. `localize_video` — One-step video localization workflow (`source`, `target_lang`, optional `source_lang`, `erase_subtitles`, `subtitle_band`, `lip_sync`, `captions`, `caption_preset`, `caption_font`, `keep_background`, `glossary`, `quality`, `dry_run`, `idempotency_key`, `webhook_url`): runs `plan_dub` with managed translation, compiles a standard `TimelineSpec`, and validates/estimates (`dry_run: true`) or submits a render job. Follow up with `revise_render` on `/dub/segments/<i>/text` to tweak individual lines while reusing cached speech and GPU stages.
11. `generate_tts` — Synthesize speech via Fish Audio `s3-pro` (supports zero-shot voice cloning from audio or MP4) or OpenAI-compatible TTS (`text`, optional `provider`, `voice`, `model`, `speed`, `format`, `reference_audio`) -> returns `asset_uri`, `duration_sec`, `credits_used` (20 credits / 1,000 UTF-8 bytes).
12. `get_timeline_schema` — Fetch canonical `timeline.schema.json` (supports optional `section` and `enums_only` to save tokens).
13. `list_caption_fonts` — The 12 bundled caption fonts for `captions.font` (id, Chinese/English name, scripts, style, best use; all SIL OFL 1.1) and how Chinese falls back to them when a `captions.font_url` font has no Chinese glyphs. 0 credits.
14. `validate_timeline` — Dry-run validate Timeline JSON and estimate credits without charging (`timeline_json`). Returns `errors` (block the render, incl. missing/unready/expired `asset://` sources and clips ending past the uploaded media) and `warnings` (render proceeds); each entry has `path` (JSON Pointer) and, when the fix is certain, `suggested_patch` (RFC 6902 ops to apply before validating again).
15. `render_video` — Submit render job (`timeline_json`, optional `idempotency_key`).
16. `get_render_status` — Poll job status, progress, `actual_credits`, `cache_savings` (credits not charged because unchanged stages were reused), `parent_job_id`, `output_url`, `thumbnail_url`, `contact_sheet_url`, and `quality_report` once done (loudness, black/frozen/silent segments, `warnings`) (`job_id`).
17. `cancel_render` — Cancel an active (`QUEUED` or running) render job immediately; processing already completed and the running time of the current GPU stage or encode are charged and the rest of the reservation refunded atomically (`job_id`).
18. `retry_render` — Re-submit a `FAILED` render job using its original Timeline JSON payload (`job_id`, optional `refresh`).
19. `revise_render` — Create a new render from an earlier job's timeline plus a JSON Patch of only the changes (`job_id`, `patch`, optional `dry_run`, `refresh`, `idempotency_key`). Use for every iteration after the first render.
20. `delete_asset` — Immediately delete a workspace-owned media asset from Cloudflare R2 and mark it `EXPIRED` (`asset_id` or `asset://...`).

### Local stdio MCP (`@cutspec/mcp`) — 17 Tools
Replaces `create_upload_link`/`get_upload_status` with direct local-file `upload_local_media` (computes SHA-256 locally, checks instant dedupe, uploads directly to R2) and provides `inspect_media` (zero-upload local `ffprobe`; a local file is uploaded only with `remote: true`), `detect_silences`, `extract_contact_sheet`, `precheck_face`, `get_transcript`, `plan_dub`, `localize_video`, `generate_tts`, `get_timeline_schema`, `list_caption_fonts`, `validate_timeline`, `render_video`, `get_render_status`, `cancel_render`, `retry_render`, `revise_render`, `delete_asset` (injecting `asset_uri` whenever a local file is auto-uploaded).

---

## 4. HTTP REST API Reference

| Method & Path | Purpose | Key Payload / Notes |
| :--- | :--- | :--- |
| `GET /v1/schema` | Public JSON Schema | No auth required |
| `GET /v1/fonts` | Bundled caption font catalog (`captions.font` ids) | No auth required |
| `POST /v1/uploads/init` | Start Direct-to-R2 upload | `{"filename", "size_bytes", "content_type", "sha256"}` |
| `POST /v1/uploads/{asset_id}/complete` | Finalize upload | `{}` (single) or `{"parts": [{"part_number", "etag"}]}` (multipart) |
| `GET /v1/assets` | List workspace assets | Optional `?limit=` |
| `GET /v1/assets/{asset_id}` | Get single asset metadata | Returns status, size, expiry |
| `DELETE /v1/assets/{asset_id}` | Delete asset immediately | Deletes R2 object and marks `EXPIRED` |
| `POST /v1/uploads/sessions` | Mint browser upload session | Returns `token` + `upload_url` (`/u/:token`) |
| `GET /v1/upload-sessions/{token}` | Poll browser upload session | Public (rate-limited) |
| `POST /v1/media/inspect` | Probe media metadata | `{"source": "asset://..."}` |
| `POST /v1/media/silences` | Detect silent intervals | `{"source", "noise_db": -35, "min_duration": 0.5}` |
| `POST /v1/media/contact-sheet` | Extract keyframe grid | `{"source", "interval_sec": 2, "columns": 4, "rows": 3}` |
| `POST /v1/media/precheck-face` | Face suitability check before lip-sync / avatar renders | `{"source", "media_type": "image|video", "samples": 5}` |
| `POST /v1/media/transcript` | Word-level ASR transcript | `{"source", "language": "en"}` |
| `POST /v1/media/dub-plan` | Dub plan for video translation: diarized sentences with time windows and syllable budgets | `{"source", "language": "zh", "target_lang": "en", "voice_rate": 4.2, "translate": false, "glossary_id": "...", "glossary": {}}` |
| `POST /v1/media/dub-plan/async` | Start async dub plan (`202` `plan_id`) — never hits CDN 100s timeout | Same body as `/v1/media/dub-plan`; poll `GET /v1/media/dub-plan/{id}` |
| `POST /v1/media/dub-plan/batch-async` | Start multi-language batch dub plan (`202` `plan_id`, up to 8 `target_langs`) | `{"source", "language": "zh", "target_langs": ["en","es","ja"], "glossary_id": "...", "glossary": {}}`; shares 1× inspect/ASR/speakers |
| `GET /v1/media/dub-plan/{id}` | Poll async single or batch dub plan | Returns `status` (`RUNNING`/`COMPLETED`/`FAILED`), `stage`, `result` or `batch_results` |
| `GET / POST / PUT / DELETE /v1/glossaries` | Workspace brand glossaries CRUD (max 50/workspace) | `{"name", "description", "entries": {"term": "translation"}, "is_default": true}` |
| `GET / POST / PUT / DELETE /v1/localize/projects` | Cloud-synced localization projects (cross-device studio state & multi-language job matrix; `GET .../by-job/{job_id}`) | Auto-created on `POST /v1/workflows/localize` and `/batch`; returns `project_id` + `studio_url` (or `project_warning`). Pass `project_id` to add languages of the same video to an existing project. On `PUT`, send the `updated_at` you loaded as `base_updated_at`: `409 project_conflict` means it was saved elsewhere since |
| `POST /v1/workflows/localize` | One-step video localization workflow (plan + translate + dub + captions + optional subtitle erase & lip-sync) | `{"source", "target_lang": "en", "glossary_id": "...", "erase_subtitles": false, "lip_sync": "off", "quality": "draft", "dry_run": false}` — returns `project_id` & `studio_url` |
| `POST /v1/workflows/localize/batch` | Multi-language matrix localization (up to 8 `target_langs`, shared subtitle-removal & vocal-separation cache) | `{"source", "target_langs": ["en","es","ja"], "plans_by_lang": {...}, "dry_run": false}` — returns `estimated_net_credits`, `estimated_shared_savings`, `project_id` & `studio_url` |
| `POST /v1/media/tts` | Synthesize TTS voiceover -> `asset://...` | `{"text", "provider": "auto|fish_audio|openai_compat", "voice", "model", "speed", "format", "reference_audio"}` |
| `POST /v1/renders/validate` | Dry-run validate + estimate | Raw Timeline JSON body; returns `valid`, `estimated_credits`, itemized `credits_breakdown`, `has_gpu_stage`, `errors` and `warnings` (each with `path` and, when certain, `suggested_patch`); checks `asset://` sources against the uploaded media |
| `POST /v1/renders` | Submit async render (`202`) | Raw Timeline JSON body + `Idempotency-Key` header; returns `remaining_credits` & optional `low_balance_warning` |
| `GET /v1/renders` | List recent render jobs | Workspace-scoped |
| `GET /v1/renders/{id}` | Poll render status & URLs | Returns `status`, `progress`, `stages`, `output_url`, `thumbnail_url`, `contact_sheet_url`, `quality_report`, `actual_credits`, `credits_breakdown`, `cache_savings`, `parent_job_id` |
| `POST /v1/renders/{id}/cancel` | Cancel active render job | Charges completed processing and the current stage's running time, refunds the rest atomically & releases concurrency slot |
| `POST /v1/renders/{id}/retry` | Retry failed render job | Re-submits original payload (`202 Accepted` with new `job_id`); optional body `{"refresh": true}` |
| `POST /v1/renders/{id}/revise` | Re-render with only the changes | `{"patch": [RFC 6902 ops], "dry_run": false, "refresh": false}` + optional `Idempotency-Key`; `202` new job with `parent_job_id`, `200` dry run (`timeline`, `valid`, `estimated_credits`), `422 invalid_patch` (`details[0].index` = failing op) |

---

## 5. Direct-to-R2 Upload Flow

1. Compute local file SHA-256 hex digest and byte size.
2. Call `POST /v1/uploads/init` with `{ filename, size_bytes, content_type, sha256 }`.
3. If `instant_hit: true`, reuse `asset_uri` immediately (0 upload bytes).
4. Otherwise `PUT` raw bytes to `upload_url` (or each part's `presigned_url` for multipart) with `Content-Type` matching `content_type`.
5. Call `POST /v1/uploads/{asset_id}/complete` to verify size/SHA-256 server-side and activate `asset://ast_...`.

---

## 6. Job Lifecycle, Credits & Error Handling

- **Terminal states**: `COMPLETED`, `FAILED` (non-terminal: `QUEUED`, `NORMALIZING_COLOR`, `RUNNING_GPU`, `ENCODING_FINAL`, etc.).
- **Credit settlement & pricing**:
  - Perception endpoints (`inspect`, `silences`, `contact-sheet`, `precheck-face`, `transcript`) cost **0 credits**.
  - Pure-CPU 1080p render: **1 credit / sec** (4K: 2 credits / sec); Skia pill-box captions: **+1 credit / sec**.
  - **TTS Voiceover** (`POST /v1/media/tts`, `cutspec tts`, MCP `generate_tts`, or inline `audio_overlay[].tts`): **20 credits / 1,000 UTF-8 bytes** (min 1 credit; ~60 credits / 1,000 CJK chars; at most 5,000 characters of text per request).
  - **Modal GPU stages** (additive on top of base render):
    - AI Auto-Reframe (`crop: "auto_reframe*"`): **+2 credits / sec** (+1 when the deployment has no GPU endpoint and the CPU worker runs it)
    - AI Background Removal (`background_removal`): **+3 credits / sec**
    - Practical-RIFE Frame Interpolation (`frame_interpolation`): **+4 credits / sec**
    - Lip-Sync (`fast` MuseTalk / `quality` LatentSync / `studio`): **+12 / +20 / +35 credits / sec** (talking segments only when `only_talking_segments: true`)
    - Single-Image Digital Human (`timeline[].avatar`, MiniMax-H3 Ref2VA): **+25 credits / sec**
  - Render jobs reserve `estimated_credits` at submit time and settle `actual_credits` on completion.
  - **Render cache**: stages whose inputs are unchanged from an earlier render in the same workspace (TTS, caption transcripts, auto-reframe, background removal, avatar, lip-sync, RIFE) are reused and **not charged**; `cache_savings` on the job lists the credits saved per component. Cached results live 7 days after their last use. `output.cache: "refresh"` (or `refresh: true` on revise/retry) recomputes everything.
  - **`FAILED` jobs settle automatically**: platform faults refund 100% of reserved credits; failures caused by the spec, and cancels, charge only processing already completed (finished GPU stages, generated GPU clips, dub/TTS speech; plus the base CPU charge if the job hit its time limit; a cancel also pays for the time the running GPU stage or encode has taken). Paid results are cached and reused free on resubmission.
- **Idempotency**: Repeating `POST /v1/renders` with the same `Idempotency-Key` within 24h returns `200 OK` with the original `job_id` without re-charging.
- **Common HTTP errors**:
  - `400 validation_failed` / `invalid_json`: Check `errors[]` (`field`, `code`, `message`) against `GET /v1/schema`.
  - `401 unauthorized`: Missing or invalid API key / JWT.
  - `402 insufficient_credits`: Workspace credit balance is below `estimated_credits`.
  - `429 concurrency_limit_exceeded` / rate limit: Respect `Retry-After` header and wait for running jobs to finish.

---

## 7. Webhooks

Set `output.webhook_url` to a public `https://` endpoint (SSRF-guarded; private/link-local IPs are blocked):
- Events: `render.completed`, `render.failed`.
- Verify header `X-Signature-256: sha256=<hex>`: the HMAC-SHA256 of the raw request body under the workspace's own signing secret (`whsec_…`), shown and rotated in the console under API Keys → Webhook Signing Secret (verified email required). Resetting a forgotten password also replaces the secret, so update the receiver afterwards. Compare in constant time and reject mismatches.
