FROM golang:1.26-alpine AS builder

RUN apk add --no-cache git

WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /jellyflix-ingestion ./cmd/app

FROM alpine:3.20

RUN apk add --no-cache ffmpeg ca-certificates tzdata

RUN adduser -D -u 1000 ingestion
USER ingestion

COPY --from=builder /jellyflix-ingestion /usr/local/bin/jellyflix-ingestion

ENTRYPOINT ["jellyflix-ingestion"]
CMD ["--config", "/etc/jellyflix-ingestion/config.yaml"]
