package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseCodexUsageFullSchema(t *testing.T) {
	raw := []byte(`{
		"plan_type": "plus",
		"rate_limit": {
			"limit_reached": false,
			"primary_window": {"used_percent": 32.5, "reset_at": 1796200000, "limit_window_seconds": 18000},
			"secondary_window": {"used_percent": 14, "reset_at": 1796600000, "limit_window_seconds": 604800}
		},
		"additional_rate_limits": [
			{
				"limit_name": "codex_review",
				"rate_limit": {
					"limit_reached": true,
					"primary_window": {"used_percent": 100, "reset_at": "2026-12-03T10:00:00Z"}
				}
			},
			{
				"metered_feature": "gpt-5.3-codex-spark",
				"rate_limit": {
					"limit_reached": false,
					"primary_window": {"percent_used": 20, "resets_at": 1796205000000}
				}
			}
		],
		"rate_limit_reset_credits": {"available_count": 2}
	}`)

	u, err := ParseCodexUsage(raw, "free")
	if err != nil {
		t.Fatalf("ParseCodexUsage failed: %v", err)
	}
	if u.PlanType != "plus" {
		t.Fatalf("plan=%q, want plus", u.PlanType)
	}
	if u.LimitReached || !u.ReviewLimitReached || u.SparkLimitReached {
		t.Fatalf("unexpected limit flags: main=%v review=%v spark=%v", u.LimitReached, u.ReviewLimitReached, u.SparkLimitReached)
	}
	if u.ResetCredits != 2 {
		t.Fatalf("resetCredits=%d, want 2", u.ResetCredits)
	}
	if s := u.Quotas["session"]; s.UsedPct != 32.5 || s.RemainingPct != 67.5 || s.WindowSeconds != 18000 || s.ResetAt == "" {
		t.Fatalf("unexpected session window: %+v", s)
	}
	if w := u.Quotas["weekly"]; w.UsedPct != 14 || w.RemainingPct != 86 || w.WindowSeconds != 604800 {
		t.Fatalf("unexpected weekly window: %+v", w)
	}
	if r := u.Quotas["review_session"]; r.UsedPct != 100 || r.RemainingPct != 0 || r.ResetAt != "2026-12-03T10:00:00Z" {
		t.Fatalf("unexpected review window: %+v", r)
	}
	if sp := u.Quotas["spark_session"]; sp.UsedPct != 20 || sp.RemainingPct != 80 || sp.ResetAt == "" {
		t.Fatalf("unexpected spark window: %+v", sp)
	}
}

func TestFetchAllChatGPTUsageCacheForceAndUnsupported(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer tok-codex" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if got := r.Header.Get("ChatGPT-Account-ID"); got != "acct-org-1" {
			http.Error(w, "missing account header", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"plan_type": "free",
			"rate_limit": map[string]any{
				"limit_reached": false,
				"primary_window": map[string]any{
					"used_percent":         45,
					"reset_at":             time.Now().Add(2 * time.Hour).Unix(),
					"limit_window_seconds": 18000,
				},
			},
		})
	}))
	defer srv.Close()

	mgr := NewSIWCManager(filepath.Join(t.TempDir(), "chatgpt-accounts.json"), srv.Client())
	mgr.codexUsageURL = srv.URL

	futureExp := time.Now().Add(2 * time.Hour).UnixMilli()
	if err := mgr.writeLocked([]Account{
		{
			ID:               "chatgpt-codex-1",
			Email:            "codex@example.com",
			AuthMode:         AuthModeCodex,
			ChatGPTAccountID: "acct-org-1",
			PlanType:         "free",
			Status:           "connected",
			Active:           true,
			AccessToken:      "tok-codex",
			ExpiresAt:        futureExp,
		},
		{
			ID:          "chatgpt-siwc-2",
			Email:       "siwc@example.com",
			AuthMode:    AuthModeSIWC,
			PlanType:    "plus",
			Status:      "connected",
			AccessToken: "tok-siwc",
			ExpiresAt:   futureExp,
		},
	}); err != nil {
		t.Fatalf("seed accounts: %v", err)
	}

	res1, err := mgr.FetchAllChatGPTUsage(context.Background(), false)
	if err != nil {
		t.Fatalf("FetchAllChatGPTUsage: %v", err)
	}
	if len(res1) != 2 {
		t.Fatalf("expected 2 results, got %d", len(res1))
	}
	if res1[0].Status != "ok" || res1[0].Cached || res1[0].Quotas["session"].RemainingPct != 55 {
		t.Fatalf("unexpected codex result: %+v", res1[0])
	}
	if res1[1].Status != "unsupported" {
		t.Fatalf("expected siwc unsupported, got %+v", res1[1])
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", calls.Load())
	}

	// Second call within TTL must hit cache
	res2, err := mgr.FetchAllChatGPTUsage(context.Background(), false)
	if err != nil {
		t.Fatalf("cached FetchAllChatGPTUsage: %v", err)
	}
	if !res2[0].Cached || calls.Load() != 1 {
		t.Fatalf("expected cached hit with 1 call, got cached=%v calls=%d", res2[0].Cached, calls.Load())
	}

	// Force=true bypasses cache
	res3, err := mgr.FetchAllChatGPTUsage(context.Background(), true)
	if err != nil {
		t.Fatalf("forced FetchAllChatGPTUsage: %v", err)
	}
	if res3[0].Cached || calls.Load() != 2 {
		t.Fatalf("expected forced refresh (2 calls), got cached=%v calls=%d", res3[0].Cached, calls.Load())
	}
}
