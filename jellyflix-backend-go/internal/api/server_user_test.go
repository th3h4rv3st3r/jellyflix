package api

import (
	"testing"

	"github.com/jellyflix/jellyflix-backend-go/internal/config"
	"github.com/jellyflix/jellyflix-backend-go/internal/legacyauth"
)

func TestMapUserRecordBuildsTypedPolicyAndConfiguration(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		ServerID:   "server-id",
		ServerName: "Rembrandt",
	}

	user := legacyauth.UserRecord{
		ID:                         "user-id",
		Username:                   "luis",
		HasPassword:                true,
		EnableAutoLogin:            false,
		AuthenticationProviderID:   "auth-provider",
		PasswordResetProviderID:    "reset-provider",
		DisplayCollectionsView:     true,
		DisplayMissingEpisodes:     false,
		EnableLocalPassword:        false,
		EnableNextEpisodeAutoPlay:  true,
		EnableUserPreferenceAccess: true,
		HidePlayedInLatest:         true,
		InvalidLoginAttemptCount:   0,
		MaxActiveSessions:          0,
		PlayDefaultAudioTrack:      true,
		RememberAudioSelections:    true,
		RememberSubtitleSelections: true,
		SubtitleMode:               0,
		SyncPlayAccess:             0,
		Permissions: map[int]bool{
			permissionEnableMediaPlayback: true,
			permissionIsHidden:            true,
		},
	}

	dto := mapUserRecord(user, cfg)

	if dto.Policy.AuthenticationProviderID != "auth-provider" {
		t.Fatalf("expected auth provider id, got %q", dto.Policy.AuthenticationProviderID)
	}
	if dto.Policy.PasswordResetProviderID != "reset-provider" {
		t.Fatalf("expected password reset provider id, got %q", dto.Policy.PasswordResetProviderID)
	}
	if !dto.Policy.EnableMediaPlayback {
		t.Fatal("expected media playback permission to be true")
	}
	if dto.Configuration.SubtitleMode == nil || *dto.Configuration.SubtitleMode != "Default" {
		t.Fatalf("expected default subtitle mode, got %+v", dto.Configuration.SubtitleMode)
	}
	if dto.Configuration.GroupedFolders == nil || dto.Configuration.LatestItemsExcludes == nil {
		t.Fatalf("expected configuration arrays to be initialized, got %+v", dto.Configuration)
	}
}
