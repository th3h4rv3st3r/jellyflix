package models

import "time"

type AuthenticateByNameRequest struct {
	Username string `json:"Username"`
	Pw       string `json:"Pw"`
}

type AuthenticationResult struct {
	User        User        `json:"User"`
	SessionInfo SessionInfo `json:"SessionInfo"`
	AccessToken string      `json:"AccessToken"`
	ServerID    string      `json:"ServerId"`
}

type SessionInfo struct {
	ID                    string                 `json:"Id"`
	UserID                string                 `json:"UserId"`
	UserName              string                 `json:"UserName"`
	Client                string                 `json:"Client,omitempty"`
	LastActivityDate      time.Time              `json:"LastActivityDate"`
	LastPlaybackCheckIn   time.Time              `json:"LastPlaybackCheckIn"`
	DeviceName            string                 `json:"DeviceName,omitempty"`
	DeviceType            string                 `json:"DeviceType,omitempty"`
	DeviceID              string                 `json:"DeviceId,omitempty"`
	ApplicationVersion    string                 `json:"ApplicationVersion,omitempty"`
	IsActive              bool                   `json:"IsActive"`
	SupportsMediaControl  bool                   `json:"SupportsMediaControl"`
	SupportsRemoteControl bool                   `json:"SupportsRemoteControl"`
	ServerID              string                 `json:"ServerId,omitempty"`
	UserPrimaryImageTag   *string                `json:"UserPrimaryImageTag,omitempty"`
	Capabilities          *ClientCapabilitiesDTO `json:"Capabilities,omitempty"`
}

type ClientCapabilitiesDTO struct {
	PlayableMediaTypes           []string       `json:"PlayableMediaTypes,omitempty"`
	SupportedCommands            []string       `json:"SupportedCommands,omitempty"`
	SupportsMediaControl         bool           `json:"SupportsMediaControl"`
	SupportsPersistentIdentifier bool           `json:"SupportsPersistentIdentifier"`
	DeviceProfile                map[string]any `json:"DeviceProfile,omitempty"`
	AppStoreURL                  string         `json:"AppStoreUrl,omitempty"`
	IconURL                      string         `json:"IconUrl,omitempty"`
}

type EndPointInfo struct {
	IsLocal     bool `json:"IsLocal"`
	IsInNetwork bool `json:"IsInNetwork"`
}
