// Package jira lists issues from Jira Cloud by a JQL query.
//
// The API token lives in the macOS Keychain (service "trmnl-jira") and is sent
// only to the configured Jira site, over HTTPS.
package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	keychainService = "trmnl-jira"
	// MaxIssues is how many issues one fetch returns at most.
	MaxIssues = 20
)

var (
	ErrNoToken = errors.New("нет токена Jira в Связке ключей")
	ErrAuth    = errors.New("Jira не приняла e-mail или токен")
)

type Issue struct {
	Key        string
	Summary    string
	InProgress bool // status category "In Progress"
}

func Fetch(ctx context.Context, site, email, jql string) ([]Issue, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", keychainService, "-w").Output()
	token := strings.TrimSpace(string(out))
	if err != nil || token == "" {
		return nil, ErrNoToken
	}
	return search(ctx, http.DefaultClient, site, email, token, jql)
}

func search(ctx context.Context, hc *http.Client, site, email, token, jql string) ([]Issue, error) {
	if !strings.HasPrefix(site, "https://") {
		return nil, fmt.Errorf("jira: адрес %q должен начинаться с https://", site)
	}
	q := url.Values{"jql": {jql}, "fields": {"summary,status"}, "maxResults": {strconv.Itoa(MaxIssues)}}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(site, "/")+"/rest/api/3/search/jql?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(email, token)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jira: %w", err)
	}
	defer resp.Body.Close()
	// With bad credentials Jira Cloud may answer 200 as to an anonymous user
	// (no issues at all) and only says so in this header.
	if resp.StatusCode == http.StatusUnauthorized || strings.Contains(resp.Header.Get("X-Seraph-LoginReason"), "FAILED") {
		return nil, ErrAuth
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			ErrorMessages []string `json:"errorMessages"`
		}
		if json.NewDecoder(resp.Body).Decode(&e) == nil && len(e.ErrorMessages) > 0 {
			return nil, fmt.Errorf("jira: HTTP %d: %s", resp.StatusCode, e.ErrorMessages[0])
		}
		return nil, fmt.Errorf("jira: HTTP %d", resp.StatusCode)
	}
	var r struct {
		Issues []struct {
			Key    string `json:"key"`
			Fields struct {
				Summary string `json:"summary"`
				Status  struct {
					Category struct {
						Key string `json:"key"`
					} `json:"statusCategory"`
				} `json:"status"`
			} `json:"fields"`
		} `json:"issues"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("jira: %w", err)
	}
	issues := make([]Issue, 0, len(r.Issues))
	for _, i := range r.Issues {
		issues = append(issues, Issue{Key: i.Key, Summary: i.Fields.Summary, InProgress: i.Fields.Status.Category.Key == "indeterminate"})
	}
	// Issues in progress first; otherwise keep the JQL order.
	slices.SortStableFunc(issues, func(a, b Issue) int {
		switch {
		case a.InProgress == b.InProgress:
			return 0
		case a.InProgress:
			return -1
		}
		return 1
	})
	return issues, nil
}
