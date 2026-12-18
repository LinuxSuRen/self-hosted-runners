// Package github optionally enriches node status with the runner list of a
// GitHub repository or organization. Failures never fail a refresh batch; the
// caller reports them as github_api_failed instead.
package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// defaultBaseURL is the public GitHub REST endpoint.
const defaultBaseURL = "https://api.github.com"

// perPage is the maximum page size accepted by the GitHub API.
const perPage = 100

// maxPages bounds pagination in case of a misbehaving upstream.
const maxPages = 100

// Client fetches runner statuses from GitHub.
type Client struct {
	cfg        config.GitHub
	baseURL    string
	httpClient *http.Client
	logger     *slog.Logger
}

// New creates a client. A nil config means GitHub enrichment is disabled.
func New(cfg *config.GitHub, logger *slog.Logger) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	client := &Client{
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		logger:     logger,
	}
	if cfg != nil {
		client.cfg = *cfg
	}
	return client
}

// tokenEnv returns the environment variable name holding the token.
func (c *Client) tokenEnv() string {
	if strings.TrimSpace(c.cfg.TokenEnv) != "" {
		return strings.TrimSpace(c.cfg.TokenEnv)
	}
	return "GITHUB_TOKEN"
}

// token returns the configured token, if any.
func (c *Client) token() string { return strings.TrimSpace(os.Getenv(c.tokenEnv())) }

// Configured reports whether the client has enough settings to call GitHub.
func (c *Client) Configured() bool {
	if c == nil {
		return false
	}
	if strings.TrimSpace(c.cfg.Owner) == "" {
		return false
	}
	if c.cfg.Scope == "org" {
		return c.token() != ""
	}
	return strings.TrimSpace(c.cfg.Repo) != "" && c.token() != ""
}

// runnersURL returns the first page URL for the configured scope.
func (c *Client) runnersURL() string {
	owner := strings.TrimSpace(c.cfg.Owner)
	repo := strings.TrimSpace(c.cfg.Repo)
	if c.cfg.Scope == "org" {
		return fmt.Sprintf("%s/orgs/%s/actions/runners", c.baseURL, owner)
	}
	return fmt.Sprintf("%s/repos/%s/%s/actions/runners", c.baseURL, owner, repo)
}

// runnerList is the GitHub API response subset we care about.
type runnerList struct {
	TotalCount int `json:"total_count"`
	Runners    []struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
		Busy   bool   `json:"busy"`
	} `json:"runners"`
}

// RunnerStatuses returns runner name -> online|busy|offline.
func (c *Client) RunnerStatuses(ctx context.Context) (map[string]string, error) {
	if !c.Configured() {
		return nil, apperr.GitHubNotConfigured()
	}
	statuses := make(map[string]string)
	for page := 1; page <= maxPages; page++ {
		url := fmt.Sprintf("%s?per_page=%d&page=%d", c.runnersURL(), perPage, page)
		list, err := c.fetchPage(ctx, url)
		if err != nil {
			return nil, err
		}
		for _, runner := range list.Runners {
			statuses[runner.Name] = mapRunnerStatus(runner.Status, runner.Busy)
		}
		if len(list.Runners) < perPage {
			break
		}
		if list.TotalCount > 0 && page*perPage >= list.TotalCount {
			break
		}
	}
	return statuses, nil
}

// fetchPage performs one authenticated GET.
func (c *Client) fetchPage(ctx context.Context, url string) (*runnerList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, apperr.GitHubAPIFailed(fmt.Errorf("build github request: %w", err))
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+c.token())

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, apperr.GitHubAPIFailed(fmt.Errorf("call github api: %w", err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, apperr.GitHubAPIFailed(fmt.Errorf("read github response: %w", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, apperr.GitHubAPIFailed(fmt.Errorf("github api status %d: %s", resp.StatusCode, truncate(string(body), 200)))
	}
	var list runnerList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, apperr.GitHubAPIFailed(fmt.Errorf("decode github response: %w", err))
	}
	return &list, nil
}

// mapRunnerStatus maps the GitHub runner fields to the API enum.
func mapRunnerStatus(status string, busy bool) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "online":
		if busy {
			return model.RunnerStatusBusy
		}
		return model.RunnerStatusOnline
	case "offline":
		return model.RunnerStatusOffline
	default:
		return model.RunnerStatusUnknown
	}
}

// truncate shortens a string for log/cause purposes.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "..."
}
