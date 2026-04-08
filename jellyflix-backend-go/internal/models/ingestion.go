package models

import "time"

type IngestionSummary struct {
	Running          int        `json:"Running"`
	Completed        int        `json:"Completed"`
	Failed           int        `json:"Failed"`
	Preview          int        `json:"Preview"`
	Total            int        `json:"Total"`
	ApplyTotal       int        `json:"ApplyTotal"`
	TerminalTotal    int        `json:"TerminalTotal"`
	PreviewOnlyTotal int        `json:"PreviewOnlyTotal"`
	LatestStarted    *time.Time `json:"LatestStarted,omitempty"`
	LatestFinished   *time.Time `json:"LatestFinished,omitempty"`
}

type IngestionJob struct {
	JobID           string     `json:"JobId"`
	RequestID       string     `json:"RequestId"`
	SourcePath      string     `json:"SourcePath"`
	SourceName      string     `json:"SourceName"`
	DetectedTitle   string     `json:"DetectedTitle"`
	MatchedTitle    string     `json:"MatchedTitle"`
	MediaType       string     `json:"MediaType"`
	Status          string     `json:"Status"`
	TmdbID          *int       `json:"TmdbId,omitempty"`
	ItemID          *string    `json:"ItemId,omitempty"`
	DestinationPath string     `json:"DestinationPath"`
	FailureReason   string     `json:"FailureReason"`
	StartedAt       *time.Time `json:"StartedAt,omitempty"`
	FinishedAt      *time.Time `json:"FinishedAt,omitempty"`
}

type IngestionJobDetail struct {
	Job    IngestionJob        `json:"Job"`
	Events []IngestionJobEvent `json:"Events"`
}

type IngestionJobEvent struct {
	ID          int64      `json:"Id"`
	JobID       string     `json:"JobId"`
	Level       string     `json:"Level"`
	EventType   string     `json:"EventType"`
	Message     string     `json:"Message"`
	PayloadJSON *string    `json:"PayloadJson,omitempty"`
	CreatedAt   *time.Time `json:"CreatedAt,omitempty"`
}

type IngestionFailureGroup struct {
	Reason         string     `json:"Reason"`
	Count          int        `json:"Count"`
	LatestJobID    *string    `json:"LatestJobId,omitempty"`
	LatestSource   string     `json:"LatestSource"`
	LatestFinished *time.Time `json:"LatestFinished,omitempty"`
}

type IngestionMetrics struct {
	LibraryTotal         int        `json:"LibraryTotal"`
	LibraryMovies        int        `json:"LibraryMovies"`
	LibrarySeries        int        `json:"LibrarySeries"`
	JobsRunning          int        `json:"JobsRunning"`
	JobsCompleted24h     int        `json:"JobsCompleted24h"`
	JobsFailed24h        int        `json:"JobsFailed24h"`
	JobsSkipped24h       int        `json:"JobsSkipped24h"`
	AIParseFailures24h   int        `json:"AIParseFailures24h"`
	AITmdbRetryFailures24h int      `json:"AITmdbRetryFailures24h"`
	SegmentSidecars      int        `json:"SegmentSidecars"`
	SegmentNonEmpty      int        `json:"SegmentNonEmpty"`
	UpdatedAt            *time.Time `json:"UpdatedAt,omitempty"`
}

type MetricsResponse struct {
	UptimeSeconds int64             `json:"UptimeSeconds"`
	Ingestion     *IngestionMetrics `json:"Ingestion,omitempty"`
}
