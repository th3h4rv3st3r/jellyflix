package nativeauth

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestIssueAndAuthenticateTokenRoundTrip(t *testing.T) {
	t.Parallel()

	service := New("0123456789abcdef0123456789abcdef", 24*time.Hour)
	service.now = func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }

	token, principal, err := service.Issue("user-1", "luis", "server-1", ClientContext{
		Client:   "Swiftfin",
		Device:   "iPhone",
		DeviceID: "device-1",
		Version:  "1.0.0",
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if principal == nil || principal.Source != "native" {
		t.Fatalf("expected native principal, got %+v", principal)
	}

	parsed, err := service.AuthenticateToken(nil, token)
	if err != nil {
		t.Fatalf("authenticate token: %v", err)
	}
	if parsed == nil || parsed.UserID != "user-1" || parsed.DeviceID != "device-1" {
		t.Fatalf("unexpected parsed principal: %+v", parsed)
	}
}

func TestAuthenticateTokenRejectsExpiredToken(t *testing.T) {
	t.Parallel()

	service := New("0123456789abcdef0123456789abcdef", time.Hour)
	service.now = func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }
	token, _, err := service.Issue("user-1", "luis", "server-1", ClientContext{})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	service.now = func() time.Time { return time.Unix(1_700_000_000+7200, 0).UTC() }
	if _, err := service.AuthenticateToken(nil, token); err == nil {
		t.Fatal("expected expired token error")
	} else if !IsCredentialError(err) {
		t.Fatalf("expected credential error, got %v", err)
	}
}

func TestAuthenticateTokenRejectsInvalidSignatureAsCredentialError(t *testing.T) {
	t.Parallel()

	issuer := New("0123456789abcdef0123456789abcdef", 24*time.Hour)
	issuer.now = func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }
	token, _, err := issuer.Issue("user-1", "luis", "server-1", ClientContext{})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	validator := New("fedcba9876543210fedcba9876543210", 24*time.Hour)
	validator.now = issuer.now
	if _, err := validator.AuthenticateToken(nil, token); err == nil {
		t.Fatal("expected invalid signature error")
	} else if !IsCredentialError(err) {
		t.Fatalf("expected credential error, got %v", err)
	}
}

func TestParseClientContextReadsMediaBrowserAuthorizationHeader(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest("POST", "/Users/AuthenticateByName", nil)
	req.Header.Set("X-Emby-Authorization", `MediaBrowser Client="Swiftfin", Device="iPhone", DeviceId="abc", Version="2.0.0"`)

	ctx := ParseClientContext(req)
	if ctx.Client != "Swiftfin" || ctx.Device != "iPhone" || ctx.DeviceID != "abc" || ctx.Version != "2.0.0" {
		t.Fatalf("unexpected client context: %+v", ctx)
	}
}
