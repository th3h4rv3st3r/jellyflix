package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/legacyauth"
	"github.com/jellyflix/jellyflix-backend-go/internal/nativeauth"
)

func TestWithRequestIDPreservesIncomingHeader(t *testing.T) {
	t.Parallel()

	server := &Server{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := server.withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, want := requestIDFromContext(r.Context()), "req-123"; got != want {
			t.Fatalf("request id in context = %q, want %q", got, want)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.Header.Set("X-Request-ID", "req-123")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if got, want := recorder.Header().Get("X-Request-ID"), "req-123"; got != want {
		t.Fatalf("response X-Request-ID = %q, want %q", got, want)
	}
}

func TestWithRequestIDGeneratesHeaderWhenMissing(t *testing.T) {
	t.Parallel()

	server := &Server{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handler := server.withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requestIDFromContext(r.Context()) == "" {
			t.Fatal("expected generated request id in context")
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))

	if recorder.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected generated X-Request-ID header")
	}
}

func TestAuthenticateRequestFallsBackToLegacyTokenAfterInvalidNativeCookie(t *testing.T) {
	t.Parallel()

	authStore := openTestIngestionAuthStore(t, filepath.Join(t.TempDir(), "legacy-auth.db"))
	t.Cleanup(func() {
		_ = authStore.Close()
	})
	issuer := nativeauth.New("0123456789abcdef0123456789abcdef", 24*time.Hour)
	issuerToken, _, err := issuer.Issue("user-1", "luis", "server-1", nativeauth.ClientContext{})
	if err != nil {
		t.Fatalf("issue native token: %v", err)
	}

	server := &Server{
		cfg:    config.Config{ServerName: "Jellyflix"},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		auth:   authStore,
		native: nativeauth.New("fedcba9876543210fedcba9876543210", 24*time.Hour),
	}

	request := httptest.NewRequest(http.MethodGet, "/Users/Me", nil)
	request.Header.Set("X-Emby-Token", "admin-device-token")
	request.AddCookie(&http.Cookie{
		Name:  "jellyflix_auth",
		Value: issuerToken,
	})

	principal, err := server.authenticateRequest(request)
	if err != nil {
		t.Fatalf("authenticate request: %v", err)
	}
	if principal == nil {
		t.Fatal("expected authenticated principal")
	}
	if principal.Source != "device" || principal.UserID != "user-admin" {
		t.Fatalf("unexpected principal: %+v", principal)
	}
}

func TestRequireAuthorizedBrowseUserReturnsUnauthorizedForInvalidNativeToken(t *testing.T) {
	t.Parallel()

	issuer := nativeauth.New("0123456789abcdef0123456789abcdef", 24*time.Hour)
	token, _, err := issuer.Issue("user-1", "luis", "server-1", nativeauth.ClientContext{})
	if err != nil {
		t.Fatalf("issue native token: %v", err)
	}

	server := &Server{
		cfg:      config.Config{ServerName: "Jellyflix"},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		native:   nativeauth.New("fedcba9876543210fedcba9876543210", 24*time.Hour),
		auth:     (*legacyauth.Store)(nil),
		sessions: nil,
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/Users/Me", nil)
	request.AddCookie(&http.Cookie{
		Name:  "jellyflix_auth",
		Value: token,
	})

	_, ok := server.requireAuthorizedBrowseUser(recorder, request)
	if ok {
		t.Fatal("expected unauthorized request to be rejected")
	}
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}
