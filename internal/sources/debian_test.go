package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const debianFixture = `{
  "openssl": {
    "CVE-2026-0001": {
      "description": "Example issue",
      "releases": {
        "bookworm": {
          "status": "resolved",
          "urgency": "high",
          "fixed_version": "3.0.16-1",
          "repositories": {"bookworm": "3.0.13-1", "bookworm-security": "3.0.16-1"}
        },
        "sid": {
          "status": "open",
          "fixed_version": "0",
          "repositories": {"sid": "3.0.17-1"}
        }
      }
    },
    "DSA-1234-1": {
      "releases": {
        "bookworm": {"status": "resolved", "fixed_version": "3.0.16-1"}
      }
    }
  }
}`

func TestDebianParser(t *testing.T) {
	sourceTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	findings, err := (DebianJSONParser{}).Parse(strings.NewReader(debianFixture), "https://example.com/tracker.json", sourceTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 3 {
		t.Fatalf("expected 3 release findings, got %d", len(findings))
	}
	for _, finding := range findings {
		if finding.SourceTime != sourceTime || finding.TrackerURL == "" {
			t.Fatalf("source metadata missing: %#v", finding)
		}
		if finding.CVEID == "CVE-2026-0001" && finding.Release == "sid" {
			if finding.FixedVersion != "0" || finding.Repositories["sid"] == finding.FixedVersion {
				t.Fatalf("fixed_version zero semantics or repository version confused: %#v", finding)
			}
		}
	}
}

func TestDebianParserDetectsSchemaDrift(t *testing.T) {
	drift := strings.Replace(debianFixture, `"fixed_version": "3.0.16-1"`, `"fixed_version": 30016`, 1)
	_, err := (DebianJSONParser{}).Parse(strings.NewReader(drift), "https://example.com", time.Now())
	var driftError *SchemaDriftError
	if !errors.As(err, &driftError) {
		t.Fatalf("expected schema drift error, got %v", err)
	}
}

func TestDebianSearchPackages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/src/openssl/" {
			t.Errorf("unexpected path %s", request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"package":"openssl","versions":[{"version":"3.0.16-1","suites":["bookworm","sid"]},{"version":"3.0.17-1","suites":["sid"]},{"version":"3.0.15-1","suites":["bookworm"]}]}`)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL + "/api/src/", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "openssl", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d: %#v", len(candidates), candidates)
	}
	if candidates[0].Name != "openssl" || candidates[0].Version != "3.0.17-1" || candidates[0].URL == "" {
		t.Fatalf("unexpected candidate: %#v", candidates[0])
	}
	if len(candidates[0].Suites) != 1 || candidates[0].Suites[0] != "sid" {
		t.Fatalf("expected suites of the latest version, got %#v", candidates[0].Suites)
	}
}

func TestDebianSearchPackagesNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL, HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "missing-package", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("expected no candidates for an unknown package, got %#v", candidates)
	}
}
