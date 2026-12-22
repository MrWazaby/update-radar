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
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Suites  []string `json:"suites"`
	URL     string   `json:"url"`
}

type debianSourcePackage struct {
	Package  string `json:"package"`
	Versions []struct {
		Version string   `json:"version"`
		Suites  []string `json:"suites"`
	} `json:"versions"`
}

func (c *DebianClient) SearchPackages(ctx context.Context, query string, _ int) ([]DebianPackageCandidate, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("a search query is required")
	}
	baseURL := c.SearchBaseURL
	if baseURL == "" {
		baseURL = "https://sources.debian.org/api/src/"
	}
	endpoint, err := url.Parse(strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(query) + "/")
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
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
	if response.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return []DebianPackageCandidate{}, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("Debian sources returned HTTP %d", response.StatusCode)
	}
	var pkg debianSourcePackage
	if err := json.NewDecoder(io.LimitReader(response.Body, 10<<20)).Decode(&pkg); err != nil {
		return nil, errors.New("Debian sources returned an invalid package response")
	}
	name := strings.TrimSpace(pkg.Package)
	if name == "" {
		return []DebianPackageCandidate{}, nil
	}
	candidate := DebianPackageCandidate{
		Name: name,
		URL:  "https://sources.debian.org/src/" + url.PathEscape(name) + "/",
	}
	for _, entry := range pkg.Versions {
		entryVersion := strings.TrimSpace(entry.Version)
		if entryVersion == "" {
			continue
		}
		if candidate.Version == "" || version.CompareDebian(entryVersion, candidate.Version) > 0 {
			candidate.Version = entryVersion
			candidate.Suites = entry.Suites
		}
	}
	return []DebianPackageCandidate{candidate}, nil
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
