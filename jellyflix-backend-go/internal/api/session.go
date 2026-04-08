package api

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jellyflix/jellyflix-backend-go/internal/authstore"
	"github.com/jellyflix/jellyflix-backend-go/internal/sessionstate"
)

func (s *Server) ensureSession(principal *authstore.Principal) string {
	if s == nil || s.sessions == nil || principal == nil {
		return ""
	}

	sessionID := strings.TrimSpace(principal.SessionID)
	if sessionID == "" {
		sessionID = synthesizeSessionID(principal)
		if sessionID == "" {
			return ""
		}
		principal.SessionID = sessionID
	}

	now := time.Now().UTC()
	session, ok := s.sessions.Get(sessionID)
	if !ok {
		s.sessions.Upsert(sessionstate.Session{
			ID:                    sessionID,
			UserID:                strings.TrimSpace(principal.UserID),
			UserName:              strings.TrimSpace(principal.Username),
			Client:                strings.TrimSpace(principal.Client),
			DeviceName:            strings.TrimSpace(principal.Device),
			DeviceID:              strings.TrimSpace(principal.DeviceID),
			ApplicationVersion:    strings.TrimSpace(principal.Version),
			LastActivityDate:      now,
			LastPlaybackCheckIn:   now,
			IsActive:              true,
			SupportsMediaControl:  false,
			SupportsRemoteControl: false,
			ServerID:              s.cfg.ServerID,
		})
		return sessionID
	}

	session.UserID = firstNonEmpty(session.UserID, principal.UserID)
	session.UserName = firstNonEmpty(session.UserName, principal.Username)
	session.Client = firstNonEmpty(session.Client, principal.Client)
	session.DeviceName = firstNonEmpty(session.DeviceName, principal.Device)
	session.DeviceID = firstNonEmpty(session.DeviceID, principal.DeviceID)
	session.ApplicationVersion = firstNonEmpty(session.ApplicationVersion, principal.Version)
	session.ServerID = firstNonEmpty(session.ServerID, s.cfg.ServerID)
	session.IsActive = true
	if session.LastActivityDate.IsZero() {
		session.LastActivityDate = now
	}
	if session.LastPlaybackCheckIn.IsZero() {
		session.LastPlaybackCheckIn = now
	}
	s.sessions.Upsert(session)
	return sessionID
}

func synthesizeSessionID(principal *authstore.Principal) string {
	if principal == nil {
		return ""
	}

	if deviceID := strings.TrimSpace(principal.DeviceID); deviceID != "" {
		return uuid.NewSHA1(uuid.NameSpaceOID, []byte("legacy-session:device:"+deviceID)).String()
	}
	if token := strings.TrimSpace(principal.Token); token != "" {
		return uuid.NewSHA1(uuid.NameSpaceOID, []byte("legacy-session:token:"+token)).String()
	}
	if userID := strings.TrimSpace(principal.UserID); userID != "" {
		return uuid.NewSHA1(uuid.NameSpaceOID, []byte("legacy-session:user:"+userID+":"+strings.TrimSpace(principal.Username))).String()
	}
	return ""
}
