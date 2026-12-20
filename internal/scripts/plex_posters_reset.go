package scripts

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
	"github.com/chazlarson/media-scripts/internal/tmdb"
)

func registerPlexPosterResets(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "reset-posters-plex",
		Category:     "plex",
		Name:         "Reset Posters (Plex)",
		Description:  "Reset movie, show, season, episode posters (and optional square art) to Plex's default artwork.",
		RequiresPlex: true,
		Run:          runResetPostersPlex,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "reset-posters-tmdb",
		Category:     "plex",
		Name:         "Reset Posters (TMDB)",
		Description:  "Reset movie, show, season, and episode posters in Plex to TMDB's default artwork.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runResetPostersTMDB,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "build-assets-tmdb",
		Category:     "plex",
		Name:         "Build Assets (TMDB)",
		Description:  "Build a Kometa asset directory from TMDB default posters for items in target Plex libraries.",
		RequiresPlex: true,
		RequiresTMDB: true,
		Run:          runBuildAssetsTMDB,
	})
}

func loadStatusSet(path string, flush, dryRun bool) map[string]bool {
	set := map[string]bool{}
	if flush && !dryRun {
		_ = os.Remove(path)
		return set
	}
	f, err := os.Open(path)
	if err != nil {
		return set
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			set[line] = true
		}
	}
	return set
}

func recordStatus(path, key string, set map[string]bool, dryRun bool) {
	set[key] = true
	if dryRun {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintln(f, key)
}

func runResetPostersPlex(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	cfg := env.Config.ResetPosters
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	labels := cfg.TargetLabels
	if len(labels) == 0 {
		labels = []string{""}
	}

	for _, sec := range sections {
		if !cfg.OverrideOverlayGuard {
			hasOverlay, err := p.HasOverlayLabel(ctx, sec.Key)
			if err == nil && hasOverlay {
				env.Warnf("Skipping %s: Kometa 'Overlay' label detected. Enable reset_posters.override_overlay_guard to override.", sec.Title)
				continue
			}
		}

		statusPath := env.ResolvePath(sec.UUID + ".txt")
		done := loadStatusSet(statusPath, cfg.FlushStatusAtStart || cfg.ClearStatus, cfg.DryRun)
		secID, _ := strconv.Atoi(sec.Key)

		for _, lbl := range labels {
			var filters map[string]string
			if lbl != "" {
				filters = map[string]string{"label": lbl}
			}
			items, err := p.SectionItems(ctx, sec.Key, filters)
			if err != nil {
				env.Warnf("Failed loading %s: %v", sec.Title, err)
				continue
			}
			env.Logf("Resetting Plex posters for %d items in %s (dry_run=%v)...", len(items), sec.Title, cfg.DryRun)

			for i, it := range items {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i+1, len(items), it.Title)
				if done[it.RatingKey] {
					continue
				}

				posters, err := p.ArtworkList(ctx, it.RatingKey, "posters")
				var showPoster *plex.Artwork
				if err == nil && len(posters) > 0 {
					showPoster = &posters[0]
					if cfg.DryRun {
						env.Logf("  [DRY RUN] set poster for %s -> %s", it.Title, showPoster.Key)
					} else if err := p.SetArtwork(ctx, it.RatingKey, "poster", showPoster.Key); err != nil {
						env.Warnf("  set poster failed for %s: %v", it.Title, err)
					}
				}

				if cfg.ResetSquareArt {
					if squares, err := p.ArtworkList(ctx, it.RatingKey, "squareArt"); err == nil && len(squares) > 0 {
						if !cfg.DryRun {
							_ = p.SetArtwork(ctx, it.RatingKey, "squareArt", squares[0].Key)
						}
					}
				}

				if sec.Type == "show" && cfg.ResetSeasons {
					seasons, _ := p.Children(ctx, it.RatingKey)
					for _, s := range seasons {
						if done[s.RatingKey] {
							continue
						}
						sp, _ := p.ArtworkList(ctx, s.RatingKey, "posters")
						var chosen *plex.Artwork
						if len(sp) > 0 {
							chosen = &sp[0]
						} else if cfg.ResetSeasonsWithSeries {
							chosen = showPoster
						}
						if chosen != nil && !cfg.DryRun {
							_ = p.SetArtwork(ctx, s.RatingKey, "poster", chosen.Key)
						}
						if cfg.ResetEpisodes {
							eps, _ := p.Children(ctx, s.RatingKey)
							for _, ep := range eps {
								if done[ep.RatingKey] {
									continue
								}
								if epp, err := p.ArtworkList(ctx, ep.RatingKey, "posters"); err == nil && len(epp) > 0 && !cfg.DryRun {
									_ = p.SetArtwork(ctx, ep.RatingKey, "poster", epp[0].Key)
								}
								if cfg.TrackStatus {
									recordStatus(statusPath, ep.RatingKey, done, cfg.DryRun)
								}
							}
						}
						if cfg.TrackStatus {
							recordStatus(statusPath, s.RatingKey, done, cfg.DryRun)
						}
					}
				}

				if cfg.RemoveLabels && lbl != "" && !cfg.DryRun {
					_ = p.EditItem(ctx, secID, plex.TypeCode(sec.Type), it.RatingKey, map[string]string{
						"label[].tag.tag-": lbl,
					})
				}
				if cfg.TrackStatus {
					recordStatus(statusPath, it.RatingKey, done, cfg.DryRun)
				}
				if err := env.SleepDelay(ctx); err != nil {
					return err
				}
			}
		}

		if !cfg.RetainStatusFile && !cfg.DryRun {
			_ = os.Remove(statusPath)
		}
	}
	return nil
}

func runResetPostersTMDB(ctx context.Context, env *runner.Env) error {
	return resetOrBuildTMDB(ctx, env, false)
}

func runBuildAssetsTMDB(ctx context.Context, env *runner.Env) error {
	return resetOrBuildTMDB(ctx, env, true)
}

func resetOrBuildTMDB(ctx context.Context, env *runner.Env, buildAssetsOnly bool) error {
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
	baseImgURL := tmCfg.Images.SecureBaseURL
	cfg := env.Config.ResetPosters
	artCfg := env.Config.Artwork

	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	labels := cfg.TargetLabels
	if len(labels) == 0 {
		labels = []string{""}
	}

	for _, sec := range sections {
		if !buildAssetsOnly && !cfg.OverrideOverlayGuard {
			hasOverlay, err := p.HasOverlayLabel(ctx, sec.Key)
			if err == nil && hasOverlay {
				env.Warnf("Skipping %s: Kometa 'Overlay' label detected. Enable reset_posters.override_overlay_guard to override.", sec.Title)
				continue
			}
		}

		statusPath := env.ResolvePath(sec.UUID + "-tmdb.txt")
		done := loadStatusSet(statusPath, cfg.FlushStatusAtStart || cfg.ClearStatus, cfg.DryRun)
		secID, _ := strconv.Atoi(sec.Key)

		assetOpts := media.AssetPathOptions{
			AssetDir:               env.ResolvePath(artCfg.AssetDir),
			LibraryName:            sec.Title,
			AssetsByLibrary:        artCfg.AssetsByLibrary,
			UseAssetFolders:        artCfg.UseAssetFolders,
			UseAssetSubfolders:     artCfg.UseAssetSubfolders,
			UseAssetTypeSubfolders: artCfg.UseAssetTypeSubfolders,
		}

		for _, lbl := range labels {
			var filters map[string]string
			if lbl != "" {
				filters = map[string]string{"label": lbl}
			}
			items, err := p.SectionItems(ctx, sec.Key, filters)
			if err != nil {
				env.Warnf("Failed loading %s: %v", sec.Title, err)
				continue
			}
			mode := "Resetting TMDB posters"
			if buildAssetsOnly {
				mode = "Building TMDB assets"
			}
			env.Logf("%s for %d items in %s (dry_run=%v)...", mode, len(items), sec.Title, cfg.DryRun)

			for i, it := range items {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				env.Progress(i+1, len(items), it.Title)
				if done[it.RatingKey] {
					continue
				}

				ids := it.ExtractIDs()
				tmdbID := ids.TMDB
				if tmdbID == "" && ids.TVDB != "" && sec.Type == "show" {
					if found, err := tm.FindByExternalID(ctx, ids.TVDB, "tvdb_id"); err == nil && len(found.TVResults) > 0 {
						tmdbID = strconv.Itoa(found.TVResults[0].ID)
					}
				}
				if tmdbID == "" {
					continue
				}

				var posterPath string
				var tvShow *tmdb.TVShow
				if sec.Type == "movie" {
					m, err := tm.Movie(ctx, tmdbID)
					if err != nil {
						env.Warnf("  TMDB movie %s: %v", it.Title, err)
						continue
					}
					posterPath = m.PosterPath
				} else {
					s, err := tm.TVShow(ctx, tmdbID)
					if err != nil {
						env.Warnf("  TMDB show %s: %v", it.Title, err)
						continue
					}
					tvShow = s
					posterPath = s.PosterPath
				}

				assetName := it.AssetName()
				if posterPath != "" {
					if err := applyTMDBPoster(ctx, env, p, tm, baseImgURL, it.RatingKey, sec.Type, assetName, 0, 0, posterPath, assetOpts, buildAssetsOnly, cfg.DryRun); err != nil {
						env.Warnf("  %s poster: %v", it.Title, err)
					}
				}

				if sec.Type == "show" && tvShow != nil && cfg.ResetSeasons {
					seasons, _ := p.Children(ctx, it.RatingKey)
					seasonMap := map[int]string{}
					for _, ts := range tvShow.Seasons {
						seasonMap[ts.SeasonNumber] = ts.PosterPath
					}
					for _, ps := range seasons {
						spPath := seasonMap[ps.Index]
						if spPath == "" && cfg.ResetSeasonsWithSeries {
							spPath = posterPath
						}
						if spPath != "" {
							_ = applyTMDBPoster(ctx, env, p, tm, baseImgURL, ps.RatingKey, "season", assetName, ps.Index, 0, spPath, assetOpts, buildAssetsOnly, cfg.DryRun)
						}
						if cfg.ResetEpisodes {
							detail, err := tm.TVSeason(ctx, tmdbID, ps.Index)
							if err == nil {
								epMap := map[int]string{}
								for _, te := range detail.Episodes {
									epMap[te.EpisodeNumber] = te.StillPath
								}
								eps, _ := p.Children(ctx, ps.RatingKey)
								for _, pe := range eps {
									if stPath := epMap[pe.Index]; stPath != "" {
										_ = applyTMDBPoster(ctx, env, p, tm, baseImgURL, pe.RatingKey, "episode", assetName, ps.Index, pe.Index, stPath, assetOpts, buildAssetsOnly, cfg.DryRun)
									}
								}
							}
						}
					}
				}

				if !buildAssetsOnly && cfg.RemoveLabels && lbl != "" && !cfg.DryRun {
					_ = p.EditItem(ctx, secID, plex.TypeCode(sec.Type), it.RatingKey, map[string]string{
						"label[].tag.tag-": lbl,
					})
				}
				if cfg.TrackStatus {
					recordStatus(statusPath, it.RatingKey, done, cfg.DryRun)
				}
				if err := env.SleepDelay(ctx); err != nil {
					return err
				}
			}
		}

		if !cfg.RetainStatusFile && !cfg.DryRun {
			_ = os.Remove(statusPath)
		}
	}
	return nil
}

func applyTMDBPoster(
	ctx context.Context,
	env *runner.Env,
	p *plex.Client,
	tm *tmdb.Client,
	baseImgURL, ratingKey, itemType, assetName string,
	seasonNum, episodeNum int,
	tmdbPath string,
	assetOpts media.AssetPathOptions,
	buildAssetsOnly, dryRun bool,
) error {
	if dryRun {
		env.Logf("  [DRY RUN] %s %s -> %s", itemType, assetName, tmdbPath)
		return nil
	}
	imgBytes, err := tm.DownloadImage(ctx, baseImgURL, "original", tmdbPath)
	if err != nil {
		return err
	}
	if buildAssetsOnly {
		ext := media.DetectImageExt(imgBytes)
		if ext == "" {
			ext = ".jpg"
		}
		dest := media.AssetTargetPath(assetOpts, itemType, assetName, "poster", seasonNum, episodeNum, ext)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, imgBytes, 0o644)
	}
	return p.UploadPoster(ctx, ratingKey, imgBytes)
}
