package scripts

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexStatus(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "grab-all-status",
		Category:     "plex",
		Name:         "Grab All Status",
		Description:  "Export watched status for the server owner and all shared users across libraries to status.txt.",
		RequiresPlex: true,
		Run:          runGrabAllStatus,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "apply-all-status",
		Category:     "plex",
		Name:         "Apply All Status",
		Description:  "Apply watched status from status.txt to the target Plex server across users and mapped libraries.",
		RequiresPlex: true,
		Params: []runner.ParamSpec{
			{Key: "status_file", Label: "Status File", Default: "status.txt", Placeholder: "status.txt"},
			{Key: "dry_run", Label: "Dry Run (true/false)", Placeholder: "false"},
		},
		Run: runApplyAllStatus,
	})
}

func runGrabAllStatus(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	info, err := p.ServerInfo(ctx)
	if err != nil {
		return err
	}
	acct, err := p.MyPlexAccountInfo(ctx)
	ownerName := env.Config.StatusSync.PlexOwner
	if err == nil && acct.Username != "" {
		ownerName = acct.Username
	}
	if ownerName == "" {
		ownerName = "owner"
	}

	var lines []string
	collectForClient := func(username string, client *plex.Client) {
		env.Logf("=== Collecting watched status for %s ===", username)
		sections, err := client.Sections(ctx)
		if err != nil {
			env.Warnf("  sections failed for %s: %v", username, err)
			return
		}
		for _, sec := range sections {
			if ctx.Err() != nil {
				return
			}
			if sec.Type != "movie" && sec.Type != "show" {
				continue
			}
			items, err := client.SectionItems(ctx, sec.Key, nil)
			if err != nil {
				env.Warnf("  items failed for %s/%s: %v", username, sec.Title, err)
				continue
			}
			if sec.Type == "movie" {
				for _, m := range items {
					if m.ViewCount > 0 {
						cr := m.ContentRating
						if cr == "" {
							cr = "NONE"
						}
						lines = append(lines, fmt.Sprintf("%s\tmovie\t%s\t%s\t%d\t%s", username, sec.Title, m.Title, m.Year, cr))
					}
				}
			} else if sec.Type == "show" {
				for _, sh := range items {
					if sh.ViewedLeafCount <= 0 {
						continue
					}
					eps, err := client.AllLeaves(ctx, sh.RatingKey, nil)
					if err != nil {
						continue
					}
					for _, ep := range eps {
						if ep.ViewCount > 0 {
							lines = append(lines, fmt.Sprintf("%s\tshow\t%s\t%s\t%s\t%s",
								username, sec.Title, ep.GrandparentTitle, ep.SeasonEpisode(), ep.Title))
						}
					}
				}
			}
		}
	}

	collectForClient(ownerName, p)

	users, err := p.SharedUsers(ctx, info.MachineIdentifier)
	if err != nil {
		env.Warnf("Could not fetch shared users: %v", err)
	} else {
		for i, u := range users {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(users), u.Title)
			if u.Token == "" {
				env.Warnf("  no server token for %s; skipping", u.Title)
				continue
			}
			name := u.Title
			if name == "" {
				name = u.Username
			}
			collectForClient(name, p.WithToken(u.Token))
		}
	}

	outPath := env.ResolvePath("status.txt")
	if err := os.WriteFile(outPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	env.Logf("Saved %d watched entries to %s", len(lines), outPath)
	return nil
}

var seRegex = regexp.MustCompile(`(?i)^s(\d+)e(\d+)$`)

func runApplyAllStatus(ctx context.Context, env *runner.Env) error {
	targetURL := env.Config.StatusSync.TargetPlexURL
	targetToken := env.Config.StatusSync.TargetPlexToken
	if targetURL == "" {
		targetURL = env.Config.Plex.URL
	}
	if targetToken == "" {
		targetToken = env.Config.Plex.Token
	}
	if targetURL == "" || targetToken == "" {
		return fmt.Errorf("target Plex URL and token must be configured")
	}

	baseClient := plex.NewClient(targetURL, targetToken, env.Config.Plex.TimeoutSeconds, env.Config.Plex.SkipVerifySSL, env.Config.Plex.ClientIdentifier)
	info, err := baseClient.ServerInfo(ctx)
	if err != nil {
		return err
	}
	users, _ := baseClient.SharedUsers(ctx, info.MachineIdentifier)
	userTokens := map[string]string{}
	for _, u := range users {
		if u.Title != "" && u.Token != "" {
			userTokens[strings.ToLower(u.Title)] = u.Token
		}
		if u.Username != "" && u.Token != "" {
			userTokens[strings.ToLower(u.Username)] = u.Token
		}
	}

	owner := strings.ToLower(env.Config.StatusSync.TargetPlexOwner)
	if owner == "" {
		owner = strings.ToLower(env.Config.StatusSync.PlexOwner)
	}
	dryRun := strings.EqualFold(env.Param("dry_run", "false"), "true")

	statusPath := env.ResolvePath(env.Param("status_file", "status.txt"))
	f, err := os.Open(statusPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", statusPath, err)
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			lines = append(lines, sc.Text())
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}

	libMap := env.Config.StatusSync.LibraryMap
	marked := 0
	skipped := 0

	clientCache := map[string]*plex.Client{}
	sectionCache := map[string]map[string]plex.Section{}

	getClient := func(user string) *plex.Client {
		lu := strings.ToLower(user)
		if c, ok := clientCache[lu]; ok {
			return c
		}
		if lu == owner || owner == "" {
			clientCache[lu] = baseClient
			return baseClient
		}
		if tok, ok := userTokens[lu]; ok {
			c := baseClient.WithToken(tok)
			clientCache[lu] = c
			return c
		}
		return nil
	}

	getSection := func(user, libName string) (plex.Section, bool) {
		lu := strings.ToLower(user)
		if _, ok := sectionCache[lu]; !ok {
			c := getClient(user)
			if c == nil {
				return plex.Section{}, false
			}
			secs, err := c.Sections(ctx)
			if err != nil {
				return plex.Section{}, false
			}
			m := make(map[string]plex.Section, len(secs))
			for _, s := range secs {
				m[strings.ToLower(s.Title)] = s
			}
			sectionCache[lu] = m
		}
		s, ok := sectionCache[lu][strings.ToLower(libName)]
		return s, ok
	}

	for i, line := range lines {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		env.Progress(i+1, len(lines), fmt.Sprintf("Applying %d/%d", i+1, len(lines)))
		parts := strings.Split(line, "\t")
		if len(parts) < 6 {
			continue
		}
		user := strings.TrimSpace(parts[0])
		mediaType := strings.TrimSpace(parts[1])
		libName := strings.TrimSpace(parts[2])
		if mapped, ok := libMap[libName]; ok && mapped != "" {
			libName = mapped
		}

		client := getClient(user)
		if client == nil {
			skipped++
			continue
		}
		sec, ok := getSection(user, libName)
		if !ok {
			skipped++
			continue
		}

		switch mediaType {
		case "movie":
			title := strings.TrimSpace(parts[3])
			year, _ := strconv.Atoi(strings.TrimSpace(parts[4]))
			items, err := client.SectionItems(ctx, sec.Key, map[string]string{"title": title, "unwatched": "1"})
			if err != nil {
				continue
			}
			for _, it := range items {
				if it.Title == title && (year == 0 || it.Year == year) && it.ViewCount == 0 {
					if dryRun {
						env.Logf("[DRY RUN] mark watched: %s - %s (%d)", user, title, year)
					} else if err := client.MarkPlayed(ctx, it.RatingKey); err == nil {
						env.Logf("Marked watched: %s - %s (%d)", user, title, year)
						marked++
					}
					break
				}
			}
		case "show":
			series := strings.TrimSpace(parts[3])
			seCode := strings.ToLower(strings.TrimSpace(parts[4]))
			if !seRegex.MatchString(seCode) {
				continue
			}
			shows, err := client.SectionItems(ctx, sec.Key, map[string]string{"title": series, "unwatched": "1"})
			if err != nil {
				continue
			}
			for _, sh := range shows {
				if sh.Title != series {
					continue
				}
				eps, err := client.AllLeaves(ctx, sh.RatingKey, nil)
				if err != nil {
					continue
				}
				for _, ep := range eps {
					if strings.EqualFold(ep.SeasonEpisode(), seCode) && ep.ViewCount == 0 {
						if dryRun {
							env.Logf("[DRY RUN] mark watched: %s - %s %s", user, series, seCode)
						} else if err := client.MarkPlayed(ctx, ep.RatingKey); err == nil {
							env.Logf("Marked watched: %s - %s %s", user, series, seCode)
							marked++
						}
						break
					}
				}
				break
			}
		}
	}

	env.Logf("Done applying status: marked=%d skipped=%d (dry_run=%v)", marked, skipped, dryRun)
	return nil
}
