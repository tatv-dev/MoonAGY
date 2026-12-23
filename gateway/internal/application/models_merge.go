package application

import (
	"fmt"
	"strings"

	"moonagy/internal/domain/config"
)

// MergeDiscoveredModels appends newly discovered models to the named enabled
// provider while preserving all existing model entries, toggles, aliases, and
// overrides. Returns the list of newly appended model IDs.
func MergeDiscoveredModels(cfg *config.Config, providerID string, discovered []config.ModelConfig) []string {
	if cfg == nil || len(discovered) == 0 {
		return nil
	}

	var target *config.ProviderConfig
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == providerID {
			target = &cfg.Providers[i]
			break
		}
	}
	if target == nil || !target.Enabled {
		return nil
	}

	existingIDs := make(map[string]bool, len(target.Models))
	for _, m := range target.Models {
		if id := strings.TrimSpace(m.ID); id != "" {
			existingIDs[id] = true
		}
	}

	usedAliases := make(map[string]bool)
	for _, p := range cfg.Providers {
		for _, m := range p.Models {
			a := strings.TrimSpace(m.Alias)
			if a == "" {
				a = strings.ToLower(strings.TrimSpace(m.ID))
			}
			if a != "" {
				usedAliases[a] = true
			}
		}
	}

	prefix := strings.ToLower(strings.TrimSpace(providerID))
	var added []string
	for _, cand := range discovered {
		id := strings.TrimSpace(cand.ID)
		if id == "" || existingIDs[id] {
			continue
		}
		cand.ID = id
		if strings.TrimSpace(cand.Name) == "" {
			cand.Name = id
		}

		alias := strings.TrimSpace(cand.Alias)
		if alias == "" {
			alias = strings.ToLower(id)
		}
		if usedAliases[alias] {
			base := alias
			if prefix != "" && !strings.HasPrefix(base, prefix+"-") {
				base = prefix + "-" + base
			}
			candAlias := base
			for n := 2; usedAliases[candAlias]; n++ {
				candAlias = fmt.Sprintf("%s-%d", base, n)
			}
			alias = candAlias
		}
		cand.Alias = alias

		existingIDs[id] = true
		usedAliases[alias] = true
		target.Models = append(target.Models, cand)
		added = append(added, id)
	}
	return added
}
