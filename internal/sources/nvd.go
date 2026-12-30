package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Vulnerability struct {
	CVEID          string
	Summary        string
	PublishedAt    time.Time
	ModifiedAt     time.Time
	CVSSVersion    string
	CVSSVector     string
	CVSSScore      float64
	Severity       string
	References     []string
	Configurations json.RawMessage
	Source         string
	SourceURL      string
	Raw            json.RawMessage
}

type NVDClient struct {
	BaseURL   string
	APIKey    string
	HTTP      *RetryClient
	PageDelay time.Duration
}

func (c *NVDClient) FetchCVEs(ctx context.Context, keyword string) ([]Vulnerability, error) {
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://services.nvd.nist.gov/rest/json/cves/2.0"
	}
	var vulnerabilities []Vulnerability
	for start := 0; start < 40000; {
		if start > 0 && c.PageDelay > 0 {
			timer := time.NewTimer(c.PageDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		endpoint, err := url.Parse(baseURL)
		if err != nil {
			return nil, err
		}
		query := endpoint.Query()
		query.Set("resultsPerPage", "2000")
		query.Set("startIndex", strconv.Itoa(start))
		if strings.TrimSpace(keyword) != "" {
			query.Set("keywordSearch", keyword)
		}
		endpoint.RawQuery = query.Encode()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", "Update-Radar/1.0")
		if c.APIKey != "" {
			request.Header.Set("apiKey", c.APIKey)
		}
		response, err := c.http().Do(request)
		if err != nil {
			return nil, err
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			response.Body.Close()
			return nil, fmt.Errorf("NVD returned HTTP %d", response.StatusCode)
		}
		var page nvdPage
		decoder := json.NewDecoder(io.LimitReader(response.Body, 50<<20))
		decodeErr := decoder.Decode(&page)
		response.Body.Close()
		if decodeErr != nil {
			return nil, errors.New("NVD returned an invalid CVE page")
		}
		for _, item := range page.Vulnerabilities {
			vulnerability, err := parseNVDVulnerability(item.CVE)
			if err != nil {
				return nil, err
			}
			vulnerabilities = append(vulnerabilities, *vulnerability)
		}
		if len(page.Vulnerabilities) == 0 || start+len(page.Vulnerabilities) >= page.TotalResults {
			break
		}
		start += len(page.Vulnerabilities)
	}
	return vulnerabilities, nil
}

func (c *NVDClient) http() *RetryClient {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &RetryClient{}
}

type nvdPage struct {
	TotalResults    int `json:"totalResults"`
	Vulnerabilities []struct {
		CVE json.RawMessage `json:"cve"`
	} `json:"vulnerabilities"`
}

func parseNVDTimestamp(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, errors.New("invalid NVD timestamp")
}

func parseNVDVulnerability(raw json.RawMessage) (*Vulnerability, error) {
	var item struct {
		ID           string `json:"id"`
		Published    string `json:"published"`
		LastModified string `json:"lastModified"`
		Descriptions []struct {
			Language string `json:"lang"`
			Value    string `json:"value"`
		} `json:"descriptions"`
		Metrics    map[string][]json.RawMessage `json:"metrics"`
		References []struct {
			URL string `json:"url"`
		} `json:"references"`
		Configurations json.RawMessage `json:"configurations"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, errors.New("NVD CVE schema is invalid")
	}
	if !strings.HasPrefix(item.ID, "CVE-") {
		return nil, errors.New("NVD CVE is missing a stable CVE ID")
	}
	published, err := parseNVDTimestamp(item.Published)
	if err != nil {
		return nil, errors.New("NVD CVE has an invalid publication timestamp")
	}
	modified, err := parseNVDTimestamp(item.LastModified)
	if err != nil {
		modified = published
	}
	vulnerability := &Vulnerability{
		CVEID:          item.ID,
		PublishedAt:    published.UTC(),
		ModifiedAt:     modified.UTC(),
		Severity:       "unknown",
		Configurations: item.Configurations,
		Source:         "nvd",
		SourceURL:      "https://nvd.nist.gov/vuln/detail/" + item.ID,
		Raw:            raw,
	}
	for _, description := range item.Descriptions {
		if description.Language == "en" {
			vulnerability.Summary = description.Value
			break
		}
	}
	for _, reference := range item.References {
		parsed, err := url.Parse(reference.URL)
		if err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.User == nil {
			vulnerability.References = append(vulnerability.References, reference.URL)
		}
		if len(vulnerability.References) >= 100 {
			break
		}
	}
	for _, key := range []string{"cvssMetricV31", "cvssMetricV30", "cvssMetricV2", "cvssMetricV40"} {
		for _, rawMetric := range item.Metrics[key] {
			var metric struct {
				CVSSData struct {
					Version      string  `json:"version"`
					VectorString string  `json:"vectorString"`
					BaseScore    float64 `json:"baseScore"`
					BaseSeverity string  `json:"baseSeverity"`
				} `json:"cvssData"`
				BaseSeverity string `json:"baseSeverity"`
			}
			if json.Unmarshal(rawMetric, &metric) != nil {
				continue
			}
			vulnerability.CVSSVersion = metric.CVSSData.Version
			vulnerability.CVSSVector = metric.CVSSData.VectorString
			vulnerability.CVSSScore = metric.CVSSData.BaseScore
			vulnerability.Severity = strings.ToLower(metric.CVSSData.BaseSeverity)
			if vulnerability.Severity == "" {
				vulnerability.Severity = strings.ToLower(metric.BaseSeverity)
			}
			if vulnerability.Severity == "" {
				vulnerability.Severity = SeverityFromCVSS(metric.CVSSData.BaseScore)
			}
			return vulnerability, nil
		}
	}
	return vulnerability, nil
}

func SeverityFromCVSS(score float64) string {
	switch {
	case score >= 9:
		return "critical"
	case score >= 7:
		return "high"
	case score >= 4:
		return "medium"
	case score > 0:
		return "low"
	default:
		return "unknown"
	}
}
