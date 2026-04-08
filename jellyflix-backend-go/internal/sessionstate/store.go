package sessionstate

import (
	"strings"
	"sync"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

type Session struct {
	ID                    string
	UserID                string
	UserName              string
	Client                string
	DeviceName            string
	DeviceID              string
	ApplicationVersion    string
	LastActivityDate      time.Time
	LastPlaybackCheckIn   time.Time
	IsActive              bool
	SupportsMediaControl  bool
	SupportsRemoteControl bool
	ServerID              string
	Capabilities          *models.ClientCapabilitiesDTO
	PlaySessionID         string
	NowPlayingItemID      string
	PlaybackPositionTicks int64
	IsPaused              bool
}

type Store struct {
	mu       sync.RWMutex
	sessions map[string]Session
}

func New() *Store {
	return &Store{
		sessions: make(map[string]Session, 32),
	}
}

func (s *Store) Upsert(session Session) {
	if s == nil || strings.TrimSpace(session.ID) == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session.ID] = session
}

func (s *Store) Get(sessionID string) (Session, bool) {
	if s == nil {
		return Session{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.sessions[strings.TrimSpace(sessionID)]
	return session, ok
}

func (s *Store) Touch(sessionID string, timestamp time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return
	}
	session.LastActivityDate = timestamp.UTC()
	s.sessions[sessionID] = session
}

func (s *Store) UpdateCapabilities(sessionID string, capabilities *models.ClientCapabilitiesDTO, timestamp time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return
	}

	session.Capabilities = capabilities
	session.LastActivityDate = timestamp.UTC()
	session.SupportsMediaControl = capabilities != nil && capabilities.SupportsMediaControl
	session.SupportsRemoteControl = session.SupportsMediaControl
	s.sessions[sessionID] = session
}

func (s *Store) UpdatePlayback(sessionID, playSessionID, itemID string, positionTicks int64, isPaused bool, timestamp time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return
	}

	session.PlaySessionID = strings.TrimSpace(playSessionID)
	session.NowPlayingItemID = strings.TrimSpace(itemID)
	session.PlaybackPositionTicks = positionTicks
	session.IsPaused = isPaused
	session.LastActivityDate = timestamp.UTC()
	session.LastPlaybackCheckIn = timestamp.UTC()
	s.sessions[sessionID] = session
}

func (s *Store) ClearPlayback(sessionID string, timestamp time.Time) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[strings.TrimSpace(sessionID)]
	if !ok {
		return
	}

	session.PlaySessionID = ""
	session.NowPlayingItemID = ""
	session.PlaybackPositionTicks = 0
	session.IsPaused = false
	session.LastActivityDate = timestamp.UTC()
	session.LastPlaybackCheckIn = timestamp.UTC()
	s.sessions[sessionID] = session
}

func (s *Store) ActiveItemIDsForUser(userID string) []string {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]string, 0, 4)
	for _, session := range s.sessions {
		if session.UserID != strings.TrimSpace(userID) || session.NowPlayingItemID == "" {
			continue
		}
		result = append(result, session.NowPlayingItemID)
	}
	return result
}

func (s *Store) List() []Session {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		result = append(result, session)
	}
	return result
}

func (s *Store) Remove(sessionID string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, strings.TrimSpace(sessionID))
}

func (s *Store) PruneInactive(cutoff time.Time) int {
	if s == nil || cutoff.IsZero() {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	removed := 0
	for sessionID, session := range s.sessions {
		lastSeen := session.LastActivityDate
		if session.LastPlaybackCheckIn.After(lastSeen) {
			lastSeen = session.LastPlaybackCheckIn
		}
		if lastSeen.IsZero() || !lastSeen.Before(cutoff) {
			continue
		}
		delete(s.sessions, sessionID)
		removed++
	}

	return removed
}
