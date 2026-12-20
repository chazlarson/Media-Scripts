package scripts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/runner"
	"gopkg.in/yaml.v3"
)

func registerKometaCollections(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "extract-collections",
		Category:     "kometa",
		Name:         "Extract Collections",
		Description:  "Export Plex collections and their posters/backgrounds into Kometa-compatible YAML files.",
		RequiresPlex: true,
		Run:          runExtractCollections,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "top-n-actor-coll",
		Category:     "kometa",
		Name:         "Top-N Actor Collections",
		Description:  "Generate a Kometa people-collections YAML file for the top N actors in each configured library.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runTopNActorColl,
	})
}

func sortOrderText(code string) string {
	switch code {
	case "0":
		return "release"
	case "1":
		return "alpha"
	case "2":
		return "custom"
	default:
		return "release"
	}
}

func runExtractCollections(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	cfgDir, err := env.EnsureDir("config")
	if err != nil {
		return err
	}

	for _, sec := range sections {
		safeLib := media.SanitizeFilename(sec.Title)
		colls, err := p.Collections(ctx, sec.Key)
		if err != nil {
			env.Warnf("Failed loading collections for %s: %v", sec.Title, err)
			continue
		}
		if len(colls) == 0 {
			env.Logf("%s has no collections to export", sec.Title)
			continue
		}

		artDir := filepath.Join(cfgDir, safeLib+"-artwork")
		bgDir := filepath.Join(cfgDir, safeLib+"-background")
		_ = os.MkdirAll(artDir, 0o755)
		_ = os.MkdirAll(bgDir, 0o755)

		out := map[string]any{
			"collections": map[string]any{},
		}
		collsMap := out["collections"].(map[string]any)

		env.Logf("Exporting %d collection(s) from %s...", len(colls), sec.Title)
		for i, c := range colls {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(colls), c.Title)
			safeTitle := media.SanitizeFilename(c.Title)

			entry := map[string]any{
				"sort_title":       c.TitleSort,
				"collection_order": sortOrderText(string(c.CollectionSort)),
			}
			if c.Summary != "" {
				entry["summary"] = c.Summary
			}
			if c.Thumb != "" {
				if data, err := p.DownloadMedia(ctx, c.Thumb); err == nil {
					ext := media.DetectImageExt(data)
					if ext == "" {
						ext = ".png"
					}
					fp := filepath.Join(artDir, safeTitle+ext)
					if os.WriteFile(fp, data, 0o644) == nil {
						entry["file_poster"] = "./" + filepath.ToSlash(filepath.Join("config", safeLib+"-artwork", safeTitle+ext))
					}
				}
			}
			if c.Art != "" {
				if data, err := p.DownloadMedia(ctx, c.Art); err == nil {
					ext := media.DetectImageExt(data)
					if ext == "" {
						ext = ".png"
					}
					fp := filepath.Join(bgDir, safeTitle+ext)
					if os.WriteFile(fp, data, 0o644) == nil {
						entry["file_background"] = "./" + filepath.ToSlash(filepath.Join("config", safeLib+"-background", safeTitle+ext))
					}
				}
			}

			items, _ := p.CollectionItems(ctx, c.RatingKey)
			titles := make([]string, 0, len(items))
			for _, it := range items {
				titles = append(titles, it.Title)
			}
			entry["plex_search"] = map[string]any{
				"any": map[string]any{
					"title.is": titles,
				},
			}
			collsMap[c.Title] = entry
		}

		ymlPath := filepath.Join(cfgDir, safeLib+"-existing.yml")
		raw, err := yaml.Marshal(out)
		if err != nil {
			return err
		}
		if err := os.WriteFile(ymlPath, append([]byte("---\n"), raw...), 0o644); err != nil {
			return err
		}
		env.Logf("Wrote %s", ymlPath)
	}
	return nil
}

const topNActorTemplateHeader = `######################################################
#               People Collections                   #
######################################################
templates:
  Person:
    smart_filter:
      any:
        actor: tmdb
        director: tmdb
        writer: tmdb
        producer: tmdb
      sort_by: year.asc
      validate: false
    tmdb_person: <<person>>
    sort_title: +9_<<collection_name>>
    schedule: weekly(monday)
    collection_order: release
    collection_mode: hide

collections:
`

func runTopNActorColl(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	cfg := env.Config.People
	castDepth := cfg.CastDepth
	if castDepth <= 0 {
		castDepth = 20
	}
	topCount := cfg.TopCount
	if topCount <= 0 {
		topCount = 10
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
		actors := map[string]int{}
		env.Logf("Scanning %d items in %s for top %d actors...", len(items), sec.Title, topCount)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			ids := it.ExtractIDs()
			if ids.TMDB == "" {
				continue
			}
			cr, err := tm.Credits(ctx, sec.Type, ids.TMDB)
			if err != nil {
				continue
			}
			seen := map[string]bool{}
			limit := len(cr.Cast)
			if limit > castDepth {
				limit = castDepth
			}
			for _, a := range cr.Cast[:limit] {
				if a.KnownForDepartment != "Acting" {
					continue
				}
				k := fmt.Sprintf("%d-%s", a.ID, a.Name)
				if !seen[k] {
					actors[k]++
					seen[k] = true
				}
			}
		}

		sorted := sortCounts(actors)
		if len(sorted) > topCount {
			sorted = sorted[:topCount]
		}
		var sb strings.Builder
		sb.WriteString(topNActorTemplateHeader)
		for _, e := range sorted {
			parts := strings.SplitN(e.Key, "-", 2)
			if len(parts) != 2 {
				continue
			}
			env.Logf("  %4d  %s (TMDB %s)", e.Count, parts[1], parts[0])
			sb.WriteString(fmt.Sprintf("  %s:\n    template: {name: Person, person: %s}\n", parts[1], parts[0]))
		}
		outPath := env.ResolvePath(fmt.Sprintf("%s Top %d Actors.yml", media.SanitizeFilename(sec.Title), topCount))
		if err := os.WriteFile(outPath, []byte(sb.String()), 0o644); err != nil {
			return err
		}
		env.Logf("Wrote %s", outPath)
	}
	return nil
}
