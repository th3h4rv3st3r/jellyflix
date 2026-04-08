package api

import "net/http"

const imageCacheControlValue = "public, max-age=3600, stale-while-revalidate=86400"

func setImageCacheHeaders(header http.Header) {
	if header == nil {
		return
	}
	header.Set("Cache-Control", imageCacheControlValue)
	header.Set("Vary", "Accept-Encoding")
}
