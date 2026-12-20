package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyTemplate(t *testing.T) {
	templatePath := filepath.Join("..", "..", "config.template.yaml")
	data, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatalf("read config.template.yaml: %v", err)
	}
	if !IsLegacyYAML(data) {
		t.Fatalf("expected config.template.yaml to be detected as legacy v1 YAML")
	}

	cfg, wasLegacy, notes, err := ParseBytes(data)
	if err != nil {
		t.Fatalf("ParseBytes failed: %v", err)
	}
	if !wasLegacy {
		t.Fatalf("expected wasLegacy=true")
	}
	if len(notes) == 0 {
		t.Fatalf("expected migration notes")
	}
	if cfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("schema version = %d, want %d", cfg.SchemaVersion, CurrentSchemaVersion)
	}
	if len(cfg.Plex.Libraries) != 3 || cfg.Plex.Libraries[0] != "Movies" || cfg.Plex.Libraries[2] != "Movies 4K" {
		t.Errorf("unexpected libraries: %#v", cfg.Plex.Libraries)
	}
	if cfg.Artwork.PosterDepth != 20 {
		t.Errorf("poster_depth = %d, want 20", cfg.Artwork.PosterDepth)
	}
	if len(cfg.Artwork.Collections) != 0 {
		t.Errorf("expected placeholder Bing|Bang|Boing to be cleared, got %#v", cfg.Artwork.Collections)
	}
	if len(cfg.ResetPosters.TargetLabels) != 0 {
		t.Errorf("expected placeholder target_labels to be cleared, got %#v", cfg.ResetPosters.TargetLabels)
	}
	if !cfg.MetadataExport.Fields.Title || !cfg.MetadataExport.OnlyFirstGenre {
		t.Errorf("expected metadata export fields preserved")
	}

	// Round-trip save & reload as v2
	tmp := filepath.Join(t.TempDir(), "config.yaml")
	if err := cfg.Save(tmp); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	res, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if res.WasLegacy {
		t.Errorf("expected saved v2 config not to be detected as legacy")
	}
	if len(res.Config.Plex.Libraries) != 3 {
		t.Errorf("expected 3 libraries after reload, got %d", len(res.Config.Plex.Libraries))
	}
}
