package plex

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const MaxDownloadBytes = 25 * 1024 * 1024

// Client is a pure-Go HTTP client for a Plex Media Server.
type Client struct {
	BaseURL          string
	Token            string
	ClientIdentifier string
	HTTP             *http.Client
}

// NewClient creates a configured Plex client.
func NewClient(baseURL, token string, timeoutSec int, skipVerifySSL bool, clientID string) *Client {
	if timeoutSec <= 0 {
		timeoutSec = 360
	}
	if clientID == "" {
		clientID = "media-scripts"
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if skipVerifySSL {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	return &Client{
		BaseURL:          strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:            strings.TrimSpace(token),
		ClientIdentifier: clientID,
		HTTP: &http.Client{
			Timeout:   time.Duration(timeoutSec) * time.Second,
			Transport: transport,
		},
	}
}

// WithToken returns a shallow copy of the client using a different X-Plex-Token (e.g. a shared user's token).
func (c *Client) WithToken(token string) *Client {
	cp := *c
	cp.Token = strings.TrimSpace(token)
	return &cp
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, body io.Reader, contentType string, out any) error {
	if c.BaseURL == "" {
		return fmt.Errorf("plex base URL is not configured")
	}
	u := c.BaseURL + path
	if len(query) > 0 {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Client-Identifier", c.ClientIdentifier)
	req.Header.Set("X-Plex-Product", "Media-Scripts")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("plex unauthorized (401): check your Plex token")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("plex %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// ServerInfo fetches basic server metadata from GET /.
func (c *Client) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	var resp struct {
		MediaContainer struct {
			FriendlyName      string `json:"friendlyName"`
			Version           string `json:"version"`
			MachineIdentifier string `json:"machineIdentifier"`
			Platform          string `json:"platform"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/", nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return &ServerInfo{
		FriendlyName:      resp.MediaContainer.FriendlyName,
		Version:           resp.MediaContainer.Version,
		MachineIdentifier: resp.MediaContainer.MachineIdentifier,
		Platform:          resp.MediaContainer.Platform,
	}, nil
}

// Sections returns all library sections on the server.
func (c *Client) Sections(ctx context.Context) ([]Section, error) {
	var resp struct {
		MediaContainer struct {
			Directory []Section `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/library/sections", nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Directory, nil
}

// SectionSize returns the total item count for a library section.
func (c *Client) SectionSize(ctx context.Context, sectionKey string) (int, error) {
	var resp struct {
		MediaContainer struct {
			TotalSize int `json:"totalSize"`
			Size      int `json:"size"`
		} `json:"MediaContainer"`
	}
	q := url.Values{
		"X-Plex-Container-Start": {"0"},
		"X-Plex-Container-Size":  {"0"},
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/sections/%s/all", sectionKey), q, nil, "", &resp); err != nil {
		return 0, err
	}
	if resp.MediaContainer.TotalSize > 0 {
		return resp.MediaContainer.TotalSize, nil
	}
	return resp.MediaContainer.Size, nil
}

// TargetSections resolves configured library names to Section structs.
// If configured is empty, returns all movie and show sections.
func (c *Client) TargetSections(ctx context.Context, configured []string) ([]Section, error) {
	all, err := c.Sections(ctx)
	if err != nil {
		return nil, err
	}
	if len(configured) == 0 {
		var out []Section
		for _, s := range all {
			if s.Type == "movie" || s.Type == "show" {
				out = append(out, s)
			}
		}
		return out, nil
	}
	byTitle := make(map[string]Section, len(all))
	for _, s := range all {
		byTitle[strings.ToLower(strings.TrimSpace(s.Title))] = s
	}
	var out []Section
	for _, name := range configured {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		sec, ok := byTitle[key]
		if !ok {
			var avail []string
			for _, s := range all {
				avail = append(avail, s.Title)
			}
			return nil, fmt.Errorf("library %q not found (available: %s)", name, strings.Join(avail, ", "))
		}
		out = append(out, sec)
	}
	return out, nil
}

// SectionItems fetches all items in a library section with optional filters.
func (c *Client) SectionItems(ctx context.Context, sectionKey string, filters map[string]string) ([]Item, error) {
	q := url.Values{"includeGuids": {"1"}}
	for k, v := range filters {
		q.Set(k, v)
	}
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/sections/%s/all", sectionKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// HasOverlayLabel checks if any item in the section carries the "Overlay" label (Kometa guard).
func (c *Client) HasOverlayLabel(ctx context.Context, sectionKey string) (bool, error) {
	items, err := c.SectionItems(ctx, sectionKey, map[string]string{
		"label":                  "Overlay",
		"X-Plex-Container-Start": "0",
		"X-Plex-Container-Size":  "1",
	})
	if err != nil {
		return false, err
	}
	return len(items) > 0, nil
}

// GetItem fetches full metadata for a single ratingKey.
func (c *Client) GetItem(ctx context.Context, ratingKey string) (*Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	q := url.Values{"includeGuids": {"1"}}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/metadata/%s", ratingKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	if len(resp.MediaContainer.Metadata) == 0 {
		return nil, fmt.Errorf("item %s not found", ratingKey)
	}
	return &resp.MediaContainer.Metadata[0], nil
}

// Children fetches child items (e.g., seasons of a show, episodes of a season, items in a collection).
func (c *Client) Children(ctx context.Context, ratingKey string) ([]Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	q := url.Values{"includeGuids": {"1"}}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/metadata/%s/children", ratingKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// AllLeaves fetches all episodes of a show.
func (c *Client) AllLeaves(ctx context.Context, showRatingKey string, extra map[string]string) ([]Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	q := url.Values{"includeGuids": {"1"}}
	for k, v := range extra {
		q.Set(k, v)
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/metadata/%s/allLeaves", showRatingKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// Collections returns all collections in a library section.
func (c *Client) Collections(ctx context.Context, sectionKey string) ([]Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/sections/%s/collections", sectionKey), nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// CollectionItems returns all items belonging to a collection.
func (c *Client) CollectionItems(ctx context.Context, collectionRatingKey string) ([]Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	q := url.Values{"includeGuids": {"1"}}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/collections/%s/children", collectionRatingKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// DeleteCollection deletes a collection by ratingKey.
func (c *Client) DeleteCollection(ctx context.Context, ratingKey string) error {
	return c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("/library/collections/%s", ratingKey), nil, nil, "", nil)
}

// ArtworkList fetches posters, arts, logos, or squareArt for an item.
// kind must be one of "posters", "arts", "clearLogo", "squareArt".
func (c *Client) ArtworkList(ctx context.Context, ratingKey, kind string) ([]Artwork, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Artwork `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/metadata/%s/%s", ratingKey, kind), nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// SetArtwork selects an existing Plex artwork by URL/key.
// kind is "poster", "art", or "squareArt".
func (c *Client) SetArtwork(ctx context.Context, ratingKey, kind, artKey string) error {
	q := url.Values{"url": {artKey}}
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/library/metadata/%s/%s", ratingKey, kind), q, nil, "", nil)
}

// UploadPoster uploads raw image bytes as a new poster for ratingKey.
func (c *Client) UploadPoster(ctx context.Context, ratingKey string, imgBytes []byte) error {
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/library/metadata/%s/posters", ratingKey), nil, bytes.NewReader(imgBytes), "application/octet-stream", nil)
}

// UploadPosterURL asks Plex to fetch and set a poster from a URL.
func (c *Client) UploadPosterURL(ctx context.Context, ratingKey, imageURL string) error {
	q := url.Values{"url": {imageURL}}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/library/metadata/%s/posters", ratingKey), q, nil, "", nil)
}

// RefreshItem triggers a metadata refresh on an item.
func (c *Client) RefreshItem(ctx context.Context, ratingKey string) error {
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/library/metadata/%s/refresh", ratingKey), nil, nil, "", nil)
}

// SearchMatches searches for metadata matches using a specific agent.
func (c *Client) SearchMatches(ctx context.Context, ratingKey, agent string) ([]MatchResult, error) {
	q := url.Values{"manual": {"1"}}
	if agent != "" {
		q.Set("agent", agent)
	}
	var resp struct {
		MediaContainer struct {
			SearchResult []MatchResult `json:"SearchResult"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/library/metadata/%s/matches", ratingKey), q, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.SearchResult, nil
}

// ApplyMatch applies a metadata match to an item.
func (c *Client) ApplyMatch(ctx context.Context, ratingKey, guid, name string) error {
	q := url.Values{"guid": {guid}, "name": {name}}
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/library/metadata/%s/match", ratingKey), q, nil, "", nil)
}

// EditItem updates fields on an item via PUT /library/sections/{sectionID}/all.
func (c *Client) EditItem(ctx context.Context, sectionID int, itemType int, ratingKey string, params map[string]string) error {
	q := url.Values{
		"type": {strconv.Itoa(itemType)},
		"id":   {ratingKey},
	}
	for k, v := range params {
		q.Set(k, v)
	}
	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/library/sections/%d/all", sectionID), q, nil, "", nil)
}

// EditUserRating sets an item's user rating (0..10).
func (c *Client) EditUserRating(ctx context.Context, ratingKey string, rating float64) error {
	q := url.Values{
		"key":        {ratingKey},
		"identifier": {"com.plexapp.plugins.library"},
		"rating":     {strconv.FormatFloat(rating, 'f', 1, 64)},
	}
	return c.doJSON(ctx, http.MethodPut, "/:/rate", q, nil, "", nil)
}

// MarkPlayed marks a movie or episode as watched.
func (c *Client) MarkPlayed(ctx context.Context, ratingKey string) error {
	q := url.Values{
		"identifier": {"com.plexapp.plugins.library"},
		"key":        {ratingKey},
	}
	return c.doJSON(ctx, http.MethodGet, "/:/scrobble", q, nil, "", nil)
}

// Playlists lists all playlists visible to the current token.
func (c *Client) Playlists(ctx context.Context) ([]Playlist, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Playlist `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/playlists", nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// PlaylistItems fetches items inside a playlist.
func (c *Client) PlaylistItems(ctx context.Context, ratingKey string) ([]Item, error) {
	var resp struct {
		MediaContainer struct {
			Metadata []Item `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/playlists/%s/items", ratingKey), nil, nil, "", &resp); err != nil {
		return nil, err
	}
	return resp.MediaContainer.Metadata, nil
}

// DownloadMedia fetches raw bytes for a relative Plex media path (e.g. /library/metadata/123/thumb/...).
func (c *Client) DownloadMedia(ctx context.Context, relPath string) ([]byte, error) {
	if !strings.HasPrefix(relPath, "/") {
		return nil, fmt.Errorf("plex media path must start with /")
	}
	u := c.BaseURL + relPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Client-Identifier", c.ClientIdentifier)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download %s returned %d", relPath, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownloadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDownloadBytes {
		return nil, fmt.Errorf("media exceeds %d byte limit", MaxDownloadBytes)
	}
	return data, nil
}

// MyPlexAccountInfo fetches the Plex.tv account associated with this token.
func (c *Client) MyPlexAccountInfo(ctx context.Context) (*MyPlexAccount, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://plex.tv/api/v2/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Client-Identifier", c.ClientIdentifier)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plex.tv user lookup returned %d", resp.StatusCode)
	}
	var acct MyPlexAccount
	if err := json.NewDecoder(resp.Body).Decode(&acct); err != nil {
		return nil, err
	}
	return &acct, nil
}

// SharedUsers fetches shared users from plex.tv and optionally resolves their server tokens.
func (c *Client) SharedUsers(ctx context.Context, machineID string) ([]SharedUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://plex.tv/api/users", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Client-Identifier", c.ClientIdentifier)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plex.tv users returned %d", resp.StatusCode)
	}
	var container struct {
		Users []struct {
			ID       string `xml:"id,attr"`
			Username string `xml:"username,attr"`
			Title    string `xml:"title,attr"`
			Email    string `xml:"email,attr"`
		} `xml:"User"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&container); err != nil {
		return nil, err
	}

	tokenByUser := map[string]string{}
	if machineID != "" {
		tokenByUser, _ = c.sharedServerTokens(ctx, machineID)
	}

	out := make([]SharedUser, 0, len(container.Users))
	for _, u := range container.Users {
		out = append(out, SharedUser{
			ID:       u.ID,
			Username: u.Username,
			Title:    u.Title,
			Email:    u.Email,
			Token:    tokenByUser[u.ID],
		})
	}
	return out, nil
}

func (c *Client) sharedServerTokens(ctx context.Context, machineID string) (map[string]string, error) {
	u := fmt.Sprintf("https://plex.tv/api/servers/%s/shared_servers", url.PathEscape(machineID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Plex-Token", c.Token)
	req.Header.Set("X-Plex-Client-Identifier", c.ClientIdentifier)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("shared_servers returned %d", resp.StatusCode)
	}
	var container struct {
		SharedServers []struct {
			UserID      string `xml:"userID,attr"`
			AccessToken string `xml:"accessToken,attr"`
		} `xml:"SharedServer"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&container); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(container.SharedServers))
	for _, s := range container.SharedServers {
		if s.UserID != "" && s.AccessToken != "" {
			out[s.UserID] = s.AccessToken
		}
	}
	return out, nil
}

// TypeCode returns Plex's numeric type ID for edit endpoints.
func TypeCode(mediaType string) int {
	switch mediaType {
	case "movie":
		return 1
	case "show":
		return 2
	case "season":
		return 3
	case "episode":
		return 4
	case "collection":
		return 18
	default:
		return 1
	}
}
