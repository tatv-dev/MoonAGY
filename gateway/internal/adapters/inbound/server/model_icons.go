package server

import (
	"encoding/base64"
	"strings"

	"moonagy/internal/domain/config"
)

type iconPair struct {
	light string
	dark  string
}

func svgDataURI(svg string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(svg)))
}

var (
	iconOpenAI = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#10a37f" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 6.5v11M7.2 9.25l9.6 5.5M16.8 9.25l-9.6 5.5"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#19c37d" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M12 6.5v11M7.2 9.25l9.6 5.5M16.8 9.25l-9.6 5.5"/></svg>`),
	}
	iconAnthropic = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#d97757" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 18 11 6h2l4.5 12M8.5 14h7"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#e89578" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6.5 18 11 6h2l4.5 12M8.5 14h7"/></svg>`),
	}
	iconDeepSeek = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#4d6bfe" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 14c1.5-4.5 5.2-7 9.5-7 3.2 0 5.5 1.8 6.5 4.2-1.8.4-3.2 1.2-4 2.3 1.4.4 2.7.2 3.8-.5-.7 3.1-3.5 5-7.3 5C8.2 18 5.2 16.5 4 14Z"/><circle cx="13.5" cy="11.2" r="1" fill="#4d6bfe"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#6c8cff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 14c1.5-4.5 5.2-7 9.5-7 3.2 0 5.5 1.8 6.5 4.2-1.8.4-3.2 1.2-4 2.3 1.4.4 2.7.2 3.8-.5-.7 3.1-3.5 5-7.3 5C8.2 18 5.2 16.5 4 14Z"/><circle cx="13.5" cy="11.2" r="1" fill="#6c8cff"/></svg>`),
	}
	iconQwen = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#615ced" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 3 20 7.5 20 16.5 12 21 4 16.5 4 7.5 12 3"/><circle cx="12" cy="12" r="3"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#8b87ff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 3 20 7.5 20 16.5 12 21 4 16.5 4 7.5 12 3"/><circle cx="12" cy="12" r="3"/></svg>`),
	}
	iconLocal = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#2d3748" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#cbd5e1" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/></svg>`),
	}
	iconOpenRouter = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#6467f2" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="12" r="2.5"/><circle cx="18" cy="7" r="2.5"/><circle cx="18" cy="17" r="2.5"/><path d="M8.3 11 15.6 8M8.3 13l7.3 3"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#8b8eff" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="12" r="2.5"/><circle cx="18" cy="7" r="2.5"/><circle cx="18" cy="17" r="2.5"/><path d="M8.3 11 15.6 8M8.3 13l7.3 3"/></svg>`),
	}
	iconMoonAGY = iconPair{
		light: svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#3b82f6" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M19.5 14.5A8 8 0 1 1 9.5 4.5a6.5 6.5 0 0 0 10 10Z"/></svg>`),
		dark:  svgDataURI(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#60a5fa" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M19.5 14.5A8 8 0 1 1 9.5 4.5a6.5 6.5 0 0 0 10 10Z"/></svg>`),
	}
)

// catalogIconDetails returns Antigravity's ModelDetails.iconDetails map for a
// MoonAGY provider/model so custom models display brand icons in the picker.
func catalogIconDetails(p config.ProviderConfig, m config.ModelConfig) map[string]any {
	key := strings.ToLower(p.ID + " " + p.Name + " " + p.API + " " + m.ID + " " + m.Name)
	var pair iconPair
	switch {
	case strings.Contains(key, "deepseek"):
		pair = iconDeepSeek
	case strings.Contains(key, "anthropic") || strings.Contains(key, "claude"):
		pair = iconAnthropic
	case strings.Contains(key, "chatgpt") || strings.Contains(key, "openai") || strings.Contains(key, "gpt-"):
		pair = iconOpenAI
	case strings.Contains(key, "qwen"):
		pair = iconQwen
	case strings.Contains(key, "ollama") || strings.Contains(key, "lmstudio") || strings.Contains(key, "local") || strings.Contains(key, "vllm"):
		pair = iconLocal
	case strings.Contains(key, "openrouter"):
		pair = iconOpenRouter
	default:
		pair = iconMoonAGY
	}
	return map[string]any{
		"uri":     pair.light,
		"darkUri": pair.dark,
	}
}
