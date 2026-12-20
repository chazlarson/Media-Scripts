package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chazlarson/media-scripts/internal/config"
	"github.com/chazlarson/media-scripts/internal/plex"
	"github.com/chazlarson/media-scripts/internal/tmdb"
)

// ParamSpec describes an optional runtime parameter shown in the Web UI and accepted via CLI flags.
type ParamSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder,omitempty"`
	Default     string `json:"default,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
}

// ScriptDef describes a runnable script in the unified toolkit.
type ScriptDef struct {
	ID           string                 `json:"id"`
	Aliases      []string               `json:"aliases,omitempty"`
	Category     string                 `json:"category"` // plex | kometa | tmdb
	Name         string                 `json:"name"`
	Description  string                 `json:"description"`
	RequiresPlex bool                   `json:"requires_plex"`
	RequiresTMDB bool                   `json:"requires_tmdb"`
	Params       []ParamSpec            `json:"params,omitempty"`
	Run          func(context.Context, *Env) error `json:"-"`
}

// Env is passed to every script execution.
type Env struct {
	Config  *config.Config
	WorkDir string
	Params  map[string]string

	logFn      func(level, msg string)
	progressFn func(current, total int, msg string)
}

func NewEnv(cfg *config.Config, workDir string, params map[string]string, logFn func(level, msg string), progressFn func(current, total int, msg string)) *Env {
	if params == nil {
		params = map[string]string{}
	}
	return &Env{
		Config:     cfg,
		WorkDir:    workDir,
		Params:     params,
		logFn:      logFn,
		progressFn: progressFn,
	}
}

func (e *Env) Logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if e.logFn != nil {
		e.logFn("info", msg)
	}
}

func (e *Env) Warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if e.logFn != nil {
		e.logFn("warn", msg)
	}
}

func (e *Env) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if e.logFn != nil {
		e.logFn("error", msg)
	}
}

func (e *Env) Debugf(format string, args ...any) {
	if e.Config != nil && e.Config.General.Verbose {
		msg := fmt.Sprintf(format, args...)
		if e.logFn != nil {
			e.logFn("debug", msg)
		}
	}
}

func (e *Env) Progress(current, total int, msg string) {
	if e.progressFn != nil {
		e.progressFn(current, total, msg)
	}
}

func (e *Env) Param(key, fallback string) string {
	if v := strings.TrimSpace(e.Params[key]); v != "" {
		return v
	}
	return fallback
}

// ResolvePath resolves a relative path against the script's WorkDir.
func (e *Env) ResolvePath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(e.WorkDir, p)
}

// EnsureDir creates a directory (resolved against WorkDir if relative).
func (e *Env) EnsureDir(p string) (string, error) {
	full := e.ResolvePath(p)
	if err := os.MkdirAll(full, 0o755); err != nil {
		return "", err
	}
	return full, nil
}

// Plex returns a configured Plex client.
func (e *Env) Plex() (*plex.Client, error) {
	if e.Config == nil || strings.TrimSpace(e.Config.Plex.URL) == "" || strings.TrimSpace(e.Config.Plex.Token) == "" {
		return nil, fmt.Errorf("plex.url and plex.token must be configured in config.yaml")
	}
	return plex.NewClient(
		e.Config.Plex.URL,
		e.Config.Plex.Token,
		e.Config.Plex.TimeoutSeconds,
		e.Config.Plex.SkipVerifySSL,
		e.Config.Plex.ClientIdentifier,
	), nil
}

// TMDB returns a configured TMDB client.
func (e *Env) TMDB() (*tmdb.Client, error) {
	if e.Config == nil || strings.TrimSpace(e.Config.TMDB.APIKey) == "" {
		return nil, fmt.Errorf("tmdb.api_key must be configured in config.yaml")
	}
	return tmdb.NewClient(e.Config.TMDB.APIKey, e.Config.TMDB.Language), nil
}

// SleepDelay waits for general.delay_seconds while honoring context cancellation.
func (e *Env) SleepDelay(ctx context.Context) error {
	if e.Config == nil || e.Config.General.DelaySeconds <= 0 {
		return ctx.Err()
	}
	d := time.Duration(e.Config.General.DelaySeconds) * time.Second
	if e.Config.General.DelaySeconds == 99 {
		d = 500 * time.Millisecond
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Registry holds all registered scripts.
type Registry struct {
	mu      sync.RWMutex
	scripts map[string]*ScriptDef
	aliases map[string]string
}

func NewRegistry() *Registry {
	return &Registry{
		scripts: make(map[string]*ScriptDef),
		aliases: make(map[string]string),
	}
}

func (r *Registry) Register(def *ScriptDef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := strings.ToLower(def.ID)
	r.scripts[id] = def
	r.aliases[id] = id
	r.aliases[strings.ToLower(def.Category+"/"+def.ID)] = id
	for _, a := range def.Aliases {
		la := strings.ToLower(a)
		r.aliases[la] = id
		r.aliases[strings.ToLower(def.Category+"/"+a)] = id
	}
}

func (r *Registry) Lookup(token string) (*ScriptDef, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t := strings.TrimSpace(strings.ReplaceAll(token, "\\", "/"))
	t = strings.TrimSuffix(t, ".py")
	key := strings.ToLower(t)
	if id, ok := r.aliases[key]; ok {
		return r.scripts[id], nil
	}
	return nil, fmt.Errorf("unknown script %q (run 'media-scripts list' to see available scripts)", token)
}

func (r *Registry) List(category string) []*ScriptDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cat := strings.ToLower(strings.TrimSpace(category))
	var out []*ScriptDef
	for _, s := range r.scripts {
		if cat != "" && strings.ToLower(s.Category) != cat {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].ID < out[j].ID
	})
	return out
}
