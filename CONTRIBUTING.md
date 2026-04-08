# Contributing

## Principles

- Keep runtime simple and cheap
- Prefer deterministic metadata over AI creativity
- Push expensive work to ingestion/offline processing
- Preserve compatibility first
- Avoid broad refactors without tests or measured payoff

## Workflow

1. Make small, isolated changes
2. Keep behavior stable unless the change is intentional
3. Run local builds before proposing deployment
4. Prefer additive migrations and safe defaults
5. Document new env vars, endpoints, and operational behavior

## Required checks

### Frontend

```bash
cd jellyflix-web
npm run build
```

### Backend

```bash
cd jellyflix-backend-go
go build ./...
```

### Ingestion

```bash
cd jellyflix-ingestion
go build ./...
```

## Configuration

- Never hardcode secrets in source files
- Prefer environment variables or `*_FILE` secret mounts
- Keep `.env.example` updated when adding configuration

## Deployment

- Keep deployment examples generic and environment-agnostic
- Do not commit developer-specific hosts, domains, or infrastructure paths

## Coding notes

- Favor explicit, boring code over clever abstractions
- Keep hot paths small and predictable
- Treat file moves, transcodes, and refresh logic as failure-prone operations
- When in doubt, preserve existing published media paths instead of renaming automatically
