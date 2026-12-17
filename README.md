# Niner

**Niner** is a fast, single-binary, local-first AI API gateway and router written in Go with an embedded Svelte 5 dashboard.

Route requests from coding agents and chat clients (Claude Code, Cline, Cursor, Codex, OpenAI/Anthropic SDKs) across multiple AI providers with automatic fallback, protocol translation, account rotation, token optimization, and usage tracking.

## Features

- **Unified API Gateway** — Exposes OpenAI (`/v1/chat/completions`, `/v1/embeddings`, `/v1/models`, `/v1/audio/*`) and Anthropic (`/v1/messages`) compatible endpoints.
- **Cross-Protocol Translation** — Seamless translation between OpenAI, Anthropic Claude, and Gemini formats with streaming SSE support.
- **Smart Routing & Fallbacks** — Model combos, multi-account rotation, quota/cooldown handling, and proxy pools.
- **Embedded Dashboard** — Built-in Svelte 5 web UI embedded directly into the Go binary (no separate Node runtime required in production).
- **Pure-Go Storage** — Zero-CGO SQLite (`modernc.org/sqlite`) and optional PostgreSQL backend.
- **Token Saver** — Built-in prompt/output compression filters to reduce token usage.

## Prerequisites

- **Go** `1.27+`
- **Bun** (for building the embedded Svelte 5 dashboard in `web/`)

## Quick Start (Development)

```bash
# 1. Install Go dependencies
go mod download

# 2. Build the embedded web dashboard
cd web
bun install
bun run build
cd ..

# 3. Run Niner
go run ./cmd/niner
```

To compile a standalone binary:

```bash
go build -o niner ./cmd/niner
```

## Project Structure

```text
.
├── cmd/
│   ├── niner/        # Main CLI & gateway server entrypoint
│   └── niner-tray/   # Optional desktop system tray companion
├── internal/
│   ├── handlers/     # Chat, dashboard, OAuth, and media HTTP handlers
│   ├── providers/    # Provider catalog, models, aliases, OAuth config
│   ├── proxy/        # Upstream executors & streaming adapters
│   ├── translator/   # OpenAI <-> Anthropic <-> Gemini translators
│   ├── tokensaver/   # Token compression middleware
│   ├── builtintools/ # Proxy-side tool calling & system prompt
│   └── db/           # SQLite / PostgreSQL persistence layer
├── web/              # Svelte 5 + Vite dashboard (embedded via web/embed.go)
└── deploy/           # Docker Compose deployment files
```

## Docker

```bash
docker compose up -d --build
```

## License

MIT — see [LICENSE](./LICENSE).
