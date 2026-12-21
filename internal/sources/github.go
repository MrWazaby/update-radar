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

type GitHubClient struct {
	BaseURL string
	Token   string
	HTTP    *RetryClient
}

var repositoryPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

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
	hash := sha256.Sum256(raw)
	return &Release{
		ProductID:   productID,
		Source:      "github",
		SourceID:    strconv.FormatInt(item.ID, 10),
		Tag:         item.TagName,
		Normalized:  version.NormalizeTag(item.TagName),
		Title:       title,
		Notes:       item.Body,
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
