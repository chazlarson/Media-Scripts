package scripts

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexDiagnostics(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "check-square-art",
		Category:     "plex",
		Name:         "Check Square Art",
		Description:  "Report posters, backgrounds, logos, and Plex square-art availability in target libraries.",
		RequiresPlex: true,
		Params: []runner.ParamSpec{
			{Key: "sample_size", Label: "Sample Size (0 = all)", Default: "25", Placeholder: "25"},
		},
		Run: runCheckSquareArt,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "list-low-poster-counts",
		Category:     "plex",
		Name:         "List Low Poster Counts",
		Description:  "Report items that have fewer than the configured poster threshold in Plex.",
		RequiresPlex: true,
		Run:          runListLowPosterCounts,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "list-item-ids",
		Category:     "plex",
		Name:         "List Item IDs",
		Description:  "List TMDB, TVDB, and IMDb IDs for items in configured libraries and/or collections.",
		RequiresPlex: true,
		Run:          runListItemIDs,
	})
}

func runCheckSquareArt(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sampleSize := 25
	if v := env.Param("sample_size", "25"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			sampleSize = n
		}
	}

	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			env.Logf("Skipping %s (%s); unsupported library type", sec.Title, sec.Type)
			continue
		}
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		if sampleSize > 0 && len(items) > sampleSize {
			items = items[:sampleSize]
		}

		var withPosters, withBGs, withLogos, withSquares, withCurrentSquare int
		var examples []string
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), fmt.Sprintf("%s: %s", sec.Title, it.Title))
			if posters, err := p.ArtworkList(ctx, it.RatingKey, "posters"); err == nil && len(posters) > 0 {
				withPosters++
			}
			if arts, err := p.ArtworkList(ctx, it.RatingKey, "arts"); err == nil && len(arts) > 0 {
				withBGs++
			}
			if logos, err := p.ArtworkList(ctx, it.RatingKey, "clearLogo"); err == nil && len(logos) > 0 {
				withLogos++
			}
			if squares, err := p.ArtworkList(ctx, it.RatingKey, "squareArt"); err == nil && len(squares) > 0 {
				withSquares++
				if len(examples) < 5 {
					examples = append(examples, fmt.Sprintf("%s (%d)", it.Title, len(squares)))
				}
			}
			if it.SquareArtURL() != "" {
				withCurrentSquare++
			}
		}

		total := len(items)
		env.Logf("LIBRARY: %s (%s) sampled=%d", sec.Title, sec.Type, total)
		env.Logf("  posters:            %d/%d", withPosters, total)
		env.Logf("  backgrounds:        %d/%d", withBGs, total)
		env.Logf("  logos:              %d/%d", withLogos, total)
		env.Logf("  square_art_list:    %d/%d", withSquares, total)
		env.Logf("  current_square_url: %d/%d", withCurrentSquare, total)
		if len(examples) > 0 {
			env.Logf("  square art examples: %s", strings.Join(examples, ", "))
		}
	}
	return nil
}

func runListLowPosterCounts(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	threshold := env.Config.Maintenance.LowPosterThreshold
	if threshold <= 0 {
		threshold = 10
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Scanning %d items in %s (threshold < %d posters)...", len(items), sec.Title, threshold)
		low := 0
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			posters, err := p.ArtworkList(ctx, it.RatingKey, "posters")
			if err != nil {
				env.Warnf("  %s: %v", it.Title, err)
				continue
			}
			if len(posters) < threshold {
				env.Logf("  %s: %d poster(s)", it.Title, len(posters))
				low++
			}
		}
		env.Logf("Found %d/%d items below threshold in %s.", low, len(items), sec.Title)
	}
	return nil
}

func runListItemIDs(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	cfg := env.Config.ItemIDs

	formatIDs := func(libType string, it plex.Item) string {
		ids := it.ExtractIDs()
		imdb := ids.IMDB
		if imdb == "" {
			imdb = "N/A"
		}
		if libType == "movie" {
			tmdb := ids.TMDB
			if tmdb == "" {
				tmdb = "N/A"
			}
			return fmt.Sprintf("TMDb: %7s | IMDb: %10s | %s", tmdb, imdb, it.Title)
		}
		tvdb := ids.TVDB
		if tvdb == "" {
			tvdb = "N/A"
		}
		return fmt.Sprintf("TVDb: %6s | IMDb: %10s | %s", tvdb, imdb, it.Title)
	}

	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		if cfg.IncludeCollectionMembers {
			colls, err := p.Collections(ctx, sec.Key)
			if err == nil {
				for _, c := range colls {
					cItems, err := p.CollectionItems(ctx, c.RatingKey)
					if err != nil {
						continue
					}
					for idx, ci := range cItems {
						env.Logf("Collection: %s [%d/%d] | %s", c.Title, idx+1, len(cItems), formatIDs(sec.Type, ci))
					}
				}
			}
		}
		if cfg.OnlyCollectionMembers {
			continue
		}

		if len(cfg.Collections) > 0 {
			for _, cname := range cfg.Collections {
				items, err := p.SectionItems(ctx, sec.Key, map[string]string{"collection": cname})
				if err != nil {
					env.Warnf("Collection %s in %s: %v", cname, sec.Title, err)
					continue
				}
				for i, it := range items {
					env.Progress(i+1, len(items), it.Title)
					env.Logf("[%d/%d] %s", i+1, len(items), formatIDs(sec.Type, it))
				}
			}
		} else {
			items, err := p.SectionItems(ctx, sec.Key, nil)
			if err != nil {
				env.Warnf("Failed loading %s: %v", sec.Title, err)
				continue
			}
			env.Logf("=== %s (%d items) ===", sec.Title, len(items))
			for i, it := range items {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i+1, len(items), it.Title)
				env.Logf("[%d/%d] %s", i+1, len(items), formatIDs(sec.Type, it))
			}
		}
	}
	return nil
}
