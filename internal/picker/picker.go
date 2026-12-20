package picker

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/plex"
)

const MaxUploadBytes = 20 * 1024 * 1024

// AssetCache tracks which asset folder names currently have poster or background files on disk.
type AssetCache struct {
	MoviePosters      map[string]bool `json:"movie_posters"`
	MovieBackgrounds  map[string]bool `json:"movie_backgrounds"`
	SeriesPosters     map[string]bool `json:"series_posters"`
	SeriesBackgrounds map[string]bool `json:"series_backgrounds"`
	ComputedAt        *time.Time      `json:"computed_at"`
	AssetRoot         string          `json:"asset_root"`
}

// Service manages Plex Image Picker operations and asset-directory caching.
type Service struct {
	mu    sync.RWMutex
	cache *AssetCache
}

func NewService() *Service {
	return &Service{}
}

// ScanAssets walks assetRoot/movies and assetRoot/series to detect existing posters and backgrounds.
func (s *Service) ScanAssets(assetRoot string) *AssetCache {
	now := time.Now()
	c := &AssetCache{
		MoviePosters:      map[string]bool{},
		MovieBackgrounds:  map[string]bool{},
		SeriesPosters:     map[string]bool{},
		SeriesBackgrounds: map[string]bool{},
		ComputedAt:        &now,
		AssetRoot:         assetRoot,
	}

	scanBucket := func(sub string, posters, bgs map[string]bool) {
		dir := filepath.Join(assetRoot, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			files, err := os.ReadDir(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				lower := strings.ToLower(f.Name())
				if strings.HasPrefix(lower, "poster.") {
					posters[e.Name()] = true
				} else if strings.HasPrefix(lower, "background.") {
					bgs[e.Name()] = true
				}
			}
		}
	}

	scanBucket("movies", c.MoviePosters, c.MovieBackgrounds)
	scanBucket("series", c.SeriesPosters, c.SeriesBackgrounds)

	s.mu.Lock()
	s.cache = c
	s.mu.Unlock()
	return c
}

func (s *Service) Cache() *AssetCache {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cache
}

// AssetDestination computes the output path inside assetRoot matching plex-image-picker's layout.
func AssetDestination(assetRoot string, item *plex.Item, parentShow *plex.Item, artType string, ext string) string {
	if ext == "" {
		ext = ".jpg"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	bucket := "movies"
	assetName := item.AssetName()
	if item.Type == "show" || item.Type == "season" || item.Type == "episode" {
		bucket = "series"
		if parentShow != nil {
			assetName = parentShow.AssetName()
		}
	}
	safeAsset := media.SanitizeFilename(assetName)
	dir := filepath.Join(assetRoot, bucket, safeAsset)

	var filename string
	switch item.Type {
	case "season":
		if artType == "background" {
			filename = fmt.Sprintf("Season%02d_background%s", item.Index, ext)
		} else if artType == "square" {
			filename = fmt.Sprintf("Season%02d_square%s", item.Index, ext)
		} else {
			filename = fmt.Sprintf("Season%02d%s", item.Index, ext)
		}
	case "episode":
		if artType == "background" {
			filename = fmt.Sprintf("S%02dE%02d_background%s", item.ParentIndex, item.Index, ext)
		} else if artType == "square" {
			filename = fmt.Sprintf("S%02dE%02d_square%s", item.ParentIndex, item.Index, ext)
		} else {
			filename = fmt.Sprintf("S%02dE%02d%s", item.ParentIndex, item.Index, ext)
		}
	default:
		switch artType {
		case "background":
			filename = "background" + ext
		case "logo":
			filename = "logo" + ext
		case "square":
			filename = "square" + ext
		default:
			filename = "poster" + ext
		}
	}
	return filepath.Join(dir, filename)
}

// SaveAssetBytes writes image bytes to disk and updates the in-memory cache if present.
func (s *Service) SaveAssetBytes(assetRoot string, item *plex.Item, parentShow *plex.Item, artType string, data []byte) (string, error) {
	ext := media.DetectImageExt(data)
	if ext == "" {
		return "", fmt.Errorf("file does not appear to be a valid image")
	}
	dest := AssetDestination(assetRoot, item, parentShow, artType, ext)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return "", err
	}
	// Update cache entry if cache was computed
	s.mu.Lock()
	if s.cache != nil && s.cache.AssetRoot == assetRoot {
		folder := filepath.Base(filepath.Dir(dest))
		if item.Type == "movie" {
			if artType == "background" {
				s.cache.MovieBackgrounds[folder] = true
			} else if artType == "poster" {
				s.cache.MoviePosters[folder] = true
			}
		} else {
			if artType == "background" {
				s.cache.SeriesBackgrounds[folder] = true
			} else if artType == "poster" {
				s.cache.SeriesPosters[folder] = true
			}
		}
	}
	s.mu.Unlock()
	return dest, nil
}

// FetchExternalImage downloads an arbitrary public http(s) image URL with SSRF protection.
func FetchExternalImage(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("only http and https URLs are allowed")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("URL must include a hostname")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("cannot resolve host %q", host)
	}
	for _, ip := range ips {
		if isBlockedIP(ip.IP) {
			return nil, fmt.Errorf("URL host resolves to a private or local address")
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote server returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxUploadBytes {
		return nil, fmt.Errorf("image exceeds 20 MB size limit")
	}
	return data, nil
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}
