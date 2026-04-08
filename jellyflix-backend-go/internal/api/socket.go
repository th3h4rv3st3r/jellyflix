package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

const socketKeepAliveInterval = 30 * time.Second

func (s *Server) handleSocket(w http.ResponseWriter, r *http.Request) {
	principal, ok := s.requireAuthorizedBrowseUser(w, r)
	if !ok {
		return
	}

	sessionID := s.ensureSession(principal)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns:  socketAllowedOrigins(s.cfg.PublishedServerURL, r.Host),
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		s.logger.Error("accept websocket failed", "path", r.URL.Path, "error", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closing")

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	client := s.sockets.register(principal.UserID, sessionID, conn)
	defer s.sockets.unregister(client)

	if sessionID != "" {
		s.sessions.Touch(sessionID, time.Now().UTC())
	}

	go s.socketKeepAlive(ctx, client, sessionID)

	for {
		messageType, reader, err := conn.Reader(ctx)
		if err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure || websocket.CloseStatus(err) == websocket.StatusGoingAway {
				return
			}
			if !errors.Is(err, context.Canceled) {
				s.logger.Warn("websocket read failed", "path", r.URL.Path, "error", err)
			}
			return
		}

		if _, err := io.Copy(io.Discard, reader); err != nil {
			s.logger.Warn("discard websocket payload failed", "path", r.URL.Path, "error", err)
			return
		}

		if sessionID != "" {
			s.sessions.Touch(sessionID, time.Now().UTC())
		}

		if messageType == websocket.MessageText || messageType == websocket.MessageBinary {
			continue
		}
	}
}

func (s *Server) socketKeepAlive(ctx context.Context, client *socketClient, sessionID string) {
	ticker := time.NewTicker(socketKeepAliveInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := client.ping(pingCtx)
			cancel()
			if err != nil {
				return
			}
			if sessionID != "" {
				s.sessions.Touch(sessionID, time.Now().UTC())
			}
		}
	}
}

func socketAllowedOrigins(publishedServerURL, requestHost string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, 3)

	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	if parsed, err := url.Parse(strings.TrimSpace(publishedServerURL)); err == nil {
		add(parsed.Hostname())
		add(parsed.Host)
	}
	add(strings.TrimSpace(requestHost))

	if len(result) == 0 {
		return nil
	}
	return result
}
