package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/chazlarson/media-scripts/internal/config"
	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/picker"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

//go:embed static/*
var staticFiles embed.FS

// Server serves the embedded Web UI, Config Manager, Script Runner, and Plex Image Picker.
type Server struct {
	Version    string
	ConfigPath string
	Manager    *runner.Manager
	Picker     *picker.Service

	mu             sync.RWMutex
	cfg            *config.Config
	wasLegacy      bool
	migrationNotes []string
	configExisted  bool
}

func NewServer(version, configPath string, loadRes *config.LoadResult, mgr *runner.Manager) *Server {
	return &Server{
		Version:        version,
		ConfigPath:     loadRes.Path,
		Manager:        mgr,
		Picker:         picker.NewService(),
		cfg:            loadRes.Config,
		wasLegacy:      loadRes.WasLegacy,
		migrationNotes: loadRes.MigrationNotes,
		configExisted:  loadRes.Existed,
	}
}

func (s *Server) currentConfig() *config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := *s.cfg
	return &cp
}

func (s *Server) plexClient() (*plex.Client, error) {
	cfg := s.currentConfig()
	if cfg.Plex.URL == "" || cfg.Plex.Token == "" {
		return nil, fmt.Errorf("plex.url and plex.token are not configured")
	}
	return plex.NewClient(cfg.Plex.URL, cfg.Plex.Token, cfg.Plex.TimeoutSeconds, cfg.Plex.SkipVerifySSL, cfg.Plex.ClientIdentifier), nil
}

func (s *Server) assetRoot(override string) string {
	cfg := s.currentConfig()
	raw := strings.TrimSpace(override)
	if raw == "" {
		raw = cfg.Artwork.AssetDir
	}
	if raw == "" {
		raw = "assets"
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	return filepath.Join(cfg.EffectiveWorkDir(s.ConfigPath), raw)
}

// Handler returns the root http.Handler for the embedded web app.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Core & Config API
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.handlePutConfig)
	mux.HandleFunc("POST /api/config/import-legacy", s.handleImportLegacy)
	mux.HandleFunc("POST /api/plex/test", s.handleTestPlex)

	// Scripts & Jobs API
	mux.HandleFunc("GET /api/scripts", s.handleListScripts)
	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("POST /api/jobs", s.handleStartJob)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("GET /api/jobs/{id}/stream", s.handleStreamJob)

	// Folded-in Plex Image Picker API
	mux.HandleFunc("GET /api/picker/libraries", s.handlePickerLibraries)
	mux.HandleFunc("GET /api/picker/items", s.handlePickerItems)
	mux.HandleFunc("GET /api/picker/item/{key}", s.handlePickerItem)
	mux.HandleFunc("GET /api/picker/proxy", s.handlePickerProxy)
	mux.HandleFunc("POST /api/picker/download", s.handlePickerDownload)
	mux.HandleFunc("POST /api/picker/upload-url", s.handlePickerUploadURL)
	mux.HandleFunc("POST /api/picker/upload-file", s.handlePickerUploadFile)
	mux.HandleFunc("POST /api/picker/refresh-cache", s.handlePickerRefreshCache)

	// Embedded static SPA
	sub, _ := fs.Sub(staticFiles, "static")
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("/", fileServer)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         s.Version,
		"config_path":     s.ConfigPath,
		"config_existed":  s.configExisted,
		"was_legacy":      s.wasLegacy,
		"migration_notes": s.migrationNotes,
		"plex_configured": s.cfg.Plex.URL != "" && s.cfg.Plex.Token != "",
		"tmdb_configured": s.cfg.TMDB.APIKey != "",
		"work_dir":        s.cfg.EffectiveWorkDir(s.ConfigPath),
		"script_count":    len(s.Manager.Registry.List("")),
	})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentConfig()
	yamlBytes, _ := cfg.MarshalYAMLBytes()
	writeJSON(w, http.StatusOK, map[string]any{
		"config": cfg,
		"yaml":   string(yamlBytes),
	})
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var next config.Config
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	next.Normalize()
	if err := next.Save(s.ConfigPath); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	s.mu.Lock()
	s.cfg = &next
	s.configExisted = true
	s.wasLegacy = false
	s.migrationNotes = nil
	s.mu.Unlock()

	yamlBytes, _ := next.MarshalYAMLBytes()
	writeJSON(w, http.StatusOK, map[string]any{
		"config": &next,
		"yaml":   string(yamlBytes),
		"saved":  s.ConfigPath,
	})
}

func (s *Server) handleImportLegacy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		YAML  string `json:"yaml"`
		Apply bool   `json:"apply"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(body.YAML) == "" {
		writeError(w, http.StatusBadRequest, "yaml content is required")
		return
	}
	cfg, wasLegacy, notes, err := config.ParseBytes([]byte(body.YAML))
	if err != nil {
		writeError(w, http.StatusBadRequest, "parse failed: "+err.Error())
		return
	}
	if body.Apply {
		if err := cfg.Save(s.ConfigPath); err != nil {
			writeError(w, http.StatusInternalServerError, "save failed: "+err.Error())
			return
		}
		s.mu.Lock()
		s.cfg = cfg
		s.configExisted = true
		s.wasLegacy = false
		s.migrationNotes = nil
		s.mu.Unlock()
	}
	yamlBytes, _ := cfg.MarshalYAMLBytes()
	writeJSON(w, http.StatusOK, map[string]any{
		"was_legacy": wasLegacy,
		"notes":      notes,
		"config":     cfg,
		"yaml":       string(yamlBytes),
		"applied":    body.Apply,
	})
}

func (s *Server) handleTestPlex(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL           string `json:"url"`
		Token         string `json:"token"`
		SkipVerifySSL bool   `json:"skip_verify_ssl"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	cfg := s.currentConfig()
	if body.URL == "" {
		body.URL = cfg.Plex.URL
	}
	if body.Token == "" {
		body.Token = cfg.Plex.Token
	}
	client := plex.NewClient(body.URL, body.Token, 15, body.SkipVerifySSL, cfg.Plex.ClientIdentifier)
	info, err := client.ServerInfo(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	sections, err := client.Sections(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server":   info,
		"sections": sections,
	})
}

func (s *Server) handleListScripts(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("category")
	writeJSON(w, http.StatusOK, map[string]any{
		"scripts": s.Manager.Registry.List(cat),
	})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": s.Manager.List(),
	})
}

func (s *Server) handleStartJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ScriptID string            `json:"script_id"`
		Params   map[string]string `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	cfg := s.currentConfig()
	job, err := s.Manager.Start(body.ScriptID, cfg, cfg.EffectiveWorkDir(s.ConfigPath), body.Params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, ok := s.Manager.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Manager.Cancel(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelling"})
}

func (s *Server) handleStreamJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, ch, unsub, err := s.Manager.Subscribe(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	defer unsub()

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sendEvent := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	sendEvent(map[string]any{"type": "snapshot", "job": snap})
	if snap.Status != "running" {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			sendEvent(ev)
			if ev.Type == "status" && ev.Status != "running" {
				return
			}
		}
	}
}

// --- Plex Image Picker Handlers ---

func (s *Server) handlePickerLibraries(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	secs, err := p.Sections(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var filtered []plex.Section
	for _, sec := range secs {
		if sec.Type == "movie" || sec.Type == "show" {
			filtered = append(filtered, sec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"libraries":  filtered,
		"asset_root": s.assetRoot(r.URL.Query().Get("asset_dir")),
		"cache":      s.Picker.Cache(),
	})
}

func (s *Server) handlePickerItems(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sectionKey := r.URL.Query().Get("section")
	if sectionKey == "" {
		writeError(w, http.StatusBadRequest, "section query param is required")
		return
	}
	items, err := p.SectionItems(r.Context(), sectionKey, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	letter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("letter")))
	missingOnly := r.URL.Query().Get("missing_only") == "1"
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage := 36

	cache := s.Picker.Cache()
	type pickerItem struct {
		RatingKey     string `json:"rating_key"`
		Title         string `json:"title"`
		Year          int    `json:"year"`
		Type          string `json:"type"`
		Thumb         string `json:"thumb"`
		AssetName     string `json:"asset_name"`
		HasPoster     bool   `json:"has_poster"`
		HasBackground bool   `json:"has_background"`
	}

	var matched []pickerItem
	for _, it := range items {
		if q != "" && !strings.Contains(strings.ToLower(it.Title), q) {
			continue
		}
		if letter != "" {
			bucket := media.LetterDir(it.Title)
			if letter == "0-9" {
				if len(bucket) != 1 || bucket[0] < '0' || bucket[0] > '9' {
					continue
				}
			} else if bucket != letter {
				continue
			}
		}
		an := media.SanitizeFilename(it.AssetName())
		hasP, hasB := false, false
		if cache != nil {
			if it.Type == "movie" {
				hasP = cache.MoviePosters[an]
				hasB = cache.MovieBackgrounds[an]
			} else {
				hasP = cache.SeriesPosters[an]
				hasB = cache.SeriesBackgrounds[an]
			}
		}
		if missingOnly && hasP {
			continue
		}
		matched = append(matched, pickerItem{
			RatingKey:     it.RatingKey,
			Title:         it.Title,
			Year:          it.Year,
			Type:          it.Type,
			Thumb:         it.Thumb,
			AssetName:     an,
			HasPoster:     hasP,
			HasBackground: hasB,
		})
	}

	total := len(matched)
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	start := (page - 1) * perPage
	if start > total {
		start = total
	}
	end := start + perPage
	if end > total {
		end = total
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":       matched[start:end],
		"total":       total,
		"page":        page,
		"total_pages": totalPages,
	})
}

func (s *Server) handlePickerItem(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	key := r.PathValue("key")
	artType := r.URL.Query().Get("art_type")
	if artType == "" {
		artType = "poster"
	}
	item, err := p.GetItem(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	plexKind := "posters"
	switch artType {
	case "background":
		plexKind = "arts"
	case "logo":
		plexKind = "clearLogo"
	case "square":
		plexKind = "squareArt"
	}
	artworks, _ := p.ArtworkList(r.Context(), key, plexKind)

	var children []plex.Item
	if item.Type == "show" || item.Type == "season" {
		children, _ = p.Children(r.Context(), key)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"item":     item,
		"art_type": artType,
		"artworks": artworks,
		"children": children,
	})
}

func (s *Server) handlePickerProxy(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	relPath := r.URL.Query().Get("path")
	if !strings.HasPrefix(relPath, "/") {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	data, err := p.DownloadMedia(r.Context(), relPath)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(data)
}

func (s *Server) handlePickerDownload(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		RatingKey       string `json:"rating_key"`
		ParentShowKey   string `json:"parent_show_key"`
		ArtType         string `json:"art_type"`
		ImagePath       string `json:"image_path"`
		AssetDir        string `json:"asset_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := p.GetItem(r.Context(), body.RatingKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var parentShow *plex.Item
	if body.ParentShowKey != "" {
		parentShow, _ = p.GetItem(r.Context(), body.ParentShowKey)
	} else if item.GrandparentRatingKey != "" {
		parentShow, _ = p.GetItem(r.Context(), item.GrandparentRatingKey)
	} else if item.Type == "season" && item.ParentRatingKey != "" {
		parentShow, _ = p.GetItem(r.Context(), item.ParentRatingKey)
	}

	var data []byte
	if strings.HasPrefix(body.ImagePath, "http://") || strings.HasPrefix(body.ImagePath, "https://") {
		data, err = picker.FetchExternalImage(r.Context(), body.ImagePath)
	} else {
		data, err = p.DownloadMedia(r.Context(), body.ImagePath)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "download failed: "+err.Error())
		return
	}
	dest, err := s.Picker.SaveAssetBytes(s.assetRoot(body.AssetDir), item, parentShow, body.ArtType, data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": dest})
}

func (s *Server) handlePickerUploadURL(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		RatingKey     string `json:"rating_key"`
		ParentShowKey string `json:"parent_show_key"`
		ArtType       string `json:"art_type"`
		ImageURL      string `json:"image_url"`
		AssetDir      string `json:"asset_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	item, err := p.GetItem(r.Context(), body.RatingKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var parentShow *plex.Item
	if body.ParentShowKey != "" {
		parentShow, _ = p.GetItem(r.Context(), body.ParentShowKey)
	}
	data, err := picker.FetchExternalImage(r.Context(), body.ImageURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dest, err := s.Picker.SaveAssetBytes(s.assetRoot(body.AssetDir), item, parentShow, body.ArtType, data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": dest})
}

func (s *Server) handlePickerUploadFile(w http.ResponseWriter, r *http.Request) {
	p, err := s.plexClient()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := r.ParseMultipartForm(picker.MaxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "upload too large or invalid form")
		return
	}
	file, _, err := r.FormFile("image_file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "image_file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, picker.MaxUploadBytes+1))
	if err != nil || len(data) > picker.MaxUploadBytes {
		writeError(w, http.StatusBadRequest, "file exceeds 20 MB limit")
		return
	}

	ratingKey := r.FormValue("rating_key")
	parentShowKey := r.FormValue("parent_show_key")
	artType := r.FormValue("art_type")
	assetDir := r.FormValue("asset_dir")

	item, err := p.GetItem(r.Context(), ratingKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var parentShow *plex.Item
	if parentShowKey != "" {
		parentShow, _ = p.GetItem(r.Context(), parentShowKey)
	}
	dest, err := s.Picker.SaveAssetBytes(s.assetRoot(assetDir), item, parentShow, artType, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": dest})
}

func (s *Server) handlePickerRefreshCache(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AssetDir string `json:"asset_dir"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	cache := s.Picker.ScanAssets(s.assetRoot(body.AssetDir))
	writeJSON(w, http.StatusOK, cache)
}
