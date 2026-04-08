package libraryid

import (
	"strings"

	"github.com/google/uuid"
)

var mediaPathNamespace = uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")

// FromMediaPath derives a deterministic UUID v5 from the media file path.
func FromMediaPath(mediaPath string) string {
	return uuid.NewSHA1(mediaPathNamespace, []byte(strings.ToLower(mediaPath))).String()
}
