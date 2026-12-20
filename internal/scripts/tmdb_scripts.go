package scripts

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/runner"
	"github.com/chazlarson/media-scripts/internal/tmdb"
)

func registerTMDBScripts(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "tmdb-people",
		Category:     "tmdb",
		Name:         "TMDB People",
		Description:  "Download TMDB profile images for a list of person names or TMDB IDs in people_list.txt.",
		RequiresTMDB: true,
		Params: []runner.ParamSpec{
			{Key: "people_file", Label: "People List File", Default: "people_list.txt"},
		},
		Run: runTMDBPeople,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "tmdb-logos",
		Aliases:      []string{"tmdb_logos"},
		Category:     "tmdb",
		Name:         "TMDB Logos",
		Description:  "Download TMDB clear logos for movies and shows in the configured Plex libraries.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runTMDBLogos,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "get-tmdb-original-language",
		Aliases:      []string{"get_TMDB_Original_Language"},
		Category:     "tmdb",
		Name:         "Get TMDB Original Language",
		Description:  "Export TSV reports of original language (from TMDB), countries, and audio tracks for Plex libraries or CSV input files.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runTMDBOriginalLanguage,
	})
}

func runTMDBPeople(ctx context.Context, env *runner.Env) error {
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	tmCfg, err := tm.Configuration(ctx)
	if err != nil {
		return err
	}
	peopleFile := env.ResolvePath(env.Param("people_file", env.Config.People.TMDBPeopleFile))
	f, err := os.Open(peopleFile)
	if err != nil {
		return fmt.Errorf("open %s: %w (create a file with one person name or TMDB ID per line)", peopleFile, err)
	}
	defer f.Close()

	var queries []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			queries = append(queries, line)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}

	outDir, err := env.EnsureDir(env.Config.People.TMDBPeopleDir)
	if err != nil {
		return err
	}
	depth := env.Config.People.TMDBPersonDepth
	if depth <= 0 {
		depth = 10
	}

	savePerson := func(person tmdb.Person) bool {
		if person.ProfilePath == "" {
			return false
		}
		img, err := tm.DownloadImage(ctx, tmCfg.Images.SecureBaseURL, "original", person.ProfilePath)
		if err != nil {
			env.Warnf("  download %s: %v", person.Name, err)
			return false
		}
		dest := filepath.Join(outDir, fmt.Sprintf("%s-%d.jpg", media.SanitizeFilename(person.Name), person.ID))
		if err := os.WriteFile(dest, img, 0o644); err != nil {
			return false
		}
		env.Logf("  saved %s", dest)
		return true
	}

	saved := 0
	for i, q := range queries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		env.Progress(i+1, len(queries), q)
		if id, err := strconv.Atoi(q); err == nil {
			p, err := tm.Person(ctx, id)
			if err != nil {
				env.Warnf("  person %d: %v", id, err)
				continue
			}
			if savePerson(*p) {
				saved++
			}
			continue
		}
		results, err := tm.SearchPeople(ctx, q)
		if err != nil {
			env.Warnf("  search %q: %v", q, err)
			continue
		}
		limit := len(results)
		if limit > depth {
			limit = depth
		}
		for _, person := range results[:limit] {
			if savePerson(person) {
				saved++
			}
		}
	}
	env.Logf("Saved %d profile image(s) to %s", saved, outDir)
	return nil
}

func runTMDBLogos(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	tmCfg, err := tm.Configuration(ctx)
	if err != nil {
		return err
	}
	logoRoot, err := env.EnsureDir(env.Config.Artwork.LogoDir)
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	saved := 0
	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Fetching TMDB logos for %d item(s) in %s...", len(items), sec.Title)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			ids := it.ExtractIDs()
			if ids.TMDB == "" {
				continue
			}
			imgs, err := tm.Images(ctx, sec.Type, ids.TMDB)
			if err != nil || len(imgs.Logos) == 0 {
				continue
			}
			logoPath := imgs.Logos[0].FilePath
			data, err := tm.DownloadImage(ctx, tmCfg.Images.SecureBaseURL, "original", logoPath)
			if err != nil {
				continue
			}
			dir := filepath.Join(logoRoot, media.SanitizeFilename(sec.Title), media.SanitizeFilename(it.Title))
			_ = os.MkdirAll(dir, 0o755)
			dest := filepath.Join(dir, filepath.Base(logoPath))
			if err := os.WriteFile(dest, data, 0o644); err == nil {
				env.Debugf("  saved logo: %s", dest)
				saved++
			}
		}
	}
	env.Logf("Downloaded %d TMDB logo(s) into %s", saved, logoRoot)
	return nil
}

func runTMDBOriginalLanguage(ctx context.Context, env *runner.Env) error {
	tm, err := env.TMDB()
	if err != nil {
		return err
	}
	headers := []string{
		"Part File", "Part File Combined", "Original Title", "Country",
		"Audio Stream Language", "Audio Stream Title", "IMDB ID", "TMDB ID", "TVDB ID", "Original Language",
	}

	lookupLang := func(isShow bool, tmdbID, tvdbID string) string {
		if isShow {
			if tmdbID != "" {
				if s, err := tm.TVShow(ctx, tmdbID); err == nil && s.OriginalLanguage != "" {
					return s.OriginalLanguage
				}
			}
			if tvdbID != "" {
				if found, err := tm.FindByExternalID(ctx, tvdbID, "tvdb_id"); err == nil && len(found.TVResults) > 0 {
					return found.TVResults[0].OriginalLanguage
				}
			}
			return "UNKNOWN"
		}
		if tmdbID != "" {
			if m, err := tm.Movie(ctx, tmdbID); err == nil && m.OriginalLanguage != "" {
				return m.OriginalLanguage
			}
		}
		return "UNKNOWN"
	}

	writeTSV := func(name string, rows [][]string) error {
		outPath := env.ResolvePath(media.SanitizeFilename(name) + "-output.txt")
		f, err := os.Create(outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		w := csv.NewWriter(f)
		w.Comma = '\t'
		_ = w.Write(headers)
		for _, r := range rows {
			_ = w.Write(r)
		}
		w.Flush()
		env.Logf("Wrote %d row(s) to %s", len(rows), outPath)
		return w.Error()
	}

	if len(env.Config.OriginalLanguage.InputFiles) > 0 {
		for _, fn := range env.Config.OriginalLanguage.InputFiles {
			inPath := env.ResolvePath(fn)
			f, err := os.Open(inPath)
			if err != nil {
				env.Warnf("Open %s: %v", inPath, err)
				continue
			}
			r := csv.NewReader(f)
			r.Comma = '\t'
			r.FieldsPerRecord = -1
			recs, err := r.ReadAll()
			_ = f.Close()
			if err != nil {
				env.Warnf("Parse %s: %v", inPath, err)
				continue
			}
			var outRows [][]string
			for i, row := range recs {
				if i == 0 || len(row) < 9 {
					continue
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i, len(recs)-1, row[2])
				isShow := !strings.Contains(strings.ToLower(row[1]), "movie")
				lang := lookupLang(isShow, row[7], row[8])
				outRows = append(outRows, append(row[:9], lang))
			}
			stem := strings.TrimSuffix(filepath.Base(fn), filepath.Ext(fn))
			if err := writeTSV(stem, outRows); err != nil {
				return err
			}
		}
		return nil
	}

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
		var rows [][]string
		env.Logf("Resolving original language for %d item(s) in %s...", len(items), sec.Title)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			ids := it.ExtractIDs()
			title := it.Title
			if it.OriginalTitle != "" {
				title = it.OriginalTitle
			}
			countries := strings.Join(joinTags(it.Countries), ", ")
			var filePath, fileName string
			var audioLangs, audioTitles []string
			if len(it.Media) > 0 && len(it.Media[0].Parts) > 0 {
				part := it.Media[0].Parts[0]
				filePath = part.File
				fileName = filepath.Base(strings.ReplaceAll(filePath, "\\", "/"))
				for _, st := range part.Streams {
					if st.StreamType == 2 {
						audioLangs = append(audioLangs, st.Language)
						audioTitles = append(audioTitles, st.DisplayTitle)
					}
				}
			}
			lang := lookupLang(sec.Type == "show", ids.TMDB, ids.TVDB)
			rows = append(rows, []string{
				fileName, filePath, title, countries,
				strings.Join(audioLangs, ", "), strings.Join(audioTitles, ", "),
				ids.IMDB, ids.TMDB, ids.TVDB, lang,
			})
			if err := env.SleepDelay(ctx); err != nil {
				return err
			}
		}
		if err := writeTSV(sec.Title, rows); err != nil {
			return err
		}
	}
	return nil
}
