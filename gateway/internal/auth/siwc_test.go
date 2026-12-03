package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSIWCSignInAndRefresh(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	nB64 := base64.RawURLEncoding.EncodeToString(privKey.N.Bytes())
	eB64 := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privKey.E)).Bytes())

	var issuer string
	var issuedNonce string
	refreshCount := 0

	signJWT := func(claims map[string]any) string {
		hdr, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"})
		pl, _ := json.Marshal(claims)
		body := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pl)
		sum := sha256.Sum256([]byte(body))
		sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatalf("SignPKCS1v15: %v", err)
		}
		return body + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 issuer,
				"authorization_endpoint": issuer + "/authorize",
				"token_endpoint":         issuer + "/oauth/token",
				"jwks_uri":               issuer + "/jwks.json",
			})
		case "/jwks.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1", "n": nB64, "e": eB64,
				}},
			})
		case "/oauth/token":
			_ = r.ParseForm()
			gt := r.Form.Get("grant_type")
			now := time.Now().Unix()
			if gt == "authorization_code" {
				idTok := signJWT(map[string]any{
					"iss":   issuer,
					"sub":   "user-123",
					"aud":   "client_abc",
					"nonce": issuedNonce,
					"email": "dev@example.com",
					"name":  "Dev User",
					"iat":   now,
					"exp":   now + 3600,
				})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "at_initial",
					"refresh_token": "rt_initial",
					"id_token":      idTok,
					"token_type":    "Bearer",
					"expires_in":    120,
					"scope":         "openid profile email offline_access " + SIWCSharingScope,
				})
				return
			}
			refreshCount++
			idTok := signJWT(map[string]any{
				"iss":   issuer,
				"sub":   "user-123",
				"aud":   "client_abc",
				"email": "dev@example.com",
				"name":  "Dev User",
				"iat":   now,
				"exp":   now + 3600,
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "at_refreshed",
				"refresh_token": "rt_refreshed",
				"id_token":      idTok,
				"token_type":    "Bearer",
				"expires_in":    3600,
				"scope":         "openid profile email offline_access " + SIWCSharingScope,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	issuer = srv.URL

	mgr := NewSIWCManager(filepath.Join(t.TempDir(), "chatgpt.json"), srv.Client())
	mgr.issuer = issuer
	mgr.resourceURL = "https://api.openai.com/v1"

	summary, err := mgr.StartSignIn(context.Background(), "", false, func(authURL string) error {
		u, err := url.Parse(authURL)
		if err != nil {
			return err
		}
		q := u.Query()
		issuedNonce = q.Get("nonce")
		cb := q.Get("redirect_uri") + "?code=auth_code_1&state=" + url.QueryEscape(q.Get("state")) + "&client_id=client_abc"
		go func() {
			resp, gerr := http.Get(cb)
			if gerr == nil {
				resp.Body.Close()
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatalf("StartSignIn: %v", err)
	}
	if summary.Email != "dev@example.com" || !summary.SharingEnabled || !summary.Active {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// Token expires in 120s (< 5m window), so AccessToken must refresh automatically.
	tok, _, err := mgr.AccessToken(context.Background(), summary.ID)
	if err != nil {
		t.Fatalf("AccessToken: %v", err)
	}
	if tok != "at_refreshed" || refreshCount != 1 {
		t.Fatalf("expected refreshed token and 1 refresh, got %q count=%d", tok, refreshCount)
	}

	// Next call uses cached refreshed token (expires in 3600s).
	tok2, _, err := mgr.AccessToken(context.Background(), "")
	if err != nil || tok2 != "at_refreshed" || refreshCount != 1 {
		t.Fatalf("expected cached token without refresh, got %q err=%v count=%d", tok2, err, refreshCount)
	}

	if list, err := mgr.Remove(context.Background(), summary.ID); err != nil || len(list) != 0 {
		t.Fatalf("Remove failed: list=%v err=%v", list, err)
	}
}

func TestFormatSIWCError(t *testing.T) {
	err := FormatSIWCError(429, []byte(`{"error":{"code":"subscription_sharing_v2_usage_limit_exceeded"}}`))
	if !strings.Contains(err.Error(), "subscription sharing limit") {
		t.Fatalf("unexpected formatted error: %v", err)
	}
}
