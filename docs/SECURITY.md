# Security Notes

## Auth model

Jellyflix currently uses a compatibility-first hybrid model:
- web receives an `HttpOnly` auth cookie
- token-compatible request flows remain available for Jellyfin-style clients and playback/session compatibility

This is intentional to preserve interoperability with iOS, Android, and other Jellyfin-compatible apps.

## Secrets

Services support both direct environment variables and `*_FILE` secret mounts.

Example pattern:
- `FOO=value`
- `FOO_FILE=/path/to/secret`

## CSP

The web entrypoint includes a basic Content Security Policy for lower-risk browser operation.

## Ingestion safety

The ingestion service now includes:
- provider circuit breakers
- provider rate gates
- startup cleanup of stale staging directories
- dead-letter style retry queue for failed jobs
- conservative movie refresh behavior by default

## Operational recommendation

Do not redeploy the ingestion service in the middle of a large transcode unless interruption is acceptable.
