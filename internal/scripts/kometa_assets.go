package scripts

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/chazlarson/media-scripts/internal/media"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerKometaAssets(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:           "originals-to-assets",
		Aliases:      []string{"original-to-assets"},
		Category:     "kometa",
		Name:         "Originals to Assets",
		Description:  "Copy images from Kometa's '<Library> Original Posters' backup folder into a Kometa asset directory.",
		RequiresPlex: true,
		Run:          runOriginalsToAssets,
	})

	reg.Register(&runner.ScriptDef{
		ID:           "clean-overlay-backup",
		Category:     "kometa",
		Name:         "Clean Overlay Backup",
		Description:  "Delete orphaned files from Kometa's '<Library> Original Posters' backup directory that no longer exist in Plex.",
		RequiresPlex: true,
		Params: []runner.ParamSpec{
			{Key: "dry_run", Label: "Dry Run (true/false)", Placeholder: "false"},
		},
		Run: runCleanOverlayBackup,
	})

	reg.Register(&runner.ScriptDef{
		ID:          "overlay-default-posters",
		Category:    "kometa",
		Name:        "Overlay Default Posters",
		Description: "Clone/update Kometa-Team/Default-Images and composite local PNG overlays onto default collection posters.",
		Run:         runOverlayDefaultPosters,
	})

	reg.Register(&runner.ScriptDef{
		ID:          "captions",
		Category:    "kometa",
		Name:        "YouTube Channel Captions",
		Description: "Download subtitle/caption files (.srt) for a YouTube channel (uses yt-dlp if installed).",
		Params: []runner.ParamSpec{
			{Key: "channel_url", Label: "YouTube Channel URL", Placeholder: "https://www.youtube.com/@channel"},
			{Key: "output_dir", Label: "Output Directory", Default: "youtube_captions"},
			{Key: "language", Label: "Subtitle Language", Default: "en"},
		},
		Run: runCaptions,
	})
}

func runOriginalsToAssets(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	kometaDir := env.Config.Kometa.ConfigDir
	if kometaDir == "" {
		kometaDir = "/opt/kometa/config"
	}
	artCfg := env.Config.Artwork
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	copied, missing := 0, 0
	for _, sec := range sections {
		if sec.Type != "movie" && sec.Type != "show" {
			continue
		}
		origDir := filepath.Join(kometaDir, "overlays", sec.Title+" Original Posters")
		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		assetLookup := map[string]string{}
		var allItems []plex.Item
		for _, it := range items {
			assetLookup[it.RatingKey] = it.AssetName()
			allItems = append(allItems, it)
			if sec.Type == "show" {
				seasons, _ := p.Children(ctx, it.RatingKey)
				for _, s := range seasons {
					allItems = append(allItems, s)
					eps, _ := p.Children(ctx, s.RatingKey)
					allItems = append(allItems, eps...)
				}
			}
		}

		opts := media.AssetPathOptions{
			AssetDir:               env.ResolvePath(artCfg.AssetDir),
			LibraryName:            sec.Title,
			AssetsByLibrary:        false,
			UseAssetFolders:        artCfg.UseAssetFolders,
			UseAssetSubfolders:     artCfg.UseAssetSubfolders,
			UseAssetTypeSubfolders: artCfg.UseAssetTypeSubfolders,
		}

		env.Logf("Processing %d items in %s from %s...", len(allItems), sec.Title, origDir)
		for i, it := range allItems {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(allItems), it.Title)
			src := filepath.Join(origDir, it.RatingKey+".jpg")
			if _, err := os.Stat(src); err != nil {
				missing++
				continue
			}

			var assetName string
			var seasonNum, epNum int
			switch it.Type {
			case "movie", "show":
				assetName = assetLookup[it.RatingKey]
			case "season":
				assetName = assetLookup[it.ParentRatingKey]
				seasonNum = it.Index
			case "episode":
				assetName = assetLookup[it.GrandparentRatingKey]
				seasonNum = it.ParentIndex
				epNum = it.Index
			}
			if assetName == "" {
				assetName = it.AssetName()
			}

			dest := media.AssetTargetPath(opts, it.Type, assetName, "poster", seasonNum, epNum, ".jpg")
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				env.Warnf("  mkdir %s: %v", dest, err)
				continue
			}
			if err := copyFile(src, dest); err != nil {
				env.Warnf("  copy %s -> %s: %v", src, dest, err)
				continue
			}
			copied++
		}
	}
	env.Logf("Completed originals-to-assets: copied=%d missing=%d", copied, missing)
	return nil
}

func runCleanOverlayBackup(ctx context.Context, env *runner.Env) error {
	p, err := env.Plex()
	if err != nil {
		return err
	}
	kometaDir := env.Config.Kometa.ConfigDir
	if kometaDir == "" {
		return fmt.Errorf("kometa.config_dir must be configured")
	}
	dryRun := strings.EqualFold(env.Param("dry_run", "false"), "true")
	sections, err := p.TargetSections(ctx, env.Config.Plex.Libraries)
	if err != nil {
		return err
	}

	for _, sec := range sections {
		backupDir := filepath.Join(kometaDir, "overlays", sec.Title+" Original Posters")
		entries, err := os.ReadDir(backupDir)
		if err != nil {
			env.Warnf("Cannot read %s: %v", backupDir, err)
			continue
		}
		backups := map[string]string{}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			rk := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			backups[rk] = filepath.Join(backupDir, e.Name())
		}
		env.Logf("%s: found %d backup files in %s", sec.Title, len(backups), backupDir)

		items, err := p.SectionItems(ctx, sec.Key, nil)
		if err != nil {
			env.Warnf("Failed loading %s: %v", sec.Title, err)
			continue
		}
		liveKeys := map[string]bool{}
		for i, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			env.Progress(i+1, len(items), it.Title)
			liveKeys[it.RatingKey] = true
			if sec.Type == "show" {
				seasons, _ := p.Children(ctx, it.RatingKey)
				for _, s := range seasons {
					liveKeys[s.RatingKey] = true
				}
				eps, _ := p.AllLeaves(ctx, it.RatingKey, nil)
				for _, ep := range eps {
					liveKeys[ep.RatingKey] = true
				}
			}
		}

		orphans := 0
		for rk, fullPath := range backups {
			if !liveKeys[rk] {
				orphans++
				if dryRun {
					env.Logf("  [DRY RUN] would delete orphan: %s", fullPath)
				} else if err := os.Remove(fullPath); err != nil {
					env.Warnf("  delete %s: %v", fullPath, err)
				} else {
					env.Logf("  deleted orphan: %s", fullPath)
				}
			}
		}
		env.Logf("%s: %d orphaned backup file(s) (dry_run=%v)", sec.Title, orphans, dryRun)
	}
	return nil
}

func runOverlayDefaultPosters(ctx context.Context, env *runner.Env) error {
	repoURL := "https://github.com/Kometa-Team/Default-Images"
	localDir := env.ResolvePath("Kometa-Images")
	outDir := env.ResolvePath("Kometa-Images-Overlaid")
	overlayDir := env.ResolvePath("default_collection_overlays")

	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("git is required for overlay-default-posters")
	}

	if _, err := os.Stat(localDir); os.IsNotExist(err) {
		env.Logf("Cloning %s into %s...", repoURL, localDir)
		cmd := exec.CommandContext(ctx, "git", "clone", "--depth=1", repoURL, localDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git clone failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	} else {
		env.Logf("Updating %s...", localDir)
		cmd := exec.CommandContext(ctx, "git", "-C", localDir, "pull", "--ff-only")
		if out, err := cmd.CombinedOutput(); err != nil {
			env.Warnf("git pull warning: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}

	var globalOverlay image.Image
	if f, err := os.Open(filepath.Join(overlayDir, "overlay-template.png")); err == nil {
		globalOverlay, _, _ = image.Decode(f)
		_ = f.Close()
	}

	var targets []string
	_ = filepath.WalkDir(localDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".github" || d.Name() == "overlays" || d.Name() == "logos" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
			return nil
		}
		stem := strings.TrimSuffix(d.Name(), ext)
		if strings.Contains(stem, "!_") || stem == "overlay" {
			return nil
		}
		targets = append(targets, path)
		return nil
	})

	env.Logf("Compositing overlays onto %d default poster(s)...", len(targets))
	processed := 0
	for i, srcPath := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(localDir, srcPath)
		env.Progress(i+1, len(targets), rel)

		parts := strings.Split(filepath.ToSlash(rel), "/")
		ov := globalOverlay
		if len(parts) > 0 {
			if f, err := os.Open(filepath.Join(overlayDir, parts[0]+".png")); err == nil {
				if img, _, err := image.Decode(f); err == nil {
					ov = img
				}
				_ = f.Close()
			}
		}

		sf, err := os.Open(srcPath)
		if err != nil {
			continue
		}
		srcImg, _, err := image.Decode(sf)
		_ = sf.Close()
		if err != nil {
			continue
		}

		bounds := srcImg.Bounds()
		canvas := image.NewRGBA(bounds)
		draw.Draw(canvas, bounds, srcImg, bounds.Min, draw.Src)
		if ov != nil {
			draw.Draw(canvas, bounds, ov, ov.Bounds().Min, draw.Over)
		}

		destPath := filepath.Join(outDir, rel)
		_ = os.MkdirAll(filepath.Dir(destPath), 0o755)
		df, err := os.Create(destPath)
		if err != nil {
			continue
		}
		_ = png.Encode(df, canvas)
		_ = df.Close()
		processed++
	}
	env.Logf("Processed %d overlaid poster(s) into %s", processed, outDir)
	return nil
}

func runCaptions(ctx context.Context, env *runner.Env) error {
	channelURL := env.Param("channel_url", env.Config.Captions.ChannelURL)
	if channelURL == "" {
		return fmt.Errorf("channel_url is required (set in config captions.channel_url or run parameter)")
	}
	outDir, err := env.EnsureDir(env.Param("output_dir", env.Config.Captions.OutputDir))
	if err != nil {
		return err
	}
	lang := env.Param("language", env.Config.Captions.Language)
	if lang == "" {
		lang = "en"
	}

	if ytdlp, err := exec.LookPath("yt-dlp"); err == nil {
		env.Logf("Running yt-dlp to download %s captions for %s into %s...", lang, channelURL, outDir)
		cmd := exec.CommandContext(ctx, ytdlp,
			"--skip-download",
			"--write-subs",
			"--write-auto-subs",
			"--sub-langs", lang,
			"--convert-subs", "srt",
			"-o", filepath.Join(outDir, "%(title)s.%(ext)s"),
			channelURL,
		)
		out, err := cmd.CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				env.Logf("  %s", trimmed)
			}
		}
		return err
	}

	// Lightweight fallback: verify channel URL is reachable and guide user to install yt-dlp
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(channelURL)
	if err != nil {
		return fmt.Errorf("yt-dlp not found and channel fetch failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	titleRe := regexp.MustCompile(`<title>(.*?)</title>`)
	if m := titleRe.FindSubmatch(body); len(m) > 1 {
		env.Logf("Reached channel page: %s", string(m[1]))
	}
	return fmt.Errorf("yt-dlp is not installed on PATH; install yt-dlp (e.g. 'brew install yt-dlp') to download YouTube channel captions")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
