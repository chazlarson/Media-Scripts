package scripts

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/chazlarson/media-scripts/internal/runner"
	"github.com/chazlarson/media-scripts/internal/tmdb"
)

func registerPlexPeople(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "actor-count",
		Category:     "plex",
		Name:         "Actor Count",
		Description:  "Count actor (or director) credit frequencies across Plex libraries via TMDB, with optional gender breakdown and Kometa YAML.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runActorCount,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "crew-count",
		Category:     "plex",
		Name:         "Crew Count",
		Description:  "Count crew credit frequencies (e.g. Directors) across Plex libraries via TMDB.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runCrewCount,
	})
}

func genderName(g int) string {
	switch g {
	case 1:
		return "Female"
	case 2:
		return "Male"
	case 3:
		return "Non-binary"
	default:
		return "Unknown/Not set"
	}
}

type countEntry struct {
	Key   string
	Count int
}

func sortCounts(m map[string]int) []countEntry {
	out := make([]countEntry, 0, len(m))
	for k, v := range m {
		out = append(out, countEntry{Key: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func runActorCount(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	cfg := env.Config.People
	if cfg.BuildCollections && (cfg.MinGenderNone+cfg.MinGenderFemale+cfg.MinGenderMale+cfg.MinGenderNB) > cfg.NumCollections {
		return fmt.Errorf("minimum gender requirements exceed people.num_collections (%d)", cfg.NumCollections)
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
		people := map[string]int{}
		byGender := map[int]map[string]int{0: {}, 1: {}, 2: {}, 3: {}}

		env.Logf("Counting credits across %d items in %s...", len(items), sec.Title)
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
				env.Debugf("  TMDB credits error for %s: %v", it.Title, err)
				continue
			}
			var list []tmdb.CreditPerson
			if strings.EqualFold(cfg.JobType, "Director") {
				for _, c := range cr.Crew {
					if c.Job == "Director" {
						list = append(list, c)
					}
				}
			} else {
				list = cr.Cast
			}
			if cfg.CastDepth > 0 && len(list) > cfg.CastDepth {
				list = list[:cfg.CastDepth]
			}
			for _, person := range list {
				if cfg.KnownForOnly && person.KnownForDepartment != "Acting" {
					continue
				}
				key := fmt.Sprintf("%s - %d - %s", person.Name, person.ID, genderName(person.Gender))
				people[key]++
				if cfg.TrackGender {
					if _, ok := byGender[person.Gender]; ok {
						byGender[person.Gender][key]++
					}
				}
			}
		}

		sorted := sortCounts(people)
		limit := cfg.TopCount
		if limit <= 0 || limit > len(sorted) {
			limit = len(sorted)
		}
		env.Logf("=== Top %d %s(s) in %s ===", limit, cfg.JobType, sec.Title)
		for _, e := range sorted[:limit] {
			env.Logf("  %4d  %s", e.Count, e.Key)
		}

		if cfg.BuildCollections {
			selected := map[string]int{}
			pick := func(src map[string]int, minCount int) {
				for i, e := range sortCounts(src) {
					if i >= minCount {
						break
					}
					selected[e.Key] = e.Count
				}
			}
			pick(byGender[0], cfg.MinGenderNone)
			pick(byGender[1], cfg.MinGenderFemale)
			pick(byGender[2], cfg.MinGenderMale)
			pick(byGender[3], cfg.MinGenderNB)
			for _, e := range sorted {
				if len(selected) >= cfg.NumCollections {
					break
				}
				if _, exists := selected[e.Key]; !exists {
					selected[e.Key] = e.Count
				}
			}

			var sb strings.Builder
			sb.WriteString("- default: actor\n  template_variables:\n    include:\n")
			for _, e := range sortCounts(selected) {
				name := strings.Split(e.Key, " - ")[0]
				sb.WriteString("      - " + name + "\n")
			}
			env.Logf("--- Kometa YAML ---\n%s--- END YAML ---", sb.String())
		}
	}
	return nil
}

func runCrewCount(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	cfg := env.Config.People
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
		individuals := map[string]int{}
		jobs := map[string]int{}

		env.Logf("Scanning crew across %d items in %s (job=%s)...", len(items), sec.Title, cfg.CrewTargetJob)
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
			seenPerson := map[string]bool{}
			seenJob := map[string]bool{}
			limit := len(cr.Crew)
			if cfg.CrewDepth > 0 && limit > cfg.CrewDepth {
				limit = cfg.CrewDepth
			}
			for _, c := range cr.Crew[:limit] {
				if c.Job == cfg.CrewTargetJob {
					k := fmt.Sprintf("%s - %d", c.Name, c.ID)
					if !seenPerson[k] {
						individuals[k]++
						seenPerson[k] = true
					}
				}
				if cfg.CrewShowJobs && c.Job != "" && !seenJob[c.Job] {
					jobs[c.Job]++
					seenJob[c.Job] = true
				}
			}
		}

		sorted := sortCounts(individuals)
		limit := cfg.CrewCount
		if limit <= 0 || limit > len(sorted) {
			limit = len(sorted)
		}
		env.Logf("=== Top %d %s(s) in %s ===", limit, cfg.CrewTargetJob, sec.Title)
		for _, e := range sorted[:limit] {
			env.Logf("  %4d  %s", e.Count, e.Key)
		}
		if cfg.CrewShowJobs {
			env.Logf("=== Jobs defined in %s ===", sec.Title)
			for _, e := range sortCounts(jobs) {
				env.Logf("  %4d  %s", e.Count, e.Key)
			}
		}
	}
	return nil
}
