package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	CurrentSchemaVersion = 2
	ConfigDirEnv         = "MEDIA_SCRIPTS_CONFIG_DIR"
	DefaultConfigName    = "config.yaml"
)

// Config is the cleaned v2 configuration schema for Media Scripts.
type Config struct {
	SchemaVersion int `yaml:"schema_version" json:"schema_version"`

	Plex             PlexConfig             `yaml:"plex" json:"plex"`
	TMDB             TMDBConfig             `yaml:"tmdb" json:"tmdb"`
	TVDB             TVDBConfig             `yaml:"tvdb" json:"tvdb"`
	General          GeneralConfig          `yaml:"general" json:"general"`
	Kometa           KometaConfig           `yaml:"kometa" json:"kometa"`
	Artwork          ArtworkConfig          `yaml:"artwork" json:"artwork"`
	ResetPosters     ResetPostersConfig     `yaml:"reset_posters" json:"reset_posters"`
	StatusSync       StatusSyncConfig       `yaml:"status_sync" json:"status_sync"`
	Collections      CollectionsConfig      `yaml:"collections" json:"collections"`
	ItemIDs          ItemIDsConfig          `yaml:"item_ids" json:"item_ids"`
	Maintenance      MaintenanceConfig      `yaml:"maintenance" json:"maintenance"`
	People           PeopleConfig           `yaml:"people" json:"people"`
	MetadataExport   MetadataExportConfig   `yaml:"metadata_export" json:"metadata_export"`
	OriginalLanguage OriginalLanguageConfig `yaml:"original_language" json:"original_language"`
	Captions         CaptionsConfig         `yaml:"captions" json:"captions"`
}

type PlexConfig struct {
	URL              string   `yaml:"url" json:"url"`
	Token            string   `yaml:"token" json:"token"`
	TimeoutSeconds   int      `yaml:"timeout_seconds" json:"timeout_seconds"`
	SkipVerifySSL    bool     `yaml:"skip_verify_ssl" json:"skip_verify_ssl"`
	ClientIdentifier string   `yaml:"client_identifier" json:"client_identifier"`
	Libraries        []string `yaml:"libraries" json:"libraries"`
}

type TMDBConfig struct {
	APIKey   string `yaml:"api_key" json:"api_key"`
	Language string `yaml:"language" json:"language"`
}

type TVDBConfig struct {
	APIKey string `yaml:"api_key" json:"api_key"`
}

type GeneralConfig struct {
	DelaySeconds int    `yaml:"delay_seconds" json:"delay_seconds"`
	Verbose      bool   `yaml:"verbose" json:"verbose"`
	WorkDir      string `yaml:"work_dir,omitempty" json:"work_dir"`
}

type KometaConfig struct {
	ConfigDir string `yaml:"config_dir" json:"config_dir"`
}

type ArtworkConfig struct {
	// What to grab
	IncludeCollections bool     `yaml:"include_collections" json:"include_collections"`
	OnlyCollections    bool     `yaml:"only_collections" json:"only_collections"`
	Collections        []string `yaml:"collections" json:"collections"`
	Seasons            bool     `yaml:"seasons" json:"seasons"`
	Episodes           bool     `yaml:"episodes" json:"episodes"`
	Backgrounds        bool     `yaml:"backgrounds" json:"backgrounds"`
	CurrentBackground  bool     `yaml:"current_background" json:"current_background"`
	Logos              bool     `yaml:"logos" json:"logos"`
	SquareArt          bool     `yaml:"square_art" json:"square_art"`
	OnlyCurrent        bool     `yaml:"only_current" json:"only_current"`
	PosterDepth        int      `yaml:"poster_depth" json:"poster_depth"`

	// Filtering / Overlays
	KeepJunk             bool `yaml:"keep_junk" json:"keep_junk"`
	DetectOverlays       bool `yaml:"detect_overlays" json:"detect_overlays"`
	RetainOverlaid       bool `yaml:"retain_overlaid" json:"retain_overlaid"`
	RetainKometaOverlaid bool `yaml:"retain_kometa_overlaid" json:"retain_kometa_overlaid"`
	RetainTCMOverlaid    bool `yaml:"retain_tcm_overlaid" json:"retain_tcm_overlaid"`

	// Output layout
	UseAssetNaming         bool   `yaml:"use_asset_naming" json:"use_asset_naming"`
	UseAssetFolders        bool   `yaml:"use_asset_folders" json:"use_asset_folders"`
	UseAssetSubfolders     bool   `yaml:"use_asset_subfolders" json:"use_asset_subfolders"`
	UseAssetTypeSubfolders bool   `yaml:"use_asset_type_subfolders" json:"use_asset_type_subfolders"`
	AssetsByLibrary        bool   `yaml:"assets_by_library" json:"assets_by_library"`
	AssetDir               string `yaml:"asset_dir" json:"asset_dir"`
	LogoDir                string `yaml:"logo_dir" json:"logo_dir"`
	PosterDir              string `yaml:"poster_dir" json:"poster_dir"`
	CurrentPosterDir       string `yaml:"current_poster_dir" json:"current_poster_dir"`
	ConsolidatePosters     bool   `yaml:"consolidate_posters" json:"consolidate_posters"`

	// Tracking & behavior
	TrackURLs         bool     `yaml:"track_urls" json:"track_urls"`
	TrackCompletion   bool     `yaml:"track_completion" json:"track_completion"`
	TrackImageSources bool     `yaml:"track_image_sources" json:"track_image_sources"`
	Download          bool     `yaml:"download" json:"download"`
	FoldersOnly       bool     `yaml:"folders_only" json:"folders_only"`
	DefaultYearsBack  int      `yaml:"default_years_back" json:"default_years_back"`
	ThreadedDownloads bool     `yaml:"threaded_downloads" json:"threaded_downloads"`
	ResetLibraries    []string `yaml:"reset_libraries" json:"reset_libraries"`
}

type ResetPostersConfig struct {
	TrackStatus            bool     `yaml:"track_status" json:"track_status"`
	ClearStatus            bool     `yaml:"clear_status" json:"clear_status"`
	RetainStatusFile       bool     `yaml:"retain_status_file" json:"retain_status_file"`
	FlushStatusAtStart     bool     `yaml:"flush_status_at_start" json:"flush_status_at_start"`
	LocalArchive           bool     `yaml:"local_archive" json:"local_archive"`
	OverrideOverlayGuard   bool     `yaml:"override_overlay_guard" json:"override_overlay_guard"`
	TargetLabels           []string `yaml:"target_labels" json:"target_labels"`
	RemoveLabels           bool     `yaml:"remove_labels" json:"remove_labels"`
	ResetSeasons           bool     `yaml:"reset_seasons" json:"reset_seasons"`
	ResetEpisodes          bool     `yaml:"reset_episodes" json:"reset_episodes"`
	ResetSquareArt         bool     `yaml:"reset_square_art" json:"reset_square_art"`
	ResetSeasonsWithSeries bool     `yaml:"reset_seasons_with_series" json:"reset_seasons_with_series"`
	DryRun                 bool     `yaml:"dry_run" json:"dry_run"`
}

type StatusSyncConfig struct {
	PlexOwner       string            `yaml:"plex_owner" json:"plex_owner"`
	TargetPlexURL   string            `yaml:"target_plex_url" json:"target_plex_url"`
	TargetPlexToken string            `yaml:"target_plex_token" json:"target_plex_token"`
	TargetPlexOwner string            `yaml:"target_plex_owner" json:"target_plex_owner"`
	LibraryMap      map[string]string `yaml:"library_map" json:"library_map"`
}

type CollectionsConfig struct {
	Keep             []string `yaml:"keep" json:"keep"`
	DeleteContaining string   `yaml:"delete_containing" json:"delete_containing"`
}

type ItemIDsConfig struct {
	IncludeCollectionMembers bool     `yaml:"include_collection_members" json:"include_collection_members"`
	OnlyCollectionMembers    bool     `yaml:"only_collection_members" json:"only_collection_members"`
	Collections              []string `yaml:"collections" json:"collections"`
}

type MaintenanceConfig struct {
	Refresh1970Only       bool   `yaml:"refresh_1970_only" json:"refresh_1970_only"`
	RematchUnmatchedOnly  bool   `yaml:"rematch_unmatched_only" json:"rematch_unmatched_only"`
	AdjustDateFuturesOnly bool   `yaml:"adjust_date_futures_only" json:"adjust_date_futures_only"`
	AdjustDateEpochOnly   bool   `yaml:"adjust_date_epoch_only" json:"adjust_date_epoch_only"`
	LowPosterThreshold    int    `yaml:"low_poster_threshold" json:"low_poster_threshold"`
	SetRatingLibrary      string `yaml:"set_rating_library" json:"set_rating_library"`
}

type PeopleConfig struct {
	CastDepth        int    `yaml:"cast_depth" json:"cast_depth"`
	TopCount         int    `yaml:"top_count" json:"top_count"`
	JobType          string `yaml:"job_type" json:"job_type"`
	KnownForOnly     bool   `yaml:"known_for_only" json:"known_for_only"`
	BuildCollections bool   `yaml:"build_collections" json:"build_collections"`
	NumCollections   int    `yaml:"num_collections" json:"num_collections"`
	TrackGender      bool   `yaml:"track_gender" json:"track_gender"`
	MinGenderNone    int    `yaml:"min_gender_none" json:"min_gender_none"`
	MinGenderFemale  int    `yaml:"min_gender_female" json:"min_gender_female"`
	MinGenderMale    int    `yaml:"min_gender_male" json:"min_gender_male"`
	MinGenderNB      int    `yaml:"min_gender_nb" json:"min_gender_nb"`
	CrewDepth        int    `yaml:"crew_depth" json:"crew_depth"`
	CrewCount        int    `yaml:"crew_count" json:"crew_count"`
	CrewTargetJob    string `yaml:"crew_target_job" json:"crew_target_job"`
	CrewShowJobs     bool   `yaml:"crew_show_jobs" json:"crew_show_jobs"`
	TMDBPeopleDir    string `yaml:"tmdb_people_dir" json:"tmdb_people_dir"`
	TMDBPersonDepth  int    `yaml:"tmdb_person_depth" json:"tmdb_person_depth"`
	TMDBPeopleFile   string `yaml:"tmdb_people_file" json:"tmdb_people_file"`
}

type MetadataExportConfig struct {
	OnlyFirstGenre bool                `yaml:"only_first_genre" json:"only_first_genre"`
	IncludeFiles   bool                `yaml:"include_files" json:"include_files"`
	Fields         MetadataFieldsFlags `yaml:"fields" json:"fields"`
}

type MetadataFieldsFlags struct {
	AudienceRating      bool `yaml:"audience_rating" json:"audience_rating"`
	AudioLanguage       bool `yaml:"audio_language" json:"audio_language"`
	Collection          bool `yaml:"collection" json:"collection"`
	ContentRating       bool `yaml:"content_rating" json:"content_rating"`
	Country             bool `yaml:"country" json:"country"`
	CriticRating        bool `yaml:"critic_rating" json:"critic_rating"`
	Director            bool `yaml:"director" json:"director"`
	Edition             bool `yaml:"edition" json:"edition"`
	Genre               bool `yaml:"genre" json:"genre"`
	Labels              bool `yaml:"labels" json:"labels"`
	OriginalTitle       bool `yaml:"original_title" json:"original_title"`
	OriginallyAvailable bool `yaml:"originally_available" json:"originally_available"`
	Producer            bool `yaml:"producer" json:"producer"`
	SortTitle           bool `yaml:"sort_title" json:"sort_title"`
	Studio              bool `yaml:"studio" json:"studio"`
	SubtitleLanguage    bool `yaml:"subtitle_language" json:"subtitle_language"`
	Summary             bool `yaml:"summary" json:"summary"`
	Tagline             bool `yaml:"tagline" json:"tagline"`
	Title               bool `yaml:"title" json:"title"`
	UserRating          bool `yaml:"user_rating" json:"user_rating"`
	Writer              bool `yaml:"writer" json:"writer"`
}

type OriginalLanguageConfig struct {
	InputFiles []string `yaml:"input_files" json:"input_files"`
}

type CaptionsConfig struct {
	ChannelURL string `yaml:"channel_url" json:"channel_url"`
	OutputDir  string `yaml:"output_dir" json:"output_dir"`
	Language   string `yaml:"language" json:"language"`
}

// Default returns a Config populated with sensible defaults.
func Default() *Config {
	return &Config{
		SchemaVersion: CurrentSchemaVersion,
		Plex: PlexConfig{
			URL:              "http://localhost:32400",
			Token:            "",
			TimeoutSeconds:   360,
			SkipVerifySSL:    false,
			ClientIdentifier: "media-scripts",
			Libraries:        []string{},
		},
		TMDB: TMDBConfig{
			APIKey:   "",
			Language: "en",
		},
		TVDB: TVDBConfig{
			APIKey: "",
		},
		General: GeneralConfig{
			DelaySeconds: 0,
			Verbose:      false,
		},
		Kometa: KometaConfig{
			ConfigDir: "",
		},
		Artwork: ArtworkConfig{
			IncludeCollections:     true,
			OnlyCollections:        false,
			Collections:            []string{},
			Seasons:                true,
			Episodes:               true,
			Backgrounds:            true,
			CurrentBackground:      true,
			Logos:                  true,
			SquareArt:              false,
			OnlyCurrent:            false,
			PosterDepth:            20,
			KeepJunk:               false,
			DetectOverlays:         false,
			RetainOverlaid:         false,
			RetainKometaOverlaid:   false,
			RetainTCMOverlaid:      false,
			UseAssetNaming:         true,
			UseAssetFolders:        true,
			UseAssetSubfolders:     false,
			UseAssetTypeSubfolders: false,
			AssetsByLibrary:        true,
			AssetDir:               "assets",
			LogoDir:                "tmdb_logos",
			PosterDir:              "extracted_posters",
			CurrentPosterDir:       "current_posters",
			ConsolidatePosters:     false,
			TrackURLs:              true,
			TrackCompletion:        true,
			TrackImageSources:      true,
			Download:               true,
			FoldersOnly:            false,
			DefaultYearsBack:       2,
			ThreadedDownloads:      false,
			ResetLibraries:         []string{},
		},
		ResetPosters: ResetPostersConfig{
			TrackStatus:            true,
			ClearStatus:            false,
			RetainStatusFile:       false,
			FlushStatusAtStart:     false,
			LocalArchive:           true,
			OverrideOverlayGuard:   false,
			TargetLabels:           []string{},
			RemoveLabels:           false,
			ResetSeasons:           true,
			ResetEpisodes:          true,
			ResetSquareArt:         false,
			ResetSeasonsWithSeries: false,
			DryRun:                 false,
		},
		StatusSync: StatusSyncConfig{
			LibraryMap: map[string]string{},
		},
		Collections: CollectionsConfig{
			Keep: []string{},
		},
		ItemIDs: ItemIDsConfig{
			Collections: []string{},
		},
		Maintenance: MaintenanceConfig{
			Refresh1970Only:       true,
			RematchUnmatchedOnly:  true,
			AdjustDateFuturesOnly: false,
			AdjustDateEpochOnly:   true,
			LowPosterThreshold:    10,
		},
		People: PeopleConfig{
			CastDepth:        20,
			TopCount:         10,
			JobType:          "Actor",
			KnownForOnly:     false,
			BuildCollections: false,
			NumCollections:   20,
			TrackGender:      true,
			MinGenderNone:    5,
			MinGenderFemale:  5,
			MinGenderMale:    5,
			MinGenderNB:      5,
			CrewDepth:        20,
			CrewCount:        100,
			CrewTargetJob:    "Director",
			CrewShowJobs:     false,
			TMDBPeopleDir:    "people_posters",
			TMDBPersonDepth:  10,
			TMDBPeopleFile:   "people_list.txt",
		},
		MetadataExport: MetadataExportConfig{
			OnlyFirstGenre: true,
			IncludeFiles:   false,
			Fields: MetadataFieldsFlags{
				AudienceRating:      true,
				AudioLanguage:       true,
				Collection:          true,
				ContentRating:       true,
				Country:             true,
				CriticRating:        true,
				Director:            true,
				Edition:             true,
				Genre:               true,
				Labels:              true,
				OriginalTitle:       true,
				OriginallyAvailable: true,
				Producer:            true,
				SortTitle:           true,
				Studio:              true,
				SubtitleLanguage:    true,
				Summary:             true,
				Tagline:             true,
				Title:               true,
				UserRating:          true,
				Writer:              true,
			},
		},
		OriginalLanguage: OriginalLanguageConfig{
			InputFiles: []string{},
		},
		Captions: CaptionsConfig{
			OutputDir: "youtube_captions",
			Language:  "en",
		},
	}
}

// ResolvePath returns the path to config.yaml, honoring explicit flag,
// MEDIA_SCRIPTS_CONFIG_DIR, or the current working directory.
func ResolvePath(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	if dir := strings.TrimSpace(os.Getenv(ConfigDirEnv)); dir != "" {
		return filepath.Join(dir, DefaultConfigName)
	}
	return DefaultConfigName
}

// EffectiveWorkDir returns the directory where scripts should read/write working files.
func (c *Config) EffectiveWorkDir(configPath string) string {
	if c != nil && strings.TrimSpace(c.General.WorkDir) != "" {
		return c.General.WorkDir
	}
	if dir := strings.TrimSpace(os.Getenv(ConfigDirEnv)); dir != "" {
		return dir
	}
	if configPath != "" {
		abs, err := filepath.Abs(configPath)
		if err == nil {
			return filepath.Dir(abs)
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

// LoadResult describes a config load and whether a legacy config was auto-migrated in memory.
type LoadResult struct {
	Config         *Config
	Path           string
	WasLegacy      bool
	MigrationNotes []string
	Existed        bool
}

// Load reads config from path. If the file does not exist, it returns Default() with Existed=false.
// If the file uses the legacy v1 schema, it automatically migrates it in memory.
func Load(path string) (*LoadResult, error) {
	resolved := ResolvePath(path)
	data, err := os.ReadFile(resolved)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &LoadResult{
				Config:  Default(),
				Path:    resolved,
				Existed: false,
			}, nil
		}
		return nil, fmt.Errorf("read config %s: %w", resolved, err)
	}

	cfg, wasLegacy, notes, err := ParseBytes(data)
	if err != nil {
		return nil, fmt.Errorf("parse config %s: %w", resolved, err)
	}
	return &LoadResult{
		Config:         cfg,
		Path:           resolved,
		WasLegacy:      wasLegacy,
		MigrationNotes: notes,
		Existed:        true,
	}, nil
}

// ParseBytes parses YAML bytes as either v2 or legacy v1 (auto-migrating v1).
func ParseBytes(data []byte) (*Config, bool, []string, error) {
	if IsLegacyYAML(data) {
		cfg, notes, err := MigrateLegacyYAML(data)
		if err != nil {
			return nil, true, nil, err
		}
		return cfg, true, notes, nil
	}

	cfg := Default()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, false, nil, err
	}
	cfg.Normalize()
	return cfg, false, nil, nil
}

// Normalize ensures non-nil slices/maps and valid defaults.
func (c *Config) Normalize() {
	if c.SchemaVersion < CurrentSchemaVersion {
		c.SchemaVersion = CurrentSchemaVersion
	}
	if c.Plex.TimeoutSeconds <= 0 {
		c.Plex.TimeoutSeconds = 360
	}
	if c.Plex.ClientIdentifier == "" {
		c.Plex.ClientIdentifier = "media-scripts"
	}
	c.Plex.URL = strings.TrimRight(strings.TrimSpace(c.Plex.URL), "/")
	c.StatusSync.TargetPlexURL = strings.TrimRight(strings.TrimSpace(c.StatusSync.TargetPlexURL), "/")
	if c.TMDB.Language == "" {
		c.TMDB.Language = "en"
	}
	if c.Plex.Libraries == nil {
		c.Plex.Libraries = []string{}
	}
	if c.Artwork.Collections == nil {
		c.Artwork.Collections = []string{}
	}
	if c.Artwork.ResetLibraries == nil {
		c.Artwork.ResetLibraries = []string{}
	}
	if c.ResetPosters.TargetLabels == nil {
		c.ResetPosters.TargetLabels = []string{}
	}
	if c.StatusSync.LibraryMap == nil {
		c.StatusSync.LibraryMap = map[string]string{}
	}
	if c.Collections.Keep == nil {
		c.Collections.Keep = []string{}
	}
	if c.ItemIDs.Collections == nil {
		c.ItemIDs.Collections = []string{}
	}
	if c.OriginalLanguage.InputFiles == nil {
		c.OriginalLanguage.InputFiles = []string{}
	}
	if c.Artwork.AssetDir == "" {
		c.Artwork.AssetDir = "assets"
	}
	if c.Artwork.LogoDir == "" {
		c.Artwork.LogoDir = "tmdb_logos"
	}
	if c.Artwork.PosterDir == "" {
		c.Artwork.PosterDir = "extracted_posters"
	}
	if c.Artwork.CurrentPosterDir == "" {
		c.Artwork.CurrentPosterDir = "current_posters"
	}
	if c.People.TMDBPeopleDir == "" {
		c.People.TMDBPeopleDir = "people_posters"
	}
	if c.People.TMDBPeopleFile == "" {
		c.People.TMDBPeopleFile = "people_list.txt"
	}
	if c.Captions.OutputDir == "" {
		c.Captions.OutputDir = "youtube_captions"
	}
	if c.Captions.Language == "" {
		c.Captions.Language = "en"
	}
}

// MarshalYAMLBytes encodes the config cleanly with 2-space indentation.
func (c *Config) MarshalYAMLBytes() ([]byte, error) {
	c.Normalize()
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Save writes the config to path, creating parent directories if needed.
func (c *Config) Save(path string) error {
	resolved := ResolvePath(path)
	if dir := filepath.Dir(resolved); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create config directory: %w", err)
		}
	}
	data, err := c.MarshalYAMLBytes()
	if err != nil {
		return err
	}
	return os.WriteFile(resolved, data, 0o600)
}
