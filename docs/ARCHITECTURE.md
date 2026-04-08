# Architecture

## Core services

### `media-backend`
- serves the web application
- handles authentication and user state
- serves catalog reads and playback metadata
- exposes `/health`, `/ready`, and `/Metrics`

### `jellyflix-ingestion`
- watches `_incoming` directories
- enriches items through AI + TMDB
- writes NFO, artwork, and segments
- normalizes delivery assets when needed
- runs periodic repair passes over the final library roots

## Data model

### `library.db`
Stores:
- media catalog entries
- ingestion jobs and ingestion job events
- scan state for periodic repair
- failed job retry queue

### `auth.db`
Stores:
- native auth users and permissions
- device tokens and API keys
- user state and profile images

## Playback model

The platform is intentionally hybrid for compatibility.

### Web
- browser requests can authenticate by cookie and by token header
- web UI still keeps token-compatible behavior for playback/session calls
- this preserves compatibility while keeping the backend ready for stricter cookie-based auth later

### iOS / Android / TV apps
- rely on token-compatible Jellyfin-style auth and playback routes
- playback info must stay compatible with direct play, direct stream, and standard stream URLs

## Ingestion strategy

- `_incoming` is the main source of new work
- final library roots are watched only for delete/rename events
- periodic refresh scans final roots using cached file state
- suspicious or changed items are requeued for metadata repair
- movies are conservative by default; series and anime can self-heal more aggressively

## Queue model

There are three runtime queues:
- `heavy` — large/expensive transcodes
- `movies` — standard movie ingestion
- `series` — standard series/anime ingestion

This prevents heavy jobs from blocking all lighter work.

## AI provider chain

Filename cleanup and TMDB-ready search title generation use this order:
1. Groq
2. OpenRouter
3. Gemini 2.5 Flash
4. local parser fallback

All providers are expected to return a TMDB-search-ready title, not a marketing rewrite.

## Operational goals

- keep runtime cheap and predictable
- keep ingest safe and recoverable
- preserve compatibility with Jellyfin-style clients
- avoid broad reprocessing of already healthy items
