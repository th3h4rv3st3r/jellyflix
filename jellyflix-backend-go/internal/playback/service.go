package playback

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jellyflix/jellyflix-backend-go/internal/models"
)

var ErrItemNotFound = errors.New("playback item not found")

type ItemResolver interface {
	ResolvePlaybackItem(ctx context.Context, itemID string) (*ResolvedItem, error)
}

type AssetProber interface {
	Probe(ctx context.Context, path string) (*AssetInfo, error)
}

type Service struct {
	resolver ItemResolver
	prober   AssetProber
	roots    []string
}

type ResolvedItem struct {
	ItemID       string
	Name         string
	Path         string
	RunTimeTicks *int64
	Size         *int64
	SegmentsPath string
	Source       string
}

type AssetInfo struct {
	Path                       string
	Container                  string
	Size                       int64
	RunTimeTicks               int64
	Bitrate                    int
	DefaultAudioStreamIndex    *int
	DefaultSubtitleStreamIndex *int
	Streams                    []AssetStream
}

type AssetStream struct {
	Index         int
	Type          string
	Codec         string
	CodecTag      string
	Language      string
	Title         string
	IsDefault     bool
	IsForced      bool
	Width         *int
	Height        *int
	Channels      *int
	ChannelLayout string
	BitRate       *int
	SampleRate    *int
	Profile       string
	Level         *float64
	IsAVC         *bool
	PixelFormat   string
	ExternalPath  string
}

type StreamAsset struct {
	ItemID       string
	Path         string
	Name         string
	SegmentsPath string
	ContentType  string
	ETag         string
	File         *os.File
	FileInfo     os.FileInfo
	Probe        *AssetInfo
}

func New(resolver ItemResolver, prober AssetProber, allowedRoots ...string) *Service {
	roots := make([]string, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		roots = append(roots, root)
	}

	return &Service{
		resolver: resolver,
		prober:   prober,
		roots:    roots,
	}
}

func (s *Service) GetPlaybackInfo(ctx context.Context, itemID string, token string) (*models.PlaybackInfoResponse, error) {
	asset, err := s.resolveAsset(ctx, itemID)
	if err != nil {
		return nil, err
	}
	defer asset.File.Close()

	if !isUniversalDelivery(asset.Probe) {
		errorCode := "NoCompatibleStream"
		return &models.PlaybackInfoResponse{
			MediaSources: []models.MediaSourceInfo{},
			ErrorCode:    &errorCode,
		}, nil
	}

	streamURL := buildStreamURL(itemID, asset.ETag, token)
	requiredHeaders := map[string]string{}
	if strings.TrimSpace(token) != "" {
		requiredHeaders["X-Emby-Token"] = strings.TrimSpace(token)
	}
	mediaSource := models.MediaSourceInfo{
		Protocol:                   "Http",
		ID:                         itemID,
		Path:                       streamURL,
		Type:                       "Default",
		Container:                  strings.ToLower(asset.Probe.Container),
		Name:                       asset.Name,
		IsRemote:                   false,
		SupportsTranscoding:        true,
		SupportsDirectStream:       true,
		SupportsDirectPlay:         true,
		SupportsProbing:            true,
		MediaStreams:               buildMediaStreams(asset.Probe.Streams),
		RequiredHTTPHeaders:        requiredHeaders,
		TranscodingURL:             streamURL,
		TranscodingSubProtocol:     "http",
		TranscodingContainer:       strings.ToLower(asset.Probe.Container),
		HasSegments:                strings.TrimSpace(asset.SegmentsPath) != "",
		Formats:                    []string{strings.ToLower(asset.Probe.Container)},
		DefaultAudioStreamIndex:    asset.Probe.DefaultAudioStreamIndex,
		DefaultSubtitleStreamIndex: asset.Probe.DefaultSubtitleStreamIndex,
	}

	if asset.Probe.Size > 0 {
		mediaSource.Size = &asset.Probe.Size
	}
	if asset.Probe.RunTimeTicks > 0 {
		mediaSource.RunTimeTicks = &asset.Probe.RunTimeTicks
	}
	if asset.Probe.Bitrate > 0 {
		mediaSource.Bitrate = &asset.Probe.Bitrate
	}
	if asset.ETag != "" {
		mediaSource.ETag = asset.ETag
	}

	return &models.PlaybackInfoResponse{
		MediaSources:  []models.MediaSourceInfo{mediaSource},
		PlaySessionID: uuid.NewString(),
	}, nil
}

func (s *Service) OpenStream(ctx context.Context, itemID string) (*StreamAsset, error) {
	return s.resolveAsset(ctx, itemID)
}

func (s *Service) resolveAsset(ctx context.Context, itemID string) (*StreamAsset, error) {
	if s == nil || s.resolver == nil || s.prober == nil {
		return nil, fmt.Errorf("playback service is not configured")
	}

	item, err := s.resolver.ResolvePlaybackItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if item == nil || strings.TrimSpace(item.Path) == "" {
		return nil, ErrItemNotFound
	}

	safePath, err := resolveSafePlaybackPath(item.Path, s.roots)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrItemNotFound
		}
		return nil, fmt.Errorf("resolve playback asset %s: %w", item.Path, err)
	}

	file, err := os.Open(safePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrItemNotFound
		}
		return nil, fmt.Errorf("open playback asset %s: %w", safePath, err)
	}

	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("stat playback asset %s: %w", safePath, err)
	}

	probe, err := s.prober.Probe(ctx, safePath)
	if err != nil {
		file.Close()
		return nil, err
	}
	probe.Streams = append(probe.Streams, discoverExternalSubtitleStreams(safePath, probe.Streams)...)

	name := strings.TrimSpace(item.Name)
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(safePath), filepath.Ext(safePath))
	}

	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(safePath)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	etag := fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UTC().UnixNano())
	return &StreamAsset{
		ItemID:       itemID,
		Path:         safePath,
		Name:         name,
		SegmentsPath: item.SegmentsPath,
		ContentType:  contentType,
		ETag:         etag,
		File:         file,
		FileInfo:     info,
		Probe:        probe,
	}, nil
}

func buildStreamURL(itemID, etag, token string) string {
	values := url.Values{}
	values.Set("static", "true")
	values.Set("mediaSourceId", itemID)
	if strings.TrimSpace(etag) != "" {
		values.Set("Tag", strings.Trim(etag, `"`))
	}
	if strings.TrimSpace(token) != "" {
		values.Set("api_key", strings.TrimSpace(token))
	}

	return fmt.Sprintf("/Videos/%s/stream?%s", url.PathEscape(itemID), values.Encode())
}

func buildMediaStreams(streams []AssetStream) []models.MediaStream {
	if len(streams) == 0 {
		return []models.MediaStream{}
	}

	result := make([]models.MediaStream, 0, len(streams))
	for _, stream := range streams {
		if strings.EqualFold(strings.TrimSpace(stream.Type), "Unknown") {
			continue
		}
		result = append(result, models.MediaStream{
			Codec:         stream.Codec,
			CodecTag:      stream.CodecTag,
			Language:      stream.Language,
			Title:         stream.Title,
			DisplayTitle:  buildDisplayTitle(stream),
			Type:          stream.Type,
			Index:         stream.Index,
			IsDefault:     stream.IsDefault,
			IsForced:      stream.IsForced,
			IsExternal:    strings.TrimSpace(stream.ExternalPath) != "",
			Width:         stream.Width,
			Height:        stream.Height,
			Channels:      stream.Channels,
			ChannelLayout: stream.ChannelLayout,
			BitRate:       stream.BitRate,
			SampleRate:    stream.SampleRate,
			Profile:       stream.Profile,
			Level:         stream.Level,
			IsAVC:         stream.IsAVC,
			PixelFormat:   stream.PixelFormat,
			Path:          "",
		})
	}
	return result
}

func buildDisplayTitle(stream AssetStream) string {
	switch stream.Type {
	case "Video":
		parts := make([]string, 0, 3)
		if stream.Width != nil && stream.Height != nil {
			parts = append(parts, fmt.Sprintf("%dx%d", *stream.Width, *stream.Height))
		}
		if stream.Codec != "" {
			parts = append(parts, strings.ToUpper(stream.Codec))
		}
		if stream.Profile != "" {
			parts = append(parts, stream.Profile)
		}
		return strings.TrimSpace(strings.Join(parts, " - "))
	case "Audio":
		parts := make([]string, 0, 4)
		primary := streamPrimaryLabel(stream)
		if primary == "" {
			if stream.IsDefault {
				primary = "Faixa principal"
			} else {
				primary = fmt.Sprintf("Faixa %d", stream.Index+1)
			}
		}
		parts = append(parts, primary)
		if stream.ChannelLayout != "" {
			parts = append(parts, stream.ChannelLayout)
		} else if stream.Channels != nil {
			parts = append(parts, fmt.Sprintf("%d ch", *stream.Channels))
		}
		return strings.TrimSpace(strings.Join(parts, " - "))
	case "Subtitle":
		if strings.TrimSpace(stream.ExternalPath) != "" {
			return formatExternalSubtitleLabel(stream.Language, stream.Title, stream.IsForced)
		}
		parts := make([]string, 0, 3)
		if primary := streamPrimaryLabel(stream); primary != "" {
			parts = append(parts, primary)
		}
		if stream.Codec != "" {
			parts = append(parts, strings.ToUpper(stream.Codec))
		}
		if stream.IsForced {
			parts = append(parts, "Forced")
		}
		return strings.TrimSpace(strings.Join(parts, " - "))
	default:
		return stream.Title
	}
}

func streamPrimaryLabel(stream AssetStream) string {
	if title := strings.TrimSpace(stream.Title); title != "" {
		return title
	}
	return strings.TrimSpace(stream.Language)
}

func isUniversalDelivery(info *AssetInfo) bool {
	if info == nil {
		return false
	}

	container := strings.ToLower(strings.TrimSpace(info.Container))
	if container != "mp4" {
		return false
	}

	var videoCodec string
	var audioCodec string
	for _, stream := range info.Streams {
		switch stream.Type {
		case "Video":
			if videoCodec == "" {
				videoCodec = strings.ToLower(strings.TrimSpace(stream.Codec))
			}
		case "Audio":
			if audioCodec == "" {
				audioCodec = strings.ToLower(strings.TrimSpace(stream.Codec))
			}
		}
	}

	if videoCodec != "h264" {
		return false
	}
	if audioCodec != "" && audioCodec != "aac" {
		return false
	}
	return true
}
