package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNVDParsesCVSSV4(t *testing.T) {
	vulnerability, err := parseNVDVulnerability([]byte(`{"id":"CVE-2026-23838","published":"2026-01-19T19:16:03.937","lastModified":"2026-01-20T21:41:20.975","descriptions":[{"lang":"en","value":"Example vulnerability"}],"metrics":{"cvssMetricV40":[{"cvssData":{"version":"4.0","vectorString":"CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:N/VA:N/SC:N/SI:N/SA:N","baseScore":8.7,"baseSeverity":"HIGH"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if vulnerability.CVSSVersion != "4.0" || vulnerability.CVSSScore != 8.7 || vulnerability.Severity != "high" {
		t.Fatalf("unexpected CVSS v4 vulnerability: %#v", vulnerability)
	}
}

func TestNVDPaginationAndCVSS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("apiKey") != "server-key" {
			t.Error("NVD key missing")
		}
		writer.Header().Set("Content-Type", "application/json")
		start := request.URL.Query().Get("startIndex")
		id := "CVE-2026-0001"
		if start == "1" {
			id = "CVE-2026-0002"
		}
		fmt.Fprintf(writer, `{"totalResults":2,"vulnerabilities":[{"cve":{"id":%q,"published":"2026-01-01T00:00:00.123","lastModified":"2026-01-02T00:00:00.456","descriptions":[{"lang":"en","value":"Example vulnerability"}],"metrics":{"cvssMetricV31":[{"cvssData":{"version":"3.1","vectorString":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H","baseScore":9.8,"baseSeverity":"CRITICAL"}}]},"references":[{"url":"https://example.com/advisory"}],"configurations":[{"nodes":[{"criteria":{"cpe23Uri":"cpe:2.3:a:openssl:openssl:*:*:*:*:*:*:*:*"}}]}]}}]}`, id)
	}))
	defer server.Close()
	client := NVDClient{BaseURL: server.URL, APIKey: "server-key", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	vulnerabilities, err := client.FetchCVEs(context.Background(), "openssl")
	if err != nil {
		t.Fatal(err)
	}
	if len(vulnerabilities) != 2 || vulnerabilities[0].CVSSScore != 9.8 || vulnerabilities[0].Severity != "critical" {
		t.Fatalf("unexpected vulnerabilities: %#v", vulnerabilities)
	}
	confidence, matched := MatchVulnerability(ProductMatchData{Name: "OpenSSL", Vendor: "OpenSSL"}, vulnerabilities[0], false)
	if !matched || confidence != "high" {
		t.Fatalf("expected high-confidence CPE match, got %q %v", confidence, matched)
	}
	confidence, matched = MatchVulnerability(ProductMatchData{Name: "Other"}, vulnerabilities[0], true)
	if !matched || confidence != "low" {
		t.Fatalf("expected low-confidence keyword match, got %q %v", confidence, matched)
	}
}
