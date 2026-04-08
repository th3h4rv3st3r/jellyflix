package models

import "time"

type DisplayPreferences struct {
	ID                 string            `json:"Id"`
	ViewType           string            `json:"ViewType,omitempty"`
	SortBy             string            `json:"SortBy,omitempty"`
	IndexBy            string            `json:"IndexBy,omitempty"`
	RememberIndexing   bool              `json:"RememberIndexing"`
	PrimaryImageHeight int               `json:"PrimaryImageHeight"`
	PrimaryImageWidth  int               `json:"PrimaryImageWidth"`
	CustomPrefs        map[string]string `json:"CustomPrefs"`
	ScrollDirection    int               `json:"ScrollDirection"`
	ShowBackdrop       bool              `json:"ShowBackdrop"`
	RememberSorting    bool              `json:"RememberSorting"`
	SortOrder          int               `json:"SortOrder"`
	ShowSidebar        bool              `json:"ShowSidebar"`
	Client             string            `json:"Client,omitempty"`
}

type PlaybackStartInfo struct {
	CanSeek             bool   `json:"CanSeek"`
	ItemID              string `json:"ItemId"`
	SessionID           string `json:"SessionId,omitempty"`
	MediaSourceID       string `json:"MediaSourceId,omitempty"`
	AudioStreamIndex    *int   `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"SubtitleStreamIndex,omitempty"`
	IsPaused            bool   `json:"IsPaused"`
	IsMuted             bool   `json:"IsMuted"`
	PositionTicks       *int64 `json:"PositionTicks,omitempty"`
	PlayMethod          string `json:"PlayMethod,omitempty"`
	LiveStreamID        string `json:"LiveStreamId,omitempty"`
	PlaySessionID       string `json:"PlaySessionId,omitempty"`
}

type PlaybackProgressInfo struct {
	CanSeek             bool   `json:"CanSeek"`
	ItemID              string `json:"ItemId"`
	SessionID           string `json:"SessionId,omitempty"`
	MediaSourceID       string `json:"MediaSourceId,omitempty"`
	AudioStreamIndex    *int   `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"SubtitleStreamIndex,omitempty"`
	IsPaused            bool   `json:"IsPaused"`
	IsMuted             bool   `json:"IsMuted"`
	PositionTicks       *int64 `json:"PositionTicks,omitempty"`
	PlaybackStartTicks  *int64 `json:"PlaybackStartTimeTicks,omitempty"`
	VolumeLevel         *int   `json:"VolumeLevel,omitempty"`
	PlayMethod          string `json:"PlayMethod,omitempty"`
	LiveStreamID        string `json:"LiveStreamId,omitempty"`
	PlaySessionID       string `json:"PlaySessionId,omitempty"`
}

type PlaybackStopInfo struct {
	ItemID        string `json:"ItemId"`
	SessionID     string `json:"SessionId,omitempty"`
	MediaSourceID string `json:"MediaSourceId,omitempty"`
	PositionTicks *int64 `json:"PositionTicks,omitempty"`
	LiveStreamID  string `json:"LiveStreamId,omitempty"`
	PlaySessionID string `json:"PlaySessionId,omitempty"`
	Failed        bool   `json:"Failed"`
}

type SessionQueryResult struct {
	Items []SessionInfo `json:"Items"`
}

type PlaybackUserDataUpdate struct {
	ItemID              string
	UserID              string
	LastPlayedDate      time.Time
	PlaybackPosition    int64
	RuntimeTicks        int64
	AudioStreamIndex    *int
	SubtitleStreamIndex *int
	Completed           bool
	IncrementPlayCount  bool
}
