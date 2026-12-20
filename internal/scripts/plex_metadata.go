package scripts

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexMetadata(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "refresh-metadata",
		Category:     "plex",
		Name:         "Refresh Metadata",
		Description:  "Refresh Plex metadata individually for items in target libraries (optionally 1970-01-01 dates only).",
		RequiresPlex: true,
		Run:          runRefreshMetadata,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "rematch-items",
		Category:     "plex",
		Name:         "Rematch Items",
		Description:  "Automatically rematch unmatched (or all) items across Plex metadata agents.",
		RequiresPlex: true,
		Run:          runRematchItems,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "reverse-genres",
		Category:     "plex",
		Name:         "Reverse Genres",
		Description:  "Reverse the genre tag order on every item in target Plex libraries.",
		RequiresPlex: true,
		Run:          runReverseGenres,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "set-user-rating",
		Category:     "plex",
		Name:         "Set User Rating",
		Description:  "Set audience, critic, and user ratings on the first item of a test library (or specified rating).",
		RequiresPlex: true,
		Params: []runner.ParamSpec{
			{Key: "library", Label: "Library Name (optional)", Placeholder: "defaults to maintenance.set_rating_library or first configured library"},
			{Key: "rating", Label: "Rating 0.0-10.0 (blank = random)", Placeholder: "random"},
		},
		Run: runSetUserRating,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "adjust-added-dates",
		Category:     "plex",
		Name:         "Adjust Added Dates",
		Description:  "Fix broken addedAt and originallyAvailableAt dates in Plex using TMDB release/air dates.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runAdjustAddedDates,
	})
}

func runRefreshMetadata(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	only1970 := env.Config.Maintenance.Refresh1970Only
	for _, sec := range sections {
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Refreshing %d items in %s (refresh_1970_only=%v)...", len(items), sec.Title, only1970)
		refreshed := 0
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			if only1970 && it.OriginallyAvailableAt != "1970-01-01" {
				continue
			}
			var lastErr error
			for attempt := 1; attempt <= 5; attempt++ {
				if lastErr = p.RefreshItem(ctx, it.RatingKey); lastErr == nil {
					refreshed++
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			if lastErr != nil {
				env.Warnf("  failed refreshing %s: %v", it.Title, lastErr)
			}
			if err := env.SleepDelay(ctx); err != nil {
				return err
			}
		}
		env.Logf("Refreshed %d items in %s.", refreshed, sec.Title)
	}
	return nil
}

func runRematchItems(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	unmatchedOnly := env.Config.Maintenance.RematchUnmatchedOnly

	for _, sec := range sections {
		var filters map[string]string
		if unmatchedOnly {
			filters = map[string]string{"unmatched": "1"}
		}
		items, err := p.SectionItems(ctx, sec.Key, filters)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		agents := []string{"tv.plex.agents.movie", "com.plexapp.agents.imdb", "com.plexapp.agents.themoviedb"}
		if sec.Type == "show" {
			agents = []string{"tv.plex.agents.series", "com.plexapp.agents.thetvdb"}
		}
		env.Logf("Rematching %d items in %s (unmatched_only=%v)...", len(items), sec.Title, unmatchedOnly)
		matched := 0
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			done := false
			for _, agt := range agents {
				matches, err := p.SearchMatches(ctx, it.RatingKey, agt)
				if err != nil || len(matches) == 0 {
					continue
				}
				if err := p.ApplyMatch(ctx, it.RatingKey, matches[0].GUID, matches[0].Name); err == nil {
					env.Logf("  matched %s -> %s (%s)", it.Title, matches[0].Name, agt)
					matched++
					done = true
					break
				}
			}
			if !done {
				env.Warnf("  no match found for %s", it.Title)
			}
		}
		env.Logf("Matched %d/%d items in %s.", matched, len(items), sec.Title)
	}
	return nil
}

func runReverseGenres(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	for _, sec := range sections {
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		secID, _ := strconv.Atoi(sec.Key)
		typeCode := plex.TypeCode(sec.Type)
		env.Logf("Reversing genres for %d items in %s...", len(items), sec.Title)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			if len(it.Genres) < 2 {
				continue
			}
			var oldNames []string
			for _, g := range it.Genres {
				oldNames = append(oldNames, g.Tag)
			}
			// Remove existing genres
			if err := p.EditItem(ctx, secID, typeCode, it.RatingKey, map[string]string{
				"genre[].tag.tag-": strings.Join(oldNames, ","),
			}); err != nil {
				env.Warnf("  remove genres failed on %s: %v", it.Title, err)
				continue
			}
			// Re-add in reverse order
			params := map[string]string{}
			for idx := 0; idx < len(oldNames); idx++ {
				rev := oldNames[len(oldNames)-1-idx]
				params[fmt.Sprintf("genre[%d].tag.tag", idx)] = rev
			}
			if err := p.EditItem(ctx, secID, typeCode, it.RatingKey, params); err != nil {
				env.Warnf("  add reversed genres failed on %s: %v", it.Title, err)
			} else {
				env.Debugf("  reversed genres on %s", it.Title)
			}
		}
	}
	return nil
}

func runSetUserRating(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	libName := env.Param("library", env.Config.Maintenance.SetRatingLibrary)
	if libName == "" && len(env.Config.Plex.Libraries) > 0 {
		libName = env.Config.Plex.Libraries[0]
	}
	sections, err := p.TargetSections(ctx, []string{libName})
	if err != nil {
		return err
	}
	sec := sections[0]
	items, err := p.SectionItems(ctx, sec.Key, nil)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("library %s has no items", sec.Title)
	}
	item := items[0]
	ratingVal := math.Round(rand.Float64()*100) / 10
	if raw := env.Param("rating", ""); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return fmt.Errorf("invalid rating %q: %w", raw, err)
		}
		ratingVal = parsed
	}

	secID, _ := strconv.Atoi(sec.Key)
	typeCode := plex.TypeCode(sec.Type)
	env.Logf("Working with %q in %s (setting ratings to %.1f)", item.Title, sec.Title, ratingVal)
	env.Logf("Before: audience=%.1f critic=%.1f user=%.1f", item.AudienceRating, item.Rating, item.UserRating)

	ratingStr := fmt.Sprintf("%.1f", ratingVal)
	if err := p.EditItem(ctx, secID, typeCode, item.RatingKey, map[string]string{
		"audienceRating.value": ratingStr,
		"rating.value":         ratingStr,
	}); err != nil {
		return err
	}
	if err := p.EditUserRating(ctx, item.RatingKey, ratingVal); err != nil {
		return err
	}

	reloaded, err := p.GetItem(ctx, item.RatingKey)
	if err == nil {
		env.Logf("After:  audience=%.1f critic=%.1f user=%.1f", reloaded.AudienceRating, reloaded.Rating, reloaded.UserRating)
	}
	return nil
}

func runAdjustAddedDates(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	futuresOnly := env.Config.Maintenance.AdjustDateFuturesOnly
	epochOnly := env.Config.Maintenance.AdjustDateEpochOnly
	todayStr := time.Now().Format("2006-01-02")

	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		var filters map[string]string
		if futuresOnly {
			filters = map[string]string{"addedAt>>": todayStr}
		}
		items, err := p.SectionItems(ctx, sec.Key, filters)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		secID, _ := strconv.Atoi(sec.Key)
		env.Logf("Checking %d items in %s (futures_only=%v, epoch_only=%v)...", len(items), sec.Title, futuresOnly, epochOnly)

		updated := 0
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)

			if epochOnly && it.OriginallyAvailableAt != "1970-01-01" {
				continue
			}
			ids := it.ExtractIDs()
			if ids.TMDB == "" {
				continue
			}

			var releaseDateStr string
			if sec.Type == "movie" {
				m, err := tm.Movie(ctx, ids.TMDB)
				if err != nil {
					env.Warnf("  TMDB movie %s (%s): %v", it.Title, ids.TMDB, err)
					continue
				}
				releaseDateStr = m.ReleaseDate
			} else {
				s, err := tm.TVShow(ctx, ids.TMDB)
				if err != nil {
					env.Warnf("  TMDB show %s (%s): %v", it.Title, ids.TMDB, err)
					continue
				}
				releaseDateStr = s.FirstAirDate
			}

			relTime, err := time.Parse("2006-01-02", releaseDateStr)
			if err != nil {
				continue
			}
			addedTime := time.Unix(it.AddedAt, 0)
			params := map[string]string{}
			if math.Abs(addedTime.Sub(relTime).Hours()) > 24 {
				params["addedAt.value"] = strconv.FormatInt(relTime.Unix(), 10)
			}
			if it.OriginallyAvailableAt != releaseDateStr {
				params["originallyAvailableAt.value"] = releaseDateStr
			}
			if len(params) > 0 {
				if err := p.EditItem(ctx, secID, plex.TypeCode(sec.Type), it.RatingKey, params); err != nil {
					env.Warnf("  update %s failed: %v", it.Title, err)
				} else {
					env.Logf("  updated %s -> %s", it.Title, releaseDateStr)
					updated++
				}
			}
		}
		env.Logf("Updated %d items in %s.", updated, sec.Title)
	}
	return nil
}
