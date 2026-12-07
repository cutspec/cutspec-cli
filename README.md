# CutSpec CLI

Official command-line interface for [CutSpec](https://cutspec.dev) — AI-native declarative video editing.

Single zero-dependency binary with Direct-to-R2 SHA-256 deduplicated uploads, 0-credit media perception, offline Timeline JSON Schema validation, async render polling/download, and a built-in Agent Skill installer.

## Install

### Quick install (macOS & Linux)

```bash
curl -fsSL https://raw.githubusercontent.com/cutspec/cutspec-cli/main/install.sh | sh
```

### Go install

```bash
go install github.com/cutspec/cutspec-cli/cmd/cutspec@latest
```

### Prebuilt binaries

Download archives for macOS (`arm64`/`amd64`), Linux (`amd64`/`arm64`), and Windows (`amd64`) from [GitHub Releases](https://github.com/cutspec/cutspec-cli/releases).

## Quickstart

```bash
# 1. Authenticate (create a key at https://cutspec.dev/console/keys)
cutspec auth set-key cs_live_...
# Or export CUTSPEC_API_KEY="cs_live_..."

# 2. (Optional) Install the embedded CutSpec Agent Skill for Claude Code / Cursor / Codex / OpenClaw / Antigravity
cutspec skill add

# 3. Upload local media (SHA-256 instant dedupe + Direct-to-R2)
cutspec upload clip.mp4 --json

# 4. Inspect media & detect silences (0 credits)
cutspec inspect clip.mp4 --json
cutspec silences clip.mp4 --json

# 5. Validate timeline (offline by default; --remote for credit estimate)
cutspec validate timeline.json --remote

# 6. Render, wait for completion, and download MP4 + cover thumbnail
cutspec render timeline.json --wait -o out.mp4 --thumb cover.jpg --json
```

## Commands

| Command | Description |
| :--- | :--- |
| `cutspec auth set-key / status / logout` | Manage API key and endpoint (`~/.config/cutspec/config.json`) |
| `cutspec upload <file...>` | Direct-to-R2 upload with SHA-256 instant deduplication -> `asset://ast_...` |
| `cutspec assets` | List workspace assets |
| `cutspec inspect <source>` | Probe media metadata (0 credits; auto-uploads local files) |
| `cutspec silences <source>` | Detect silent spans (0 credits) |
| `cutspec contact-sheet <source> [-o sheet.jpg]` | Extract tiled JPEG contact sheet (0 credits) |
| `cutspec transcript <source>` | Word-level ASR transcript (0 credits) |
| `cutspec schema [--remote]` | Print canonical `timeline.schema.json` |
| `cutspec validate <timeline.json \| -> [--remote]` | Offline schema validation (or remote with credit estimate) |
| `cutspec render <timeline.json \| -> [--wait] [-o out.mp4] [--thumb cover.jpg]` | Submit idempotent render job, poll, and download |
| `cutspec status <job_id> [--wait] [-o out.mp4]` | Check or poll render status |
| `cutspec jobs` | List recent render jobs |
| `cutspec skill add / install / list` | Install the embedded CutSpec Agent Skill |

All commands support `--json` for machine-readable output.

## Links

- Website & Docs: https://cutspec.dev
- Agent Skills Repo: https://github.com/cutspec/skills (`npx skills add cutspec/skills`)
- Remote HTTP MCP: `https://api.cutspec.dev/mcp`
