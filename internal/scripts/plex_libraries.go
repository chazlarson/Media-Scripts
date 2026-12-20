package scripts

import (
	"context"
	"strings"
	"time"

	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexLibraries(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "list-libraries",
		Category:     "plex",
		Name:         "List Libraries",
		Description:  "List all Plex libraries with key, type, agent, scanner, timestamps, item count, and UUID.",
		RequiresPlex: true,
		Run:          runListLibraries,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "list-collections",
		Category:     "plex",
		Name:         "List Collections",
		Description:  "List all collections in the configured Plex libraries.",
		RequiresPlex: true,
		Run:          runListCollections,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "user-emails",
		Category:     "plex",
		Name:         "User Emails",
		Description:  "Extract usernames and email addresses for all shared Plex users.",
		RequiresPlex: true,
		Run:          runUserEmails,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "show-all-playlists",
		Category:     "plex",
		Name:         "Show All Playlists",
		Description:  "Show contents of all playlists across shared Plex users.",
		RequiresPlex: true,
		Run:          runShowAllPlaylists,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "delete-collections",
		Category:     "plex",
		Name:         "Delete Collections",
		Description:  "Delete collections from target libraries, keeping configured exceptions or filtering by substring.",
		RequiresPlex: true,
		Params: []runner.ParamSpec{
			{Key: "dry_run", Label: "Dry Run (true/false)", Placeholder: "false"},
		},
		Run: runDeleteCollections,
	})
}

func runListLibraries(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.Sections(ctx)
	if err != nil {
		return err
	}
	env.Logf("%-4s | %-24s | %-8s | %-10s | %-19s | %s", "Key", "Name", "Type", "Items", "Updated At", "UUID")
	env.Logf("%s", strings.Repeat("-", 105))
	for i, s := range sections {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		size, _ := p.SectionSize(ctx, s.Key)
		updated := time.Unix(s.UpdatedAt, 0).Format("2006-01-02 15:04:05")
		env.Logf("%-4s | %-24s | %-8s | %-10d | %-19s | %s", s.Key, s.Title, s.Type, size, updated, s.UUID)
		env.Progress(i+1, len(sections), s.Title)
		if err := env.SleepDelay(ctx); err != nil {
			return err
		}
	}
	env.Logf("Total libraries: %d", len(sections))
	return nil
}

func runListCollections(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}
	for _, sec := range sections {
		colls, err := p.Collections(ctx, sec.Key)
		if err != nil {
			env.Warnf("Failed to load collections for %s: %v", sec.Title, err)
			continue
		}
		env.Logf("=== %s (%d collections) ===", sec.Title, len(colls))
		for i, c := range colls {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Logf("  %s", c.Title)
			env.Progress(i+1, len(colls), c.Title)
		}
	}
	return nil
}

func runUserEmails(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	users, err := p.SharedUsers(ctx, "")
	if err != nil {
		return err
	}
	env.Logf("Found %d shared user(s):", len(users))
	for _, u := range users {
		name := u.Username
		if name == "" {
			name = u.Title
		}
		env.Logf("  %s - %s", name, u.Email)
	}
	return nil
}

func runShowAllPlaylists(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	info, err := p.ServerInfo(ctx)
	if err != nil {
		return err
	}
	users, err := p.SharedUsers(ctx, info.MachineIdentifier)
	if err != nil {
		return err
	}

	// Include owner first
	ownerPlaylists, err := p.Playlists(ctx)
	if err == nil && len(ownerPlaylists) > 0 {
		env.Logf("=== Server Owner (%d playlists) ===", len(ownerPlaylists))
		for _, pl := range ownerPlaylists {
			logPlaylist(ctx, env, p, "Owner", pl.Title, pl.RatingKey)
		}
	}

	for i, u := range users {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		env.Progress(i+1, len(users), u.Title)
		if u.Token == "" {
			continue
		}
		up := p.WithToken(u.Token)
		playlists, err := up.Playlists(ctx)
		if err != nil || len(playlists) == 0 {
			continue
		}
		env.Logf("=== %s (%d playlists) ===", u.Title, len(playlists))
		for _, pl := range playlists {
			logPlaylist(ctx, env, up, u.Title, pl.Title, pl.RatingKey)
		}
	}
	return nil
}

func logPlaylist(ctx context.Context, env *runner.Env, client *plex.Client, user, title, key string) {
	items, err := client.PlaylistItems(ctx, key)
	if err != nil {
		env.Warnf("  playlist %s: %v", title, err)
		return
	}
	env.Logf("  --- %s playlist: %s (%d items) ---", user, title, len(items))
	for _, it := range items {
		label := it.Title
		if it.Type == "episode" {
			label = it.GrandparentTitle + " " + it.SeasonEpisode() + " " + it.Title
		}
		env.Logf("    %-7s - %s", it.Type, label)
	}
}

func runDeleteCollections(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	keepSet := make(map[string]bool, len(env.Config.Collections.Keep))
	for _, k := range env.Config.Collections.Keep {
		keepSet[strings.TrimSpace(k)] = true
	}
	containing := env.Config.Collections.DeleteContaining
	dryRun := strings.EqualFold(env.Param("dry_run", "false"), "true")

	deleted := 0
	kept := 0
	for _, sec := range sections {
		colls, err := p.Collections(ctx, sec.Key)
		if err != nil {
			env.Warnf("Failed to load collections for %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Processing %d collections in %s...", len(colls), sec.Title)
		for i, c := range colls {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(colls), c.Title)
			if keepSet[c.Title] {
				env.Logf("  keeping: %s", c.Title)
				kept++
				continue
			}
			if containing != "" && !strings.Contains(c.Title, containing) {
				kept++
				continue
			}
			if dryRun {
				env.Logf("  [DRY RUN] would delete: %s", c.Title)
			} else {
				if err := p.DeleteCollection(ctx, c.RatingKey); err != nil {
					env.Warnf("  failed to delete %s: %v", c.Title, err)
				} else {
					env.Logf("  deleted: %s", c.Title)
					deleted++
				}
			}
			if err := env.SleepDelay(ctx); err != nil {
				return err
			}
		}
	}
	env.Logf("Done: deleted=%d kept=%d (dry_run=%v)", deleted, kept, dryRun)
	return nil
}
