package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// poolAccount builds a connected codex account valid for one hour.
func poolAccount(id string, priority int, active bool, now time.Time) Account {
	return Account{
		ID: id, Subject: "sub-" + id, ClientID: CodexOAuthClientID,
		AuthMode: AuthModeCodex, ChatGPTAccountID: "acct_" + id, PlanType: "free",
		Status: "connected", Active: active, SharingEnabled: true,
		Priority:     priority,
		AccessToken:  "at_" + id,
		RefreshToken: "rt_" + id,
		ExpiresAt:    now.Add(time.Hour).UnixMilli(),
		UpdatedAt:    now.UTC(),
	}
}

func seedPoolAccounts(t *testing.T, path string, pool PoolConfig, accounts ...Account) {
	t.Helper()
	raw, err := json.MarshalIndent(accountStoreFile{Version: 1, Accounts: accounts, Pool: pool}, "", "  ")
	if err != nil {
		t.Fatalf("marshal seed: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("write seed: %v", err)
	}
}

func newPoolManager(t *testing.T) (*SIWCManager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chatgpt-accounts.json")
	return NewSIWCManager(path, nil), path
}

func TestPoolFillFirstPriorityOrder(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	// Store order deliberately differs from priority order.
	seedPoolAccounts(t, path, PoolConfig{},
		poolAccount("acc-b", 2, false, now),
		poolAccount("acc-a", 1, true, now),
	)
	for i := 0; i < 3; i++ {
		ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
		if err != nil {
			t.Fatalf("select #%d: %v", i, err)
		}
		if ti.Account.ID != "acc-a" {
			t.Fatalf("fill-first must drain acc-a first, got %s", ti.Account.ID)
		}
	}
	// Lock acc-a account-wide: rotation moves to acc-b.
	m.MarkAccountFailed("acc-a", "gpt-x", http.StatusTooManyRequests, nil, "")
	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-b" {
		t.Fatalf("expected failover to acc-b, got %s err=%v", ti.Account.ID, err)
	}
}

func TestPoolRoundRobinStickyAndLRU(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	// Deterministic clock: each selection advances 1s so LRU ordering by
	// LastUsedAt (millisecond resolution) cannot tie when picks run fast.
	tick := now
	m.now = func() time.Time { tick = tick.Add(time.Second); return tick }
	seedPoolAccounts(t, path, PoolConfig{Strategy: PoolStrategyRoundRobin, StickyLimit: 2},
		poolAccount("acc-a", 1, true, now),
		poolAccount("acc-b", 2, false, now),
	)
	var got []string
	for i := 0; i < 6; i++ {
		ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
		if err != nil {
			t.Fatalf("select #%d: %v", i, err)
		}
		got = append(got, ti.Account.ID)
	}
	// sticky=2: first pick a (LRU tie → priority), reuse a, then b, b, a, a.
	want := []string{"acc-a", "acc-a", "acc-b", "acc-b", "acc-a", "acc-a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("round-robin sequence = %v, want %v", got, want)
		}
	}
}

func TestPoolRoundRobinSameMillisecondTieRotation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stickyLimit int
		want        []string
	}{
		{name: "rotate each pick", stickyLimit: 1, want: []string{"acc-a", "acc-b", "acc-a", "acc-b"}},
		{name: "preserve sticky window", stickyLimit: 2, want: []string{"acc-a", "acc-a", "acc-b", "acc-b", "acc-a", "acc-a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, path := newPoolManager(t)
			now := time.UnixMilli(1_700_000_000_000)
			m.now = func() time.Time { return now }
			seedPoolAccounts(t, path, PoolConfig{Strategy: PoolStrategyRoundRobin, StickyLimit: tc.stickyLimit},
				poolAccount("acc-a", 1, true, now),
				poolAccount("acc-b", 2, false, now),
			)
			var got []string
			for i := range tc.want {
				ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
				if err != nil {
					t.Fatalf("select #%d: %v", i, err)
				}
				got = append(got, ti.Account.ID)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("same-millisecond round-robin sequence = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestPoolSkipsDisabledAndReauth(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	disabled := poolAccount("acc-off", 1, true, now)
	disabled.Disabled = true
	reauth := poolAccount("acc-reauth", 2, false, now)
	reauth.Status = "reauth_required"
	seedPoolAccounts(t, path, PoolConfig{}, disabled, reauth, poolAccount("acc-ok", 3, false, now))

	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-ok" {
		t.Fatalf("expected acc-ok, got %s err=%v", ti.Account.ID, err)
	}
	// Pinned disabled account is rejected explicitly.
	if _, err := m.SelectPoolCandidate(context.Background(), "acc-off", "gpt-x", nil); err == nil {
		t.Fatal("pinned disabled account must error")
	}
}

func TestPoolModelScopedVsAccountWideLocks(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	seedPoolAccounts(t, path, PoolConfig{}, poolAccount("acc-a", 1, true, now))

	// Model-scoped lock: other models still use acc-a.
	m.MarkAccountFailed("acc-a", "gpt-x", http.StatusBadRequest, []byte(`{"error":{"message":"The model is not supported"}}`), "")
	if _, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil); err == nil {
		t.Fatal("gpt-x must be locked")
	} else {
		var pe *PoolExhaustedError
		if !errors.As(err, &pe) {
			t.Fatalf("expected PoolExhaustedError, got %v", err)
		}
	}
	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-y", nil)
	if err != nil || ti.Account.ID != "acc-a" {
		t.Fatalf("gpt-y must remain usable, got %s err=%v", ti.Account.ID, err)
	}

	// Account-wide lock blocks every model.
	m.MarkAccountFailed("acc-a", "gpt-y", http.StatusTooManyRequests, nil, "")
	if _, err := m.SelectPoolCandidate(context.Background(), "", "gpt-y", nil); err == nil {
		t.Fatal("account-wide lock must block gpt-y too")
	}

	// Success on another model clears the account-wide lock.
	m.MarkAccountSuccess("acc-a", "gpt-z")
	if _, err := m.SelectPoolCandidate(context.Background(), "", "gpt-y", nil); err != nil {
		t.Fatalf("success must clear account-wide lock: %v", err)
	}
}

func TestClassifyAccountErrorRules(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name           string
		status         int
		body           string
		retryAfter     string
		wantFailover   bool
		wantModelScope bool
		minCooldown    time.Duration
		maxCooldown    time.Duration
	}{
		{"codex usage_limit resets_in", 429, `{"error":{"type":"usage_limit_reached","resets_in_seconds":120}}`, "", true, false, 119 * time.Second, 121 * time.Second},
		{"codex usage_limit resets_at", 429, fmt.Sprintf(`{"error":{"type":"usage_limit_reached","resets_at":%d}}`, now.Add(90*time.Second).Unix()), "", true, false, 88 * time.Second, 92 * time.Second},
		{"codex usage_limit capped 30m", 429, `{"error":{"type":"usage_limit_reached","resets_in_seconds":99999}}`, "", true, false, MaxRateLimitCooldown, MaxRateLimitCooldown},
		{"retry-after seconds", 429, `{}`, "45", true, false, 45 * time.Second, MaxRateLimitCooldown},
		{"retry-after http-date", 429, `{}`, now.Add(60 * time.Second).UTC().Format(http.TimeFormat), true, false, 55 * time.Second, 61 * time.Second},
		{"429 backoff base", 429, `{}`, "", true, false, BackoffBase, BackoffMax},
		{"401 auth cooldown", 401, `{"error":{"code":"invalid_token"}}`, "", true, false, AuthFailureCooldown, AuthFailureCooldown},
		{"403 auth cooldown", 403, `{}`, "", true, false, AuthFailureCooldown, AuthFailureCooldown},
		{"400 request scoped", 400, `{"error":{"message":"invalid schema"}}`, "", false, false, 0, 0},
		{"404 request scoped", 404, `{"error":{"message":"unknown endpoint"}}`, "", false, false, 0, 0},
		{"400 model unsupported text", 400, `{"error":{"message":"The model is not supported on this plan"}}`, "", true, true, ModelUnsupportedLock, ModelUnsupportedLock},
		{"400 rate limit text", 400, `{"error":{"message":"Rate limit reached for requests"}}`, "", true, false, BackoffBase, BackoffMax},
		{"5xx transient", 502, `bad gateway`, "", true, false, TransientCooldown, TransientCooldown},
		{"network transient", 0, ``, "", true, false, TransientCooldown, TransientCooldown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cd, modelScoped, failover, _ := ClassifyAccountError(tc.status, []byte(tc.body), tc.retryAfter, 0, now)
			if failover != tc.wantFailover || modelScoped != tc.wantModelScope {
				t.Fatalf("failover=%v modelScoped=%v, want %v/%v", failover, modelScoped, tc.wantFailover, tc.wantModelScope)
			}
			if cd < tc.minCooldown || cd > tc.maxCooldown {
				t.Fatalf("cooldown=%v outside [%v, %v]", cd, tc.minCooldown, tc.maxCooldown)
			}
		})
	}
}

func TestPoolExhaustedEarliestResetAndResetCooldown(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	seedPoolAccounts(t, path, PoolConfig{},
		poolAccount("acc-a", 1, true, now),
		poolAccount("acc-b", 2, false, now),
	)
	m.MarkAccountFailed("acc-a", "gpt-x", 429, []byte(`{"error":{"type":"usage_limit_reached","resets_in_seconds":300}}`), "")
	m.MarkAccountFailed("acc-b", "gpt-x", 429, []byte(`{"error":{"type":"usage_limit_reached","resets_in_seconds":60}}`), "")

	_, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	var pe *PoolExhaustedError
	if !errors.As(err, &pe) {
		t.Fatalf("expected PoolExhaustedError, got %v", err)
	}
	if pe.Total != 2 {
		t.Fatalf("Total=%d, want 2", pe.Total)
	}
	// Earliest reset must be acc-b's ~60s, not acc-a's 300s.
	remaining := pe.EarliestResetAt - now.UnixMilli()
	if remaining < 55_000 || remaining > 65_000 {
		t.Fatalf("earliest reset %dms, want ~60000", remaining)
	}

	// Summaries expose cooldown to the UI.
	list, _ := m.List()
	for _, a := range list {
		if a.CooldownUntil <= now.UnixMilli() {
			t.Fatalf("account %s missing cooldown overlay", a.ID)
		}
	}

	// Reset one account: it becomes selectable again.
	if _, err := m.ResetCooldown("acc-b"); err != nil {
		t.Fatalf("ResetCooldown: %v", err)
	}
	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-b" {
		t.Fatalf("expected acc-b after reset, got %s err=%v", ti.Account.ID, err)
	}
	// Reset all.
	if _, err := m.ResetCooldown(""); err != nil {
		t.Fatalf("ResetCooldown all: %v", err)
	}
	ti, err = m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-a" {
		t.Fatalf("expected acc-a after full reset, got %s err=%v", ti.Account.ID, err)
	}
}

func TestPoolReorderAndEnablePromotion(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	seedPoolAccounts(t, path, PoolConfig{},
		poolAccount("acc-a", 1, true, now),
		poolAccount("acc-b", 2, false, now),
		poolAccount("acc-c", 3, false, now),
	)
	list, err := m.ReorderAccounts([]string{"acc-c", "acc-a"})
	if err != nil {
		t.Fatalf("Reorder: %v", err)
	}
	if list[0].ID != "acc-c" || list[1].ID != "acc-a" || list[2].ID != "acc-b" {
		t.Fatalf("reorder result = %v", []string{list[0].ID, list[1].ID, list[2].ID})
	}
	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-c" {
		t.Fatalf("fill-first must follow new priority, got %s", ti.Account.ID)
	}
	// Persisted order matches priority order.
	raw, _ := os.ReadFile(path)
	var doc accountStoreFile
	_ = json.Unmarshal(raw, &doc)
	if doc.Accounts[0].ID != "acc-c" {
		t.Fatalf("persisted order not sorted: %s first", doc.Accounts[0].ID)
	}

	// Disabling the active account promotes the first enabled one.
	if _, err := m.Activate("acc-a"); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	list, err = m.SetAccountEnabled("acc-a", false)
	if err != nil {
		t.Fatalf("SetAccountEnabled: %v", err)
	}
	var activeID string
	for _, a := range list {
		if a.Active {
			activeID = a.ID
		}
		if a.ID == "acc-a" && !a.Disabled {
			t.Fatal("acc-a must be disabled")
		}
	}
	if activeID == "" || activeID == "acc-a" {
		t.Fatalf("active must be promoted away from acc-a, got %q", activeID)
	}
}

func TestPoolConfigPreservedAcrossWrites(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	seedPoolAccounts(t, path, PoolConfig{},
		poolAccount("acc-a", 1, true, now),
		poolAccount("acc-b", 2, false, now),
	)
	want := PoolConfig{Strategy: PoolStrategyRoundRobin, StickyLimit: 7}
	if _, err := m.SetPoolConfig(want); err != nil {
		t.Fatalf("SetPoolConfig: %v", err)
	}
	checkPool := func(op string) {
		got, err := m.PoolConfig()
		if err != nil || got != want {
			t.Fatalf("pool config lost after %s: %+v err=%v", op, got, err)
		}
	}
	checkPool("SetPoolConfig")
	if _, err := m.Activate("acc-b"); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	checkPool("Activate")
	if _, err := m.SetAccountEnabled("acc-a", false); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	checkPool("SetAccountEnabled")
	if _, err := m.ReorderAccounts([]string{"acc-b", "acc-a"}); err != nil {
		t.Fatalf("Reorder: %v", err)
	}
	checkPool("Reorder")
	if _, err := m.Remove(context.Background(), "acc-a"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	checkPool("Remove")

	// Import a codex auth file: pool survives and new account gets Priority.
	dir := t.TempDir()
	authPath := filepath.Join(dir, "auth.json")
	codexAuth := map[string]any{
		"tokens": map[string]any{
			"access_token":  "at_imported",
			"refresh_token": "rt_imported",
			"account_id":    "acct_imported",
		},
	}
	raw, _ := json.Marshal(codexAuth)
	if err := os.WriteFile(authPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	acc, err := m.ImportCodexAuthFile(authPath)
	if err != nil {
		t.Fatalf("ImportCodexAuthFile: %v", err)
	}
	if acc.Priority == 0 {
		t.Fatal("imported account must get a priority")
	}
	checkPool("ImportCodexAuthFile")

	// Normalize clamps.
	if got := NormalizePoolConfig(PoolConfig{Strategy: "bogus", StickyLimit: 999}); got.Strategy != PoolStrategyFillFirst || got.StickyLimit != 50 {
		t.Fatalf("NormalizePoolConfig = %+v", got)
	}
	if got := NormalizePoolConfig(PoolConfig{}); got.StickyLimit != DefaultStickyLimit {
		t.Fatalf("default sticky = %d", got.StickyLimit)
	}
}

// Token-fetch failure on the first candidate (revoked refresh token) must
// penalize just that account and rotate to the healthy one.
func TestPoolTokenFailureRotatesToNextAccount(t *testing.T) {
	var mu sync.Mutex
	refreshed := map[string]int{}
	var issuer *httptest.Server
	issuer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 issuer.URL,
				"authorization_endpoint": issuer.URL + "/authorize",
				"token_endpoint":         issuer.URL + "/oauth/token",
				"jwks_uri":               issuer.URL + "/jwks.json",
			})
			return
		}
		_ = r.ParseForm()
		rt := r.Form.Get("refresh_token")
		mu.Lock()
		refreshed[rt]++
		mu.Unlock()
		if rt == "rt_acc-bad" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at_fresh_good", "refresh_token": "rt_rotated",
			"token_type": "Bearer", "expires_in": 3600,
		})
	}))
	defer issuer.Close()

	m, path := newPoolManager(t)
	m.SetIssuerForTest(issuer.URL)
	m.SetHTTPClientForTest(issuer.Client())
	now := time.Now()
	bad := poolAccount("acc-bad", 1, true, now)
	bad.ExpiresAt = now.Add(time.Minute).UnixMilli() // inside refresh window → forces refresh
	seedPoolAccounts(t, path, PoolConfig{}, bad, poolAccount("acc-good", 2, false, now))

	ti, err := m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil {
		t.Fatalf("expected rotation to acc-good, got err=%v", err)
	}
	if ti.Account.ID != "acc-good" {
		t.Fatalf("expected acc-good, got %s", ti.Account.ID)
	}
	// acc-bad now cooling: next select also returns acc-good without retrying bad.
	ti, err = m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
	if err != nil || ti.Account.ID != "acc-good" {
		t.Fatalf("second select: %s err=%v", ti.Account.ID, err)
	}
}

// Concurrent selection + per-account refresh must be race-free and must not
// serialize different accounts behind one global refresh lock.
func TestPoolConcurrentSelectRaceFree(t *testing.T) {
	m, path := newPoolManager(t)
	now := time.Now()
	seedPoolAccounts(t, path, PoolConfig{Strategy: PoolStrategyRoundRobin, StickyLimit: 1},
		poolAccount("acc-a", 1, true, now),
		poolAccount("acc-b", 2, false, now),
		poolAccount("acc-c", 3, false, now),
	)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				switch (i + j) % 4 {
				case 0:
					_, _ = m.SelectPoolCandidate(context.Background(), "", "gpt-x", nil)
				case 1:
					m.MarkAccountSuccess(fmt.Sprintf("acc-%c", 'a'+j%3), "gpt-x")
				case 2:
					_, _ = m.List()
				case 3:
					m.MarkAccountFailed(fmt.Sprintf("acc-%c", 'a'+j%3), "gpt-y", 400, []byte(`{}`), "")
				}
			}
		}(i)
	}
	wg.Wait()
}
