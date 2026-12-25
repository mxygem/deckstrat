// Package config loads deckstrat settings from an optional JSON file and
// DECKSTRAT_* environment variables. Environment variables win.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultFile is read from the working directory when present.
	DefaultFile = ".env.json"
	envPrefix   = "DECKSTRAT_"
	// JustTCGKeyVar is JustTCG's conventional variable, read when
	// DECKSTRAT_JUST_TCG_API_KEY is unset.
	JustTCGKeyVar = "JUSTTCG_API_KEY"
)

type Config struct {
	// Env selects the section of the config file, e.g. "development".
	Env string
	// JustTCGAPIKey authenticates JustTCG price requests.
	JustTCGAPIKey string `json:"-"`
	// CacheDir holds cached catalog responses.
	CacheDir string
	// OfflineDir, when set, holds a card data snapshot that every
	// command reads instead of the TCGdex API. See cmd/snapshot.
	OfflineDir string
}

// keys maps config file keys, and the env vars made from them, to the
// fields they set.
func (c *Config) keys() map[string]*string {
	return map[string]*string{
		"just_tcg_api_key": &c.JustTCGAPIKey,
		"cache_dir":        &c.CacheDir,
		"offline_dir":      &c.OfflineDir,
	}
}

// Options let callers and tests override where config comes from.
type Options struct {
	// File is the config file path. Empty means DECKSTRAT_CONFIG, then DefaultFile.
	File string
	// Environ returns the environment as KEY=value pairs. Nil means os.Environ.
	Environ func() []string
}

// Load reads config. A missing config file is not an error.
//
// The file holds one object per environment:
//
//	{"development": {"just_tcg_api_key": "..."}}
//
// Each key can be overridden by an upper-cased env var, e.g.
// DECKSTRAT_JUST_TCG_API_KEY; JUSTTCG_API_KEY also sets the key, below
// the DECKSTRAT_ variable but above the file. DECKSTRAT_ENV (or ENVIRONMENT) picks the
// section and defaults to "development".
func Load(opts Options) (*Config, error) {
	environ := opts.Environ
	if environ == nil {
		environ = os.Environ
	}
	vars := envMap(environ())

	envName := firstNonEmpty(vars[envPrefix+"ENV"], vars["ENVIRONMENT"], "development")
	path := firstNonEmpty(opts.File, vars[envPrefix+"CONFIG"], DefaultFile)

	cfg := &Config{}
	fields := cfg.keys()

	sections := map[string]map[string]any{}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("loading %s: %w", path, err)
	default:
		if err := json.Unmarshal(b, &sections); err != nil {
			return nil, fmt.Errorf("loading %s: %w", path, err)
		}
	}
	for key, v := range sections[envName] {
		field, ok := fields[key]
		if !ok {
			continue
		}
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("reading %q config: %s must be a string", envName, key)
		}
		*field = s
	}

	// Env vars override file values.
	for key, field := range fields {
		if v, ok := vars[envPrefix+strings.ToUpper(key)]; ok {
			*field = v
		}
	}
	cfg.Env = envName
	if v := vars[JustTCGKeyVar]; v != "" && vars[envPrefix+"JUST_TCG_API_KEY"] == "" {
		cfg.JustTCGAPIKey = v
	}

	if cfg.CacheDir == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("finding cache dir: %w", err)
		}
		cfg.CacheDir = filepath.Join(dir, "deckstrat")
	}
	return cfg, nil
}

// RequireJustTCG reports a helpful error when the JustTCG key is missing.
func (c *Config) RequireJustTCG() error {
	if c.JustTCGAPIKey == "" {
		return fmt.Errorf("no JustTCG API key: set %s, %sJUST_TCG_API_KEY, or just_tcg_api_key under %q in %s", JustTCGKeyVar, envPrefix, c.Env, DefaultFile)
	}
	return nil
}

// String redacts secrets so a Config is safe to log with %v and %+v.
func (c Config) String() string {
	key := "<unset>"
	if c.JustTCGAPIKey != "" {
		key = "<redacted>"
	}
	return fmt.Sprintf("Config{Env:%s JustTCGAPIKey:%s CacheDir:%s OfflineDir:%s}", c.Env, key, c.CacheDir, c.OfflineDir)
}

func envMap(pairs []string) map[string]string {
	m := make(map[string]string, len(pairs))
	for _, p := range pairs {
		if k, v, ok := strings.Cut(p, "="); ok {
			m[k] = v
		}
	}
	return m
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// GoString redacts secrets for %#v.
func (c Config) GoString() string { return c.String() }
