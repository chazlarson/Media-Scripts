package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// IsLegacyYAML inspects raw YAML bytes and returns true when the file uses
// the legacy Python v1 config.yaml structure rather than schema_version: 2.
func IsLegacyYAML(data []byte) bool {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil || raw == nil {
		return false
	}
	if v, ok := raw["schema_version"]; ok {
		if toInt(v, 0) >= CurrentSchemaVersion {
			return false
		}
	}
	// Legacy top-level keys that do not exist in v2.
	legacyKeys := []string{
		"plex_api",
		"image_download",
		"status",
		"list_item_ids",
		"delete_collection",
		"refresh_metadata",
		"rematch_items",
		"reset_added_at",
		"actor",
		"low_poster_count",
		"crew",
		"metadata",
		"tmdb_people",
	}
	for _, k := range legacyKeys {
		if _, ok := raw[k]; ok {
			return true
		}
	}
	if gen, ok := raw["general"].(map[string]any); ok {
		for _, k := range []string{"tmdb_key", "tvdb_key", "library_names", "superchat", "delay"} {
			if _, ok := gen[k]; ok {
				return true
			}
		}
	}
	return false
}

// MigrateLegacyYAML converts a legacy Python config.yaml into the clean v2 Config.
func MigrateLegacyYAML(data []byte) (*Config, []string, error) {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, nil, fmt.Errorf("parse legacy yaml: %w", err)
	}
	if raw == nil {
		return Default(), []string{"Empty YAML file; initialized with defaults."}, nil
	}

	cfg := Default()
	var notes []string

	// plex_api
	if v, ok := lookup(raw, "plex_api.auth_server.base_url"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "YOUR_PLEX_URL" {
			cfg.Plex.URL = strings.TrimRight(s, "/")
		}
	}
	if v, ok := lookup(raw, "plex_api.auth_server.token"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "YOUR_PLEX_TOKEN" {
			cfg.Plex.Token = s
		}
	}
	if v, ok := lookup(raw, "plex_api.timeout"); ok {
		cfg.Plex.TimeoutSeconds = toInt(v, cfg.Plex.TimeoutSeconds)
	}
	if v, ok := lookup(raw, "plex_api.skip_verify_ssl"); ok {
		cfg.Plex.SkipVerifySSL = toBool(v, cfg.Plex.SkipVerifySSL)
	}
	if v, ok := lookup(raw, "plex_api.header_identifier"); ok {
		if s := strings.TrimSpace(toString(v)); s != "" {
			cfg.Plex.ClientIdentifier = s
		}
	}

	// general
	if v, ok := lookup(raw, "general.tmdb_key"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "TMDB_API_KEY" {
			cfg.TMDB.APIKey = s
		}
	}
	if v, ok := lookup(raw, "general.tvdb_key"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "TVDB_V4_API_KEY" {
			cfg.TVDB.APIKey = s
		}
	}
	if v, ok := lookup(raw, "general.delay"); ok {
		cfg.General.DelaySeconds = toInt(v, cfg.General.DelaySeconds)
	}
	if v, ok := lookup(raw, "general.library_names"); ok {
		cfg.Plex.Libraries = splitCSV(v)
	}
	if v, ok := lookup(raw, "general.superchat"); ok {
		cfg.General.Verbose = toBool(v, cfg.General.Verbose)
	}

	// kometa
	if v, ok := lookup(raw, "kometa.config_dir"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "/kometa/is/here/" {
			cfg.Kometa.ConfigDir = s
		}
	}

	// image_download.what_to_grab
	if v, ok := lookup(raw, "image_download.what_to_grab.include_collection_artwork"); ok {
		cfg.Artwork.IncludeCollections = toBool(v, cfg.Artwork.IncludeCollections)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.only_collection_artwork"); ok {
		cfg.Artwork.OnlyCollections = toBool(v, cfg.Artwork.OnlyCollections)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.only_these_collections"); ok {
		cols := splitPipe(v)
		if !(len(cols) == 3 && cols[0] == "Bing" && cols[1] == "Bang" && cols[2] == "Boing") {
			cfg.Artwork.Collections = cols
		} else {
			notes = append(notes, "Cleared placeholder image_download.what_to_grab.only_these_collections ('Bing|Bang|Boing').")
		}
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.seasons"); ok {
		cfg.Artwork.Seasons = toBool(v, cfg.Artwork.Seasons)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.episodes"); ok {
		cfg.Artwork.Episodes = toBool(v, cfg.Artwork.Episodes)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.backgrounds"); ok {
		cfg.Artwork.Backgrounds = toBool(v, cfg.Artwork.Backgrounds)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.artwork"); ok {
		cfg.Artwork.CurrentBackground = toBool(v, cfg.Artwork.CurrentBackground)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.logos"); ok {
		cfg.Artwork.Logos = toBool(v, cfg.Artwork.Logos)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.square_art"); ok {
		cfg.Artwork.SquareArt = toBool(v, cfg.Artwork.SquareArt)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.only_current"); ok {
		cfg.Artwork.OnlyCurrent = toBool(v, cfg.Artwork.OnlyCurrent)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.poster_depth"); ok {
		cfg.Artwork.PosterDepth = toInt(v, cfg.Artwork.PosterDepth)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.keep_junk"); ok {
		cfg.Artwork.KeepJunk = toBool(v, cfg.Artwork.KeepJunk)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.find_overlaid_images"); ok {
		cfg.Artwork.DetectOverlays = toBool(v, cfg.Artwork.DetectOverlays)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.retain_overlaid_images"); ok {
		cfg.Artwork.RetainOverlaid = toBool(v, cfg.Artwork.RetainOverlaid)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.retain_kometa_overlaid_images"); ok {
		cfg.Artwork.RetainKometaOverlaid = toBool(v, cfg.Artwork.RetainKometaOverlaid)
	}
	if v, ok := lookup(raw, "image_download.what_to_grab.retain_tcm_overlaid_images"); ok {
		cfg.Artwork.RetainTCMOverlaid = toBool(v, cfg.Artwork.RetainTCMOverlaid)
	}

	// image_download.where_to_put_it
	if v, ok := lookup(raw, "image_download.where_to_put_it.use_asset_naming"); ok {
		cfg.Artwork.UseAssetNaming = toBool(v, cfg.Artwork.UseAssetNaming)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.use_asset_folders"); ok {
		cfg.Artwork.UseAssetFolders = toBool(v, cfg.Artwork.UseAssetFolders)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.use_asset_subfolders"); ok {
		cfg.Artwork.UseAssetSubfolders = toBool(v, cfg.Artwork.UseAssetSubfolders)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.use_asset_type_subfolders"); ok {
		cfg.Artwork.UseAssetTypeSubfolders = toBool(v, cfg.Artwork.UseAssetTypeSubfolders)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.assets_by_libraries"); ok {
		cfg.Artwork.AssetsByLibrary = toBool(v, cfg.Artwork.AssetsByLibrary)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.asset_dir"); ok {
		cfg.Artwork.AssetDir = toString(v)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.logo_dir"); ok {
		cfg.Artwork.LogoDir = toString(v)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.poster_dir"); ok {
		cfg.Artwork.PosterDir = toString(v)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.current_poster_dir"); ok {
		cfg.Artwork.CurrentPosterDir = toString(v)
	}
	if v, ok := lookup(raw, "image_download.where_to_put_it.poster_consolidate"); ok {
		cfg.Artwork.ConsolidatePosters = toBool(v, cfg.Artwork.ConsolidatePosters)
	}

	// image_download.tracking & general
	if v, ok := lookup(raw, "image_download.tracking.track_urls"); ok {
		cfg.Artwork.TrackURLs = toBool(v, cfg.Artwork.TrackURLs)
	}
	if v, ok := lookup(raw, "image_download.tracking.track_completion"); ok {
		cfg.Artwork.TrackCompletion = toBool(v, cfg.Artwork.TrackCompletion)
	}
	if v, ok := lookup(raw, "image_download.tracking.track_image_sources"); ok {
		cfg.Artwork.TrackImageSources = toBool(v, cfg.Artwork.TrackImageSources)
	}
	if v, ok := lookup(raw, "image_download.general.poster_download"); ok {
		cfg.Artwork.Download = toBool(v, cfg.Artwork.Download)
	}
	if v, ok := lookup(raw, "image_download.general.folders_only"); ok {
		cfg.Artwork.FoldersOnly = toBool(v, cfg.Artwork.FoldersOnly)
	}
	if v, ok := lookup(raw, "image_download.general.default_years_back"); ok {
		cfg.Artwork.DefaultYearsBack = toInt(v, cfg.Artwork.DefaultYearsBack)
	}
	if v, ok := lookup(raw, "image_download.general.threaded_downloads"); ok {
		cfg.Artwork.ThreadedDownloads = toBool(v, cfg.Artwork.ThreadedDownloads)
	}
	if v, ok := lookup(raw, "image_download.general.reset_libraries"); ok {
		libs := splitCSV(v)
		if !(len(libs) == 3 && libs[0] == "Bing" && libs[1] == "Bang" && libs[2] == "Boing") {
			cfg.Artwork.ResetLibraries = libs
		} else {
			notes = append(notes, "Cleared placeholder image_download.general.reset_libraries ('Bing,Bang,Boing').")
		}
	}

	// status -> status_sync
	if v, ok := lookup(raw, "status.plex_owner"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "yournamehere" {
			cfg.StatusSync.PlexOwner = s
		}
	}
	if v, ok := lookup(raw, "status.target_plex_url"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "https://plex.domain2.tld" {
			cfg.StatusSync.TargetPlexURL = s
		}
	}
	if v, ok := lookup(raw, "status.target_plex_token"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "PLEX-TOKEN-TWO" {
			cfg.StatusSync.TargetPlexToken = s
		}
	}
	if v, ok := lookup(raw, "status.target_plex_owner"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "yournamehere" {
			cfg.StatusSync.TargetPlexOwner = s
		}
	}
	if v, ok := lookup(raw, "status.library_map"); ok {
		switch m := v.(type) {
		case map[string]any:
			for k, val := range m {
				cfg.StatusSync.LibraryMap[k] = toString(val)
			}
		case string:
			trimmed := strings.TrimSpace(m)
			if trimmed != "" && !strings.Contains(trimmed, "...") {
				var parsed map[string]string
				if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
					cfg.StatusSync.LibraryMap = parsed
				} else {
					notes = append(notes, "Could not parse status.library_map JSON; initialized empty map.")
				}
			}
		}
	}

	// reset_posters
	if v, ok := lookup(raw, "reset_posters.track_reset_status"); ok {
		cfg.ResetPosters.TrackStatus = toBool(v, cfg.ResetPosters.TrackStatus)
	}
	if v, ok := lookup(raw, "reset_posters.clear_reset_status"); ok {
		cfg.ResetPosters.ClearStatus = toBool(v, cfg.ResetPosters.ClearStatus)
	}
	if v, ok := lookup(raw, "reset_posters.local_reset_archive"); ok {
		cfg.ResetPosters.LocalArchive = toBool(v, cfg.ResetPosters.LocalArchive)
	}
	if v, ok := lookup(raw, "reset_posters.override_overlay_status"); ok {
		cfg.ResetPosters.OverrideOverlayGuard = toBool(v, cfg.ResetPosters.OverrideOverlayGuard)
	}
	if v, ok := lookup(raw, "reset_posters.target_labels"); ok {
		s := strings.TrimSpace(toString(v))
		if s != "" && s != "this label, that label" {
			cfg.ResetPosters.TargetLabels = splitCSV(v)
		} else if s == "this label, that label" {
			notes = append(notes, "Cleared placeholder reset_posters.target_labels ('this label, that label').")
		}
	}
	if v, ok := lookup(raw, "reset_posters.remove_labels"); ok {
		cfg.ResetPosters.RemoveLabels = toBool(v, cfg.ResetPosters.RemoveLabels)
	}
	if v, ok := lookup(raw, "reset_posters.reset_seasons"); ok {
		cfg.ResetPosters.ResetSeasons = toBool(v, cfg.ResetPosters.ResetSeasons)
	}
	if v, ok := lookup(raw, "reset_posters.reset_episodes"); ok {
		cfg.ResetPosters.ResetEpisodes = toBool(v, cfg.ResetPosters.ResetEpisodes)
	}
	if v, ok := lookup(raw, "reset_posters.reset_square_art"); ok {
		cfg.ResetPosters.ResetSquareArt = toBool(v, cfg.ResetPosters.ResetSquareArt)
	}
	if v, ok := lookup(raw, "reset_posters.retain_reset_status_file"); ok {
		cfg.ResetPosters.RetainStatusFile = toBool(v, cfg.ResetPosters.RetainStatusFile)
	}
	if v, ok := lookup(raw, "reset_posters.flush_status_at_start"); ok {
		cfg.ResetPosters.FlushStatusAtStart = toBool(v, cfg.ResetPosters.FlushStatusAtStart)
	}
	if v, ok := lookup(raw, "reset_posters.reset_seasons_with_series"); ok {
		cfg.ResetPosters.ResetSeasonsWithSeries = toBool(v, cfg.ResetPosters.ResetSeasonsWithSeries)
	}
	if v, ok := lookup(raw, "reset_posters.dry_run"); ok {
		cfg.ResetPosters.DryRun = toBool(v, cfg.ResetPosters.DryRun)
	}

	// list_item_ids -> item_ids
	if v, ok := lookup(raw, "list_item_ids.include_collection_members"); ok {
		cfg.ItemIDs.IncludeCollectionMembers = toBool(v, cfg.ItemIDs.IncludeCollectionMembers)
	}
	if v, ok := lookup(raw, "list_item_ids.only_collection_members"); ok {
		cfg.ItemIDs.OnlyCollectionMembers = toBool(v, cfg.ItemIDs.OnlyCollectionMembers)
	}
	if v, ok := lookup(raw, "list_item_ids.only_these_collections"); ok {
		cfg.ItemIDs.Collections = splitPipe(v)
	}

	// delete_collection -> collections
	if v, ok := lookup(raw, "delete_collection.keep_collections"); ok {
		keep := splitCSV(v)
		if !(len(keep) == 2 && keep[0] == "bing" && keep[1] == "bang") {
			cfg.Collections.Keep = keep
		} else {
			notes = append(notes, "Cleared placeholder delete_collection.keep_collections ('bing,bang').")
		}
	}
	if v, ok := lookup(raw, "delete_collection.delete_collections_containing"); ok {
		cfg.Collections.DeleteContaining = toString(v)
	}

	// maintenance
	if v, ok := lookup(raw, "refresh_metadata.refresh_1970_only"); ok {
		cfg.Maintenance.Refresh1970Only = toBool(v, cfg.Maintenance.Refresh1970Only)
	}
	if v, ok := lookup(raw, "rematch_items.unmatched_only"); ok {
		cfg.Maintenance.RematchUnmatchedOnly = toBool(v, cfg.Maintenance.RematchUnmatchedOnly)
	}
	if v, ok := lookup(raw, "reset_added_at.adjust_date_futures_only"); ok {
		cfg.Maintenance.AdjustDateFuturesOnly = toBool(v, cfg.Maintenance.AdjustDateFuturesOnly)
	}
	if v, ok := lookup(raw, "adjust_date.futures_only"); ok {
		cfg.Maintenance.AdjustDateFuturesOnly = toBool(v, cfg.Maintenance.AdjustDateFuturesOnly)
	}
	if v, ok := lookup(raw, "reset_added_at.adjust_date_epoch_only"); ok {
		cfg.Maintenance.AdjustDateEpochOnly = toBool(v, cfg.Maintenance.AdjustDateEpochOnly)
	}
	if v, ok := lookup(raw, "adjust_date.epoch_only"); ok {
		cfg.Maintenance.AdjustDateEpochOnly = toBool(v, cfg.Maintenance.AdjustDateEpochOnly)
	}
	if v, ok := lookup(raw, "low_poster_count.poster_threshold"); ok {
		cfg.Maintenance.LowPosterThreshold = toInt(v, cfg.Maintenance.LowPosterThreshold)
	}

	// actor / crew / tmdb_people -> people
	if v, ok := lookup(raw, "actor.cast_depth"); ok {
		cfg.People.CastDepth = toInt(v, cfg.People.CastDepth)
	}
	if v, ok := lookup(raw, "actor.top_count"); ok {
		cfg.People.TopCount = toInt(v, cfg.People.TopCount)
	}
	if v, ok := lookup(raw, "actor.job_type"); ok {
		cfg.People.JobType = toString(v)
	}
	if v, ok := lookup(raw, "actor.known_for_only"); ok {
		cfg.People.KnownForOnly = toBool(v, cfg.People.KnownForOnly)
	}
	if v, ok := lookup(raw, "actor.build_collections"); ok {
		cfg.People.BuildCollections = toBool(v, cfg.People.BuildCollections)
	}
	if v, ok := lookup(raw, "actor.num_collections"); ok {
		cfg.People.NumCollections = toInt(v, cfg.People.NumCollections)
	}
	if v, ok := lookup(raw, "actor.track_gender"); ok {
		cfg.People.TrackGender = toBool(v, cfg.People.TrackGender)
	}
	if v, ok := lookup(raw, "actor.min_gender_none"); ok {
		cfg.People.MinGenderNone = toInt(v, cfg.People.MinGenderNone)
	}
	if v, ok := lookup(raw, "actor.min_gender_female"); ok {
		cfg.People.MinGenderFemale = toInt(v, cfg.People.MinGenderFemale)
	}
	if v, ok := lookup(raw, "actor.min_gender_male"); ok {
		cfg.People.MinGenderMale = toInt(v, cfg.People.MinGenderMale)
	}
	if v, ok := lookup(raw, "actor.min_gender_nb"); ok {
		cfg.People.MinGenderNB = toInt(v, cfg.People.MinGenderNB)
	}
	if v, ok := lookup(raw, "crew.depth"); ok {
		cfg.People.CrewDepth = toInt(v, cfg.People.CrewDepth)
	}
	if v, ok := lookup(raw, "crew.count"); ok {
		cfg.People.CrewCount = toInt(v, cfg.People.CrewCount)
	}
	if v, ok := lookup(raw, "crew.target_job"); ok {
		cfg.People.CrewTargetJob = toString(v)
	}
	if v, ok := lookup(raw, "crew.show_jobs"); ok {
		cfg.People.CrewShowJobs = toBool(v, cfg.People.CrewShowJobs)
	}
	if v, ok := lookup(raw, "tmdb_people.poster_dir"); ok {
		cfg.People.TMDBPeopleDir = toString(v)
	}
	if v, ok := lookup(raw, "tmdb_people.person_depth"); ok {
		cfg.People.TMDBPersonDepth = toInt(v, cfg.People.TMDBPersonDepth)
	}

	// metadata -> metadata_export
	if v, ok := lookup(raw, "metadata.only_first_genre"); ok {
		cfg.MetadataExport.OnlyFirstGenre = toBool(v, cfg.MetadataExport.OnlyFirstGenre)
	}
	if v, ok := lookup(raw, "metadata.include_files"); ok {
		cfg.MetadataExport.IncludeFiles = toBool(v, cfg.MetadataExport.IncludeFiles)
	}
	metaField := func(key string, dst *bool) {
		if v, ok := lookup(raw, "metadata."+key); ok {
			*dst = toBool(v, *dst)
		}
	}
	metaField("include_audience_rating", &cfg.MetadataExport.Fields.AudienceRating)
	metaField("include_audio_language", &cfg.MetadataExport.Fields.AudioLanguage)
	metaField("include_collection", &cfg.MetadataExport.Fields.Collection)
	metaField("include_content_rating", &cfg.MetadataExport.Fields.ContentRating)
	metaField("include_country", &cfg.MetadataExport.Fields.Country)
	metaField("include_critic_rating", &cfg.MetadataExport.Fields.CriticRating)
	metaField("include_director", &cfg.MetadataExport.Fields.Director)
	metaField("include_edition", &cfg.MetadataExport.Fields.Edition)
	metaField("include_genre", &cfg.MetadataExport.Fields.Genre)
	metaField("include_labels", &cfg.MetadataExport.Fields.Labels)
	metaField("include_original_title", &cfg.MetadataExport.Fields.OriginalTitle)
	metaField("include_originally_available", &cfg.MetadataExport.Fields.OriginallyAvailable)
	metaField("include_producer", &cfg.MetadataExport.Fields.Producer)
	metaField("include_sort_title", &cfg.MetadataExport.Fields.SortTitle)
	metaField("include_studio", &cfg.MetadataExport.Fields.Studio)
	metaField("include_subtitle_language", &cfg.MetadataExport.Fields.SubtitleLanguage)
	metaField("include_summary", &cfg.MetadataExport.Fields.Summary)
	metaField("include_tagline", &cfg.MetadataExport.Fields.Tagline)
	metaField("include_title", &cfg.MetadataExport.Fields.Title)
	metaField("include_user_rating", &cfg.MetadataExport.Fields.UserRating)
	metaField("include_writer", &cfg.MetadataExport.Fields.Writer)

	// original_language
	if v, ok := lookup(raw, "original_language.input_files"); ok {
		cfg.OriginalLanguage.InputFiles = splitCSV(v)
	}

	cfg.Normalize()
	notes = append([]string{"Migrated legacy v1 config.yaml to clean v2 schema."}, notes...)
	return cfg, notes, nil
}

// MigrateFile reads a legacy config file, writes a backup if in-place, and saves the v2 config.
func MigrateFile(fromPath, toPath string) (*Config, []string, error) {
	data, err := os.ReadFile(fromPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", fromPath, err)
	}
	cfg, wasLegacy, notes, err := ParseBytes(data)
	if err != nil {
		return nil, nil, err
	}
	if !wasLegacy {
		notes = append(notes, "File was already in v2 format; normalized and saved.")
	}
	if toPath == "" {
		toPath = fromPath
	}
	if toPath == fromPath && wasLegacy {
		bakPath := fromPath + ".v1.bak"
		if err := os.WriteFile(bakPath, data, 0o600); err != nil {
			return nil, nil, fmt.Errorf("write backup %s: %w", bakPath, err)
		}
		notes = append(notes, fmt.Sprintf("Saved legacy backup to %s", bakPath))
	}
	if err := cfg.Save(toPath); err != nil {
		return nil, nil, err
	}
	return cfg, notes, nil
}

func lookup(m map[string]any, dotted string) (any, bool) {
	parts := strings.Split(dotted, ".")
	var cur any = m
	for _, p := range parts {
		nextMap, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := nextMap[p]
		if !exists {
			return nil, false
		}
		cur = val
	}
	return cur, true
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

func toInt(v any, def int) int {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err == nil {
			return n
		}
	}
	return def
}

func toBool(v any, def bool) bool {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case int:
		return t != 0
	case int64:
		return t != 0
	case float64:
		return t != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "yes", "y", "on":
			return true
		case "0", "false", "no", "n", "off", "":
			return false
		}
	}
	return def
}

func splitCSV(v any) []string {
	if list, ok := v.([]any); ok {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s := strings.TrimSpace(toString(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	s := toString(v)
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func splitPipe(v any) []string {
	if list, ok := v.([]any); ok {
		return splitCSV(list)
	}
	s := toString(v)
	var out []string
	for _, part := range strings.Split(s, "|") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
