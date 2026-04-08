package nativeauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
)

const tokenPrefix = "jng1_"

type Service struct {
	signingKey []byte
	ttl        time.Duration
	now        func() time.Time
}

type Claims struct {
	UserID    string `json:"uid"`
	Username  string `json:"usr"`
	ServerID  string `json:"sid"`
	SessionID string `json:"sess"`
	DeviceID  string `json:"did,omitempty"`
	Device    string `json:"dev,omitempty"`
	Client    string `json:"cli,omitempty"`
	Version   string `json:"ver,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

type ClientContext struct {
	Client   string
	Device   string
	DeviceID string
	Version  string
}

func New(signingKey string, ttl time.Duration) *Service {
	signingKey = strings.TrimSpace(signingKey)
	if signingKey == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	return &Service{
		signingKey: []byte(signingKey),
		ttl:        ttl,
		now:        time.Now,
	}
}

func (s *Service) Issue(userID, username, serverID string, client ClientContext) (string, *authstore.Principal, error) {
	if s == nil {
		return "", nil, errors.New("native auth is not configured")
	}
	if strings.TrimSpace(userID) == "" {
		return "", nil, errors.New("user id is required")
	}

	now := s.now().UTC()
	claims := Claims{
		UserID:    strings.TrimSpace(userID),
		Username:  strings.TrimSpace(username),
		ServerID:  strings.TrimSpace(serverID),
		SessionID: uuid.NewString(),
		DeviceID:  strings.TrimSpace(client.DeviceID),
		Device:    strings.TrimSpace(client.Device),
		Client:    strings.TrimSpace(client.Client),
		Version:   strings.TrimSpace(client.Version),
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(s.ttl).Unix(),
	}

	token, err := s.signClaims(claims)
	if err != nil {
		return "", nil, err
	}

	return token, &authstore.Principal{
		UserID:    claims.UserID,
		Username:  claims.Username,
		Token:     token,
		Source:    "native",
		SessionID: claims.SessionID,
		DeviceID:  claims.DeviceID,
		Device:    claims.Device,
		Client:    claims.Client,
		Version:   claims.Version,
	}, nil
}

func (s *Service) AuthenticateRequest(r *http.Request) (*authstore.Principal, error) {
	if s == nil {
		return nil, nil
	}
	return s.AuthenticateToken(r.Context(), authstore.ExtractToken(r))
}

func (s *Service) AuthenticateToken(_ context.Context, token string) (*authstore.Principal, error) {
	if s == nil {
		return nil, nil
	}
	claims, err := s.parseToken(token)
	if err != nil {
		if errors.Is(err, errNotNativeToken) {
			return nil, nil
		}
		return nil, err
	}

	return &authstore.Principal{
		UserID:    claims.UserID,
		Username:  claims.Username,
		Token:     token,
		Source:    "native",
		SessionID: claims.SessionID,
		DeviceID:  claims.DeviceID,
		Device:    claims.Device,
		Client:    claims.Client,
		Version:   claims.Version,
	}, nil
}

var (
	errNotNativeToken     = errors.New("not a native token")
	errInvalidNativeToken = errors.New("invalid native token")
)

func IsCredentialError(err error) bool {
	return errors.Is(err, errInvalidNativeToken)
}

func (s *Service) signClaims(claims Claims) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal native auth claims: %w", err)
	}

	payloadSegment := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, s.signingKey)
	_, _ = mac.Write([]byte(payloadSegment))
	signatureSegment := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return tokenPrefix + payloadSegment + "." + signatureSegment, nil
}

func (s *Service) parseToken(token string) (*Claims, error) {
	token = strings.TrimSpace(token)
	if token == "" || !strings.HasPrefix(token, tokenPrefix) {
		return nil, errNotNativeToken
	}

	unsigned := strings.TrimPrefix(token, tokenPrefix)
	payloadSegment, signatureSegment, ok := strings.Cut(unsigned, ".")
	if !ok || payloadSegment == "" || signatureSegment == "" {
		return nil, fmt.Errorf("%w: format", errInvalidNativeToken)
	}

	expected := hmac.New(sha256.New, s.signingKey)
	_, _ = expected.Write([]byte(payloadSegment))
	expectedSignature := expected.Sum(nil)
	actualSignature, err := base64.RawURLEncoding.DecodeString(signatureSegment)
	if err != nil {
		return nil, fmt.Errorf("%w: decode signature", errInvalidNativeToken)
	}
	if !hmac.Equal(actualSignature, expectedSignature) {
		return nil, fmt.Errorf("%w: signature", errInvalidNativeToken)
	}

	payload, err := base64.RawURLEncoding.DecodeString(payloadSegment)
	if err != nil {
		return nil, fmt.Errorf("%w: decode payload", errInvalidNativeToken)
	}

	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("%w: parse payload", errInvalidNativeToken)
	}

	now := s.now().UTC().Unix()
	if claims.ExpiresAt <= now {
		return nil, fmt.Errorf("%w: expired", errInvalidNativeToken)
	}
	if strings.TrimSpace(claims.UserID) == "" || strings.TrimSpace(claims.SessionID) == "" {
		return nil, fmt.Errorf("%w: missing required claims", errInvalidNativeToken)
	}

	return &claims, nil
}

func ParseClientContext(r *http.Request) ClientContext {
	if r == nil {
		return ClientContext{}
	}

	for _, header := range []string{"X-Emby-Authorization", "Authorization"} {
		if ctx, ok := parseAuthorizationHeader(r.Header.Get(header)); ok {
			return ctx
		}
	}

	return ClientContext{
		Client:   strings.TrimSpace(r.Header.Get("X-Application")),
		Device:   strings.TrimSpace(r.Header.Get("X-Device-Name")),
		DeviceID: strings.TrimSpace(r.Header.Get("X-Device-Id")),
		Version:  strings.TrimSpace(r.Header.Get("X-Application-Version")),
	}
}

func parseAuthorizationHeader(value string) (ClientContext, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return ClientContext{}, false
	}

	parts := strings.SplitN(value, " ", 2)
	if len(parts) != 2 {
		return ClientContext{}, false
	}

	scheme := strings.ToLower(strings.TrimSpace(parts[0]))
	if scheme != "mediabrowser" && scheme != "emby" {
		return ClientContext{}, false
	}

	var ctx ClientContext
	for _, rawParam := range strings.Split(parts[1], ",") {
		rawParam = strings.TrimSpace(rawParam)
		key, val, ok := strings.Cut(rawParam, "=")
		if !ok {
			continue
		}

		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.Trim(strings.TrimSpace(val), `"`)
		switch key {
		case "client":
			ctx.Client = val
		case "device":
			ctx.Device = val
		case "deviceid":
			ctx.DeviceID = val
		case "version":
			ctx.Version = val
		}
	}

	return ctx, true
}
