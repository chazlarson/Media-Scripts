package scripts

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/chazlarson/media-scripts/internal/db"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexIDs(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "grab-all-ids",
		Aliases:      []string{"grab-all-IDs"},
		Category:     "plex",
		Name:         "Grab All IDs",
		Description:  "Store Plex GUID, IMDb, TMDB, and TVDB IDs for all items in target libraries into ids.sqlite and changes.txt.",
		RequiresPlex: true,
		Run:          runGrabAllIDs,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "grab-all-info",
		Category:     "plex",
		Name:         "Grab All Info",
		Description:  "Collect Plex GUID, external IDs, title, and year into ids.sqlite with change tracking.",
		RequiresPlex: true,
		Run:          runGrabAllIDs,
	})

	reg.Register(&runner.ScriptDef{
		ID:          "import-ids",
		Aliases:     []string{"import-IDs"},
		Category:    "plex",
		Name:        "Import IDs",
		Description: "Import previously exported changes.txt records into ids.sqlite.",
		Params: []runner.ParamSpec{
			{Key: "changes_file", Label: "Changes File", Default: "changes.txt", Placeholder: "changes.txt"},
		},
		Run: runImportIDs,
	})
}

func runGrabAllIDs(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	store, err := db.Open(env.ResolvePath("ids.sqlite"))
	if err != nil {
		return err
	}
	defer store.Close()

	changePath := env.ResolvePath("changes.txt")
	cf, err := os.Create(changePath)
	if err != nil {
		return err
	}
	defer cf.Close()

	startCount, _ := store.CountIDs()
	fmt.Fprintf(cf, "start: %d records\n", startCount)
	env.Logf("Starting with %d records in ids.sqlite", startCount)

	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	completed, err := store.CompletedGUIDs()
	if err != nil {
		return err
	}

	newCount, updatedCount := 0, 0
	for _, sec := range sections {
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Scanning %d %s(s) in %s...", len(items), sec.Type, sec.Title)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			if it.Type == "collection" {
				continue
			}
			guid := it.PlexGUIDHash()
			if guid == "" || completed[guid] {
				continue
			}
			ids := it.ExtractIDs()
			rec := db.IDRecord{
				GUID:     guid,
				IMDB:     ids.IMDB,
				TMDB:     ids.TMDB,
				TVDB:     ids.TVDB,
				Title:    it.Title,
				Year:     it.Year,
				Type:     sec.Type,
				Complete: ids.IMDB != "" && ids.TMDB != "" && ids.TVDB != "",
			}
			action, err := store.UpsertID(rec)
			if err != nil {
				env.Warnf("  upsert %s: %v", it.Title, err)
				continue
			}
			if action == "new" || action == "updated" {
				if action == "new" {
					newCount++
				} else {
					updatedCount++
				}
				if raw, err := json.Marshal(rec); err == nil {
					fmt.Fprintf(cf, "%s - %s\n", action, string(raw))
				}
			}
		}
	}

	endCount, _ := store.CountIDs()
	fmt.Fprintf(cf, "end: %d records\n", endCount)
	env.Logf("Done! NEW: %d, UPDATED: %d (total records: %d). Wrote %s", newCount, updatedCount, endCount, changePath)
	return nil
}

func runImportIDs(ctx context.Context, env *runner.Env) error {
	store, err := db.Open(env.ResolvePath("ids.sqlite"))
	if err != nil {
		return err
	}
	defer store.Close()

	changePath := env.ResolvePath(env.Param("changes_file", "changes.txt"))
	f, err := os.Open(changePath)
	if err != nil {
		return fmt.Errorf("open %s: %w", changePath, err)
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return err
	}

	imported := 0
	for i, line := range lines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		env.Progress(i+1, len(lines), "Importing")
		parts := strings.SplitN(strings.TrimSpace(line), " - ", 2)
		if len(parts) != 2 {
			continue
		}
		payloadStr := strings.TrimSpace(parts[1])
		// Support both JSON (v2) and Python single-quoted dict literals (legacy v1)
		var rec db.IDRecord
		if err := json.Unmarshal([]byte(payloadStr), &rec); err != nil {
			normalized := strings.ReplaceAll(payloadStr, "'", `"`)
			normalized = strings.ReplaceAll(normalized, ": None", ": null")
			normalized = strings.ReplaceAll(normalized, ": True", ": true")
			normalized = strings.ReplaceAll(normalized, ": False", ": false")
			if err2 := json.Unmarshal([]byte(normalized), &rec); err2 != nil {
				env.Warnf("Skipping unparseable line %d: %v", i+1, err2)
				continue
			}
		}
		if rec.GUID == "" {
			continue
		}
		rec.Complete = rec.IMDB != "" && rec.TMDB != "" && rec.TVDB != "" && rec.Year > 0
		if _, err := store.UpsertID(rec); err != nil {
			env.Warnf("Upsert failed for %s: %v", rec.GUID, err)
			continue
		}
		imported++
	}
	env.Logf("Imported %d record(s) from %s into ids.sqlite.", imported, changePath)
	return nil
}
