package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"moonagy/internal/adapters/outbound/vault"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"moonagy/internal/adapters/outbound/antigravity"
	"moonagy/internal/adapters/outbound/auth"
	"moonagy/internal/adapters/outbound/searchai"
	"moonagy/internal/domain/config"
)

type providerPreset struct {
	ID            string
	Name          string
	API           string
	Auth          string
	BaseURL       string
	DefaultModel  string
	Reasoning     bool
	ContextWindow int
	MaxTokens     int
}

var cliPresets = map[string]providerPreset{
	"anthropic":        {ID: "anthropic", Name: "Anthropic", API: "anthropic-messages", Auth: "apiKey", BaseURL: "https://api.anthropic.com", DefaultModel: "claude-sonnet-5-6", Reasoning: true, ContextWindow: 1000000, MaxTokens: 128000},
	"openai":           {ID: "openai", Name: "OpenAI", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-6.3-astra", Reasoning: true, ContextWindow: 1050000, MaxTokens: 128000},
	"openai-responses": {ID: "openai-responses", Name: "OpenAI Responses", API: "openai-responses", Auth: "bearer", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-6.3-astra", Reasoning: true, ContextWindow: 1050000, MaxTokens: 128000},
	"flyrouter":        {ID: "flyrouter", Name: "FlyRouter", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.flyrouter.ai/v1", DefaultModel: "deepseek-v4.1-flash-1214-free", Reasoning: true, ContextWindow: 128000, MaxTokens: 16384},
	"openrouter":       {ID: "openrouter", Name: "OpenRouter", API: "openai-compatible", Auth: "bearer", BaseURL: "https://openrouter.ai/api/v1", DefaultModel: "anthropic/claude-sonnet-5.6", Reasoning: true, ContextWindow: 1000000, MaxTokens: 128000},
	"deepseek":         {ID: "deepseek", Name: "DeepSeek", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.deepseek.com/v1", DefaultModel: "deepseek-flash", Reasoning: true, ContextWindow: 1048576, MaxTokens: 393216},
	"deepseek-v4":      {ID: "deepseek-v4", Name: "DeepSeek V4", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.deepseek.com/v1", DefaultModel: "deepseek-v4-pro", Reasoning: true, ContextWindow: 1048576, MaxTokens: 393216},
	"groq":             {ID: "groq", Name: "Groq", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.groq.com/openai/v1", DefaultModel: "openai/gpt-oss-120b", Reasoning: true, ContextWindow: 131072, MaxTokens: 65536},
	"together":         {ID: "together", Name: "Together AI", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.together.xyz/v1", DefaultModel: "deepseek-ai/DeepSeek-V4.1-Flash-1214", Reasoning: true, ContextWindow: 1048576, MaxTokens: 384000},
	"fireworks":        {ID: "fireworks", Name: "Fireworks AI", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.fireworks.ai/inference/v1", DefaultModel: "accounts/fireworks/models/deepseek-v4p1-flash-1214", Reasoning: true, ContextWindow: 1048576, MaxTokens: 384000},
	"gemini":           {ID: "gemini-api", Name: "Google AI Studio", API: "openai-compatible", Auth: "bearer", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", DefaultModel: "gemini-helium", Reasoning: true, ContextWindow: 1048576, MaxTokens: 65536},
	"qwen":             {ID: "qwen", Name: "Qwen / DashScope", API: "openai-compatible", Auth: "bearer", BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", DefaultModel: "qwen4-max", Reasoning: true, ContextWindow: 1000000, MaxTokens: 262144},
	"zai":              {ID: "zai", Name: "Z.ai / GLM", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.z.ai/api/paas/v4", DefaultModel: "glm-5.4", Reasoning: true, ContextWindow: 1000000, MaxTokens: 131072},
	"kimi":             {ID: "kimi", Name: "Moonshot / Kimi", API: "openai-compatible", Auth: "bearer", BaseURL: "https://api.moonshot.ai/v1", DefaultModel: "kimi-k3.1-pro", Reasoning: true, ContextWindow: 1048576, MaxTokens: 1048576},
	"ollama":           {ID: "ollama", Name: "Ollama (Local)", API: "openai-compatible", Auth: "none", BaseURL: "http://127.0.0.1:11434/v1", DefaultModel: "llama3.3", Reasoning: false, ContextWindow: 128000, MaxTokens: 16384},
	"lmstudio":         {ID: "lmstudio", Name: "LM Studio (Local)", API: "openai-compatible", Auth: "none", BaseURL: "http://127.0.0.1:1234/v1", DefaultModel: "local-model", Reasoning: false, ContextWindow: 128000, MaxTokens: 16384},
	"chatgpt":          {ID: "chatgpt", Name: "ChatGPT Subscription", API: "openai-responses", Auth: "chatgpt-oauth", BaseURL: auth.DefaultSIWCResourceURL, DefaultModel: "gpt-6.3-astra", Reasoning: true, ContextWindow: 1050000, MaxTokens: 128000},
}

func cmdAddProvider(args []string) error {
	fs := flag.NewFlagSet("add-provider", flag.ExitOnError)
	cfgPath := fs.String("config", "", "Path to config.json vault")
	presetFlag := fs.String("preset", "", "Preset name (anthropic, openai, openai-responses, openrouter, flyrouter, deepseek, deepseek-v4, groq, together, fireworks, gemini, qwen, zai, kimi, ollama, lmstudio, chatgpt)")
	idFlag := fs.String("id", "", "Provider ID")
	nameFlag := fs.String("name", "", "Display name")
	apiFlag := fs.String("api", "", "API dialect: anthropic-messages | openai-compatible | openai-responses")
	authFlag := fs.String("auth", "", "Auth type: apiKey | bearer | none | chatgpt-oauth")
	baseURLFlag := fs.String("base-url", "", "Provider base URL")
	apiKeyFlag := fs.String("api-key", "", "API key literal (prefer --api-key-env when scripting)")
	apiKeyEnvFlag := fs.String("api-key-env", "", "Environment variable name holding the API key")
	modelFlag := fs.String("model", "", "Model ID to add (comma-separated for multiple)")
	aliasFlag := fs.String("alias", "", "Optional model alias (single model only)")
	ctxWindowFlag := fs.Int("context", 0, "Context window tokens")
	maxTokFlag := fs.Int("max-tokens", 0, "Max output tokens")
	rolesFlag := fs.String("roles", "", "Comma-separated roles: orchestrator,executor (default: both)")
	syncFlag := fs.Bool("sync", false, "Apply Antigravity sync after saving")
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	_ = fs.Parse(args)

	presetKey := strings.ToLower(strings.TrimSpace(*presetFlag))
	p, hasPreset := cliPresets[presetKey]
	if presetKey != "" && !hasPreset {
		return fmt.Errorf("unknown preset %q (try: anthropic, openai, openai-responses, openrouter, flyrouter, deepseek, deepseek-v4, groq, together, fireworks, gemini, qwen, zai, kimi, ollama, lmstudio, chatgpt)", *presetFlag)
	}

	id := strings.TrimSpace(*idFlag)
	if id == "" {
		id = p.ID
	}
	if id == "" {
		return errors.New("--id or --preset is required")
	}

	name := strings.TrimSpace(*nameFlag)
	if name == "" {
		name = p.Name
	}
	if name == "" {
		name = id
	}

	api := config.NormalizeAPIType(*apiFlag)
	if strings.TrimSpace(*apiFlag) == "" {
		if p.API != "" {
			api = p.API
		} else {
			api = "openai-compatible"
		}
	}

	authType := strings.TrimSpace(*authFlag)
	if authType == "" {
		authType = p.Auth
	}
	if authType == "" {
		if api == "anthropic-messages" {
			authType = "apiKey"
		} else {
			authType = "bearer"
		}
	}

	baseURL := strings.TrimSpace(*baseURLFlag)
	if baseURL == "" {
		baseURL = p.BaseURL
	}

	key := *apiKeyFlag
	if key == "" && strings.TrimSpace(*apiKeyEnvFlag) != "" {
		envName := strings.TrimSpace(*apiKeyEnvFlag)
		key = os.Getenv(envName)
		if key == "" {
			return fmt.Errorf("environment variable %q is unset or empty", envName)
		}
	}

	var roles []string
	if strings.TrimSpace(*rolesFlag) != "" {
		for _, r := range strings.Split(*rolesFlag, ",") {
			if tr := strings.ToLower(strings.TrimSpace(r)); tr != "" {
				roles = append(roles, tr)
			}
		}
	}

	modelRaw := strings.TrimSpace(*modelFlag)
	if modelRaw == "" {
		modelRaw = p.DefaultModel
	}
	if modelRaw == "" {
		return errors.New("--model is required when not using a preset")
	}

	ctxWin := *ctxWindowFlag
	if ctxWin <= 0 {
		ctxWin = p.ContextWindow
		if ctxWin <= 0 {
			ctxWin = 200000
		}
	}
	maxOut := *maxTokFlag
	if maxOut <= 0 {
		maxOut = p.MaxTokens
		if maxOut <= 0 {
			maxOut = 32768
		}
	}

	var models []config.ModelConfig
	parts := strings.Split(modelRaw, ",")
	for idx, rawID := range parts {
		mid := strings.TrimSpace(rawID)
		if mid == "" {
			continue
		}
		alias := strings.ToLower(strings.ReplaceAll(mid, "/", "-"))
		if len(parts) == 1 && strings.TrimSpace(*aliasFlag) != "" {
			alias = strings.TrimSpace(*aliasFlag)
		} else if idx > 0 {
			alias = strings.ToLower(strings.ReplaceAll(mid, "/", "-"))
		}
		mc := config.ModelConfig{
			ID:            mid,
			Alias:         alias,
			Name:          mid,
			Enabled:       true,
			Inputs:        []string{"text"},
			Reasoning:     p.Reasoning || api == "anthropic-messages" || api == "openai-responses",
			ContextWindow: ctxWin,
			MaxTokens:     maxOut,
			DefaultMaxOut: min(16384, maxOut),
			SupportsTools: true,
			Roles:         roles,
		}
		if mc.Reasoning {
			mc.Thinking = config.ThinkingConfig{
				Mode:         "anthropic-adaptive",
				Efforts:      []string{"low", "medium", "high"},
				DefaultLevel: "high",
			}
		}
		models = append(models, mc)
	}

	store, err := vault.NewStore(*cfgPath)
	if err != nil {
		return err
	}
	cfg := store.Get()

	src := "manual"
	if authType == "none" && strings.Contains(baseURL, "127.0.0.1") {
		src = "local"
	} else if authType == "chatgpt-oauth" {
		src = "chatgpt"
	}

	dedupeProviderAliases(cfg, id, id, models)

	prov := config.ProviderConfig{
		ID:       id,
		Name:     name,
		Enabled:  true,
		API:      api,
		BaseURL:  baseURL,
		AuthType: authType,
		APIKey:   config.NewSecret(key),
		Source:   src,
		Models:   models,
	}

	replaced := false
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == id {
			if prov.APIKey.IsEmpty() && !cfg.Providers[i].APIKey.IsEmpty() {
				prov.APIKey = cfg.Providers[i].APIKey
			}
			if len(prov.CustomHeaders) == 0 && len(cfg.Providers[i].CustomHeaders) > 0 {
				prov.CustomHeaders = cfg.Providers[i].CustomHeaders
			}
			if prov.AccountID == "" && cfg.Providers[i].AccountID != "" {
				prov.AccountID = cfg.Providers[i].AccountID
			}
			merged := append([]config.ModelConfig(nil), cfg.Providers[i].Models...)
			for _, nm := range prov.Models {
				found := false
				for j := range merged {
					if merged[j].ID == nm.ID {
						merged[j] = nm
						found = true
						break
					}
				}
				if !found {
					merged = append(merged, nm)
				}
			}
			prov.Models = merged
			cfg.Providers[i] = prov
			replaced = true
			break
		}
	}
	if !replaced {
		cfg.Providers = append(cfg.Providers, prov)
	}

	if err := store.Save(cfg); err != nil {
		return err
	}

	var syncSt *antigravity.SyncStatus
	if *syncFlag {
		st, serr := antigravity.ApplySync(store.Get())
		if serr != nil {
			return serr
		}
		syncSt = &st
	}

	if *jsonOut {
		out := map[string]any{
			"ok":         true,
			"providerId": id,
			"models":     len(models),
			"configPath": store.Path(),
		}
		if syncSt != nil {
			out["antigravity"] = syncSt
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return nil
	}

	fmt.Printf("✓ Saved provider %q (%s, %d model(s)) to %s\n", id, api, len(models), store.Path())
	if syncSt != nil {
		fmt.Printf("✓ Synced %d model(s) to Antigravity\n", len(syncSt.SyncedKeys))
	}
	return nil
}

func dedupeProviderAliases(cfg config.Config, excludeProviderID, prefix string, models []config.ModelConfig) {
	used := make(map[string]bool)
	for _, p := range cfg.Providers {
		if p.ID == excludeProviderID {
			continue
		}
		for _, m := range p.Models {
			a := strings.TrimSpace(m.Alias)
			if a == "" {
				a = strings.ToLower(m.ID)
			}
			used[a] = true
		}
	}
	for i := range models {
		a := strings.TrimSpace(models[i].Alias)
		if a == "" {
			a = strings.ToLower(models[i].ID)
		}
		if used[a] {
			cand := a
			if prefix != "" && !strings.HasPrefix(cand, prefix+"-") {
				cand = strings.ToLower(prefix) + "-" + a
			}
			for n := 2; used[cand]; n++ {
				cand = fmt.Sprintf("%s-%d", a, n)
			}
			a = cand
		}
		used[a] = true
		models[i].Alias = a
	}
}

type localDetected struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"baseUrl"`
	API     string   `json:"api"`
	Models  []string `json:"models"`
}

func probeLocalRuntimesDirect() []localDetected {
	cands := []localDetected{
		{ID: "ollama", Name: "Ollama (Local)", BaseURL: "http://127.0.0.1:11434/v1", API: "openai-compatible"},
		{ID: "lmstudio", Name: "LM Studio (Local)", BaseURL: "http://127.0.0.1:1234/v1", API: "openai-compatible"},
		{ID: "vllm", Name: "vLLM (Local)", BaseURL: "http://127.0.0.1:8000/v1", API: "openai-compatible"},
		{ID: "llamacpp", Name: "llama.cpp (Local)", BaseURL: "http://127.0.0.1:8080/v1", API: "openai-compatible"},
	}
	client := &http.Client{Timeout: 450 * time.Millisecond}
	out := make([]localDetected, 0)
	for _, c := range cands {
		resp, err := client.Get(c.BaseURL + "/models")
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			continue
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) != nil {
			continue
		}
		c.Models = make([]string, 0, len(parsed.Data))
		for _, m := range parsed.Data {
			if id := strings.TrimSpace(m.ID); id != "" {
				c.Models = append(c.Models, id)
			}
		}
		out = append(out, c)
	}
	return out
}

func cmdDetectLocal(args []string) error {
	fs := flag.NewFlagSet("detect-local", flag.ExitOnError)
	cfgPath := fs.String("config", "", "Path to config.json vault")
	addFlag := fs.Bool("add", false, "Automatically add detected runtimes and models to vault")
	syncFlag := fs.Bool("sync", false, "Apply Antigravity sync after adding")
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	_ = fs.Parse(args)

	found := probeLocalRuntimesDirect()
	added := 0
	if *addFlag && len(found) > 0 {
		store, err := vault.NewStore(*cfgPath)
		if err != nil {
			return err
		}
		cfg := store.Get()
		for _, rt := range found {
			if len(rt.Models) == 0 {
				continue
			}
			models := make([]config.ModelConfig, 0, len(rt.Models))
			for _, mid := range rt.Models {
				models = append(models, config.ModelConfig{
					ID:            mid,
					Alias:         strings.ToLower(strings.ReplaceAll(mid, ":", "-")),
					Name:          mid,
					Enabled:       true,
					Inputs:        []string{"text"},
					ContextWindow: 128000,
					MaxTokens:     16384,
					DefaultMaxOut: 8192,
					SupportsTools: true,
				})
			}
			dedupeProviderAliases(cfg, rt.ID, rt.ID, models)
			prov := config.ProviderConfig{
				ID:       rt.ID,
				Name:     rt.Name,
				Enabled:  true,
				API:      rt.API,
				BaseURL:  rt.BaseURL,
				AuthType: "none",
				Source:   "local",
				Models:   models,
			}
			updated := false
			for i := range cfg.Providers {
				if cfg.Providers[i].ID == rt.ID {
					cfg.Providers[i] = prov
					updated = true
					break
				}
			}
			if !updated {
				cfg.Providers = append(cfg.Providers, prov)
			}
			added++
		}
		if err := store.Save(cfg); err != nil {
			return err
		}
		if *syncFlag {
			if _, serr := antigravity.ApplySync(store.Get()); serr != nil {
				return serr
			}
		}
	}

	if *jsonOut {
		b, _ := json.MarshalIndent(map[string]any{"ok": true, "runtimes": found, "added": added}, "", "  ")
		fmt.Println(string(b))
		return nil
	}

	if len(found) == 0 {
		fmt.Println("No local LLM runtimes detected (checked Ollama :11434, LM Studio :1234, vLLM :8000, llama.cpp :8080).")
		return nil
	}
	for _, rt := range found {
		fmt.Printf("✓ %s at %s (%d model(s): %s)\n", rt.Name, rt.BaseURL, len(rt.Models), strings.Join(rt.Models, ", "))
	}
	if added > 0 {
		fmt.Printf("Added/updated %d local runtime(s) in vault.\n", added)
	}
	return nil
}

func cmdTestTools(args []string) error {
	fs := flag.NewFlagSet("test-tools", flag.ExitOnError)
	cfgPath := fs.String("config", "", "Path to config.json vault")
	providerID := fs.String("provider", "", "Provider ID")
	modelID := fs.String("model", "", "Model ID (defaults to first model of provider)")
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	_ = fs.Parse(args)

	if strings.TrimSpace(*providerID) == "" {
		return errors.New("--provider is required")
	}
	store, err := vault.NewStore(*cfgPath)
	if err != nil {
		return err
	}
	base := antigravity.EndpointBase(store.Get())
	payload, _ := json.Marshal(map[string]string{
		"providerId": strings.TrimSpace(*providerID),
		"modelId":    strings.TrimSpace(*modelID),
	})
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(base+"/api/v1/providers/test-tools", "application/json", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("gateway offline at %s (start with `moonagy serve`): %w", base, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if *jsonOut {
		fmt.Println(string(raw))
		return nil
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if ok, _ := out["ok"].(bool); ok {
		fmt.Printf("✓ Tool-calling probe passed for %v/%v (%vms, called %v)\n", out["providerId"], out["modelId"], out["latencyMs"], out["toolName"])
		return nil
	}
	return fmt.Errorf("tool-calling probe failed: %v", out["error"])
}

func cmdChatGPT(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: moonagy chatgpt <login|import-codex|status|models|pool|enable|disable|reset-cooldown|use|logout>")
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("chatgpt", flag.ExitOnError)
	cfgPath := fs.String("config", "", "Path to config.json vault")
	accountID := fs.String("account", "", "ChatGPT account ID")
	modeFlag := fs.String("mode", "codex", "OAuth mode for login: codex (Free/Plus/Pro) or siwc (subscription sharing)")
	fileFlag := fs.String("file", "", "Codex auth.json path for import-codex (default ~/.codex/auth.json)")
	addFlag := fs.Bool("add", false, "Add fetched subscription models as a provider")
	syncFlag := fs.Bool("sync", false, "Sync Antigravity after adding")
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	strategyFlag := fs.String("strategy", "", "Pool strategy: fill-first or round-robin")
	stickyFlag := fs.Int("sticky", 0, "Round-robin sticky limit (consecutive uses per account, 1..50)")
	_ = fs.Parse(rest)

	store, err := vault.NewStore(*cfgPath)
	if err != nil {
		return err
	}
	mgr := auth.NewSIWCManager(auth.DefaultChatGPTAccountsPath(filepath.Dir(store.Path())), nil)

	switch sub {
	case "login":
		var onAuthURL func(string)
		if !*jsonOut {
			onAuthURL = func(u string) {
				fmt.Fprintf(os.Stderr, "Open this URL to sign in with ChatGPT (%s mode):\n%s\n", *modeFlag, u)
			}
		}
		acc, err := mgr.StartSignInWithMode(context.Background(), *accountID, false, *modeFlag, nil, onAuthURL)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(acc, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		plan := acc.PlanType
		if plan == "" {
			plan = "unknown"
		}
		fmt.Printf("✓ Signed in to ChatGPT: %s (%s, mode=%s, plan=%s)\n", acc.Email, acc.ID, acc.AuthMode, plan)
		return nil
	case "import-codex":
		acc, err := mgr.ImportCodexAuthFile(*fileFlag)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(acc, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		plan := acc.PlanType
		if plan == "" {
			plan = "unknown"
		}
		fmt.Printf("✓ Imported Codex CLI login: %s (%s, plan=%s)\n", acc.Email, acc.ID, plan)
		return nil
	case "status":
		accounts, err := mgr.List()
		if err != nil {
			return err
		}
		pool, _ := mgr.PoolConfig()
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"accounts": accounts, "pool": pool}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		if len(accounts) == 0 {
			fmt.Println("No ChatGPT accounts signed in. Run `moonagy chatgpt login` (Codex OAuth) or `moonagy chatgpt import-codex`.")
			return nil
		}
		fmt.Printf("Pool: strategy=%s stickyLimit=%d\n", pool.Strategy, pool.StickyLimit)
		nowMs := time.Now().UnixMilli()
		for _, a := range accounts {
			mark := " "
			if a.Active {
				mark = "*"
			}
			line := fmt.Sprintf("%s %s (%s) mode=%s status=%s", mark, a.ID, a.Email, a.AuthMode, a.Status)
			if a.PlanType != "" {
				line += " plan=" + a.PlanType
			}
			if a.Priority > 0 {
				line += fmt.Sprintf(" priority=%d", a.Priority)
			}
			if a.Disabled {
				line += " DISABLED"
			}
			if a.CooldownUntil > nowMs {
				line += " cooldown=" + auth.FormatResetDuration(a.CooldownUntil-nowMs)
			}
			if a.RequestCount > 0 {
				line += fmt.Sprintf(" req=%d", a.RequestCount)
			}
			fmt.Println(line)
		}
		return nil
	case "pool":
		if *strategyFlag == "" && *stickyFlag == 0 {
			pool, perr := mgr.PoolConfig()
			if perr != nil {
				return perr
			}
			if *jsonOut {
				b, _ := json.MarshalIndent(pool, "", "  ")
				fmt.Println(string(b))
				return nil
			}
			fmt.Printf("Pool: strategy=%s stickyLimit=%d\n", pool.Strategy, pool.StickyLimit)
			return nil
		}
		cur, perr := mgr.PoolConfig()
		if perr != nil {
			return perr
		}
		if *strategyFlag != "" {
			if *strategyFlag != auth.PoolStrategyFillFirst && *strategyFlag != auth.PoolStrategyRoundRobin {
				return fmt.Errorf("--strategy must be %q or %q", auth.PoolStrategyFillFirst, auth.PoolStrategyRoundRobin)
			}
			cur.Strategy = *strategyFlag
		}
		if *stickyFlag != 0 {
			cur.StickyLimit = *stickyFlag
		}
		pool, perr := mgr.SetPoolConfig(cur)
		if perr != nil {
			return perr
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(pool, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("✓ Pool: strategy=%s stickyLimit=%d\n", pool.Strategy, pool.StickyLimit)
		return nil
	case "enable", "disable":
		id := strings.TrimSpace(*accountID)
		if id == "" && len(fs.Args()) > 0 {
			id = fs.Args()[0]
		}
		if id == "" {
			return errors.New("account ID required: --account <id> or positional argument")
		}
		accounts, err := mgr.SetAccountEnabled(id, sub == "enable")
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"accounts": accounts}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("✓ Account %s %sd\n", id, sub)
		return nil
	case "reset-cooldown":
		id := strings.TrimSpace(*accountID)
		if id == "" && len(fs.Args()) > 0 {
			id = fs.Args()[0]
		}
		accounts, err := mgr.ResetCooldown(id)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"accounts": accounts}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		if id == "" {
			fmt.Println("✓ Cleared cooldowns for all ChatGPT accounts")
		} else {
			fmt.Printf("✓ Cleared cooldown for account %s\n", id)
		}
		return nil
	case "use":
		if strings.TrimSpace(*accountID) == "" {
			return errors.New("--account is required")
		}
		accounts, err := mgr.Activate(*accountID)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"accounts": accounts}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("✓ Activated ChatGPT account %s\n", *accountID)
		return nil
	case "logout":
		if strings.TrimSpace(*accountID) == "" {
			return errors.New("--account is required")
		}
		accounts, err := mgr.Remove(context.Background(), *accountID)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"accounts": accounts}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("✓ Removed ChatGPT account %s\n", *accountID)
		return nil
	case "models":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		infos, acc, err := mgr.FetchModels(ctx, *accountID)
		if err != nil {
			return err
		}
		isCodex := acc.AuthMode == auth.AuthModeCodex
		baseURL := auth.DefaultSIWCResourceURL
		defaultCtxWindow := 400000
		if isCodex {
			baseURL = auth.DefaultCodexBaseURL
			defaultCtxWindow = 272000
		}
		ids := make([]string, 0, len(infos))
		for _, m := range infos {
			ids = append(ids, m.ID)
		}
		if *addFlag && len(infos) > 0 {
			cfg := store.Get()
			models := make([]config.ModelConfig, 0, len(infos))
			for _, m := range infos {
				ctxWindow := m.ContextWindow
				if ctxWindow <= 0 {
					ctxWindow = defaultCtxWindow
				}
				efforts := m.ReasoningEfforts
				defaultLevel := m.DefaultEffort
				if len(efforts) == 0 {
					efforts = []string{"low", "medium", "high"}
				}
				if defaultLevel == "" {
					defaultLevel = "medium"
				}
				inputs := m.Inputs
				if len(inputs) == 0 {
					inputs = []string{"text", "image"}
				}
				models = append(models, config.ModelConfig{
					ID: m.ID, Alias: strings.ToLower(m.ID), Name: m.Name, Enabled: true,
					Inputs: inputs, Reasoning: m.Reasoning,
					Thinking:      config.ThinkingConfig{Mode: "anthropic-adaptive", Efforts: efforts, DefaultLevel: defaultLevel},
					ContextWindow: ctxWindow, MaxTokens: 128000, DefaultMaxOut: 16384, SupportsTools: true,
				})
			}
			dedupeProviderAliases(cfg, "chatgpt-sub", "chatgpt", models)
			// Default to pool mode (all enabled accounts rotate); an explicit
			// --account pins the provider to that single account.
			pinnedAccount := ""
			if strings.TrimSpace(*accountID) != "" {
				pinnedAccount = acc.ID
			}
			prov := config.ProviderConfig{
				ID: "chatgpt-sub", Name: "ChatGPT Subscription", Enabled: true,
				API: "openai-responses", BaseURL: baseURL,
				AuthType: "chatgpt-oauth", AccountID: pinnedAccount, Source: "chatgpt", Models: models,
			}
			replaced := false
			for i := range cfg.Providers {
				if cfg.Providers[i].ID == "chatgpt-sub" {
					cfg.Providers[i] = prov
					replaced = true
					break
				}
			}
			if !replaced {
				cfg.Providers = append(cfg.Providers, prov)
			}
			if err := store.Save(cfg); err != nil {
				return err
			}
			if *syncFlag {
				if _, serr := antigravity.ApplySync(store.Get()); serr != nil {
					return serr
				}
			}
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"account": acc, "authMode": acc.AuthMode, "baseUrl": baseURL, "models": infos}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("ChatGPT models (%s, mode=%s): %s\n", acc.Email, acc.AuthMode, strings.Join(ids, ", "))
		return nil
	default:
		return fmt.Errorf("unknown chatgpt subcommand %q", sub)
	}
}

const (
	searchAIProviderID   = "google-search-ai"
	searchAIProviderName = "Google Search AI Mode"
	searchAIModelID      = "google-search-ai-mode"
	searchAIModelAlias   = "google-search-ai"
	defaultSearchAICDP   = "http://127.0.0.1:9222"
)

func normalizeSearchAICDPURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		trimmed = defaultSearchAICDP
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid Chrome CDP URL: %w", err)
	}
	if u.Scheme != "http" {
		return "", errors.New("Chrome CDP URL must use http://")
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return "", fmt.Errorf("Chrome CDP URL must target loopback (127.0.0.1, localhost, or ::1), got %q", u.Hostname())
	}
	if u.Port() == "" {
		return "", errors.New("Chrome CDP URL must include a port (e.g. http://127.0.0.1:9222)")
	}
	return u.Scheme + "://" + u.Host, nil
}

func resolveSearchAICDPURL(cfg config.Config, override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return normalizeSearchAICDPURL(override)
	}
	for _, p := range cfg.Providers {
		if p.ID == searchAIProviderID && strings.TrimSpace(p.BaseURL) != "" {
			return normalizeSearchAICDPURL(p.BaseURL)
		}
	}
	return defaultSearchAICDP, nil
}

func cmdSearchAI(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: moonagy search-ai <add|remove|launch|status> [flags]")
	}
	sub := args[0]
	rest := args[1:]

	fs := flag.NewFlagSet("search-ai", flag.ExitOnError)
	cfgPath := fs.String("config", "", "Path to config.json vault")
	cdpURLFlag := fs.String("cdp-url", "", "Loopback Chrome CDP URL (default http://127.0.0.1:9222)")
	emulateTools := fs.Bool("emulate-tools", true, "Emulate read-only tools (read_file, list_directory)")
	headless := fs.Bool("headless", false, "Launch dedicated Chrome in headless mode")
	syncFlag := fs.Bool("sync", false, "Apply Antigravity sync after saving")
	jsonOut := fs.Bool("json", false, "Emit JSON output")
	_ = fs.Parse(rest)

	store, err := vault.NewStore(*cfgPath)
	if err != nil {
		return err
	}

	switch sub {
	case "add":
		cdpURL, err := normalizeSearchAICDPURL(*cdpURLFlag)
		if err != nil {
			return err
		}
		var emulated []string
		if *emulateTools {
			emulated = []string{"read_file", "list_directory"}
		}
		prov := config.ProviderConfig{
			ID:       searchAIProviderID,
			Name:     searchAIProviderName,
			Enabled:  true,
			API:      "openai-compatible",
			BaseURL:  cdpURL,
			AuthType: "none",
			Source:   "manual",
			Models: []config.ModelConfig{
				{
					ID:            searchAIModelID,
					Alias:         searchAIModelAlias,
					Name:          searchAIProviderName,
					Enabled:       true,
					Inputs:        []string{"text"},
					ContextWindow: 32000,
					MaxTokens:     8192,
					DefaultMaxOut: 4096,
					SupportsTools: true,
					EmulatedTools: emulated,
				},
			},
		}
		cfg := store.Get()
		replaced := false
		for i := range cfg.Providers {
			if cfg.Providers[i].ID == searchAIProviderID {
				cfg.Providers[i] = prov
				replaced = true
				break
			}
		}
		if !replaced {
			cfg.Providers = append(cfg.Providers, prov)
		}
		if err := store.Save(cfg); err != nil {
			return err
		}
		if *syncFlag {
			if _, serr := antigravity.ApplySync(store.Get()); serr != nil {
				return serr
			}
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"ok": true, "provider": prov, "synced": *syncFlag}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("✓ Added %s (%s -> %s)\n", searchAIProviderName, searchAIProviderID, cdpURL)
		if *syncFlag {
			fmt.Println("✓ Synced to Antigravity")
		}
		return nil

	case "remove":
		cfg := store.Get()
		filtered := make([]config.ProviderConfig, 0, len(cfg.Providers))
		removed := false
		for _, p := range cfg.Providers {
			if p.ID == searchAIProviderID {
				removed = true
				continue
			}
			filtered = append(filtered, p)
		}
		cfg.Providers = filtered
		if err := store.Save(cfg); err != nil {
			return err
		}
		if *syncFlag {
			if _, serr := antigravity.ApplySync(store.Get()); serr != nil {
				return serr
			}
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{"ok": true, "removed": removed, "synced": *syncFlag}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		if removed {
			fmt.Printf("✓ Removed %s (%s)\n", searchAIProviderName, searchAIProviderID)
		} else {
			fmt.Printf("%s (%s) was not configured\n", searchAIProviderName, searchAIProviderID)
		}
		return nil

	case "launch":
		cdpURL, err := resolveSearchAICDPURL(store.Get(), *cdpURLFlag)
		if err != nil {
			return err
		}
		res, err := searchai.LaunchDedicatedChrome(context.Background(), cdpURL, *headless)
		if err != nil {
			return err
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		mode := "login"
		if res.Headless {
			mode = "headless"
		}
		if res.AlreadyRunning {
			fmt.Printf("✓ Chrome CDP already running on port %s (profile: %s)\n", res.Port, res.ProfileDir)
		} else {
			fmt.Printf("✓ Launched Chrome (%s mode) on port %s (profile: %s)\n", mode, res.Port, res.ProfileDir)
		}
		return nil

	case "status":
		cfg := store.Get()
		cdpURL, err := resolveSearchAICDPURL(cfg, *cdpURLFlag)
		if err != nil {
			return err
		}
		configured := false
		enabled := false
		for _, p := range cfg.Providers {
			if p.ID == searchAIProviderID {
				configured = true
				enabled = p.Enabled
				break
			}
		}
		wsURL, wsErr := searchai.ResolveBrowserWSURL(context.Background(), cdpURL, "")
		connected := wsErr == nil && wsURL != ""
		errMsg := ""
		if wsErr != nil {
			errMsg = wsErr.Error()
		}
		if *jsonOut {
			b, _ := json.MarshalIndent(map[string]any{
				"ok":         true,
				"configured": configured,
				"enabled":    enabled,
				"cdpUrl":     cdpURL,
				"connected":  connected,
				"wsUrl":      wsURL,
				"error":      errMsg,
			}, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		fmt.Printf("Provider   : configured=%v enabled=%v\n", configured, enabled)
		fmt.Printf("CDP URL    : %s\n", cdpURL)
		if connected {
			fmt.Printf("Chrome CDP : connected (%s)\n", wsURL)
		} else {
			fmt.Printf("Chrome CDP : disconnected (%s)\n", errMsg)
		}
		return nil

	default:
		return errors.New("usage: moonagy search-ai <add|remove|launch|status> [flags]")
	}
}
