# Jellyflix

Jellyflix is a lean media platform inspired by Jellyfin, rebuilt around a lightweight Go backend, an offline-first ingestion pipeline, and a React web client.

This repository is intentionally sanitized for publication. Deployment details, private infrastructure layouts, and production-only operational files are not included here.

## Goals

- Keep runtime costs low
- Prefer direct play whenever possible
- Push expensive work to ingestion/offline processing
- Preserve strong compatibility with web, iOS, Android, and TV clients
- Maintain a pragmatic architecture that is easy to deploy on small VPS hosts

## Services

- `media-backend`
  - authentication
  - catalog reads
  - playback info
  - web UI serving
  - metrics and health endpoints
- `jellyflix-ingestion`
  - file watching
  - metadata matching
  - TMDB enrichment
  - NFO and artwork writing
  - delivery normalization
  - segment detection
  - periodic library repair

## Storage

- `library.db`
  - catalog, ingestion jobs, scan state
- `auth.db`
  - auth and user state

## AI fallback chain

Filename cleanup and TMDB search preparation use this order:

1. `Groq`
2. `OpenRouter`
3. `Gemini 2.5 Flash`
4. local parser fallback

The providers are asked to return a title that is directly usable in TMDB search, not a rewritten marketing title.

## Delivery strategy

Current default strategy is a single optimized final asset:

- container: `mp4`
- video: `h264`
- audio: `aac`
- faststart enabled

Profiles are tuned per content type to balance compatibility, quality, and CPU cost.

## Metrics

Backend exposes:

- `GET /health`
- `GET /Metrics`

`/Metrics` includes ingestion job totals, catalog counts, AI failure counts, and segment statistics.

## Quick start

1. Copy `.env.example` and fill your values
2. Adjust `jellyflix-ingestion/config.example.yaml` for your environment
3. Start from `docker-compose.example.yml`
4. Point the example configuration to your own media and data locations

## Example assets included in this repository

- `docker-compose.example.yml`
- `.env.example`
- `jellyflix-ingestion/config.example.yaml`
- `docs/ARCHITECTURE.md`
- `docs/SECURITY.md`
- `CONTRIBUTING.md`

All examples are placeholders and should be adapted to your environment.

## Notes

- The ingestion refresh scanner is conservative for movies by default
- Final library roots are watched for delete/rename, not mass reprocessing
- Existing catalog repair is done in-place for safer long-lived operation
