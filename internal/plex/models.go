package plex

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// FlexString unmarshals a JSON string, number, or boolean as a string.
type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = FlexString(s)
		return nil
	}
	*f = FlexString(strings.Trim(string(b), `"`))
	return nil
}

// RatingEntry represents an item in Plex's capitalized "Rating" array.
type RatingEntry struct {
	Image string  `json:"image"`
	Value float64 `json:"value"`
	Type  string  `json:"type"`
}

// ServerInfo represents basic identity from GET /.
type ServerInfo struct {
	FriendlyName      string
	Version           string
	MachineIdentifier string
	Platform          string
}

// Section represents a Plex library section.
type Section struct {
	Key       string `json:"key"`
	UUID      string `json:"uuid"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Agent     string `json:"agent"`
	Scanner   string `json:"scanner"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	TotalSize int    `json:"-"`
}

// Tag represents a simple Plex metadata tag (Genre, Country, Director, Writer, Producer, Label, Collection).
type Tag struct {
	ID  int    `json:"id"`
	Tag string `json:"tag"`
}

// GUID represents an external ID like imdb://tt..., tmdb://123, tvdb://456.
type GUID struct {
	ID string `json:"id"`
}

// Stream represents a media stream (video=1, audio=2, subtitle=3).
type Stream struct {
	StreamType   int    `json:"streamType"`
	Language     string `json:"language"`
	LanguageCode string `json:"languageCode"`
	DisplayTitle string `json:"displayTitle"`
}

// Part represents a media file part.
type Part struct {
	File    string   `json:"file"`
	Streams []Stream `json:"Stream"`
}

// Media represents a media entry attached to a movie or episode.
type Media struct {
	Parts []Part `json:"Part"`
}

// Location represents a show's filesystem root directory.
type Location struct {
	Path string `json:"path"`
}

// ImageRef represents an image entry in Metadata.Image (e.g., clearLogo, backgroundSquare, coverPoster).
type ImageRef struct {
	Alt  string `json:"alt"`
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Item represents a movie, show, season, episode, or collection in Plex.
type Item struct {
	RatingKey             string     `json:"ratingKey"`
	Key                   string     `json:"key"`
	GUID                  string     `json:"guid"`
	Type                  string     `json:"type"`
	Title                 string     `json:"title"`
	TitleSort             string     `json:"titleSort"`
	OriginalTitle         string     `json:"originalTitle"`
	EditionTitle          string     `json:"editionTitle"`
	ParentRatingKey       string     `json:"parentRatingKey"`
	ParentTitle           string     `json:"parentTitle"`
	ParentIndex           int        `json:"parentIndex"`
	GrandparentRatingKey  string     `json:"grandparentRatingKey"`
	GrandparentTitle      string     `json:"grandparentTitle"`
	Index                 int        `json:"index"`
	Year                  int        `json:"year"`
	Duration              int64      `json:"duration"`
	Summary               string     `json:"summary"`
	Tagline               string     `json:"tagline"`
	Studio                string     `json:"studio"`
	ContentRating         string        `json:"contentRating"`
	Rating                float64       `json:"rating"`
	Ratings               []RatingEntry `json:"Rating"`
	AudienceRating        float64       `json:"audienceRating"`
	UserRating            float64       `json:"userRating"`
	OriginallyAvailableAt string        `json:"originallyAvailableAt"`
	AddedAt               int64         `json:"addedAt"`
	UpdatedAt             int64         `json:"updatedAt"`
	ViewCount             int           `json:"viewCount"`
	ViewedLeafCount       int           `json:"viewedLeafCount"`
	LeafCount             int           `json:"leafCount"`
	Thumb                 string        `json:"thumb"`
	Art                   string        `json:"art"`
	Theme                 string        `json:"theme"`
	Smart                 FlexString    `json:"smart"`
	CollectionSort        FlexString    `json:"collectionSort"`
	LibrarySectionID      int        `json:"librarySectionID"`
	LibrarySectionTitle   string     `json:"librarySectionTitle"`
	GUIDs                 []GUID     `json:"Guid"`
	Genres                []Tag      `json:"Genre"`
	Countries             []Tag      `json:"Country"`
	Directors             []Tag      `json:"Director"`
	Writers               []Tag      `json:"Writer"`
	Producers             []Tag      `json:"Producer"`
	Labels                []Tag      `json:"Label"`
	Collections           []Tag      `json:"Collection"`
	Media                 []Media    `json:"Media"`
	Locations             []Location `json:"Location"`
	Images                []ImageRef `json:"Image"`
}

// ExternalIDs holds parsed IMDb, TMDB, and TVDB identifiers.
type ExternalIDs struct {
	IMDB string
	TMDB string
	TVDB string
}

// ExtractIDs parses imdb://, tmdb://, and tvdb:// entries from Item.GUIDs.
func (it *Item) ExtractIDs() ExternalIDs {
	var ids ExternalIDs
	for _, g := range it.GUIDs {
		switch {
		case strings.HasPrefix(g.ID, "imdb://"):
			ids.IMDB = strings.TrimPrefix(g.ID, "imdb://")
		case strings.HasPrefix(g.ID, "tmdb://"):
			ids.TMDB = strings.TrimPrefix(g.ID, "tmdb://")
		case strings.HasPrefix(g.ID, "tvdb://"):
			ids.TVDB = strings.TrimPrefix(g.ID, "tvdb://")
		}
	}
	return ids
}

// PlexGUIDHash returns the trailing hash from plex://movie/<hash>, or "".
func (it *Item) PlexGUIDHash() string {
	if !strings.HasPrefix(it.GUID, "plex://") {
		return ""
	}
	parts := strings.Split(it.GUID, "/")
	if len(parts) >= 4 {
		return parts[3]
	}
	return ""
}

// SeasonEpisode returns e.g. "s01e02" for an episode.
func (it *Item) SeasonEpisode() string {
	return fmt.Sprintf("s%02de%02d", it.ParentIndex, it.Index)
}

// SquareArtURL returns the current square art path if present in Item.Images.
func (it *Item) SquareArtURL() string {
	for _, img := range it.Images {
		if img.Type == "backgroundSquare" && img.URL != "" {
			return img.URL
		}
	}
	return ""
}

// LogoURL returns the current clearLogo path if present in Item.Images.
func (it *Item) LogoURL() string {
	for _, img := range it.Images {
		if img.Type == "clearLogo" && img.URL != "" {
			return img.URL
		}
	}
	return ""
}

// AssetName computes the Kometa asset folder name from media file paths or locations.
func (it *Item) AssetName() string {
	if it.Type == "movie" {
		if len(it.Media) > 0 && len(it.Media[0].Parts) > 0 && it.Media[0].Parts[0].File != "" {
			dir := filepath.Dir(strings.ReplaceAll(it.Media[0].Parts[0].File, "\\", "/"))
			base := filepath.Base(dir)
			if base != "" && base != "." && base != "/" {
				return base
			}
		}
	}
	if it.Type == "show" && len(it.Locations) > 0 && it.Locations[0].Path != "" {
		base := filepath.Base(strings.ReplaceAll(it.Locations[0].Path, "\\", "/"))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	if it.Type == "episode" && len(it.Media) > 0 && len(it.Media[0].Parts) > 0 && it.Media[0].Parts[0].File != "" {
		// /TV Shows/Show Name/Season 01/S01E01.mkv -> Show Name
		epDir := filepath.Dir(strings.ReplaceAll(it.Media[0].Parts[0].File, "\\", "/"))
		showDir := filepath.Dir(epDir)
		base := filepath.Base(showDir)
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return it.Title
}

// Artwork represents one selectable poster/art/logo/squareArt entry from Plex.
type Artwork struct {
	Key        string `json:"key"`
	RatingKey  string `json:"ratingKey"`
	Thumb      string `json:"thumb"`
	Selected   bool   `json:"selected"`
	Provider   string `json:"provider"`
}

// Playlist represents a Plex playlist.
type Playlist struct {
	RatingKey    string `json:"ratingKey"`
	Title        string `json:"title"`
	PlaylistType string `json:"playlistType"`
	LeafCount    int    `json:"leafCount"`
}

// MyPlexAccount represents the authenticated Plex.tv owner account.
type MyPlexAccount struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Title    string `json:"title"`
}

// SharedUser represents a shared user from plex.tv.
type SharedUser struct {
	ID       string
	Username string
	Title    string
	Email    string
	Token    string // server-specific access token if resolved
}

// MatchResult represents a Plex metadata search match.
type MatchResult struct {
	GUID string `json:"guid"`
	Name string `json:"name"`
	Year int    `json:"year"`
}
