# Media-Scripts

A single, standalone Go executable (with an embedded Web UI) that unifies all 37 Plex, Kometa, and TMDB utilities plus the **Plex Image Picker**—with a built-in Configuration Manager and automatic migration from legacy `config.yaml` files.

## Highlights

- **Single double-clickable executable** for **macOS, Windows, and Linux** (zero Python/runtime dependencies).
- **Embedded Web UI** (opens automatically in your browser when double-clicked):
  - **Tools**: Run any of the 37 Plex, Kometa, or TMDB scripts with live streaming logs, progress bars, and cancellation.
  - **Image Picker**: Browse Plex libraries, shows, seasons, and episodes; pick posters, backgrounds, logos, or square art; upload from URL or local file; scan your asset directory for missing posters.
  - **Configuration**: Visual editor for the clean v2 `config.yaml` schema, Plex connection tester, YAML preview, and one-click **Import / Migrate Legacy `config.yaml`**.
- **Full CLI & Docker support** from the exact same binary.

---

## Quick Start

### 1. Build (or download a release binary)

```bash
# Build for your current OS
make build
# -> dist/media-scripts

# Cross-compile for macOS (arm64/amd64), Windows (amd64/arm64), and Linux (amd64/arm64)
make build-all
```

### 2. Double-click to launch the Web UI

Double-click `media-scripts` (or `media-scripts.exe` on Windows), or run it with no arguments:

```bash
./dist/media-scripts
```

It starts a local web server (default `http://127.0.0.1:8787`, automatically picking a free port if busy) and opens your default browser.

### 3. CLI Usage

```bash
# List all 37 scripts
media-scripts list
media-scripts list plex

# Run any script directly
media-scripts list-libraries
media-scripts grab-all-posters
media-scripts check-square-art --sample-size=10
media-scripts plex/delete-collections --dry-run=true

# Migrate an existing legacy v1 config.yaml to v2 (saves a .v1.bak backup)
media-scripts migrate --from config.yaml

# Create a fresh v2 config.yaml
media-scripts init-config

# Start Web UI headless / custom port
media-scripts ui --addr 0.0.0.0:8787 --no-browser
```

---

## Configuration & Legacy Migration

Media Scripts v2 uses a clean, strongly-typed YAML schema (`schema_version: 2`) with real booleans, YAML lists (no more comma/pipe-separated strings), and native maps.

- **Automatic compatibility**: If you point `media-scripts` at an older Python `config.yaml`, it automatically detects and migrates it in memory.
- **Upgrade on disk**: Run `media-scripts migrate --from config.yaml` (which writes a `.v1.bak` backup first), or open the **Configuration** tab in the Web UI and click **Import Legacy `config.yaml`**.

---

## Docker

```bash
docker build -t media-scripts .

# Run the Web UI + Image Picker + Config Manager on http://localhost:8787
docker run --rm -p 8787:8787 -v /path/to/config:/config media-scripts

# Run a single CLI script
docker run --rm -v /path/to/config:/config media-scripts list
docker run --rm -v /path/to/config:/config media-scripts grab-all-posters
```

`/config` holds `config.yaml` plus any SQLite databases, logs, and downloaded artwork. On first start with no `config.yaml`, a starter v2 `config.yaml` is created automatically.

---

## Included Tools (37 Scripts + Image Picker)

### Plex (25)
`actor-count`, `adjust-added-dates`, `apply-all-status`, `build-assets-tmdb`, `check-square-art`, `crew-count`, `delete-collections`, `grab-all-ids`, `grab-all-info`, `grab-all-posters`, `grab-all-status`, `grab-imdb-posters`, `import-ids`, `list-collections`, `list-item-ids`, `list-libraries`, `list-low-poster-counts`, `refresh-metadata`, `rematch-items`, `reset-posters-plex`, `reset-posters-tmdb`, `reverse-genres`, `set-user-rating`, `show-all-playlists`, `user-emails`

### Kometa (9)
`captions`, `clean-overlay-backup`, `extract-collections`, `kometa-mal-auth`, `kometa-trakt-auth`, `metadata-extractor`, `originals-to-assets`, `overlay-default-posters`, `top-n-actor-coll`

### TMDB (3)
`get-tmdb-original-language`, `tmdb-logos`, `tmdb-people`

### Folded-In Web App
**Plex Image Picker** is built directly into the **Image Picker** tab of the Web UI.

---

## Legacy Python Scripts

The original Python scripts (`Plex/`, `Kometa/`, `TMDB/`, `plex-image-picker/`, `orchestrator.py`) remain in the repository for reference until you're ready to remove them.
