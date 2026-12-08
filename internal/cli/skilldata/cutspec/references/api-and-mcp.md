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
- **API Key Auth** (either header works):
  - `Authorization: Bearer cs_live_...`
  - `X-API-Key: cs_live_...`
- **Local stdio MCP (`@cutspec/mcp`)**:
  - Env vars: `CUTSPEC_API_KEY=cs_live_...`, optional `CUTSPEC_API_URL=https://api.cutspec.dev`

---

## 2. `cutspec` CLI Quick Reference

Single static Go binary (`cmd/cutspec`, build via `make build-cli` -> `bin/cutspec`). All commands support `--json` for machine-readable output and accept flags before or after positional arguments.

```bash
# Auth (or set CUTSPEC_API_KEY env var)
cutspec auth set-key cs_live_... [--api-url https://api.cutspec.dev]
cutspec auth status [--verify] [--json]

# Upload & Assets (SHA-256 instant dedupe + Direct-to-R2 multipart)
cutspec upload clip.mp4 bgm.mp3 --json
cutspec assets --limit 20 --json

# 0-Credit Perception (inspect uses local ffprobe by default; pass --remote to force cloud probe)
# silences/contact-sheet/transcript (and inspect --remote) inject asset_uri when auto-uploading local files
cutspec inspect clip.mp4 [--remote] --json
cutspec silences clip.mp4 --noise-db -35 --min-duration 0.5 --json
cutspec contact-sheet clip.mp4 --interval 2 --columns 4 --rows 3 -o sheet.jpg --json
cutspec transcript clip.mp4 --language en --json

# TTS Voiceover Synthesis (Fish Audio + OpenAI-compatible /audio/speech) -> asset://...
cutspec tts "Hello from CutSpec" [--provider auto|fish_audio|openai_compat] [--voice ...] [--speed 1.0] [--ref-audio sample.wav] [-o voice.mp3] --json

# Schema & Validation (validate --remote always runs fast offline check with enum hints first)
cutspec schema [--enums | --section <name>]
cutspec validate timeline.json --json
cutspec validate timeline.json --remote

# Render & Jobs (auto Idempotency-Key; --wait prints job_id, credits, stage timings & local output stats)
cutspec render timeline.json --wait -o out.mp4 --thumb cover.jpg
cutspec status <job_id> --wait -o out.mp4 --json
cutspec jobs --limit 20 --json
```

---

## 3. MCP Tools

### Remote HTTP MCP (`https://api.cutspec.dev/mcp`) — 11 Tools
1. `create_upload_link` — Mint a 15-minute browser upload URL (`/u/:token`) for users without local disk access.
2. `get_upload_status` — Poll upload session by `token` to retrieve `asset_uri` (`asset://ast_...`).
3. `inspect_media` — Probe video/image/audio metadata (`source`). 0 credits.
4. `detect_silences` — Detect silent spans (`source`, `noise_db`, `min_duration`). 0 credits.
5. `extract_contact_sheet` — Generate tiled JPEG contact sheet (`source`, `interval_sec`, `columns`, `rows`). 0 credits.
6. `get_transcript` — Word-level ASR transcript (`source`, optional `language`). 0 credits.
7. `generate_tts` — Synthesize speech via Fish Audio `s3-pro` (supports zero-shot voice cloning from audio or MP4) or OpenAI-compatible TTS (`text`, optional `provider`, `voice`, `model`, `speed`, `format`, `reference_audio`) -> returns `asset_uri`, `duration_sec`, `credits_used` (15 credits / 1,000 UTF-8 bytes).
8. `get_timeline_schema` — Fetch canonical `timeline.schema.json` (supports optional `section` and `enums_only` to save tokens).
9. `validate_timeline` — Dry-run validate Timeline JSON and estimate credits without charging (`timeline_json`).
10. `render_video` — Submit render job (`timeline_json`, optional `idempotency_key`).
11. `get_render_status` — Poll job status, progress, `actual_credits`, `output_url`, `thumbnail_url` (`job_id`).

### Local stdio MCP (`@cutspec/mcp`) — 10 Tools
Replaces `create_upload_link`/`get_upload_status` with direct local-file `upload_local_media` (computes SHA-256 locally, checks instant dedupe, uploads directly to R2) and provides `inspect_media` (zero-upload local `ffprobe` by default; pass `remote: true` for cloud probe), `detect_silences`, `extract_contact_sheet`, `get_transcript`, `generate_tts`, `get_timeline_schema`, `validate_timeline`, `render_video`, `get_render_status` (injecting `asset_uri` whenever a local file is auto-uploaded).

---

## 4. HTTP REST API Reference

| Method & Path | Purpose | Key Payload / Notes |
| :--- | :--- | :--- |
| `GET /v1/schema` | Public JSON Schema | No auth required |
| `POST /v1/uploads/init` | Start Direct-to-R2 upload | `{"filename", "size_bytes", "content_type", "sha256"}` |
| `POST /v1/uploads/{asset_id}/complete` | Finalize upload | `{}` (single) or `{"parts": [{"part_number", "etag"}]}` (multipart) |
| `GET /v1/assets` | List workspace assets | Optional `?limit=` |
| `GET /v1/assets/{asset_id}` | Get single asset metadata | Returns status, size, expiry |
| `POST /v1/uploads/sessions` | Mint browser upload session | Returns `token` + `upload_url` (`/u/:token`) |
| `GET /v1/upload-sessions/{token}` | Poll browser upload session | Public (rate-limited) |
| `POST /v1/media/inspect` | Probe media metadata | `{"source": "asset://..."}` |
| `POST /v1/media/silences` | Detect silent intervals | `{"source", "noise_db": -35, "min_duration": 0.5}` |
| `POST /v1/media/contact-sheet` | Extract keyframe grid | `{"source", "interval_sec": 2, "columns": 4, "rows": 3}` |
| `POST /v1/media/transcript` | Word-level ASR transcript | `{"source", "language": "en"}` |
| `POST /v1/media/tts` | Synthesize TTS voiceover -> `asset://...` | `{"text", "provider": "auto|fish_audio|openai_compat", "voice", "model", "speed", "format", "reference_audio"}` |
| `POST /v1/renders/validate` | Dry-run validate + estimate | Raw Timeline JSON body; returns `valid`, `estimated_credits`, `has_gpu_stage`, `errors` |
| `POST /v1/renders` | Submit async render (`202`) | Raw Timeline JSON body + `Idempotency-Key` header |
| `GET /v1/renders` | List recent render jobs | Workspace-scoped |
| `GET /v1/renders/{id}` | Poll render status & URLs | Returns `status`, `progress`, `stages`, `output_url`, `thumbnail_url`, `actual_credits` |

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
- **Credit settlement**:
  - Perception endpoints (`inspect`, `silences`, `contact-sheet`, `transcript`) cost **0 credits**.
  - Render jobs reserve `estimated_credits` at submit time and settle `actual_credits` on completion.
  - **`FAILED` jobs automatically refund 100% of reserved credits.**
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
- Verify header `X-Signature-256: sha256=<hex>` using HMAC-SHA256 of the raw request body with `WEBHOOK_SIGNING_SECRET`.
