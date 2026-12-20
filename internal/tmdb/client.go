package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultBaseURL      = "https://api.themoviedb.org/3"
	DefaultImageBaseURL = "https://image.tmdb.org/t/p/"
)

// Client is a pure-Go TMDB v3 REST API client.
type Client struct {
	APIKey   string
	Language string
	BaseURL  string
	HTTP     *http.Client
}

func NewClient(apiKey, language string) *Client {
	if language == "" {
		language = "en"
	}
	return &Client{
		APIKey:   strings.TrimSpace(apiKey),
		Language: language,
		BaseURL:  DefaultBaseURL,
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) getJSON(ctx context.Context, path string, extra url.Values, out any) error {
	if c.APIKey == "" {
		return fmt.Errorf("TMDB API key is not configured")
	}
	q := url.Values{
		"api_key":  {c.APIKey},
		"language": {c.Language},
	}
	for k, vals := range extra {
		q[k] = vals
	}
	u := strings.TrimRight(c.BaseURL, "/") + path + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("tmdb GET %s returned %d: %s", path, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type Configuration struct {
	Images struct {
		SecureBaseURL string `json:"secure_base_url"`
	} `json:"images"`
}

func (c *Client) Configuration(ctx context.Context) (*Configuration, error) {
	var cfg Configuration
	if err := c.getJSON(ctx, "/configuration", nil, &cfg); err != nil {
		return nil, err
	}
	if cfg.Images.SecureBaseURL == "" {
		cfg.Images.SecureBaseURL = DefaultImageBaseURL
	}
	return &cfg, nil
}

type Movie struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	OriginalTitle    string `json:"original_title"`
	OriginalLanguage string `json:"original_language"`
	ReleaseDate      string `json:"release_date"`
	PosterPath       string `json:"poster_path"`
	BackdropPath     string `json:"backdrop_path"`
}

func (c *Client) Movie(ctx context.Context, id string) (*Movie, error) {
	var m Movie
	if err := c.getJSON(ctx, fmt.Sprintf("/movie/%s", url.PathEscape(id)), nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

type TVSeasonSummary struct {
	ID           int    `json:"id"`
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	PosterPath   string `json:"poster_path"`
	AirDate      string `json:"air_date"`
}

type TVShow struct {
	ID               int               `json:"id"`
	Name             string            `json:"name"`
	OriginalName     string            `json:"original_name"`
	OriginalLanguage string            `json:"original_language"`
	FirstAirDate     string            `json:"first_air_date"`
	PosterPath       string            `json:"poster_path"`
	BackdropPath     string            `json:"backdrop_path"`
	Seasons          []TVSeasonSummary `json:"seasons"`
}

func (c *Client) TVShow(ctx context.Context, id string) (*TVShow, error) {
	var s TVShow
	if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s", url.PathEscape(id)), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

type TVEpisode struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	AirDate       string `json:"air_date"`
	StillPath     string `json:"still_path"`
}

type TVSeasonDetail struct {
	ID           int         `json:"id"`
	SeasonNumber int         `json:"season_number"`
	Name         string      `json:"name"`
	PosterPath   string      `json:"poster_path"`
	Episodes     []TVEpisode `json:"episodes"`
}

func (c *Client) TVSeason(ctx context.Context, tvID string, seasonNum int) (*TVSeasonDetail, error) {
	var s TVSeasonDetail
	if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s/season/%d", url.PathEscape(tvID), seasonNum), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *Client) TVEpisode(ctx context.Context, tvID string, seasonNum, episodeNum int) (*TVEpisode, error) {
	var e TVEpisode
	if err := c.getJSON(ctx, fmt.Sprintf("/tv/%s/season/%d/episode/%d", url.PathEscape(tvID), seasonNum, episodeNum), nil, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

type CreditPerson struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	Gender             int    `json:"gender"` // 0=not set, 1=female, 2=male, 3=non-binary
	KnownForDepartment string `json:"known_for_department"`
	Job                string `json:"job"`
	Department         string `json:"department"`
	Character          string `json:"character"`
	ProfilePath        string `json:"profile_path"`
}

type Credits struct {
	Cast []CreditPerson `json:"cast"`
	Crew []CreditPerson `json:"crew"`
}

func (c *Client) Credits(ctx context.Context, mediaType, id string) (*Credits, error) {
	endpoint := "movie"
	if mediaType == "show" || mediaType == "tv" {
		endpoint = "tv"
	}
	var cr Credits
	if err := c.getJSON(ctx, fmt.Sprintf("/%s/%s/credits", endpoint, url.PathEscape(id)), nil, &cr); err != nil {
		return nil, err
	}
	return &cr, nil
}

type ImageItem struct {
	FilePath    string  `json:"file_path"`
	ISO6391     string  `json:"iso_639_1"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	VoteAverage float64 `json:"vote_average"`
}

type ImagesResponse struct {
	Logos     []ImageItem `json:"logos"`
	Posters   []ImageItem `json:"posters"`
	Backdrops []ImageItem `json:"backdrops"`
}

func (c *Client) Images(ctx context.Context, mediaType, id string) (*ImagesResponse, error) {
	endpoint := "movie"
	if mediaType == "show" || mediaType == "tv" {
		endpoint = "tv"
	}
	// Do not restrict language so we get all logos/posters if needed.
	q := url.Values{"language": {""}}
	var resp ImagesResponse
	if err := c.getJSON(ctx, fmt.Sprintf("/%s/%s/images", endpoint, url.PathEscape(id)), q, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type FindResponse struct {
	MovieResults []Movie  `json:"movie_results"`
	TVResults    []TVShow `json:"tv_results"`
}

func (c *Client) FindByExternalID(ctx context.Context, externalID, source string) (*FindResponse, error) {
	q := url.Values{"external_source": {source}}
	var resp FindResponse
	if err := c.getJSON(ctx, fmt.Sprintf("/find/%s", url.PathEscape(externalID)), q, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

type Person struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	Gender             int    `json:"gender"`
	KnownForDepartment string `json:"known_for_department"`
	ProfilePath        string `json:"profile_path"`
}

func (c *Client) Person(ctx context.Context, id int) (*Person, error) {
	var p Person
	if err := c.getJSON(ctx, fmt.Sprintf("/person/%d", id), nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) SearchPeople(ctx context.Context, query string) ([]Person, error) {
	q := url.Values{"query": {query}}
	var resp struct {
		Results []Person `json:"results"`
	}
	if err := c.getJSON(ctx, "/search/person", q, &resp); err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// DownloadImage fetches an image from TMDB's image CDN.
func (c *Client) DownloadImage(ctx context.Context, baseImageURL, size, filePath string) ([]byte, error) {
	if baseImageURL == "" {
		baseImageURL = DefaultImageBaseURL
	}
	if size == "" {
		size = "original"
	}
	u := strings.TrimRight(baseImageURL, "/") + "/" + strings.Trim(size, "/") + filePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download TMDB image %s returned %d", u, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 25*1024*1024))
}
