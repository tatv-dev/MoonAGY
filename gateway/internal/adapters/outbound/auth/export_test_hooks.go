package auth

import (
	"errors"
	"net/http"
	"time"
)

// SetIssuerForTest overrides the OIDC issuer (test use only).
func (m *SIWCManager) SetIssuerForTest(issuer string) {
	m.metaMu.Lock()
	m.metadata = nil
	m.jwks = nil
	m.metaMu.Unlock()
	m.issuer = issuer
}

// SetHTTPClientForTest overrides the HTTP client used for OIDC/token calls.
func (m *SIWCManager) SetHTTPClientForTest(c *http.Client) { m.httpClient = c }

// SetResourceURLForTest overrides the OAuth resource / API base URL.
func (m *SIWCManager) SetResourceURLForTest(u string) { m.resourceURL = u }

// SetCodexBaseURLForTest overrides the ChatGPT Codex backend base URL.
func (m *SIWCManager) SetCodexBaseURLForTest(u string) { m.codexBaseURL = u }

// SetCodexCallbackAddrForTest overrides the Codex OAuth loopback callback
// address (use "127.0.0.1:0" so tests never bind the real port 1455).
func (m *SIWCManager) SetCodexCallbackAddrForTest(addr string) { m.codexCallbackAddr = addr }

// SetBrowserOpenerForTest overrides the browser opener used when a caller
// passes nil (the gateway API path), so tests never launch a real browser.
func (m *SIWCManager) SetBrowserOpenerForTest(f func(string) error) { m.browserOpener = f }

// SetBrowserOpenerForTestHold installs an opener that keeps the flow in
// "pending" until CancelSignIn fires (or the flow times out), so API tests can
// deterministically observe pending → conflict → cancelled transitions without
// a real browser or a real OAuth callback. It watches signInState, which
// BeginSignIn's goroutine updates under loginMu after cancellation (the
// registered cancel func alone does not nil loginCancel).
func (m *SIWCManager) SetBrowserOpenerForTestHold() {
	m.SetBrowserOpenerForTest(func(string) error {
		deadline := time.Now().Add(11 * time.Minute)
		for time.Now().Before(deadline) {
			m.loginMu.Lock()
			st := m.signInState.Status
			m.loginMu.Unlock()
			if st != "pending" && st != "starting" {
				return errors.New("browser opener released: flow no longer pending")
			}
			time.Sleep(10 * time.Millisecond)
		}
		return errors.New("browser opener hold timed out")
	})
}
