package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultCodexUsageURL matches the official ChatGPT/Codex backend usage
	// endpoint (same endpoint queried by 9router's Codex usage checker).
	DefaultCodexUsageURL = "https://chatgpt.com/backend-api/wham/usage"

	codexUsageCacheTTL       = 60 * time.Second
	codexUsageRequestTimeout = 10 * time.Second
)

// QuotaWindow is a normalized percentage window (e.g. 5-hour session or 7-day
// weekly quota) returned by ChatGPT's /backend-api/wham/usage endpoint.
type QuotaWindow struct {
	UsedPct       float64 `json:"usedPct"`
	RemainingPct  float64 `json:"remainingPct"`
	ResetAt       string  `json:"resetAt,omitempty"`
	WindowSeconds int64   `json:"windowSeconds,omitempty"`
}

// ChatGPTAccountUsage is the secret-free per-account quota snapshot surfaced
// to MoonAGY Studio's Usage tab and CLI/API callers.
type ChatGPTAccountUsage struct {
	AccountID          string                 `json:"accountId"`
	Email              string                 `json:"email,omitempty"`
	Name               string                 `json:"name,omitempty"`
	AuthMode           string                 `json:"authMode"`
	PlanType           string                 `json:"planType,omitempty"`
	Status             string                 `json:"status"` // ok | unavailable | unsupported | error
	Message            string                 `json:"message,omitempty"`
	LimitReached       bool                   `json:"limitReached,omitempty"`
	ReviewLimitReached bool                   `json:"reviewLimitReached,omitempty"`
	SparkLimitReached  bool                   `json:"sparkLimitReached,omitempty"`
	ResetCredits       int                    `json:"resetCredits,omitempty"`
	Quotas             map[string]QuotaWindow `json:"quotas,omitempty"`
	FetchedAt          string                 `json:"fetchedAt"`
	Cached             bool                   `json:"cached,omitempty"`
}

type cachedAccountUsage struct {
	usage     ChatGPTAccountUsage
	expiresAt time.Time
}

func (m *SIWCManager) effectiveCodexUsageURL() string {
	if strings.TrimSpace(m.codexUsageURL) != "" {
		return strings.TrimSpace(m.codexUsageURL)
	}
	return DefaultCodexUsageURL
}

// FetchAllChatGPTUsage queries live quota snapshots for all connected ChatGPT
// accounts in parallel (bounded concurrency) while preserving account order.
func (m *SIWCManager) FetchAllChatGPTUsage(ctx context.Context, force bool) ([]ChatGPTAccountUsage, error) {
	accounts, err := m.List()
	if err != nil {
		return nil, err
	}
	out := make([]ChatGPTAccountUsage, len(accounts))
	if len(accounts) == 0 {
		return out, nil
	}

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, acct := range accounts {
		wg.Add(1)
		go func(idx int, summary AccountSummary) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[idx] = m.fetchAccountUsageSummary(ctx, summary, force)
		}(i, acct)
	}
	wg.Wait()
	return out, nil
}

// FetchAccountUsage queries live quota for one ChatGPT account by ID.
func (m *SIWCManager) FetchAccountUsage(ctx context.Context, accountID string, force bool) (ChatGPTAccountUsage, error) {
	accounts, err := m.List()
	if err != nil {
		return ChatGPTAccountUsage{}, err
	}
	for _, a := range accounts {
		if a.ID == accountID {
			return m.fetchAccountUsageSummary(ctx, a, force), nil
		}
	}
	return ChatGPTAccountUsage{}, fmt.Errorf("ChatGPT account %q not found", accountID)
}

func (m *SIWCManager) fetchAccountUsageSummary(ctx context.Context, acct AccountSummary, force bool) ChatGPTAccountUsage {
	now := m.now().UTC()
	base := ChatGPTAccountUsage{
		AccountID: acct.ID,
		Email:     acct.Email,
		Name:      acct.Name,
		AuthMode:  normalizeAuthMode(acct.AuthMode),
		PlanType:  acct.PlanType,
		FetchedAt: now.Format(time.RFC3339),
	}

	if base.AuthMode != AuthModeCodex {
		base.Status = "unsupported"
		base.Message = "Live quota API applies to Codex OAuth accounts; local request telemetry is tracked below."
		return base
	}
	if acct.Status == "reauth_required" {
		base.Status = "error"
		base.Message = "Re-authorization required for this account."
		return base
	}

	if !force {
		m.usageMu.Lock()
		if m.usageCache != nil {
			if entry, ok := m.usageCache[acct.ID]; ok && now.Before(entry.expiresAt) {
				cp := cloneAccountUsage(entry.usage)
				cp.Cached = true
				m.usageMu.Unlock()
				return cp
			}
		}
		m.usageMu.Unlock()
	}

	reqCtx, cancel := context.WithTimeout(ctx, codexUsageRequestTimeout)
	defer cancel()

	tok, err := m.TokenForAccount(reqCtx, acct.ID)
	if err != nil {
		base.Status = "error"
		base.Message = err.Error()
		return base
	}

	status, body, err := m.doCodexUsageRequest(reqCtx, tok)
	if err == nil && status == http.StatusUnauthorized {
		if refreshed, rerr := m.RefreshTokenForAccount(reqCtx, acct.ID, tok.AccessToken); rerr == nil {
			tok = refreshed
			status, body, err = m.doCodexUsageRequest(reqCtx, tok)
		}
	}
	if err != nil {
		base.Status = "unavailable"
		base.Message = "Usage check failed: " + err.Error()
		return base
	}
	if status < 200 || status >= 300 {
		base.Status = "unavailable"
		base.Message = fmt.Sprintf("Usage API temporarily unavailable (HTTP %d).", status)
		return base
	}

	parsed, err := ParseCodexUsage(body, acct.PlanType)
	if err != nil {
		base.Status = "unavailable"
		base.Message = err.Error()
		return base
	}

	parsed.AccountID = acct.ID
	parsed.Email = acct.Email
	parsed.Name = acct.Name
	parsed.AuthMode = base.AuthMode
	if parsed.PlanType == "" {
		parsed.PlanType = acct.PlanType
	}
	parsed.Status = "ok"
	parsed.FetchedAt = m.now().UTC().Format(time.RFC3339)
	parsed.Cached = false

	m.usageMu.Lock()
	if m.usageCache == nil {
		m.usageCache = make(map[string]cachedAccountUsage)
	}
	m.usageCache[acct.ID] = cachedAccountUsage{
		usage:     cloneAccountUsage(parsed),
		expiresAt: m.now().UTC().Add(codexUsageCacheTTL),
	}
	m.usageMu.Unlock()

	return parsed
}

func (m *SIWCManager) doCodexUsageRequest(ctx context.Context, tok TokenInfo) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.effectiveCodexUsageURL(), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Accept", "application/json")
	ApplyCodexHeaders(req, tok.ChatGPTAccountID, "")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

func cloneAccountUsage(u ChatGPTAccountUsage) ChatGPTAccountUsage {
	if u.Quotas != nil {
		cp := make(map[string]QuotaWindow, len(u.Quotas))
		for k, v := range u.Quotas {
			cp[k] = v
		}
		u.Quotas = cp
	}
	return u
}

// ParseCodexUsage parses the JSON returned by chatgpt.com/backend-api/wham/usage
// using the same bucket/window resolution as 9router's Codex usage service.
func ParseCodexUsage(raw []byte, fallbackPlan string) (ChatGPTAccountUsage, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ChatGPTAccountUsage{}, errors.New("invalid usage JSON from ChatGPT")
	}

	plan := firstNonEmpty(
		asString(doc["plan_type"]),
		asString(nestedField(doc, "summary", "plan")),
		fallbackPlan,
	)

	mainBucket := pickMainBucket(doc)
	reviewBucket := pickReviewBucket(doc)
	sparkBucket := pickSparkBucket(doc)

	quotas := make(map[string]QuotaWindow)
	extractWindows(quotas, "", mainBucket)
	extractWindows(quotas, "review", reviewBucket)
	extractWindows(quotas, "spark", sparkBucket)

	resetCredits := int(math.Max(0, asFloat(nestedField(doc, "rate_limit_reset_credits", "available_count"), 0)))

	out := ChatGPTAccountUsage{
		PlanType:           plan,
		LimitReached:       bucketLimitReached(mainBucket),
		ReviewLimitReached: bucketLimitReached(reviewBucket),
		SparkLimitReached:  bucketLimitReached(sparkBucket),
		ResetCredits:       resetCredits,
		Quotas:             quotas,
	}
	return out, nil
}

func unwrapRateLimit(bucket map[string]any) map[string]any {
	if bucket == nil {
		return nil
	}
	if inner, ok := bucket["rate_limit"].(map[string]any); ok {
		return inner
	}
	return bucket
}

func bucketLimitReached(bucket map[string]any) bool {
	b := unwrapRateLimit(bucket)
	if b == nil {
		return false
	}
	v, _ := b["limit_reached"].(bool)
	return v
}

func pickMainBucket(doc map[string]any) map[string]any {
	if b, ok := doc["rate_limit"].(map[string]any); ok {
		return b
	}
	if b, ok := doc["rate_limits"].(map[string]any); ok {
		return b
	}
	if byID, ok := doc["rate_limits_by_limit_id"].(map[string]any); ok {
		if b, ok := byID["codex"].(map[string]any); ok {
			return b
		}
	}
	return nil
}

func pickReviewBucket(doc map[string]any) map[string]any {
	for _, key := range []string{"code_review_rate_limit", "review_rate_limit"} {
		if b, ok := doc[key].(map[string]any); ok {
			return b
		}
	}
	if byID, ok := doc["rate_limits_by_limit_id"].(map[string]any); ok {
		for _, key := range []string{"code_review", "codex_review", "review"} {
			if b, ok := byID[key].(map[string]any); ok {
				return b
			}
		}
	}
	return findAdditionalBucket(doc, func(name string) bool {
		return name == "code_review" || name == "codex_review" || name == "review" || strings.Contains(name, "review")
	})
}

func pickSparkBucket(doc map[string]any) map[string]any {
	for _, key := range []string{"spark_rate_limit", "gpt_5_3_codex_spark_rate_limit"} {
		if b, ok := doc[key].(map[string]any); ok {
			return b
		}
	}
	if byID, ok := doc["rate_limits_by_limit_id"].(map[string]any); ok {
		for _, key := range []string{"gpt-5.3-codex-spark", "gpt_5_3_codex_spark", "spark"} {
			if b, ok := byID[key].(map[string]any); ok {
				return b
			}
		}
	}
	return findAdditionalBucket(doc, func(name string) bool {
		return strings.Contains(name, "spark") || strings.Contains(name, "5.3-codex-spark")
	})
}

func findAdditionalBucket(doc map[string]any, match func(string) bool) map[string]any {
	list, ok := doc["additional_rate_limits"].([]any)
	if !ok {
		return nil
	}
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := strings.ToLower(firstNonEmpty(
			asString(item["limit_name"]),
			asString(item["metered_feature"]),
			asString(item["id"]),
		))
		if name != "" && match(name) {
			return item
		}
	}
	return nil
}

func extractWindows(dst map[string]QuotaWindow, prefix string, bucket map[string]any) {
	inner := unwrapRateLimit(bucket)
	if inner == nil {
		return
	}
	primary := firstMap(inner["primary_window"], inner["primary"], bucket["primary_window"], bucket["primary"])
	secondary := firstMap(inner["secondary_window"], inner["secondary"], bucket["secondary_window"], bucket["secondary"])
	if primary != nil {
		key := "session"
		if prefix != "" {
			key = prefix + "_session"
		}
		dst[key] = parseQuotaWindow(primary)
	}
	if secondary != nil {
		key := "weekly"
		if prefix != "" {
			key = prefix + "_weekly"
		}
		dst[key] = parseQuotaWindow(secondary)
	}
}

func parseQuotaWindow(w map[string]any) QuotaWindow {
	used := asFloat(firstNonNil(w["used_percent"], w["percent_used"]), 0)
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	rem := 100 - used
	if rem < 0 {
		rem = 0
	}
	winSec := int64(asFloat(firstNonNil(w["limit_window_seconds"], w["window_seconds"]), 0))
	resetAt := parseResetTimestamp(firstNonNil(w["reset_at"], w["resets_at"], w["resetAt"]))
	return QuotaWindow{
		UsedPct:       math.Round(used*10) / 10,
		RemainingPct:  math.Round(rem*10) / 10,
		ResetAt:       resetAt,
		WindowSeconds: winSec,
	}
}

func parseResetTimestamp(v any) string {
	switch x := v.(type) {
	case float64:
		if x <= 0 || math.IsNaN(x) || math.IsInf(x, 0) {
			return ""
		}
		if x < 1e12 {
			return time.Unix(int64(x), 0).UTC().Format(time.RFC3339)
		}
		return time.UnixMilli(int64(x)).UTC().Format(time.RFC3339)
	case int64:
		if x <= 0 {
			return ""
		}
		if x < 1e12 {
			return time.Unix(x, 0).UTC().Format(time.RFC3339)
		}
		return time.UnixMilli(x).UTC().Format(time.RFC3339)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return ""
		}
		if n, err := strconv.ParseFloat(s, 64); err == nil && n > 0 {
			return parseResetTimestamp(n)
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
		return s
	default:
		return ""
	}
}

func nestedField(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[k]
	}
	return cur
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func asFloat(v any, fallback float64) float64 {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fallback
		}
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
	}
	return fallback
}

func firstMap(vals ...any) map[string]any {
	for _, v := range vals {
		if m, ok := v.(map[string]any); ok && m != nil {
			return m
		}
	}
	return nil
}

func firstNonNil(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}
