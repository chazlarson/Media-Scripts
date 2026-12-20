package scripts

import "github.com/chazlarson/media-scripts/internal/runner"

// RegisterAll registers all 37 Plex, Kometa, and TMDB scripts on reg.
func RegisterAll(reg *runner.Registry) {
	registerPlexLibraries(reg)
	registerPlexDiagnostics(reg)
	registerPlexMetadata(reg)
	registerPlexIDs(reg)
	registerPlexStatus(reg)
	registerPlexPeople(reg)
	registerPlexPosterResets(reg)
	registerPlexPosterGrabs(reg)
	registerKometaAuth(reg)
	registerKometaCollections(reg)
	registerKometaAssets(reg)
	registerKometaMetadata(reg)
	registerTMDBScripts(reg)
}
