package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/version"
)

type DebianFinding struct {
	SourcePackage string
	FindingID     string
	CVEID         string
	DSAID         string
	Description   string
	Release       string
	Status        string
	Urgency       string
	Repositories  map[string]string
	FixedVersion  string
	TrackerURL    string
	SourceURL     string
	SourceTime    time.Time
}

type DebianParser interface {
	Parse(reader io.Reader, sourceURL string, sourceTime time.Time) ([]DebianFinding, error)
}

type DebianJSONParser struct{}

type SchemaDriftError struct {
	Message string
}

func (e *SchemaDriftError) Error() string { return e.Message }

var (
	cvePattern = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)
	dsaPattern = regexp.MustCompile(`^DSA-[0-9]+-[0-9]+$`)
)

func (DebianJSONParser) Parse(reader io.Reader, sourceURL string, sourceTime time.Time) ([]DebianFinding, error) {
	decoder := json.NewDecoder(io.LimitReader(reader, 100<<20))
	var packages map[string]json.RawMessage
	if err := decoder.Decode(&packages); err != nil {
		return nil, &SchemaDriftError{Message: "Debian tracker export is not a package object"}
	}
	var findings []DebianFinding
	for sourcePackage, rawFindings := range packages {
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(rawFindings, &entries); err != nil {
			return nil, &SchemaDriftError{Message: fmt.Sprintf("Debian package %q has an invalid finding map", sourcePackage)}
		}
		for findingID, rawFinding := range entries {
			isCVE := cvePattern.MatchString(findingID)
			isDSA := dsaPattern.MatchString(findingID)
			if !isCVE && !isDSA {
				continue
			}
			var entry struct {
				Description string                     `json:"description"`
				Releases    map[string]json.RawMessage `json:"releases"`
			}
			if err := json.Unmarshal(rawFinding, &entry); err != nil || entry.Releases == nil {
				return nil, &SchemaDriftError{Message: fmt.Sprintf("Debian finding %q is missing a valid releases object", findingID)}
			}
			for releaseName, rawRelease := range entry.Releases {
				var release struct {
					Status       string            `json:"status"`
					Urgency      string            `json:"urgency"`
					FixedVersion *string           `json:"fixed_version"`
					Repositories map[string]string `json:"repositories"`
				}
				if err := json.Unmarshal(rawRelease, &release); err != nil || strings.TrimSpace(release.Status) == "" {
					return nil, &SchemaDriftError{Message: fmt.Sprintf("Debian finding %q release %q has invalid fields", findingID, releaseName)}
				}
				fixedVersion := ""
				if release.FixedVersion != nil {
					fixedVersion = *release.FixedVersion
				}
				finding := DebianFinding{
					SourcePackage: sourcePackage,
					FindingID:     findingID,
					Description:   entry.Description,
					Release:       releaseName,
					Status:        release.Status,
					Urgency:       strings.ToLower(release.Urgency),
					Repositories:  release.Repositories,
					FixedVersion:  fixedVersion,
					TrackerURL:    "https://security-tracker.debian.org/tracker/" + findingID,
					SourceURL:     sourceURL,
					SourceTime:    sourceTime.UTC(),
				}
				if isCVE {
					finding.CVEID = findingID
				} else {
					finding.DSAID = findingID
				}
				findings = append(findings, finding)
			}
		}
	}
	return findings, nil
}

type DebianClient struct {
	BaseURL       string
	SearchBaseURL string
	HTTP          *RetryClient
	Parser        DebianParser
}

type DebianPackageCandidate struct {
	Name     string          `json:"name"`
	URL      string          `json:"url"`
	Versions []DebianVersion `json:"versions"`
}

type DebianVersion struct {
	Version string   `json:"version"`
	Suites  []string `json:"suites"`
}

type debianSourcePackage struct {
	Package  string `json:"package"`
	Versions []struct {
		Version string   `json:"version"`
		Suites  []string `json:"suites"`
	} `json:"versions"`
}

type debianSearchResponse struct {
	Results struct {
		Exact *struct {
			Name string `json:"name"`
		} `json:"exact"`
		Other []struct {
			Name string `json:"name"`
		} `json:"other"`
	} `json:"results"`
}

func (c *DebianClient) searchBaseURL() string {
	baseURL := c.SearchBaseURL
	if baseURL == "" {
		baseURL = "https://sources.debian.org/api/src/"
	}
	return strings.TrimRight(baseURL, "/")
}

func (c *DebianClient) fetchPackage(ctx context.Context, name string) (*DebianPackageCandidate, error) {
	baseURL := c.searchBaseURL()
	endpoint := baseURL + "/" + url.PathEscape(name) + "/"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Update-Radar/1.0")
	response, err := c.http().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("Debian sources returned HTTP %d", response.StatusCode)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(io.LimitReader(response.Body, 10<<20)).Decode(&raw); err != nil {
		return nil, errors.New("Debian sources returned an invalid package response")
	}
	var errCheck struct {
		Error int `json:"error"`
	}
	if err := json.Unmarshal(raw, &errCheck); err == nil && errCheck.Error == 404 {
		return nil, nil
	}
	var pkg debianSourcePackage
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return nil, errors.New("Debian sources returned an invalid package response")
	}
	pkgName := strings.TrimSpace(pkg.Package)
	if pkgName == "" {
		return nil, nil
	}
	candidate := &DebianPackageCandidate{
		Name: pkgName,
		URL:  "https://sources.debian.org/src/" + url.PathEscape(pkgName) + "/",
	}
	seen := map[string]bool{}
	for _, entry := range pkg.Versions {
		entryVersion := strings.TrimSpace(entry.Version)
		if entryVersion == "" {
			continue
		}
		suites := make([]string, 0, len(entry.Suites))
		for _, suite := range entry.Suites {
			suite = strings.TrimSpace(suite)
			if suite != "" && !strings.HasSuffix(suite, "-proposed-updates") && !strings.HasSuffix(suite, "-backports") && !strings.HasSuffix(suite, "-security") {
				suites = append(suites, suite)
			}
		}
		if len(suites) == 0 {
			suites = entry.Suites
		}
		key := entryVersion + "\x00" + strings.Join(suites, ",")
		if seen[key] {
			continue
		}
		seen[key] = true
		candidate.Versions = append(candidate.Versions, DebianVersion{Version: entryVersion, Suites: suites})
	}
	sort.Slice(candidate.Versions, func(i, j int) bool {
		return version.CompareDebian(candidate.Versions[i].Version, candidate.Versions[j].Version) > 0
	})
	if len(candidate.Versions) > 10 {
		candidate.Versions = candidate.Versions[:10]
	}
	return candidate, nil
}

func debianNameRelevance(name, query string) int {
	name = strings.ToLower(name)
	query = strings.ToLower(strings.TrimSpace(query))
	switch {
	case name == query:
		return 0
	case strings.HasPrefix(name, query+"-"):
		return 1
	case strings.HasPrefix(name, query):
		return 2
	case strings.Contains(name, "-"+query+"-") || strings.HasSuffix(name, "-"+query):
		return 3
	case strings.Contains(name, query):
		return 4
	default:
		return 5
	}
}

func (c *DebianClient) SearchPackages(ctx context.Context, query string, limit int) ([]DebianPackageCandidate, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("a search query is required")
	}
	if limit <= 0 {
		limit = 8
	}
	baseURL := c.searchBaseURL()
	searchBase := strings.TrimSuffix(baseURL, "/src")
	searchEndpoint := searchBase + "/search/" + url.PathEscape(query) + "/"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, searchEndpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Update-Radar/1.0")
	response, err := c.http().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("Debian sources search returned HTTP %d", response.StatusCode)
	}
	var search debianSearchResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 10<<20)).Decode(&search); err != nil {
		return nil, errors.New("Debian sources returned an invalid search response")
	}
	names := make([]string, 0, len(search.Results.Other)+1)
	seen := map[string]bool{}
	if search.Results.Exact != nil {
		name := strings.TrimSpace(search.Results.Exact.Name)
		if name != "" {
			names = append(names, name)
			seen[name] = true
		}
	}
	for _, entry := range search.Results.Other {
		name := strings.TrimSpace(entry.Name)
		if name != "" && !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	sort.Slice(names, func(i, j int) bool {
		left := debianNameRelevance(names[i], query)
		right := debianNameRelevance(names[j], query)
		if left == right {
			return names[i] < names[j]
		}
		return left < right
	})
	if len(names) > limit {
		names = names[:limit]
	}
	if len(names) == 0 {
		candidate, err := c.fetchPackage(ctx, query)
		if err != nil {
			return nil, err
		}
		if candidate != nil {
			return []DebianPackageCandidate{*candidate}, nil
		}
		return []DebianPackageCandidate{}, nil
	}
	results := make([]DebianPackageCandidate, 0, len(names))
	var errs []error
	for _, name := range names {
		candidate, err := c.fetchPackage(ctx, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if candidate != nil && len(candidate.Versions) > 0 {
			results = append(results, *candidate)
		}
	}
	if len(results) == 0 && len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return results, nil
}

func (c *DebianClient) Fetch(ctx context.Context) ([]DebianFinding, error) {
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://security-tracker.debian.org/tracker/data/json"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Update-Radar/1.0")
	response, err := c.http().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("Debian tracker returned HTTP %d", response.StatusCode)
	}
	sourceTime := time.Now().UTC()
	if modified, err := http.ParseTime(response.Header.Get("Last-Modified")); err == nil {
		sourceTime = modified.UTC()
	}
	parser := c.Parser
	if parser == nil {
		parser = DebianJSONParser{}
	}
	return parser.Parse(response.Body, baseURL, sourceTime)
}

func (c *DebianClient) http() *RetryClient {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &RetryClient{}
}
