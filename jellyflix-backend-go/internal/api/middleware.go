package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/nativeauth"
)

type requestIDContextKey struct{}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return s.withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		recorder := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)

		attrs := []any{
			"request_id", requestIDFromContext(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", recorder.status,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"remote_addr", r.RemoteAddr,
		}
		if rawQuery := strings.TrimSpace(r.URL.RawQuery); rawQuery != "" {
			attrs = append(attrs, "raw_query", rawQuery)
		}
		s.logger.Info("request", attrs...)
	}))
}

func (s *Server) withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := firstNonEmpty(
			r.Header.Get("X-Request-ID"),
			r.Header.Get("X-Request-Id"),
			newRequestID(),
		)

		w.Header().Set("X-Request-ID", requestID)
		ctx := context.WithValue(r.Context(), requestIDContextKey{}, requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(requestIDContextKey{}).(string)
	return strings.TrimSpace(value)
}

func newRequestID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UTC().UnixNano())
	}
	return hex.EncodeToString(buf)
}

type statusResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statusResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (w *statusResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	if readerFrom, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return readerFrom.ReadFrom(r)
	}
	return io.Copy(w.ResponseWriter, r)
}

func writeUnauthorized(w http.ResponseWriter, cfg config.Config) {
	realm := strings.TrimSpace(cfg.ServerName)
	if realm == "" {
		realm = "Jellyfin"
	}

	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`MediaBrowser realm="%s"`, realm))
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func writeForbidden(w http.ResponseWriter) {
	http.Error(w, "forbidden", http.StatusForbidden)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(payload)
}

func (s *Server) authenticateRequest(r *http.Request) (*authstore.Principal, error) {
	tokens := authstore.ExtractTokens(r)
	if len(tokens) == 0 {
		return nil, nil
	}

	if s.native != nil {
		for _, token := range tokens {
			principal, err := s.native.AuthenticateToken(r.Context(), token)
			if err != nil {
				if nativeauth.IsCredentialError(err) {
					continue
				}
				return nil, err
			}
			if principal != nil {
				return principal, nil
			}
		}
	}

	if s.auth == nil {
		return nil, nil
	}

	for _, token := range tokens {
		principal, err := s.auth.AuthenticateToken(r.Context(), token)
		if err != nil {
			return nil, err
		}
		if principal != nil {
			return principal, nil
		}
	}

	return nil, nil
}
