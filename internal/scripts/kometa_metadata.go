package scripts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
	"gopkg.in/yaml.v3"
)

func registerKometaMetadata(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "metadata-extractor",
		Category:     "kometa",
		Name:         "Metadata Extractor",
		Description:  "Back up all Plex library metadata (movies, shows, seasons, episodes, and optional artwork) into Kometa-compatible metadata YAML files.",
		RequiresPlex: true,
		Run:          runMetadataExtractor,
	})
}

func joinTags(tags []plex.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if t.Tag != "" {
			out = append(out, t.Tag)
		}
	}
	return out
}

func runMetadataExtractor(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	cfg := env.Config.MetadataExport
	f := cfg.Fields

	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	downloadAsset := func(libTitle string, it plex.Item, relURL, filename string) string {
		if !cfg.IncludeFiles || relURL == "" {
			return ""
		}
		ids := it.ExtractIDs()
		folder := fmt.Sprintf("NO-MATCH-%s", it.RatingKey)
		if ids.IMDB != "" {
			folder = fmt.Sprintf("imdb-%s-%s", ids.IMDB, it.RatingKey)
		} else if ids.TMDB != "" {
			folder = fmt.Sprintf("tmdb-%s-%s", ids.TMDB, it.RatingKey)
		} else if ids.TVDB != "" {
			folder = fmt.Sprintf("tvdb-%s-%s", ids.TVDB, it.RatingKey)
		}
		dir := env.ResolvePath(filepath.Join("metadata-items", media.SanitizeFilename(libTitle), folder))
		_ = os.MkdirAll(dir, 0o755)
		data, err := p.DownloadMedia(ctx, relURL)
		if err != nil {
			return ""
		}
		dest := filepath.Join(dir, filename)
		if os.WriteFile(dest, data, 0o644) != nil {
			return ""
		}
		return dest
	}

	extractCommon := func(libTitle string, it plex.Item) map[string]any {
		m := map[string]any{}
		if f.Title && it.Title != "" {
			m["title"] = it.Title
		}
		if f.SortTitle && it.TitleSort != "" {
			m["sort_title"] = it.TitleSort
		}
		if f.OriginalTitle && it.OriginalTitle != "" {
			m["original_title"] = it.OriginalTitle
		}
		if f.OriginallyAvailable && it.OriginallyAvailableAt != "" {
			m["originally_available"] = it.OriginallyAvailableAt
		}
		if f.ContentRating && it.ContentRating != "" {
			m["content_rating"] = it.ContentRating
		}
		if f.Studio && it.Studio != "" {
			m["studio"] = it.Studio
		}
		if f.Tagline && it.Tagline != "" {
			m["tagline"] = it.Tagline
		}
		if f.Summary && it.Summary != "" {
			m["summary"] = it.Summary
		}
		if f.Edition && it.EditionTitle != "" {
			m["edition"] = it.EditionTitle
		}
		if f.CriticRating && it.Rating > 0 {
			m["critic_rating"] = it.Rating
		}
		if f.AudienceRating && it.AudienceRating > 0 {
			m["audience_rating"] = it.AudienceRating
		}
		if f.UserRating && it.UserRating > 0 {
			m["user_rating"] = it.UserRating
		}
		if f.Genre && len(it.Genres) > 0 {
			gs := joinTags(it.Genres)
			if cfg.OnlyFirstGenre && len(gs) > 0 {
				m["genre"] = gs[0]
			} else {
				m["genre"] = gs
			}
		}
		if f.Country && len(it.Countries) > 0 {
			m["country"] = joinTags(it.Countries)
		}
		if f.Director && len(it.Directors) > 0 {
			m["director"] = joinTags(it.Directors)
		}
		if f.Writer && len(it.Writers) > 0 {
			m["writer"] = joinTags(it.Writers)
		}
		if f.Producer && len(it.Producers) > 0 {
			m["producer"] = joinTags(it.Producers)
		}
		if f.Labels && len(it.Labels) > 0 {
			m["label"] = joinTags(it.Labels)
		}
		if f.Collection && len(it.Collections) > 0 {
			m["collection"] = joinTags(it.Collections)
		}

		if it.Type == "movie" || it.Type == "show" {
			ids := it.ExtractIDs()
			match := map[string]any{}
			if it.Type == "movie" {
				if ids.IMDB != "" {
					match["mapping_id"] = ids.IMDB
				} else if ids.TMDB != "" {
					match["mapping_id"] = ids.TMDB
				}
				if it.EditionTitle == "" {
					match["blank_edition"] = true
				} else {
					match["edition"] = it.EditionTitle
				}
			} else {
				if ids.IMDB != "" {
					match["mapping_id"] = ids.IMDB
				} else if ids.TVDB != "" {
					match["mapping_id"] = ids.TVDB
				}
			}
			if _, ok := match["mapping_id"]; !ok {
				match["title"] = it.Title
				match["year"] = it.Year
			}
			m["match"] = match
		}

		if pPath := downloadAsset(libTitle, it, it.Thumb, "poster.jpg"); pPath != "" {
			m["file_poster"] = pPath
		}
		if bPath := downloadAsset(libTitle, it, it.Art, "background.jpg"); bPath != "" {
			m["file_background"] = bPath
		}
		if sPath := downloadAsset(libTitle, it, it.SquareArtURL(), "square.jpg"); sPath != "" {
			m["file_square"] = sPath
		}
		return m
	}

	for _, sec := range sections {
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		metaMap := map[string]any{}
		env.Logf("Extracting metadata for %d item(s) in %s...", len(items), sec.Title)

		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			key := fmt.Sprintf("%s (%d)", it.Title, it.Year)
			entry := extractCommon(sec.Title, it)

			if sec.Type == "show" {
				seasons, _ := p.Children(ctx, it.RatingKey)
				seasonsMap := map[int]any{}
				for _, s := range seasons {
					sEntry := extractCommon(sec.Title, s)
					eps, _ := p.Children(ctx, s.RatingKey)
					epsMap := map[int]any{}
					for _, ep := range eps {
						epsMap[ep.Index] = extractCommon(sec.Title, ep)
					}
					if len(epsMap) > 0 {
						sEntry["episodes"] = epsMap
					}
					seasonsMap[s.Index] = sEntry
				}
				if len(seasonsMap) > 0 {
					entry["seasons"] = seasonsMap
				}
			}
			metaMap[key] = entry
		}

		out := map[string]any{"metadata": metaMap}
		raw, err := yaml.Marshal(out)
		if err != nil {
			return err
		}
		safeLib := strings.TrimSpace(media.SanitizeFilename(sec.Title))
		outPath := env.ResolvePath(fmt.Sprintf("metadata-%s.yml", safeLib))
		if err := os.WriteFile(outPath, raw, 0o644); err != nil {
			return err
		}
		env.Logf("Wrote %s (%d entries)", outPath, len(metaMap))
	}
	return nil
}
