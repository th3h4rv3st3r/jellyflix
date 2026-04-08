package nfo

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jellyflix/jellyflix-ingestion/internal/metadata"
)

// WriteMovieNFO generates a standard Kodi/Jellyfin movie.nfo file.
func WriteMovieNFO(path string, match *metadata.TmdbMatch, durationSeconds float64) error {
	movie := movieNFO{
		XMLName:       xml.Name{Local: "movie"},
		Title:         match.Title,
		OriginalTitle: coalesce(match.OriginalTitle, match.Title),
		Year:          intStr(match.Year),
		Plot:          match.Overview,
		TmdbID:        intStr(match.TmdbID),
		ImdbID:        match.ImdbID,
		Runtime:       intStr(match.RuntimeMinutes),
		Rating:        floatStr(match.VoteAverage),
		Source:        "TMDB",
		Genres:        match.Genres,
		Actors:        actorNodes(match.People),
		Directors:     personNames(match.People, "Director"),
		Credits:       personNames(match.People, "Writer"),
	}

	if durationSeconds > 0 {
		movie.DurationInSeconds = intStr(int(durationSeconds))
	}

	return writeXML(path, movie)
}

// WriteSeriesNFO generates a standard Kodi/Jellyfin tvshow.nfo file.
func WriteSeriesNFO(path string, match *metadata.TmdbMatch) error {
	show := tvshowNFO{
		XMLName:       xml.Name{Local: "tvshow"},
		Title:         match.Title,
		OriginalTitle: coalesce(match.OriginalTitle, match.Title),
		Year:          intStr(match.Year),
		Plot:          match.Overview,
		TmdbID:        intStr(match.TmdbID),
		ImdbID:        match.ImdbID,
		Rating:        floatStr(match.VoteAverage),
		Genres:        match.Genres,
		Actors:        actorNodes(match.People),
		Directors:     personNames(match.People, "Director"),
		Credits:       personNames(match.People, "Writer"),
	}

	return writeXML(path, show)
}

// EpisodeInfo holds episode-specific metadata for NFO generation.
type EpisodeInfo struct {
	SeriesTitle string
	Title       string
	Season      int
	Episode     int
	Plot        string
	TmdbID      int
	AirDate     string
	Rating      float64
	People      []metadata.PersonCredit
}

// WriteEpisodeNFO generates a standard Kodi/Jellyfin episode NFO file.
func WriteEpisodeNFO(path string, ep EpisodeInfo) error {
	details := episodeNFO{
		XMLName:   xml.Name{Local: "episodedetails"},
		Title:     ep.Title,
		ShowTitle: ep.SeriesTitle,
		Season:    intStr(ep.Season),
		Episode:   intStr(ep.Episode),
		Plot:      ep.Plot,
		TmdbID:    intStr(ep.TmdbID),
		Aired:     ep.AirDate,
		Rating:    floatStr(ep.Rating),
		Actors:    actorNodes(ep.People),
		Directors: personNames(ep.People, "Director"),
		Credits:   personNames(ep.People, "Writer"),
	}

	return writeXML(path, details)
}

// XML structures — standard Kodi NFO schema, no custom extensions.

type movieNFO struct {
	XMLName           xml.Name   `xml:"movie"`
	Title             string     `xml:"title"`
	OriginalTitle     string     `xml:"originaltitle"`
	Year              string     `xml:"year"`
	Plot              string     `xml:"plot"`
	TmdbID            string     `xml:"tmdbid"`
	ImdbID            string     `xml:"imdbid"`
	Runtime           string     `xml:"runtime"`
	Rating            string     `xml:"rating"`
	Source            string     `xml:"source"`
	DurationInSeconds string     `xml:"durationinseconds,omitempty"`
	Genres            []string   `xml:"genre"`
	Actors            []nfoActor `xml:"actor,omitempty"`
	Directors         []string   `xml:"director,omitempty"`
	Credits           []string   `xml:"credits,omitempty"`
}

type tvshowNFO struct {
	XMLName       xml.Name   `xml:"tvshow"`
	Title         string     `xml:"title"`
	OriginalTitle string     `xml:"originaltitle"`
	Year          string     `xml:"year"`
	Plot          string     `xml:"plot"`
	TmdbID        string     `xml:"tmdbid"`
	ImdbID        string     `xml:"imdbid"`
	Rating        string     `xml:"rating"`
	Genres        []string   `xml:"genre"`
	Actors        []nfoActor `xml:"actor,omitempty"`
	Directors     []string   `xml:"director,omitempty"`
	Credits       []string   `xml:"credits,omitempty"`
}

type episodeNFO struct {
	XMLName   xml.Name   `xml:"episodedetails"`
	Title     string     `xml:"title"`
	ShowTitle string     `xml:"showtitle"`
	Season    string     `xml:"season"`
	Episode   string     `xml:"episode"`
	Plot      string     `xml:"plot"`
	TmdbID    string     `xml:"tmdbid"`
	Aired     string     `xml:"aired"`
	Rating    string     `xml:"rating"`
	Actors    []nfoActor `xml:"actor,omitempty"`
	Directors []string   `xml:"director,omitempty"`
	Credits   []string   `xml:"credits,omitempty"`
}

type nfoActor struct {
	Name   string `xml:"name"`
	Role   string `xml:"role,omitempty"`
	Type   string `xml:"type,omitempty"`
	TmdbID string `xml:"tmdbid,omitempty"`
	Thumb  string `xml:"thumb,omitempty"`
}

func writeXML(path string, v interface{}) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return fmt.Errorf("create nfo dir %s: %w", dir, err)
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create nfo %s: %w", path, err)
	}
	defer f.Close()

	if _, err := f.WriteString(xml.Header); err != nil {
		return err
	}

	enc := xml.NewEncoder(f)
	enc.Indent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode nfo %s: %w", path, err)
	}

	return nil
}

func intStr(v int) string {
	if v == 0 {
		return ""
	}
	return fmt.Sprintf("%d", v)
}

func floatStr(v float64) string {
	if v == 0 {
		return ""
	}
	return fmt.Sprintf("%.1f", v)
}

func coalesce(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func actorNodes(people []metadata.PersonCredit) []nfoActor {
	if len(people) == 0 {
		return nil
	}
	result := make([]nfoActor, 0, len(people))
	for _, person := range people {
		if person.Type != "Actor" && person.Type != "GuestStar" {
			continue
		}
		result = append(result, nfoActor{
			Name:   person.Name,
			Role:   person.Role,
			Type:   person.Type,
			TmdbID: intStr(person.TmdbID),
			Thumb:  "",
		})
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func personNames(people []metadata.PersonCredit, personType string) []string {
	if len(people) == 0 {
		return nil
	}
	result := make([]string, 0, 4)
	seen := make(map[string]struct{}, 4)
	for _, person := range people {
		if person.Type != personType {
			continue
		}
		name := strings.TrimSpace(person.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, name)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
