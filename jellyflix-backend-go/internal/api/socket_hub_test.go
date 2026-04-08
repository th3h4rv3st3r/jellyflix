package api

import (
	"testing"
	"time"

	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

func TestNewUserDataChangedMessageDeduplicatesEntries(t *testing.T) {
	t.Parallel()

	message := newUserDataChangedMessage("user-1", []models.UserItemData{
		{ItemID: "item-1", Played: true, PlayCount: 1},
		{ItemID: "item-1", Played: false, PlayCount: 0},
		{ItemID: "item-2", Played: false, PlayCount: 0},
	})

	if message.MessageType != "UserDataChanged" {
		t.Fatalf("MessageType = %q, want UserDataChanged", message.MessageType)
	}
	if message.MessageID == "" {
		t.Fatal("MessageID should not be empty")
	}
	if message.Data.UserID != "user-1" {
		t.Fatalf("UserID = %q, want user-1", message.Data.UserID)
	}
	if len(message.Data.UserDataList) != 2 {
		t.Fatalf("UserDataList length = %d, want 2", len(message.Data.UserDataList))
	}
	if message.Data.UserDataList[0].ItemID != "item-1" {
		t.Fatalf("first ItemID = %q, want item-1", message.Data.UserDataList[0].ItemID)
	}
	if message.Data.UserDataList[1].ItemID != "item-2" {
		t.Fatalf("second ItemID = %q, want item-2", message.Data.UserDataList[1].ItemID)
	}
}

func TestFallbackUserItemDataDefaultsToPlayedState(t *testing.T) {
	t.Parallel()

	changedAt := time.Date(2026, 4, 4, 10, 30, 0, 0, time.UTC)
	data := fallbackUserItemData("{ABC-123}", true, changedAt)

	if data.ItemID != "{ABC-123}" {
		t.Fatalf("ItemID = %q", data.ItemID)
	}
	if !data.Played {
		t.Fatal("Played should be true")
	}
	if data.PlayCount != 1 {
		t.Fatalf("PlayCount = %d, want 1", data.PlayCount)
	}
	if data.Key != "abc123" {
		t.Fatalf("Key = %q, want abc123", data.Key)
	}
	if data.LastPlayedDate == nil {
		t.Fatal("LastPlayedDate should not be nil")
	}
	if !data.LastPlayedDate.Equal(changedAt) {
		t.Fatalf("LastPlayedDate = %v, want %v", data.LastPlayedDate, changedAt)
	}
}
