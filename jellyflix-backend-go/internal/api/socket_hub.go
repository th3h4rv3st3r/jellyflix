package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

const socketWriteTimeout = 10 * time.Second

type socketHub struct {
	mu      sync.RWMutex
	clients map[*socketClient]struct{}
}

type socketClient struct {
	userID    string
	sessionID string
	conn      *websocket.Conn
	writeMu   sync.Mutex
}

type outboundSocketMessage[T any] struct {
	MessageType string `json:"MessageType"`
	Data        T      `json:"Data,omitempty"`
	MessageID   string `json:"MessageId"`
}

type userDataChangedInfo struct {
	UserID       string                `json:"UserId"`
	UserDataList []models.UserItemData `json:"UserDataList"`
}

func newSocketHub() *socketHub {
	return &socketHub{
		clients: make(map[*socketClient]struct{}, 16),
	}
}

func (h *socketHub) register(userID, sessionID string, conn *websocket.Conn) *socketClient {
	if h == nil || conn == nil {
		return nil
	}

	client := &socketClient{
		userID:    strings.TrimSpace(userID),
		sessionID: strings.TrimSpace(sessionID),
		conn:      conn,
	}

	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()
	return client
}

func (h *socketHub) unregister(client *socketClient) {
	if h == nil || client == nil {
		return
	}

	h.mu.Lock()
	delete(h.clients, client)
	h.mu.Unlock()
}

func (h *socketHub) broadcastUserDataChanged(ctx context.Context, logger *slog.Logger, userID string, entries []models.UserItemData) {
	if h == nil || len(entries) == 0 {
		return
	}

	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}

	message := newUserDataChangedMessage(userID, entries)
	payload, err := json.Marshal(message)
	if err != nil {
		if logger != nil {
			logger.Error("marshal user data changed websocket message failed", "user_id", userID, "error", err)
		}
		return
	}

	h.mu.RLock()
	clients := make([]*socketClient, 0, len(h.clients))
	for client := range h.clients {
		if strings.EqualFold(client.userID, userID) {
			clients = append(clients, client)
		}
	}
	h.mu.RUnlock()

	for _, client := range clients {
		writeCtx, cancel := context.WithTimeout(ctx, socketWriteTimeout)
		err := client.writeText(writeCtx, payload)
		cancel()
		if err != nil {
			if logger != nil {
				logger.Warn("broadcast user data changed failed", "user_id", userID, "session_id", client.sessionID, "error", err)
			}
			h.unregister(client)
		}
	}
}

func newUserDataChangedMessage(userID string, entries []models.UserItemData) outboundSocketMessage[userDataChangedInfo] {
	copied := make([]models.UserItemData, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		itemID := strings.TrimSpace(entry.ItemID)
		if itemID == "" {
			continue
		}
		if _, ok := seen[itemID]; ok {
			continue
		}
		seen[itemID] = struct{}{}
		copied = append(copied, entry)
	}

	return outboundSocketMessage[userDataChangedInfo]{
		MessageType: "UserDataChanged",
		MessageID:   uuid.NewString(),
		Data: userDataChangedInfo{
			UserID:       strings.TrimSpace(userID),
			UserDataList: copied,
		},
	}
}

func (c *socketClient) writeText(ctx context.Context, payload []byte) error {
	if c == nil || c.conn == nil {
		return nil
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.conn.Write(ctx, websocket.MessageText, payload)
}

func (c *socketClient) ping(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return nil
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.conn.Ping(ctx)
}
