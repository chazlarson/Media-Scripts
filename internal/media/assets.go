package media

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var invalidFilenameRe = regexp.MustCompile(`[/\\?%*:|"<>\x7F\x00-\x1F]`)

// SanitizeFilename replaces characters illegal on Windows/macOS/Linux filesystems.
func SanitizeFilename(name string) string {
	cleaned := invalidFilenameRe.ReplaceAllString(strings.TrimSpace(name), "-")
	cleaned = strings.TrimRight(cleaned, ". ")
	if cleaned == "" {
		return "unnamed"
	}
	return cleaned
}

// RemoveLeadingArticles strips common leading English/Spanish articles matching Plex helpers.
func RemoveLeadingArticles(s string) string {
	for _, prefix := range []string{"The ", "A ", "An ", "El "} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimPrefix(s, prefix)
		}
	}
	return s
}

// LetterDir returns the Kometa subfolder bucket ("A"-"Z", "0"-"9", or "Other").
func LetterDir(title string) string {
	s := strings.TrimSpace(RemoveLeadingArticles(title))
	if s == "" {
		return "Other"
	}
	r := rune(s[0])
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
		return string(unicode.ToUpper(r))
	}
	if r >= '0' && r <= '9' {
		return string(r)
	}
	return "Other"
}

// AssetPathOptions controls Kometa asset directory path layout.
type AssetPathOptions struct {
	AssetDir               string
	LibraryName            string
	AssetsByLibrary        bool
	UseAssetFolders        bool
	UseAssetSubfolders     bool
	UseAssetTypeSubfolders bool
}

// AssetTargetPath computes the destination file path for a Kometa asset.
// itemType is one of "movie", "show", "season", "episode", "collection".
// artType is one of "poster", "background", "logo", "square".
// ext includes leading dot, e.g. ".jpg".
func AssetTargetPath(opts AssetPathOptions, itemType, assetName, artType string, seasonNum, episodeNum int, ext string) string {
	if ext == "" {
		ext = ".jpg"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	safeAsset := SanitizeFilename(assetName)
	base := opts.AssetDir
	if base == "" {
		base = "assets"
	}
	if opts.AssetsByLibrary && opts.LibraryName != "" {
		base = filepath.Join(base, SanitizeFilename(opts.LibraryName))
	}
	if opts.UseAssetTypeSubfolders {
		switch itemType {
		case "movie":
			base = filepath.Join(base, "movie")
		case "show", "season", "episode":
			base = filepath.Join(base, "show")
		case "collection":
			base = filepath.Join(base, "collections")
		}
	}
	if opts.UseAssetSubfolders {
		if itemType == "collection" {
			base = filepath.Join(base, "Collections")
		} else {
			base = filepath.Join(base, LetterDir(assetName))
		}
	}

	if opts.UseAssetFolders {
		dir := filepath.Join(base, safeAsset)
		return filepath.Join(dir, AssetFilenameInFolder(itemType, artType, seasonNum, episodeNum, ext))
	}
	return filepath.Join(base, AssetFilenameFlat(safeAsset, itemType, artType, seasonNum, episodeNum, ext))
}

// AssetFilenameInFolder returns the Kometa asset filename inside an item's asset folder.
func AssetFilenameInFolder(itemType, artType string, seasonNum, episodeNum int, ext string) string {
	switch itemType {
	case "season":
		if artType == "background" {
			return fmt.Sprintf("Season%02d_background%s", seasonNum, ext)
		}
		if artType == "square" {
			return fmt.Sprintf("Season%02d_square%s", seasonNum, ext)
		}
		return fmt.Sprintf("Season%02d%s", seasonNum, ext)
	case "episode":
		if artType == "background" {
			return fmt.Sprintf("S%02dE%02d_background%s", seasonNum, episodeNum, ext)
		}
		if artType == "square" {
			return fmt.Sprintf("S%02dE%02d_square%s", seasonNum, episodeNum, ext)
		}
		return fmt.Sprintf("S%02dE%02d%s", seasonNum, episodeNum, ext)
	default:
		switch artType {
		case "background":
			return "background" + ext
		case "logo":
			return "logo" + ext
		case "square":
			return "square" + ext
		default:
			return "poster" + ext
		}
	}
}

// AssetFilenameFlat returns the Kometa asset filename when asset folders are disabled.
func AssetFilenameFlat(safeAsset, itemType, artType string, seasonNum, episodeNum int, ext string) string {
	switch itemType {
	case "season":
		if artType == "background" {
			return fmt.Sprintf("%s_Season%02d_background%s", safeAsset, seasonNum, ext)
		}
		return fmt.Sprintf("%s_Season%02d%s", safeAsset, seasonNum, ext)
	case "episode":
		if artType == "background" {
			return fmt.Sprintf("%s_S%02dE%02d_background%s", safeAsset, seasonNum, episodeNum, ext)
		}
		return fmt.Sprintf("%s_S%02dE%02d%s", safeAsset, seasonNum, episodeNum, ext)
	default:
		switch artType {
		case "background":
			return fmt.Sprintf("%s_background%s", safeAsset, ext)
		case "logo":
			return fmt.Sprintf("%s_logo%s", safeAsset, ext)
		case "square":
			return fmt.Sprintf("%s_square%s", safeAsset, ext)
		default:
			return safeAsset + ext
		}
	}
}
