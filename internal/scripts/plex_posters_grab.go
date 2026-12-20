package scripts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chazlarson/media-scripts/internal/db"
	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerPlexPosterGrabs(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "grab-all-posters",
		Category:     "plex",
		Name:         "Grab All Posters",
		Description:  "Download posters, backgrounds, logos, and square art from Plex with Kometa asset naming, overlay detection, and SQLite tracking.",
		RequiresPlex: true,
		Run:          runGrabAllPosters,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "grab-imdb-posters",
		Category:     "plex",
		Name:         "Grab IMDb Posters",
		Description:  "Download posters for Plex library items by resolving their IMDb ID via TMDB.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runGrabIMDbPosters,
	})
}

type downloadJob struct {
	URL      string
	DestPath string
	Label    string
}

func runGrabAllPosters(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	store, err := db.Open(env.ResolvePath("grab-all-posters.sqlite"))
	if err != nil {
		return err
	}
	defer store.Close()

	cfg := env.Config.Artwork
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	resetSet := map[string]bool{}
	for _, r := range cfg.ResetLibraries {
		resetSet[strings.ToLower(strings.TrimSpace(r))] = true
	}

	var sourcesFile *os.File
	if cfg.TrackImageSources {
		sourcesFile, _ = os.OpenFile(env.ResolvePath("image_sources.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if sourcesFile != nil {
			defer sourcesFile.Close()
		}
	}

	var scriptFile *os.File
	if !cfg.Download {
		scriptFile, _ = os.Create(env.ResolvePath("get_images.sh"))
		if scriptFile != nil {
			defer scriptFile.Close()
			_, _ = fmt.Fprintln(scriptFile, "#!/bin/bash")
		}
	}

	var sourcesMu sync.Mutex
	downloadOne := func(job downloadJob) error {
		if cfg.TrackURLs {
			if seen, err := store.HasURL(job.URL); err == nil && seen {
				return nil
			}
		}
		if cfg.FoldersOnly {
			return os.MkdirAll(filepath.Dir(job.DestPath), 0o755)
		}
		if !cfg.Download {
			if scriptFile != nil {
				sourcesMu.Lock()
				_, _ = fmt.Fprintf(scriptFile, "mkdir -p %q && curl -fsSL -H 'X-Plex-Token: %s' %q -o %q\n",
					filepath.Dir(job.DestPath), p.Token, p.BaseURL+job.URL, job.DestPath)
				sourcesMu.Unlock()
			}
			return nil
		}

		data, err := p.DownloadMedia(ctx, job.URL)
		if err != nil {
			return err
		}
		ext := media.DetectImageExt(data)
		if ext == "" {
			if !cfg.KeepJunk {
				env.Debugf("  skipping non-image payload for %s", job.Label)
				return nil
			}
			ext = ".dat"
		}

		if cfg.DetectOverlays {
			ov := media.HasOverlayBytes(data)
			keepKometa := cfg.RetainOverlaid || cfg.RetainKometaOverlaid
			keepTCM := cfg.RetainOverlaid || cfg.RetainTCMOverlaid
			if (ov.Kometa && !keepKometa) || (ov.TCM && !keepTCM) {
				env.Debugf("  skipping overlaid image for %s (kometa=%v tcm=%v)", job.Label, ov.Kometa, ov.TCM)
				return nil
			}
		}

		finalPath := strings.TrimSuffix(job.DestPath, filepath.Ext(job.DestPath)) + ext
		if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(finalPath, data, 0o644); err != nil {
			return err
		}
		if cfg.TrackURLs {
			_ = store.AddURL(job.URL)
		}
		if sourcesFile != nil {
			sourcesMu.Lock()
			_, _ = fmt.Fprintf(sourcesFile, "%s\t%s\n", finalPath, job.URL)
			sourcesMu.Unlock()
		}
		return nil
	}

	buildDest := func(sec plex.Section, itemType, assetName, artType string, seasonNum, epNum, idx int) string {
		if cfg.UseAssetNaming {
			opts := media.AssetPathOptions{
				AssetDir:               env.ResolvePath(cfg.AssetDir),
				LibraryName:            sec.Title,
				AssetsByLibrary:        cfg.AssetsByLibrary,
				UseAssetFolders:        cfg.UseAssetFolders,
				UseAssetSubfolders:     cfg.UseAssetSubfolders,
				UseAssetTypeSubfolders: cfg.UseAssetTypeSubfolders,
			}
			base := media.AssetTargetPath(opts, itemType, assetName, artType, seasonNum, epNum, ".jpg")
			if idx > 0 {
				ext := filepath.Ext(base)
				return fmt.Sprintf("%s-%03d%s", strings.TrimSuffix(base, ext), idx+1, ext)
			}
			return base
		}
		root := env.ResolvePath(cfg.PosterDir)
		if cfg.OnlyCurrent {
			root = env.ResolvePath(cfg.CurrentPosterDir)
		}
		if !cfg.ConsolidatePosters {
			root = filepath.Join(root, media.SanitizeFilename(sec.Title))
		}
		name := fmt.Sprintf("%s-%s-%03d.jpg", media.SanitizeFilename(assetName), artType, idx+1)
		return filepath.Join(root, name)
	}

	collectArtwork := func(sec plex.Section, it plex.Item, itemType, assetName string, seasonNum, epNum int) []downloadJob {
		var jobs []downloadJob
		addKind := func(artType, plexKind, currentPath string) {
			if cfg.OnlyCurrent {
				if currentPath != "" {
					jobs = append(jobs, downloadJob{
						URL:      currentPath,
						DestPath: buildDest(sec, itemType, assetName, artType, seasonNum, epNum, 0),
						Label:    fmt.Sprintf("%s (%s)", it.Title, artType),
					})
				}
				return
			}
			list, err := p.ArtworkList(ctx, it.RatingKey, plexKind)
			if err != nil {
				return
			}
			limit := len(list)
			if cfg.PosterDepth > 0 && limit > cfg.PosterDepth {
				limit = cfg.PosterDepth
			}
			for i, a := range list[:limit] {
				u := a.Thumb
				if u == "" {
					u = a.Key
				}
				if strings.HasPrefix(u, "/") {
					jobs = append(jobs, downloadJob{
						URL:      u,
						DestPath: buildDest(sec, itemType, assetName, artType, seasonNum, epNum, i),
						Label:    fmt.Sprintf("%s (%s #%d)", it.Title, artType, i+1),
					})
				}
			}
		}

		addKind("poster", "posters", it.Thumb)
		if cfg.Backgrounds || (cfg.OnlyCurrent && cfg.CurrentBackground) {
			addKind("background", "arts", it.Art)
		}
		if cfg.Logos {
			addKind("logo", "clearLogo", it.LogoURL())
		}
		if cfg.SquareArt {
			addKind("square", "squareArt", it.SquareArtURL())
		}
		return jobs
	}

	totalDownloaded := 0
	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		env.Logf("=== Processing library: %s (%s) ===", sec.Title, sec.Type)

		var queue []downloadJob

		if cfg.IncludeCollections || cfg.OnlyCollections {
			colls, err := p.Collections(ctx, sec.Key)
			if err == nil {
				for _, c := range colls {
					queue = append(queue, collectArtwork(sec, c, "collection", c.Title, 0, 0)...)
				}
			}
		}

		if !cfg.OnlyCollections {
			var filters map[string]string
			libKey := sec.UUID
			resetLib := resetSet["all_libraries"] || resetSet[strings.ToLower(sec.Title)]
			if !resetLib {
				if lastRun, ok, _ := store.GetLastRun(libKey); ok {
					filters = map[string]string{"addedAt>>": lastRun.Format("2006-01-02")}
				} else if cfg.DefaultYearsBack > 0 {
					since := time.Now().AddDate(-cfg.DefaultYearsBack, 0, 0)
					filters = map[string]string{"addedAt>>": since.Format("2006-01-02")}
				}
			}

			items, err := p.SectionItems(ctx, sec.Key, filters)
			if err != nil {
				env.Warnf("Failed loading %s: %v", sec.Title, err)
				continue
			}
			env.Logf("Queued artwork scan for %d item(s) in %s...", len(items), sec.Title)

			for i, it := range items {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i+1, len(items), fmt.Sprintf("Scanning %s: %s", sec.Title, it.Title))
				if cfg.TrackCompletion {
					if done, _ := store.HasCompletedKey(it.RatingKey); done {
						continue
					}
				}
				assetName := it.AssetName()
				queue = append(queue, collectArtwork(sec, it, sec.Type, assetName, 0, 0)...)

				if sec.Type == "show" && cfg.Seasons {
					seasons, _ := p.Children(ctx, it.RatingKey)
					for _, s := range seasons {
						queue = append(queue, collectArtwork(sec, s, "season", assetName, s.Index, 0)...)
						if cfg.Episodes {
							eps, _ := p.Children(ctx, s.RatingKey)
							for _, ep := range eps {
								queue = append(queue, collectArtwork(sec, ep, "episode", assetName, s.Index, ep.Index)...)
							}
						}
					}
				}
				if cfg.TrackCompletion {
					_ = store.AddCompletedKey(it.RatingKey)
				}
			}
			_ = store.SetLastRun(libKey, time.Now())
		}

		env.Logf("Executing %d artwork download(s) for %s...", len(queue), sec.Title)
		if cfg.ThreadedDownloads && len(queue) > 1 {
			sem := make(chan struct{}, 6)
			var wg sync.WaitGroup
			var dlMu sync.Mutex
			doneCount := 0
			for _, job := range queue {
				if ctx.Err() != nil {
					break
				}
				wg.Add(1)
				sem <- struct{}{}
				go func(j downloadJob) {
					defer wg.Done()
					defer func() { <-sem }()
					if err := downloadOne(j); err != nil {
						env.Warnf("  %s: %v", j.Label, err)
					} else {
						dlMu.Lock()
						totalDownloaded++
						dlMu.Unlock()
					}
					dlMu.Lock()
					doneCount++
					env.Progress(doneCount, len(queue), j.Label)
					dlMu.Unlock()
				}(job)
			}
			wg.Wait()
		} else {
			for i, job := range queue {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i+1, len(queue), job.Label)
				if err := downloadOne(job); err != nil {
					env.Warnf("  %s: %v", job.Label, err)
				} else {
					totalDownloaded++
				}
				if err := env.SleepDelay(ctx); err != nil {
					return err
				}
			}
		}
	}

	env.Logf("Completed grab-all-posters (%d files processed).", totalDownloaded)
	return nil
}

func runGrabIMDbPosters(ctx context.Context, env *runner.Env) error {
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
	outRoot, err := env.EnsureDir(env.Config.Artwork.PosterDir)
	if err != nil {
		return err
	}
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	saved := 0
	for _, sec := range sections {
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		env.Logf("Resolving IMDb posters for %d items in %s...", len(items), sec.Title)
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			ids := it.ExtractIDs()
			if ids.IMDB == "" {
				continue
			}
			found, err := tm.FindByExternalID(ctx, ids.IMDB, "imdb_id")
			if err != nil {
				continue
			}
			var posterPath string
			if len(found.MovieResults) > 0 {
				posterPath = found.MovieResults[0].PosterPath
			} else if len(found.TVResults) > 0 {
				posterPath = found.TVResults[0].PosterPath
			}
			if posterPath == "" {
				continue
			}
			imgBytes, err := tm.DownloadImage(ctx, tmCfg.Images.SecureBaseURL, "original", posterPath)
			if err != nil {
				continue
			}
			ext := media.DetectImageExt(imgBytes)
			if ext == "" {
				ext = ".jpg"
			}
			destDir := outRoot
			if !env.Config.Artwork.ConsolidatePosters {
				destDir = filepath.Join(outRoot, media.SanitizeFilename(sec.Title))
				_ = os.MkdirAll(destDir, 0o755)
			}
			dest := filepath.Join(destDir, fmt.Sprintf("%s-%s%s", media.SanitizeFilename(it.Title), ids.IMDB, ext))
			if err := os.WriteFile(dest, imgBytes, 0o644); err == nil {
				saved++
			}
		}
	}
	env.Logf("Saved %d IMDb poster(s) to %s", saved, outRoot)
	return nil
}
