// Package climits reads the Claude subscription limits (5-hour session and
// weekly) that Claude Code's /usage shows.
//
// It reads Claude Code's OAuth access token from the macOS Keychain and sends
// it only to api.anthropic.com. It never refreshes the token itself: refresh
// tokens rotate, and refreshing here would log Claude Code out. When the token
// has expired, it runs one tiny headless `claude -p` call so Claude Code
// refreshes the token and writes it back; if that fails, Fetch returns
// ErrTokenExpired and the caller keeps old values.
package climits

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	usageURL        = "https://api.anthropic.com/api/oauth/usage"
	keychainService = "Claude Code-credentials"
)

var (
	ErrNoToken      = errors.New("нет входа в Claude Code")
	ErrTokenExpired = errors.New("токен Claude Code истёк")
)

// RateLimited is HTTP 429: ask again only after Wait.
type RateLimited struct{ Wait time.Duration }

func (e RateLimited) Error() string {
	return fmt.Sprintf("claude usage: HTTP 429, повтор через %s", e.Wait)
}

// retryAfter reads a Retry-After header in seconds, 15 minutes if it has none.
func retryAfter(h string) time.Duration {
	if s, err := strconv.Atoi(h); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	return 15 * time.Minute
}

type Window struct {
	Percent  float64   // 0-100
	ResetsAt time.Time // zero if unknown
}

type Limits struct {
	FiveHour *Window
	Week     *Window
	Fetched  time.Time
}

func readToken(ctx context.Context) (string, time.Time, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", keychainService, "-w").Output()
	if err != nil {
		return "", time.Time{}, ErrNoToken
	}
	var v struct {
		OAuth struct {
			AccessToken string `json:"accessToken"`
			ExpiresAt   int64  `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(bytes.TrimSpace(out), &v) != nil || v.OAuth.AccessToken == "" {
		return "", time.Time{}, ErrNoToken
	}
	var exp time.Time
	switch {
	case v.OAuth.ExpiresAt > 1e12: // milliseconds
		exp = time.UnixMilli(v.OAuth.ExpiresAt)
	case v.OAuth.ExpiresAt > 0:
		exp = time.Unix(v.OAuth.ExpiresAt, 0)
	}
	return v.OAuth.AccessToken, exp, nil
}

type apiWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

func (w *apiWindow) toWindow() *Window {
	if w == nil || w.Utilization == nil {
		return nil
	}
	out := &Window{Percent: *w.Utilization}
	if w.ResetsAt != nil {
		if t, err := time.Parse(time.RFC3339Nano, *w.ResetsAt); err == nil {
			out.ResetsAt = t
		}
	}
	return out
}

// refreshCooldown keeps a failing refresh (logged out, no claude) from
// spawning claude on every fetch.
const refreshCooldown = 30 * time.Minute

var (
	refreshMu   sync.Mutex
	lastRefresh time.Time
)

// findClaude looks past PATH too: an app started from Finder does not get the
// shell's PATH.
func findClaude() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		"/opt/homebrew/bin/claude",
		"/usr/local/bin/claude",
		filepath.Join(home, ".local/bin/claude"),
		filepath.Join(home, ".claude/local/claude"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

var errQuiet = errors.New("с 23:50 до 5:00 токен не обновляем")

// quiet covers the five hours before 04:50, when a cloud task opens the day's
// 5-hour window. A request in that time would open the window early.
func quiet(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	return m >= 23*60+50 || m < 5*60
}

// refresh has Claude Code refresh its own token: it starts with an expired
// token, refreshes it and saves the rotated pair to the Keychain. The haiku
// request costs a sliver of the 5-hour limit and opens its window.
func refresh(ctx context.Context, now time.Time) error {
	if quiet(now) {
		return errQuiet
	}
	refreshMu.Lock()
	defer refreshMu.Unlock()
	if now.Sub(lastRefresh) < refreshCooldown {
		return errors.New("обновление токена уже пробовали недавно")
	}
	lastRefresh = now
	bin := findClaude()
	if bin == "" {
		return errors.New("claude не найден")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-p", "--model", "haiku", "--no-session-persistence", "reply ok")
	cmd.Dir = os.TempDir() // no project CLAUDE.md or project hooks
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("обновление токена: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

func Fetch(ctx context.Context) (*Limits, error) {
	l, err := fetch(ctx)
	if errors.Is(err, ErrTokenExpired) {
		if rerr := refresh(ctx, time.Now()); rerr != nil {
			return nil, fmt.Errorf("%w; %v", err, rerr)
		}
		return fetch(ctx)
	}
	return l, err
}

func fetch(ctx context.Context) (*Limits, error) {
	token, exp, err := readToken(ctx)
	if err != nil {
		return nil, err
	}
	if !exp.IsZero() && time.Now().After(exp) {
		return nil, fmt.Errorf("%w (срок вышел %s)", ErrTokenExpired, exp.Local().Format("02.01 15:04"))
	}

	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", usageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("claude usage: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w (сервер ответил 401)", ErrTokenExpired)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, RateLimited{retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("claude usage: HTTP %d", resp.StatusCode)
	}
	var r struct {
		FiveHour       *apiWindow `json:"five_hour"`
		SevenDay       *apiWindow `json:"seven_day"`
		SevenDaySonnet *apiWindow `json:"seven_day_sonnet"`
		SevenDayOpus   *apiWindow `json:"seven_day_opus"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("claude usage: %w", err)
	}
	l := &Limits{FiveHour: r.FiveHour.toWindow(), Week: r.SevenDay.toWindow(), Fetched: time.Now()}
	if l.Week == nil { // some plans only report per-model weekly windows
		l.Week = r.SevenDaySonnet.toWindow()
	}
	if l.Week == nil {
		l.Week = r.SevenDayOpus.toWindow()
	}
	if l.FiveHour == nil && l.Week == nil {
		return nil, errors.New("claude usage: в ответе нет лимитов")
	}
	return l, nil
}
