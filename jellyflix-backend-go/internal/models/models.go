package models

import "time"

type SystemInfoResponse struct {
	ID                     string `json:"Id"`
	ServerName             string `json:"ServerName"`
	Version                string `json:"Version"`
	ProductName            string `json:"ProductName"`
	OperatingSystem        string `json:"OperatingSystem"`
	LocalAddress           string `json:"LocalAddress,omitempty"`
	WanAddress             string `json:"WanAddress,omitempty"`
	StartupWizardCompleted bool   `json:"StartupWizardCompleted"`
}

type BrandingConfiguration struct {
	LoginDisclaimer     *string `json:"LoginDisclaimer"`
	CustomCss           *string `json:"CustomCss"`
	SplashscreenEnabled bool    `json:"SplashscreenEnabled"`
}

type SegmentInfo struct {
	ID         string `json:"Id"`
	ItemID     string `json:"ItemId"`
	Type       string `json:"Type"`
	StartTicks int64  `json:"StartTicks"`
	EndTicks   int64  `json:"EndTicks"`
}

type QueryResult[T any] struct {
	Items            []T `json:"Items"`
	TotalRecordCount int `json:"TotalRecordCount"`
}

type NameIDPair struct {
	Name string `json:"Name"`
	ID   string `json:"Id"`
}

type BaseItemPerson struct {
	Name                    string            `json:"Name"`
	ID                      string            `json:"Id"`
	Role                    string            `json:"Role,omitempty"`
	Type                    string            `json:"Type"`
	ServerID                *string           `json:"ServerId,omitempty"`
	PrimaryImageTag         *string           `json:"PrimaryImageTag,omitempty"`
	PrimaryImageAspectRatio *float64          `json:"PrimaryImageAspectRatio,omitempty"`
	ImageTags               map[string]string `json:"ImageTags,omitempty"`
	PrimaryImagePath        string            `json:"-"`
}

type QueryFiltersLegacy struct {
	Genres          []string `json:"Genres"`
	Tags            []string `json:"Tags"`
	OfficialRatings []string `json:"OfficialRatings"`
	Years           []int    `json:"Years"`
}

type QueryFilters struct {
	Genres []NameIDPair `json:"Genres"`
	Tags   []string     `json:"Tags"`
}

type AccessSchedule struct {
	ID        *int     `json:"Id,omitempty"`
	UserID    *string  `json:"UserId,omitempty"`
	DayOfWeek *string  `json:"DayOfWeek,omitempty"`
	StartHour *float64 `json:"StartHour,omitempty"`
	EndHour   *float64 `json:"EndHour,omitempty"`
}

type UserConfiguration struct {
	AudioLanguagePreference    *string  `json:"AudioLanguagePreference,omitempty"`
	CastReceiverID             *string  `json:"CastReceiverId,omitempty"`
	DisplayCollectionsView     bool     `json:"DisplayCollectionsView"`
	DisplayMissingEpisodes     bool     `json:"DisplayMissingEpisodes"`
	EnableLocalPassword        bool     `json:"EnableLocalPassword"`
	EnableNextEpisodeAutoPlay  bool     `json:"EnableNextEpisodeAutoPlay"`
	GroupedFolders             []string `json:"GroupedFolders"`
	HidePlayedInLatest         bool     `json:"HidePlayedInLatest"`
	LatestItemsExcludes        []string `json:"LatestItemsExcludes"`
	MyMediaExcludes            []string `json:"MyMediaExcludes"`
	OrderedViews               []string `json:"OrderedViews"`
	PlayDefaultAudioTrack      bool     `json:"PlayDefaultAudioTrack"`
	RememberAudioSelections    bool     `json:"RememberAudioSelections"`
	RememberSubtitleSelections bool     `json:"RememberSubtitleSelections"`
	SubtitleLanguagePreference *string  `json:"SubtitleLanguagePreference,omitempty"`
	SubtitleMode               *string  `json:"SubtitleMode,omitempty"`
}

type UserPolicy struct {
	AccessSchedules                  []AccessSchedule `json:"AccessSchedules,omitempty"`
	AllowedTags                      []string         `json:"AllowedTags,omitempty"`
	AuthenticationProviderID         string           `json:"AuthenticationProviderId"`
	BlockUnratedItems                []string         `json:"BlockUnratedItems,omitempty"`
	BlockedChannels                  []string         `json:"BlockedChannels,omitempty"`
	BlockedMediaFolders              []string         `json:"BlockedMediaFolders,omitempty"`
	BlockedTags                      []string         `json:"BlockedTags,omitempty"`
	EnableAllChannels                bool             `json:"EnableAllChannels"`
	EnableAllDevices                 bool             `json:"EnableAllDevices"`
	EnableAllFolders                 bool             `json:"EnableAllFolders"`
	EnableAudioPlaybackTranscoding   bool             `json:"EnableAudioPlaybackTranscoding"`
	EnableCollectionManagement       bool             `json:"EnableCollectionManagement"`
	EnableContentDeletion            bool             `json:"EnableContentDeletion"`
	EnableContentDeletionFromFolders []string         `json:"EnableContentDeletionFromFolders,omitempty"`
	EnableContentDownloading         bool             `json:"EnableContentDownloading"`
	EnableLiveTvAccess               bool             `json:"EnableLiveTvAccess"`
	EnableLiveTvManagement           bool             `json:"EnableLiveTvManagement"`
	EnableLyricManagement            bool             `json:"EnableLyricManagement"`
	EnableMediaConversion            bool             `json:"EnableMediaConversion"`
	EnableMediaPlayback              bool             `json:"EnableMediaPlayback"`
	EnablePlaybackRemuxing           bool             `json:"EnablePlaybackRemuxing"`
	EnablePublicSharing              bool             `json:"EnablePublicSharing"`
	EnableRemoteAccess               bool             `json:"EnableRemoteAccess"`
	EnableRemoteControlOfOtherUsers  bool             `json:"EnableRemoteControlOfOtherUsers"`
	EnableSharedDeviceControl        bool             `json:"EnableSharedDeviceControl"`
	EnableSubtitleManagement         bool             `json:"EnableSubtitleManagement"`
	EnableSyncTranscoding            bool             `json:"EnableSyncTranscoding"`
	EnableUserPreferenceAccess       bool             `json:"EnableUserPreferenceAccess"`
	EnableVideoPlaybackTranscoding   bool             `json:"EnableVideoPlaybackTranscoding"`
	EnabledChannels                  []string         `json:"EnabledChannels,omitempty"`
	EnabledDevices                   []string         `json:"EnabledDevices,omitempty"`
	EnabledFolders                   []string         `json:"EnabledFolders,omitempty"`
	ForceRemoteSourceTranscoding     bool             `json:"ForceRemoteSourceTranscoding"`
	InvalidLoginAttemptCount         int              `json:"InvalidLoginAttemptCount"`
	IsAdministrator                  bool             `json:"IsAdministrator"`
	IsDisabled                       bool             `json:"IsDisabled"`
	IsHidden                         bool             `json:"IsHidden"`
	LoginAttemptsBeforeLockout       *int             `json:"LoginAttemptsBeforeLockout,omitempty"`
	MaxActiveSessions                int              `json:"MaxActiveSessions"`
	MaxParentalRating                *int             `json:"MaxParentalRating,omitempty"`
	MaxParentalSubRating             *int             `json:"MaxParentalSubRating,omitempty"`
	PasswordResetProviderID          string           `json:"PasswordResetProviderId"`
	RemoteClientBitrateLimit         *int             `json:"RemoteClientBitrateLimit,omitempty"`
	SyncPlayAccess                   *string          `json:"SyncPlayAccess,omitempty"`
}

type User struct {
	Name                      string            `json:"Name"`
	ServerID                  string            `json:"ServerId"`
	ServerName                string            `json:"ServerName"`
	ID                        string            `json:"Id"`
	PrimaryImageTag           *string           `json:"PrimaryImageTag"`
	HasPassword               *bool             `json:"HasPassword"`
	HasConfiguredPassword     *bool             `json:"HasConfiguredPassword"`
	HasConfiguredEasyPassword *bool             `json:"HasConfiguredEasyPassword"`
	EnableAutoLogin           *bool             `json:"EnableAutoLogin"`
	LastLoginDate             *time.Time        `json:"LastLoginDate"`
	LastActivityDate          *time.Time        `json:"LastActivityDate"`
	Configuration             UserConfiguration `json:"Configuration"`
	Policy                    UserPolicy        `json:"Policy"`
	PrimaryImageAspectRatio   *float64          `json:"PrimaryImageAspectRatio"`
}

type UserItemData struct {
	Rating                *float64   `json:"Rating"`
	PlayedPercentage      *float64   `json:"PlayedPercentage"`
	UnplayedItemCount     *int       `json:"UnplayedItemCount"`
	PlaybackPositionTicks int64      `json:"PlaybackPositionTicks"`
	PlayCount             int        `json:"PlayCount"`
	IsFavorite            bool       `json:"IsFavorite"`
	Likes                 *bool      `json:"Likes"`
	LastPlayedDate        *time.Time `json:"LastPlayedDate"`
	Played                bool       `json:"Played"`
	Key                   string     `json:"Key"`
	ItemID                string     `json:"ItemId"`
}

type BaseItem struct {
	ID                      string            `json:"Id"`
	Name                    *string           `json:"Name"`
	OriginalTitle           *string           `json:"OriginalTitle"`
	ServerID                *string           `json:"ServerId"`
	Type                    *string           `json:"Type"`
	MediaType               *string           `json:"MediaType"`
	Etag                    *string           `json:"Etag,omitempty"`
	Container               *string           `json:"Container,omitempty"`
	CollectionType          *string           `json:"CollectionType"`
	IsFolder                bool              `json:"IsFolder"`
	Path                    *string           `json:"Path"`
	SortName                *string           `json:"SortName"`
	ParentID                *string           `json:"ParentId"`
	ChildCount              *int              `json:"ChildCount"`
	RecursiveItemCount      *int              `json:"RecursiveItemCount"`
	PrimaryImageItemID      *string           `json:"PrimaryImageItemId"`
	BackdropItemID          *string           `json:"BackdropItemId"`
	ParentBackdropItemID    *string           `json:"ParentBackdropItemId"`
	ParentThumbItemID       *string           `json:"ParentThumbItemId"`
	ParentLogoItemID        *string           `json:"ParentLogoItemId"`
	PrimaryImageTag         *string           `json:"PrimaryImageTag"`
	BackdropImageTags       []string          `json:"BackdropImageTags"`
	ParentBackdropImageTags []string          `json:"ParentBackdropImageTags"`
	ImageTags               map[string]string `json:"ImageTags"`
	PrimaryImageAspectRatio *float64          `json:"PrimaryImageAspectRatio"`
	DisplayPreferencesID    *string           `json:"DisplayPreferencesId"`
	Overview                *string           `json:"Overview"`
	Genres                  []string          `json:"Genres"`
	GenreItems              []NameIDPair      `json:"GenreItems"`
	Studios                 []NameIDPair      `json:"Studios"`
	Tags                    []string          `json:"Tags"`
	People                  []BaseItemPerson  `json:"People"`
	OfficialRating          *string           `json:"OfficialRating"`
	CommunityRating         *float32          `json:"CommunityRating"`
	RunTimeTicks            *int64            `json:"RunTimeTicks"`
	MediaSourceCount        *int              `json:"MediaSourceCount,omitempty"`
	MediaSources            []MediaSourceInfo `json:"MediaSources,omitempty"`
	MediaStreams            []MediaStream     `json:"MediaStreams,omitempty"`
	ProductionYear          *int              `json:"ProductionYear"`
	DateCreated             *time.Time        `json:"DateCreated"`
	PremiereDate            *time.Time        `json:"PremiereDate"`
	IndexNumber             *int              `json:"IndexNumber"`
	ParentIndexNumber       *int              `json:"ParentIndexNumber"`
	SeriesID                *string           `json:"SeriesId"`
	SeasonID                *string           `json:"SeasonId"`
	SeriesName              *string           `json:"SeriesName"`
	SeasonName              *string           `json:"SeasonName"`
	UserData                *UserItemData     `json:"UserData"`
	ProviderIds             map[string]string `json:"ProviderIds"`
	PresentationUniqueKey   *string           `json:"PresentationUniqueKey"`
	LocationType            *string           `json:"LocationType"`
	CanDelete               bool              `json:"CanDelete"`
	CanDownload             bool              `json:"CanDownload"`
	Status                  *string           `json:"Status"`
	Taglines                []string          `json:"Taglines"`
	ExternalUrls            []ExternalURL     `json:"ExternalUrls"`
	Width                   *int              `json:"Width,omitempty"`
	Height                  *int              `json:"Height,omitempty"`
	PartCount               *int              `json:"PartCount,omitempty"`
	VideoType               *string           `json:"VideoType,omitempty"`
	AirDays                 []string          `json:"AirDays,omitempty"`
	AirTime                 *string           `json:"AirTime,omitempty"`
	LockData                *bool             `json:"LockData,omitempty"`
	LockedFields            []string          `json:"LockedFields,omitempty"`
}

// ExternalURL represents a link to an external metadata provider.
type ExternalURL struct {
	Name string `json:"Name"`
	URL  string `json:"Url"`
}
