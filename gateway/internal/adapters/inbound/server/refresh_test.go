package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"moonagy/internal/adapters/outbound/antigravity"
	"moonagy/internal/adapters/outbound/telemetry"
	"moonagy/internal/adapters/outbound/vault"
	"moonagy/internal/domain/config"
)

func TestRefreshModelsChatGPTAddsNewPreservesDisabledAndRespectsCooldown(t *testing.T) {
	issuer := newFakeSIWCIssuer(t)
	defer issuer.srv.Close()

	codex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[
			{"slug":"gpt-test","display_name":"GPT Test","context_window":272000,"supported_reasoning_levels":[{"effort":"medium"}]},
			{"slug":"gpt-5.5-codex","display_name":"GPT 5.5 Codex","context_window":400000,"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}],"default_reasoning_level":"high","input_modalities":["text","image"]}
		]}`))
	}))
	defer codex.Close()

	srv := newCodexTestServer(t, issuer, codex.URL)
	// Disable existing gpt-test to verify refresh preserves existing toggle state.
	if _, _, err := srv.store.Update(func(c *config.Config) (bool, error) {
		c.Providers[0].Models[0].Enabled = false
		return true, nil
	}); err != nil {
		t.Fatalf("disable existing model: %v", err)
	}

	var syncCalls atomic.Int32
	srv.applySync = func(cfg config.Config) (antigravity.SyncStatus, error) {
		syncCalls.Add(1)
		return antigravity.SyncStatus{SettingsChanged: true}, nil
	}

	res := srv.RefreshModels(context.Background(), true)
	if res.AddedCount != 1 || !res.Synced || res.Skipped {
		t.Fatalf("unexpected refresh result: %+v", res)
	}
	if !slices.Equal(res.Added["chatgpt-sub"], []string{"gpt-5.5-codex"}) {
		t.Fatalf("added = %v, want [gpt-5.5-codex]", res.Added["chatgpt-sub"])
	}
	if syncCalls.Load() != 1 {
		t.Fatalf("syncCalls = %d, want 1", syncCalls.Load())
	}

	prov := srv.store.Get().Providers[0]
	if len(prov.Models) != 2 {
		t.Fatalf("models len = %d, want 2", len(prov.Models))
	}
	if prov.Models[0].Enabled {
		t.Fatalf("expected existing gpt-test to remain disabled")
	}
	if prov.Models[1].ID != "gpt-5.5-codex" || !prov.Models[1].Enabled || prov.Models[1].ContextWindow != 400000 {
		t.Fatalf("unexpected new model: %+v", prov.Models[1])
	}

	// Non-forced refresh within cooldown must skip without syncing.
	cooldownRes := srv.RefreshModels(context.Background(), false)
	if !cooldownRes.Skipped || syncCalls.Load() != 1 {
		t.Fatalf("expected cooldown skip, got %+v (syncCalls=%d)", cooldownRes, syncCalls.Load())
	}

	// Forced refresh when no new models exist must NOT trigger applySync again.
	noopRes := srv.RefreshModels(context.Background(), true)
	if noopRes.AddedCount != 0 || noopRes.Synced || syncCalls.Load() != 1 {
		t.Fatalf("expected no-op refresh, got %+v (syncCalls=%d)", noopRes, syncCalls.Load())
	}
}

func TestRefreshModelsSkipsAggregatorAndHandlesHTTPPost(t *testing.T) {
	var openrouterCalls atomic.Int32
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		openrouterCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"some/model-a"},{"id":"some/model-b"}]}`))
	}))
	defer openrouter.Close()

	dir := t.TempDir()
	store, err := vault.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := store.Get()
	cfg.Server.AllowInsecureLAN = true
	cfg.Providers = []config.ProviderConfig{{
		ID: "openrouter", Name: "OpenRouter", Enabled: true,
		API: "openai-compatible", BaseURL: openrouter.URL,
		AuthType: "bearer", APIKey: config.NewSecret("sk-or-test"),
		Source: "manual",
		Models: []config.ModelConfig{{ID: "existing/model", Alias: "existing", Enabled: true}},
	}}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	srv := New(store, telemetry.NewStore(filepath.Join(dir, "data")))
	srv.applySync = func(c config.Config) (antigravity.SyncStatus, error) {
		t.Fatalf("applySync should not be called for openrouter")
		return antigravity.SyncStatus{}, nil
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/providers/refresh", nil)
	req.Host = "127.0.0.1:24180"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/providers/refresh status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK         bool `json:"ok"`
		AddedCount int  `json:"addedCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.OK || resp.AddedCount != 0 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if openrouterCalls.Load() != 0 {
		t.Fatalf("expected openrouter not to be polled on auto-refresh, got %d calls", openrouterCalls.Load())
	}
}
