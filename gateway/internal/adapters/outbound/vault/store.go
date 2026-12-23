package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"moonagy/internal/domain/config"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// persistedProvider mirrors config.ProviderConfig but writes raw API keys explicitly
// ONLY when persisting to the 0600 config vault file on disk.
type persistedProvider struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Enabled       bool                 `json:"enabled"`
	API           string               `json:"api"`
	BaseURL       string               `json:"baseUrl"`
	AuthType      string               `json:"auth"`
	APIKeyRaw     string               `json:"apiKey"`
	AccountID     string               `json:"accountId,omitempty"`
	CustomHeaders map[string]string    `json:"customHeaders,omitempty"`
	Source        string               `json:"source,omitempty"`
	Models        []config.ModelConfig `json:"models"`
}

type persistedConfig struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Server        config.ServerConfig      `json:"server"`
	Providers     []persistedProvider      `json:"providers"`
	Routing       config.RoutingConfig     `json:"routing"`
	Guardrails    config.GuardrailConfig   `json:"guardrails"`
	Antigravity   config.AntigravityConfig `json:"antigravity"`
	UpdatedAt     time.Time                `json:"updatedAt,omitempty"`
}

// Store manages thread-safe access and atomic 0600 persistence for config.Config.
type Store struct {
	mu        sync.RWMutex
	writeMu   sync.Mutex
	path      string
	cfg       config.Config
	listeners []func(config.Config)
}

// DefaultConfigDir returns an OS-native per-user config directory.
func DefaultConfigDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("MOONAGY_CONFIG_DIR")); env != "" {
		return env, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "moonagy"), nil
}

// DefaultConfigPath returns the path to the 0600 config vault file.
func DefaultConfigPath() (string, error) {
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// DefaultDataDir returns the path for telemetry & runtime state.
func DefaultDataDir() (string, error) {
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "data"), nil
}

func NewStore(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return nil, err
		}
	}
	s := &Store{
		path: path,
		cfg:  config.DefaultConfig(),
	}
	if err := s.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Exists() bool {
	_, err := os.Stat(s.path)
	return err == nil
}

func (s *Store) OnChange(fn func(config.Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
}

func (s *Store) Get() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func (s *Store) Load() error {
	if err := rejectSymlink(s.path); err != nil {
		return err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var pc persistedConfig
	if err := json.Unmarshal(raw, &pc); err != nil {
		return fmt.Errorf("parse config %s: %w", s.path, err)
	}
	cfg := fromPersisted(pc)
	applyDefaults(&cfg)
	if err := config.ValidateConfig(&cfg); err != nil {
		return fmt.Errorf("invalid config %s: %w", s.path, err)
	}

	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return nil
}

// Save validates, persists atomically with 0600 permissions, and notifies listeners.
func (s *Store) Save(next config.Config) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.saveLocked(next)
}

func (s *Store) saveLocked(next config.Config) error {
	applyDefaults(&next)
	if err := config.ValidateConfig(&next); err != nil {
		return err
	}
	next.UpdatedAt = time.Now().UTC()

	if err := s.writeAtomic(next); err != nil {
		return err
	}

	s.mu.Lock()
	s.cfg = cloneConfig(next)
	listeners := append([]func(config.Config){}, s.listeners...)
	s.mu.Unlock()

	for _, fn := range listeners {
		fn(cloneConfig(next))
	}
	return nil
}

// Update applies fn to a cloned configuration under the write lock and
// persists atomically only when fn reports changed == true.
func (s *Store) Update(fn func(*config.Config) (bool, error)) (config.Config, bool, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	next := s.Get()
	changed, err := fn(&next)
	if err != nil {
		return config.Config{}, false, err
	}
	if !changed {
		return s.Get(), false, nil
	}
	if err := s.saveLocked(next); err != nil {
		return config.Config{}, false, err
	}
	return s.Get(), true, nil
}

// UpdateFromAPI merges incoming UI/API config with existing secrets so masked
// placeholders never overwrite stored credentials, then validates & saves.
func (s *Store) UpdateFromAPI(incoming config.Config) (config.Config, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	current := s.Get()
	existingSecrets := make(map[string]config.SecretString, len(current.Providers))
	existingHeaders := make(map[string]map[string]string, len(current.Providers))
	for _, p := range current.Providers {
		existingSecrets[p.ID] = p.APIKey
		existingHeaders[p.ID] = p.CustomHeaders
	}

	for i := range incoming.Providers {
		p := &incoming.Providers[i]
		raw := p.APIKey.Expose()
		if raw == "" || strings.Contains(raw, "••••") || raw == "[REDACTED]" {
			if prev, ok := existingSecrets[p.ID]; ok {
				p.APIKey = prev
			} else if strings.Contains(raw, "••••") || raw == "[REDACTED]" {
				return config.Config{}, fmt.Errorf("provider %q: masked placeholder cannot be used as a new apiKey", p.ID)
			}
		}
		if len(p.CustomHeaders) > 0 {
			prevHdrs := existingHeaders[p.ID]
			for hk, hv := range p.CustomHeaders {
				if hv == "" || strings.Contains(hv, "••••") || hv == "[REDACTED]" {
					if pv, ok := prevHdrs[hk]; ok {
						p.CustomHeaders[hk] = pv
					} else if strings.Contains(hv, "••••") || hv == "[REDACTED]" {
						return config.Config{}, fmt.Errorf("provider %q header %q: masked placeholder cannot be saved for new header", p.ID, hk)
					}
				}
			}
		}
	}

	if err := s.saveLocked(incoming); err != nil {
		return config.Config{}, err
	}
	return s.Get(), nil
}

func (s *Store) writeAtomic(cfg config.Config) error {
	dir := filepath.Dir(s.path)
	if err := ensureSafeDir(dir); err != nil {
		return err
	}
	if err := rejectSymlink(s.path); err != nil {
		return err
	}

	pc := toPersisted(cfg)
	data, err := json.MarshalIndent(pc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ReplaceFile(tmpName, s.path); err != nil {
		return fmt.Errorf("atomic rename config: %w", err)
	}
	cleanup = false
	return nil
}

func ensureSafeDir(dir string) error {
	info, err := os.Lstat(dir)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink config directory: %s", dir)
		}
		if !info.IsDir() {
			return fmt.Errorf("config path is not a directory: %s", dir)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

func rejectSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink file for security: %s", path)
	}
	return nil
}

func toPersisted(cfg config.Config) persistedConfig {
	providers := make([]persistedProvider, len(cfg.Providers))
	for i, p := range cfg.Providers {
		providers[i] = persistedProvider{
			ID:            p.ID,
			Name:          p.Name,
			Enabled:       p.Enabled,
			API:           p.API,
			BaseURL:       p.BaseURL,
			AuthType:      p.AuthType,
			APIKeyRaw:     p.APIKey.Expose(),
			AccountID:     p.AccountID,
			CustomHeaders: cloneMap(p.CustomHeaders),
			Source:        p.Source,
			Models:        append([]config.ModelConfig{}, p.Models...),
		}
	}
	return persistedConfig{
		SchemaVersion: cfg.SchemaVersion,
		Server:        cfg.Server,
		Providers:     providers,
		Routing:       cfg.Routing,
		Guardrails:    cfg.Guardrails,
		Antigravity:   cfg.Antigravity,
		UpdatedAt:     cfg.UpdatedAt,
	}
}

func fromPersisted(pc persistedConfig) config.Config {
	providers := make([]config.ProviderConfig, len(pc.Providers))
	for i, p := range pc.Providers {
		providers[i] = config.ProviderConfig{
			ID:            p.ID,
			Name:          p.Name,
			Enabled:       p.Enabled,
			API:           p.API,
			BaseURL:       p.BaseURL,
			AuthType:      p.AuthType,
			APIKey:        config.NewSecret(p.APIKeyRaw),
			AccountID:     p.AccountID,
			CustomHeaders: cloneMap(p.CustomHeaders),
			Source:        p.Source,
			Models:        append([]config.ModelConfig{}, p.Models...),
		}
	}
	return config.Config{
		SchemaVersion: pc.SchemaVersion,
		Server:        pc.Server,
		Providers:     providers,
		Routing:       pc.Routing,
		Guardrails:    pc.Guardrails,
		Antigravity:   pc.Antigravity,
		UpdatedAt:     pc.UpdatedAt,
	}
}

func applyDefaults(cfg *config.Config) {
	def := config.DefaultConfig()
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = config.CurrentSchemaVer
	}
	if cfg.Server.Host == "" {
		cfg.Server.Host = def.Server.Host
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = def.Server.Port
	}
	if cfg.Server.ReadTimeoutSec == 0 {
		cfg.Server.ReadTimeoutSec = def.Server.ReadTimeoutSec
	}
	if cfg.Server.WriteTimeoutSec == 0 {
		cfg.Server.WriteTimeoutSec = def.Server.WriteTimeoutSec
	}
	if cfg.Server.UpstreamTimeout == 0 {
		cfg.Server.UpstreamTimeout = def.Server.UpstreamTimeout
	}
	if cfg.Routing.TierMap == nil {
		cfg.Routing.TierMap = map[string]string{}
	}
	if cfg.Guardrails.MaxRequestsPerMinute <= 0 {
		cfg.Guardrails.MaxRequestsPerMinute = def.Guardrails.MaxRequestsPerMinute
	}
	if cfg.Guardrails.MaxConcurrent == 0 {
		cfg.Guardrails.MaxConcurrent = def.Guardrails.MaxConcurrent
	}
	if cfg.Guardrails.BreakerFailureLimit == 0 {
		cfg.Guardrails.BreakerFailureLimit = def.Guardrails.BreakerFailureLimit
	}
	if cfg.Guardrails.BreakerCooldownSec == 0 {
		cfg.Guardrails.BreakerCooldownSec = def.Guardrails.BreakerCooldownSec
	}
	sanitizeLegacySources(cfg)
}

// sanitizeLegacySources migrates legacy provider sources and strips retired
// model tags on load/save without ever dropping providers, models, or API keys.
func sanitizeLegacySources(cfg *config.Config) {
	const legacySource = "omp"
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if strings.EqualFold(strings.TrimSpace(p.Source), legacySource) {
			p.Source = "manual"
		}
		for j := range p.Models {
			m := &p.Models[j]
			if len(m.Tags) == 0 {
				continue
			}
			filtered := make([]string, 0, len(m.Tags))
			changed := false
			for _, tag := range m.Tags {
				if strings.EqualFold(strings.TrimSpace(tag), legacySource) {
					changed = true
					continue
				}
				filtered = append(filtered, tag)
			}
			if changed {
				if len(filtered) == 0 {
					m.Tags = nil
				} else {
					m.Tags = filtered
				}
			}
		}
	}
}

func cloneConfig(cfg config.Config) config.Config {
	out := cfg
	out.Providers = make([]config.ProviderConfig, len(cfg.Providers))
	for i, p := range cfg.Providers {
		cp := p
		cp.CustomHeaders = cloneMap(p.CustomHeaders)
		cp.Models = make([]config.ModelConfig, len(p.Models))
		for j, m := range p.Models {
			cm := m
			cm.Inputs = append([]string{}, m.Inputs...)
			cm.Roles = append([]string{}, m.Roles...)
			cm.EmulatedTools = append([]string(nil), m.EmulatedTools...)
			cm.Tags = append([]string{}, m.Tags...)
			cm.Thinking.Efforts = append([]string{}, m.Thinking.Efforts...)
			cp.Models[j] = cm
		}
		out.Providers[i] = cp
	}
	out.Routing.TierMap = cloneMap(cfg.Routing.TierMap)
	out.Routing.FallbackOrder = append([]string{}, cfg.Routing.FallbackOrder...)
	out.Antigravity.SyncedModels = append([]string{}, cfg.Antigravity.SyncedModels...)
	return out
}

func cloneMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
