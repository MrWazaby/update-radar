package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/version"
)

type Release struct {
	ProductID   string
	Source      string
	SourceID    string
	Tag         string
	Normalized  string
	Title       string
	Notes       string
	PublishedAt time.Time
	Prerelease  bool
	Draft       bool
	URL         string
	PayloadHash string
}

type GitHubResult struct {
	Releases    []Release
	ETag        string
	NotModified bool
	Remaining   int
	Reset       time.Time
}

type RepositoryCandidate struct {
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	Description   string `json:"description"`
	Homepage      string `json:"homepage"`
	URL           string `json:"url"`
	LatestVersion string `json:"latest_version,omitempty"`
	ReleaseDate   string `json:"release_date,omitempty"`
}

func (c *GitHubClient) FetchLatestRelease(ctx context.Context, owner, repository string) (string, time.Time, error) {
	if !repositoryPart.MatchString(owner) || !repositoryPart.MatchString(repository) {
		return "", time.Time{}, errors.New("invalid GitHub repository owner or name")
	}
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", strings.TrimRight(baseURL, "/"), url.PathEscape(owner), url.PathEscape(repository))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Update-Radar/1.0")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := c.http().Do(request)
	if err != nil {
		return "", time.Time{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", time.Time{}, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", time.Time{}, fmt.Errorf("GitHub returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		TagName     string `json:"tag_name"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload); err != nil {
		return "", time.Time{}, errors.New("GitHub returned an invalid latest release response")
	}
	published, err := time.Parse(time.RFC3339, payload.PublishedAt)
	if err != nil {
		return "", time.Time{}, errors.New("GitHub latest release has an invalid publication timestamp")
	}
	return strings.TrimSpace(payload.TagName), published.UTC(), nil
}

func (c *GitHubClient) SearchRepositories(ctx context.Context, query string, limit int) ([]RepositoryCandidate, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("a search query is required")
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	endpoint := fmt.Sprintf("%s/search/repositories?q=%s&per_page=%d", strings.TrimRight(baseURL, "/"), url.QueryEscape(query), limit)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Update-Radar/1.0")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := c.http().Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		response.Body.Close()
		return nil, fmt.Errorf("GitHub returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		Items []struct {
			Name        string `json:"name"`
			FullName    string `json:"full_name"`
			Description string `json:"description"`
			Homepage    string `json:"homepage"`
			HTMLURL     string `json:"html_url"`
			Owner       struct {
				Login string `json:"login"`
			} `json:"owner"`
		} `json:"items"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(response.Body, 10<<20)).Decode(&payload)
	response.Body.Close()
	if decodeErr != nil {
		return nil, errors.New("GitHub returned an invalid search response")
	}
	candidates := make([]RepositoryCandidate, 0, len(payload.Items))
	for _, item := range payload.Items {
		owner := item.Owner.Login
		if owner == "" && item.FullName != "" {
			parts := strings.SplitN(item.FullName, "/", 2)
			if len(parts) == 2 {
				owner = parts[0]
			}
		}
		if owner == "" || item.Name == "" {
			continue
		}
		if !repositoryPart.MatchString(owner) || !repositoryPart.MatchString(item.Name) {
			continue
		}
		candidates = append(candidates, RepositoryCandidate{
			Owner:       owner,
			Name:        item.Name,
			FullName:    item.FullName,
			Description: truncateRunes(strings.TrimSpace(item.Description), 500),
			Homepage:    truncateRunes(strings.TrimSpace(item.Homepage), 2000),
			URL:         item.HTMLURL,
		})
	}
	return candidates, nil
}

type GitHubClient struct {
	BaseURL string
	Token   string
	HTTP    *RetryClient
}

var repositoryPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

const maxReleaseNotesLength = 100000
const maxReleaseTitleLength = 500

func truncateRunes(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func (c *GitHubClient) FetchReleases(ctx context.Context, productID, owner, repository, etag string) (*GitHubResult, error) {
	if !repositoryPart.MatchString(owner) || !repositoryPart.MatchString(repository) {
		return nil, errors.New("invalid GitHub repository owner or name")
	}
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	result := &GitHubResult{Remaining: -1}
	for page := 1; page <= 10; page++ {
		endpoint := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=100&page=%d", strings.TrimRight(baseURL, "/"), url.PathEscape(owner), url.PathEscape(repository), page)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "application/vnd.github+json")
		request.Header.Set("User-Agent", "Update-Radar/1.0")
		request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if c.Token != "" {
			request.Header.Set("Authorization", "Bearer "+c.Token)
		}
		if page == 1 && etag != "" {
			request.Header.Set("If-None-Match", etag)
		}
		response, err := c.http().Do(request)
		if err != nil {
			return nil, err
		}
		if remaining := response.Header.Get("X-RateLimit-Remaining"); remaining != "" {
			result.Remaining = headerInt(remaining)
		}
		if reset := headerInt64(response.Header.Get("X-RateLimit-Reset")); reset > 0 {
			result.Reset = time.Unix(reset, 0).UTC()
		}
		if page == 1 && response.StatusCode == http.StatusNotModified {
			response.Body.Close()
			result.NotModified = true
			result.ETag = response.Header.Get("ETag")
			return result, nil
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			response.Body.Close()
			return nil, fmt.Errorf("GitHub returned HTTP %d", response.StatusCode)
		}
		if page == 1 {
			result.ETag = response.Header.Get("ETag")
		}
		var rawReleases []json.RawMessage
		decoder := json.NewDecoder(io.LimitReader(response.Body, 10<<20))
		decodeErr := decoder.Decode(&rawReleases)
		response.Body.Close()
		if decodeErr != nil {
			return nil, errors.New("GitHub returned an invalid release page")
		}
		for _, raw := range rawReleases {
			release, err := parseGitHubRelease(productID, raw)
			if err != nil {
				return nil, err
			}
			if release.Draft {
				continue
			}
			result.Releases = append(result.Releases, *release)
		}
		if len(rawReleases) < 100 {
			break
		}
	}
	return result, nil
}

func (c *GitHubClient) http() *RetryClient {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &RetryClient{}
}

func parseGitHubRelease(productID string, raw json.RawMessage) (*Release, error) {
	var item struct {
		ID          int64  `json:"id"`
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		CreatedAt   string `json:"created_at"`
		Prerelease  bool   `json:"prerelease"`
		Draft       bool   `json:"draft"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, errors.New("GitHub release schema is invalid")
	}
	if item.ID == 0 || strings.TrimSpace(item.TagName) == "" {
		return nil, errors.New("GitHub release is missing a stable ID or tag")
	}
	publishedValue := item.PublishedAt
	if publishedValue == "" {
		publishedValue = item.CreatedAt
	}
	published, err := time.Parse(time.RFC3339, publishedValue)
	if err != nil {
		return nil, errors.New("GitHub release has an invalid publication timestamp")
	}
	title := strings.TrimSpace(item.Name)
	if title == "" {
		title = item.TagName
	}
	title = truncateRunes(title, maxReleaseTitleLength)
	hash := sha256.Sum256(raw)
	return &Release{
		ProductID:   productID,
		Source:      "github",
		SourceID:    strconv.FormatInt(item.ID, 10),
		Tag:         item.TagName,
		Normalized:  version.NormalizeTag(item.TagName),
		Title:       title,
		Notes:       truncateRunes(item.Body, maxReleaseNotesLength),
		PublishedAt: published.UTC(),
		Prerelease:  item.Prerelease,
		Draft:       item.Draft,
		URL:         item.HTMLURL,
		PayloadHash: hex.EncodeToString(hash[:]),
	}, nil
}

func headerInt(value string) int {
	parsed, _ := strconv.Atoi(value)
	return parsed
}

func headerInt64(value string) int64 {
	parsed, _ := strconv.ParseInt(value, 10, 64)
	return parsed
}
