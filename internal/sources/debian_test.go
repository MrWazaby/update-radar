package sources

import (
	"context"
	"encoding/json"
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
		if request.URL.Query().Get("q") == "" {
			t.Error("missing query")
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"versions":[{"package":"openssl","version":"3.0.16-1","suites":["bookworm","sid"]},{"package":"openssl","version":"3.0.17-1","suites":["sid"]},{"package":"libssl3","version":"3.0.16-1","suites":["bookworm"]}]}`)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL, HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "openssl", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 {
		t.Fatalf("expected 2 deduped candidates, got %d: %#v", len(candidates), candidates)
	}
	if candidates[0].Name != "openssl" || candidates[0].Version != "3.0.16-1" || candidates[0].URL == "" {
		t.Fatalf("unexpected first candidate: %#v", candidates[0])
	}
	if candidates[1].Name != "libssl3" {
		t.Fatalf("unexpected second candidate: %#v", candidates[1])
	}
}

func TestParseDebianSearchResultsAlternateShapes(t *testing.T) {
	packagesShape := json.RawMessage(`{"packages":[{"name":"curl","version":"8.0.1"}]}`)
	if got := parseDebianSearchResults(packagesShape); len(got) != 1 || got[0].Name != "curl" {
		t.Fatalf("packages shape not parsed: %#v", got)
	}
	arrayShape := json.RawMessage(`[{"package":"wget","version":"1.21"}]`)
	if got := parseDebianSearchResults(arrayShape); len(got) != 1 || got[0].Name != "wget" {
		t.Fatalf("array shape not parsed: %#v", got)
	}
	if got := parseDebianSearchResults(json.RawMessage(`{"unexpected":true}`)); len(got) != 0 {
		t.Fatalf("expected no candidates for unknown shape, got %#v", got)
	}
}
