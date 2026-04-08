package playback

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeResolver struct {
	item *ResolvedItem
	err  error
}

func (r fakeResolver) ResolvePlaybackItem(context.Context, string) (*ResolvedItem, error) {
	return r.item, r.err
}

type fakeProber struct {
	info *AssetInfo
	err  error
}

func (p fakeProber) Probe(context.Context, string) (*AssetInfo, error) {
	return p.info, p.err
}

func TestGetPlaybackInfoReturnsUniversalMediaSource(t *testing.T) {
	t.Parallel()

	service := New(
		fakeResolver{item: &ResolvedItem{
			ItemID: "item-1",
			Name:   "Peaky",
			Path:   filepath.Join(t.TempDir(), "Peaky.mp4"),
		}},
		fakeProber{info: &AssetInfo{
			Container:    "mp4",
			RunTimeTicks: 90 * 10_000_000,
			Bitrate:      1_500_000,
			Streams: []AssetStream{
				{Index: 0, Type: "Video", Codec: "h264"},
				{Index: 1, Type: "Audio", Codec: "aac", IsDefault: true},
			},
		}},
	)

	tmpFile := filepath.Join(t.TempDir(), "Peaky.mp4")
	if err := os.WriteFile(tmpFile, []byte("video"), 0o644); err != nil {
		t.Fatalf("write temp asset: %v", err)
	}
	service.resolver = fakeResolver{item: &ResolvedItem{
		ItemID: "item-1",
		Name:   "Peaky",
		Path:   tmpFile,
	}}

	response, err := service.GetPlaybackInfo(context.Background(), "item-1", "native-token")
	if err != nil {
		t.Fatalf("get playback info: %v", err)
	}
	if response.ErrorCode != nil {
		t.Fatalf("expected playable media source, got error %q", *response.ErrorCode)
	}
	if len(response.MediaSources) != 1 {
		t.Fatalf("expected 1 media source, got %d", len(response.MediaSources))
	}
	if response.MediaSources[0].SupportsDirectPlay {
		t.Fatal("expected managed stream shim instead of direct play")
	}
	if response.MediaSources[0].TranscodingURL == "" {
		t.Fatal("expected compatibility shim transcoding url")
	}
	if got := response.MediaSources[0].TranscodingURL; got == "" || !strings.Contains(got, "/Videos/item-1/stream?") || strings.Contains(got, "api_key=") {
		t.Fatalf("expected playback url without token query, got %q", got)
	}
}

func TestGetPlaybackInfoReturnsNoCompatibleStreamForNonCanonicalAsset(t *testing.T) {
	t.Parallel()

	tmpFile := filepath.Join(t.TempDir(), "GX.mkv")
	if err := os.WriteFile(tmpFile, []byte("video"), 0o644); err != nil {
		t.Fatalf("write temp asset: %v", err)
	}

	service := New(
		fakeResolver{item: &ResolvedItem{
			ItemID: "item-2",
			Name:   "GX",
			Path:   tmpFile,
		}},
		fakeProber{info: &AssetInfo{
			Container: "mkv",
			Streams: []AssetStream{
				{Index: 0, Type: "Video", Codec: "av1"},
				{Index: 1, Type: "Audio", Codec: "opus"},
			},
		}},
	)

	response, err := service.GetPlaybackInfo(context.Background(), "item-2", "")
	if err != nil {
		t.Fatalf("get playback info: %v", err)
	}
	if response.ErrorCode == nil || *response.ErrorCode != "NoCompatibleStream" {
		t.Fatalf("expected NoCompatibleStream, got %+v", response.ErrorCode)
	}
}
