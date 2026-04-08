package models

type PlaybackInfoRequest struct {
	UserID                            *string        `json:"UserId"`
	MaxStreamingBitrate               *int           `json:"MaxStreamingBitrate"`
	StartTimeTicks                    *int64         `json:"StartTimeTicks"`
	AudioStreamIndex                  *int           `json:"AudioStreamIndex"`
	SubtitleStreamIndex               *int           `json:"SubtitleStreamIndex"`
	MaxAudioChannels                  *int           `json:"MaxAudioChannels"`
	MediaSourceID                     *string        `json:"MediaSourceId"`
	LiveStreamID                      *string        `json:"LiveStreamId"`
	EnableDirectPlay                  *bool          `json:"EnableDirectPlay"`
	EnableDirectStream                *bool          `json:"EnableDirectStream"`
	EnableTranscoding                 *bool          `json:"EnableTranscoding"`
	AllowVideoStreamCopy              *bool          `json:"AllowVideoStreamCopy"`
	AllowAudioStreamCopy              *bool          `json:"AllowAudioStreamCopy"`
	AutoOpenLiveStream                *bool          `json:"AutoOpenLiveStream"`
	AlwaysBurnInSubtitleWhenTranscode *bool          `json:"AlwaysBurnInSubtitleWhenTranscoding"`
	DeviceProfile                     map[string]any `json:"DeviceProfile"`
}

type PlaybackInfoResponse struct {
	MediaSources  []MediaSourceInfo `json:"MediaSources"`
	PlaySessionID string            `json:"PlaySessionId,omitempty"`
	ErrorCode     *string           `json:"ErrorCode,omitempty"`
}

type MediaSourceInfo struct {
	Protocol                   string            `json:"Protocol,omitempty"`
	ID                         string            `json:"Id"`
	Path                       string            `json:"Path,omitempty"`
	Type                       string            `json:"Type,omitempty"`
	Container                  string            `json:"Container,omitempty"`
	Size                       *int64            `json:"Size,omitempty"`
	Name                       string            `json:"Name,omitempty"`
	IsRemote                   bool              `json:"IsRemote"`
	ETag                       string            `json:"ETag,omitempty"`
	RunTimeTicks               *int64            `json:"RunTimeTicks,omitempty"`
	SupportsTranscoding        bool              `json:"SupportsTranscoding"`
	SupportsDirectStream       bool              `json:"SupportsDirectStream"`
	SupportsDirectPlay         bool              `json:"SupportsDirectPlay"`
	SupportsProbing            bool              `json:"SupportsProbing"`
	MediaStreams               []MediaStream     `json:"MediaStreams"`
	Bitrate                    *int              `json:"Bitrate,omitempty"`
	RequiredHTTPHeaders        map[string]string `json:"RequiredHttpHeaders,omitempty"`
	TranscodingURL             string            `json:"TranscodingUrl,omitempty"`
	TranscodingSubProtocol     string            `json:"TranscodingSubProtocol,omitempty"`
	TranscodingContainer       string            `json:"TranscodingContainer,omitempty"`
	DefaultAudioStreamIndex    *int              `json:"DefaultAudioStreamIndex,omitempty"`
	DefaultSubtitleStreamIndex *int              `json:"DefaultSubtitleStreamIndex,omitempty"`
	HasSegments                bool              `json:"HasSegments"`
	Formats                    []string          `json:"Formats,omitempty"`
}

type MediaStream struct {
	Codec         string   `json:"Codec,omitempty"`
	CodecTag      string   `json:"CodecTag,omitempty"`
	Language      string   `json:"Language,omitempty"`
	Title         string   `json:"Title,omitempty"`
	DisplayTitle  string   `json:"DisplayTitle,omitempty"`
	Type          string   `json:"Type"`
	Index         int      `json:"Index"`
	IsDefault     bool     `json:"IsDefault"`
	IsForced      bool     `json:"IsForced"`
	IsExternal    bool     `json:"IsExternal"`
	Width         *int     `json:"Width,omitempty"`
	Height        *int     `json:"Height,omitempty"`
	Channels      *int     `json:"Channels,omitempty"`
	ChannelLayout string   `json:"ChannelLayout,omitempty"`
	BitRate       *int     `json:"BitRate,omitempty"`
	SampleRate    *int     `json:"SampleRate,omitempty"`
	Profile       string   `json:"Profile,omitempty"`
	Level         *float64 `json:"Level,omitempty"`
	IsAVC         *bool    `json:"IsAVC,omitempty"`
	PixelFormat   string   `json:"PixelFormat,omitempty"`
	Path          string   `json:"Path,omitempty"`
}
