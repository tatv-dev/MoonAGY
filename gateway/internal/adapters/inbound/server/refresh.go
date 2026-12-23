package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"moonagy/internal/adapters/outbound/auth"
	"moonagy/internal/application"
	"moonagy/internal/domain/config"
)

const refreshCooldown = 30 * time.Second

// RefreshResult summarizes newly discovered models added across providers.
type RefreshResult struct {
	Added      map[string][]string `json:"added,omitempty"`
	AddedCount int                 `json:"addedCount"`
	Skipped    bool                `json:"skipped,omitempty"`
	Synced     bool                `json:"synced,omitempty"`
	Errors     map[string]string   `json:"errors,omitempty"`
}

// StartAutoRefresh runs a non-blocking startup model scan in the background so
// newly released models (e.g., ChatGPT, local runtimes, Anthropic) appear
// without delaying gateway startup.
func (s *Server) StartAutoRefresh(ctx context.Context) {
	go func() {
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res := s.RefreshModels(rctx, true)
		if res.AddedCount > 0 {
			var parts []string
			for pid, ids := range res.Added {
				parts = append(parts, fmt.Sprintf("%s: %s", pid, strings.Join(ids, ", ")))
			}
			fmt.Printf("  Auto-refresh  : added %d new model(s) (%s)\n", res.AddedCount, strings.Join(parts, "; "))
		}
	}()
}

// RefreshModels scans enabled curated providers for newly available models and
// appends them to the config vault without overwriting existing entries.
func (s *Server) RefreshModels(ctx context.Context, force bool) RefreshResult {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	if !force && !s.lastRefresh.IsZero() && time.Since(s.lastRefresh) < refreshCooldown {
		return RefreshResult{Skipped: true}
	}

	cfg := s.store.Get()
	discoveredByProvider := make(map[string][]config.ModelConfig)
	errs := make(map[string]string)

	for _, p := range cfg.Providers {
		if !p.Enabled {
			continue
		}
		switch {
		case p.AuthType == "chatgpt-oauth":
			pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			infos, acc, err := s.siwc.FetchModels(pctx, p.AccountID)
			cancel()
			if err != nil {
				errs[p.ID] = err.Error()
				continue
			}
			discoveredByProvider[p.ID] = mapChatGPTModels(infos, acc.AuthMode)

		case strings.EqualFold(strings.TrimSpace(p.Source), "local"):
			pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, models, err := fetchUpstreamModels(pctx, s.noRedirectClient(), p)
			cancel()
			if err != nil {
				errs[p.ID] = err.Error()
				continue
			}
			discoveredByProvider[p.ID] = mapLocalModels(models)

		case p.API == "anthropic-messages":
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, models, err := fetchUpstreamModels(pctx, s.noRedirectClient(), p)
			cancel()
			if err != nil {
				errs[p.ID] = err.Error()
				continue
			}
			discoveredByProvider[p.ID] = mapAnthropicModels(models)
		}
	}

	s.lastRefresh = time.Now()

	res := RefreshResult{
		Added:  make(map[string][]string),
		Errors: errs,
	}
	if len(errs) == 0 {
		res.Errors = nil
	}
	if len(discoveredByProvider) == 0 {
		res.Added = nil
		return res
	}

	updated, changed, err := s.store.Update(func(c *config.Config) (bool, error) {
		anyAdded := false
		for pid, models := range discoveredByProvider {
			if len(models) == 0 {
				continue
			}
			if added := application.MergeDiscoveredModels(c, pid, models); len(added) > 0 {
				res.Added[pid] = added
				res.AddedCount += len(added)
				anyAdded = true
			}
		}
		return anyAdded, nil
	})
	if err != nil {
		if res.Errors == nil {
			res.Errors = make(map[string]string)
		}
		res.Errors["store"] = err.Error()
		res.Added = nil
		res.AddedCount = 0
		return res
	}

	if res.AddedCount == 0 {
		res.Added = nil
	}

	if changed && res.AddedCount > 0 && s.applySync != nil {
		if _, serr := s.applySync(updated); serr != nil {
			if res.Errors == nil {
				res.Errors = make(map[string]string)
			}
			res.Errors["sync"] = serr.Error()
		} else {
			res.Synced = true
		}
	}

	return res
}

func (s *Server) handleRefreshModels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force bool `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body)
	}
	res := s.RefreshModels(r.Context(), body.Force)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"added":      res.Added,
		"addedCount": res.AddedCount,
		"skipped":    res.Skipped,
		"synced":     res.Synced,
		"errors":     res.Errors,
	})
}

func mapChatGPTModels(infos []auth.ChatGPTModelInfo, authMode string) []config.ModelConfig {
	defaultCtxWindow := 400000
	if authMode == auth.AuthModeCodex {
		defaultCtxWindow = 272000
	}
	out := make([]config.ModelConfig, 0, len(infos))
	for _, m := range infos {
		ctxWindow := m.ContextWindow
		if ctxWindow <= 0 {
			ctxWindow = defaultCtxWindow
		}
		efforts := m.ReasoningEfforts
		if len(efforts) == 0 {
			efforts = []string{"low", "medium", "high"}
		}
		defaultLevel := m.DefaultEffort
		if defaultLevel == "" {
			defaultLevel = "medium"
		}
		inputs := m.Inputs
		if len(inputs) == 0 {
			inputs = []string{"text", "image"}
		}
		out = append(out, config.ModelConfig{
			ID:            m.ID,
			Alias:         strings.ToLower(m.ID),
			Name:          m.Name,
			Enabled:       true,
			Inputs:        inputs,
			Reasoning:     m.Reasoning,
			Thinking:      config.ThinkingConfig{Mode: "anthropic-adaptive", Efforts: efforts, DefaultLevel: defaultLevel},
			ContextWindow: ctxWindow,
			MaxTokens:     128000,
			DefaultMaxOut: 16384,
			SupportsTools: true,
		})
	}
	return out
}

func mapLocalModels(models []discoveredModel) []config.ModelConfig {
	out := make([]config.ModelConfig, 0, len(models))
	for _, m := range models {
		out = append(out, config.ModelConfig{
			ID:            m.ID,
			Alias:         strings.ToLower(m.ID),
			Name:          m.Name,
			Enabled:       true,
			Inputs:        []string{"text"},
			ContextWindow: 128000,
			MaxTokens:     16384,
			DefaultMaxOut: 8192,
			SupportsTools: true,
		})
	}
	return out
}

func mapAnthropicModels(models []discoveredModel) []config.ModelConfig {
	out := make([]config.ModelConfig, 0, len(models))
	for _, m := range models {
		if !strings.HasPrefix(strings.ToLower(m.ID), "claude-") {
			continue
		}
		out = append(out, config.ModelConfig{
			ID:            m.ID,
			Alias:         strings.ToLower(m.ID),
			Name:          m.Name,
			Enabled:       true,
			Inputs:        []string{"text", "image"},
			Reasoning:     true,
			Thinking:      config.ThinkingConfig{Mode: "anthropic-adaptive", Efforts: []string{"low", "medium", "high", "max"}, DefaultLevel: "high"},
			ContextWindow: 200000,
			MaxTokens:     64000,
			DefaultMaxOut: 16384,
			SupportsTools: true,
		})
	}
	return out
}
