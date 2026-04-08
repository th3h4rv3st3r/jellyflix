# syntax=docker/dockerfile:1
# Build local apenas (sem frontend)
# Para build com frontend: docker build -f deploy/Dockerfile.media-backend .

FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY go.sum ./
RUN go mod download
COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/jellyflix-backend-go ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates ffmpeg wget
RUN adduser -D -u 1000 backend
USER backend
WORKDIR /app
COPY --from=build /out/jellyflix-backend-go /app/jellyflix-backend-go
EXPOSE 8080
ENTRYPOINT ["/app/jellyflix-backend-go"]
