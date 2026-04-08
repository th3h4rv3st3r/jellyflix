package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/config"
)

const authCookieName = "jellyflix_auth"

func setAuthCookie(w http.ResponseWriter, r *http.Request, cfg config.Config, token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}

	cookie := &http.Cookie{
		Name:     authCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureCookieRequest(r),
	}
	if cfg.NativeAuthTokenTTL > 0 {
		cookie.MaxAge = int(cfg.NativeAuthTokenTTL.Seconds())
		cookie.Expires = time.Now().UTC().Add(cfg.NativeAuthTokenTTL)
	}

	http.SetCookie(w, cookie)
}

func clearAuthCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureCookieRequest(r),
	})
}

func refreshAuthCookie(w http.ResponseWriter, r *http.Request, cfg config.Config, token string) {
	if w == nil || r == nil {
		return
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}

	existing, err := r.Cookie(authCookieName)
	if err == nil && strings.TrimSpace(existing.Value) == token {
		return
	}

	setAuthCookie(w, r, cfg, token)
}

func isSecureCookieRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	for _, forwarded := range r.Header.Values("Forwarded") {
		if strings.Contains(strings.ToLower(forwarded), "proto=https") {
			return true
		}
	}
	return false
}
