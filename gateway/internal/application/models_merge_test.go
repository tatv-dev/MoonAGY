package application

import (
	"slices"
	"testing"

	"moonagy/internal/domain/config"
)

func TestMergeDiscoveredModelsAppendsAndPreservesExisting(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Providers = []config.ProviderConfig{
		{
			ID:      "other",
			Enabled: true,
			Models: []config.ModelConfig{
				{ID: "gpt-5.3", Alias: "gpt-5.3", Enabled: true},
			},
		},
		{
			ID:      "chatgpt-sub",
			Enabled: true,
			Models: []config.ModelConfig{
				{
					ID:            "gpt-5.2",
					Alias:         "my-custom-alias",
					Name:          "GPT 5.2 Custom",
					Enabled:       false,
					EmulatedTools: []string{"read_file"},
					Roles:         []string{"executor"},
				},
			},
		},
	}

	discovered := []config.ModelConfig{
		{ID: "gpt-5.2", Name: "GPT 5.2", Enabled: true},
		{ID: "gpt-5.3", Name: "GPT 5.3", Enabled: true},
		{ID: "gpt-5.4", Name: "GPT 5.4", Enabled: true},
	}

	added := MergeDiscoveredModels(&cfg, "chatgpt-sub", discovered)
	if !slices.Equal(added, []string{"gpt-5.3", "gpt-5.4"}) {
		t.Fatalf("added = %v, want [gpt-5.3 gpt-5.4]", added)
	}

	models := cfg.Providers[1].Models
	if len(models) != 3 {
		t.Fatalf("models len = %d, want 3", len(models))
	}

	// Existing model must remain completely untouched.
	if models[0].Enabled || models[0].Alias != "my-custom-alias" || models[0].Name != "GPT 5.2 Custom" {
		t.Fatalf("existing model mutated: %+v", models[0])
	}
	if !slices.Equal(models[0].EmulatedTools, []string{"read_file"}) || !slices.Equal(models[0].Roles, []string{"executor"}) {
		t.Fatalf("existing model metadata mutated: %+v", models[0])
	}

	// Colliding alias from "other" provider must be deduplicated with provider prefix.
	if models[1].ID != "gpt-5.3" || models[1].Alias != "chatgpt-sub-gpt-5.3" {
		t.Fatalf("deduped model = %+v", models[1])
	}
	if models[2].ID != "gpt-5.4" || models[2].Alias != "gpt-5.4" {
		t.Fatalf("new model = %+v", models[2])
	}
}

func TestMergeDiscoveredModelsSkipsDisabledOrMissing(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Providers = []config.ProviderConfig{
		{ID: "disabled-prov", Enabled: false},
	}

	if got := MergeDiscoveredModels(&cfg, "disabled-prov", []config.ModelConfig{{ID: "m1"}}); len(got) != 0 {
		t.Fatalf("expected nil for disabled provider, got %v", got)
	}
	if got := MergeDiscoveredModels(&cfg, "missing-prov", []config.ModelConfig{{ID: "m1"}}); len(got) != 0 {
		t.Fatalf("expected nil for missing provider, got %v", got)
	}
}

func TestMergeDiscoveredModelsNoopWhenAllExist(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Providers = []config.ProviderConfig{
		{
			ID:      "chatgpt-sub",
			Enabled: true,
			Models:  []config.ModelConfig{{ID: "gpt-5.2", Alias: "gpt-5.2", Enabled: true}},
		},
	}

	if got := MergeDiscoveredModels(&cfg, "chatgpt-sub", []config.ModelConfig{{ID: "gpt-5.2"}}); len(got) != 0 {
		t.Fatalf("expected no additions, got %v", got)
	}
	if len(cfg.Providers[0].Models) != 1 {
		t.Fatalf("expected 1 model, got %d", len(cfg.Providers[0].Models))
	}
}
