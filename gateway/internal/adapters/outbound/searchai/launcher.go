package searchai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type LaunchResult struct {
	OK             bool   `json:"ok"`
	Port           string `json:"port"`
	ProfileDir     string `json:"profileDir"`
	ChromePath     string `json:"chromePath,omitempty"`
	Headless       bool   `json:"headless"`
	AlreadyRunning bool   `json:"alreadyRunning,omitempty"`
}

func DefaultProfileDir() string {
	if runtime.GOOS == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			home, _ := os.UserHomeDir()
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(localAppData, "moonagy", "chrome-profile")
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		home, _ := os.UserHomeDir()
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "moonagy", "chrome-profile")
}

func FindChromeExecutable() (string, error) {
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
			if base := os.Getenv(env); base != "" {
				candidates = append(candidates, filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
			}
		}
	case "darwin":
		candidates = append(candidates, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
	default:
		candidates = append(candidates, "google-chrome", "google-chrome-stable", "chromium", "chromium-browser")
	}

	for _, c := range candidates {
		if filepath.IsAbs(c) {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return c, nil
			}
		} else if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Google Chrome executable not found")
}

// LaunchDedicatedChrome starts Chrome with MoonAGY's isolated profile and
// --remote-debugging-port so CDP works without per-session "Allow" prompts.
func LaunchDedicatedChrome(ctx context.Context, cdpBaseURL string, headless bool) (LaunchResult, error) {
	base := strings.TrimRight(strings.TrimSpace(cdpBaseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:9222"
	}
	u, err := url.Parse(base)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("invalid Chrome CDP URL: %w", err)
	}
	if u.Scheme != "http" {
		return LaunchResult{}, errors.New("Chrome CDP URL must use http://")
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return LaunchResult{}, fmt.Errorf("Chrome CDP URL must target loopback, got %q", u.Hostname())
	}
	port := u.Port()
	if port == "" {
		return LaunchResult{}, errors.New("Chrome CDP URL must include a port (e.g. http://127.0.0.1:9222)")
	}

	profileDir := DefaultProfileDir()
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	if resp, err := client.Get(base + "/json/version"); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return LaunchResult{
				OK:             true,
				Port:           port,
				ProfileDir:     profileDir,
				Headless:       headless,
				AlreadyRunning: true,
			}, nil
		}
	}

	chromePath, err := FindChromeExecutable()
	if err != nil {
		return LaunchResult{}, err
	}
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return LaunchResult{}, fmt.Errorf("create chrome profile dir: %w", err)
	}

	args := []string{
		"--remote-debugging-port=" + port,
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
	}
	if headless {
		args = append(args, "--headless=new", "--disable-gpu")
	} else {
		args = append(args, "https://www.google.com/search?udm=50")
	}

	cmd := exec.Command(chromePath, args...)
	if err := cmd.Start(); err != nil {
		return LaunchResult{}, fmt.Errorf("start Chrome: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return LaunchResult{}, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		resp, err := client.Get(base + "/json/version")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return LaunchResult{
					OK:         true,
					Port:       port,
					ProfileDir: profileDir,
					ChromePath: chromePath,
					Headless:   headless,
				}, nil
			}
		}
	}

	return LaunchResult{}, fmt.Errorf("Chrome did not expose CDP on port %s within 5s (if your main Chrome already uses port %s, set URL to http://127.0.0.1:9333)", port, port)
}
