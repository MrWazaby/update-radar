package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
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

type debianSpaceReader struct{}

func (debianSpaceReader) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = ' '
	}
	return len(buffer), nil
}

func TestDebianParserAcceptsExportLargerThanFormerLimit(t *testing.T) {
	reader := io.MultiReader(io.LimitReader(debianSpaceReader{}, 100<<20), strings.NewReader(debianFixture))
	findings, err := (DebianJSONParser{}).Parse(reader, "https://example.com/tracker.json", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 3 {
		t.Fatalf("expected 3 release findings, got %d", len(findings))
	}
}

func TestDebianParserReportsInvalidJSON(t *testing.T) {
	_, err := (DebianJSONParser{}).Parse(strings.NewReader(`{"openssl":`), "https://example.com", time.Now())
	if err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatalf("expected a useful JSON decoding error, got %v", err)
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
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/api/search/openssl/":
			fmt.Fprint(writer, `{"query":"openssl","results":{"exact":{"name":"openssl"},"other":[{"name":"libssl-dev"}]}}`)
		case "/api/src/openssl/":
			fmt.Fprint(writer, `{"package":"openssl","versions":[{"version":"3.0.16-1","suites":["bookworm","sid"]},{"version":"3.0.17-1","suites":["sid"]},{"version":"3.0.15-1","suites":["bookworm"]}]}`)
		case "/api/src/libssl-dev/":
			fmt.Fprint(writer, `{"package":"libssl-dev","versions":[{"version":"3.0.17-1","suites":["sid"]}]}`)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL + "/api/src/", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "openssl", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d: %#v", len(candidates), candidates)
	}
	if candidates[0].Name != "openssl" || candidates[0].URL == "" {
		t.Fatalf("unexpected candidate: %#v", candidates[0])
	}
	if len(candidates[0].Versions) != 3 {
		t.Fatalf("expected 3 versions, got %d: %#v", len(candidates[0].Versions), candidates[0].Versions)
	}
	if candidates[0].Versions[0].Version != "3.0.17-1" {
		t.Fatalf("expected versions sorted descending, got %#v", candidates[0].Versions)
	}
	if candidates[1].Name != "libssl-dev" {
		t.Fatalf("expected second candidate libssl-dev, got %#v", candidates[1])
	}
}

func TestDebianSearchPackagesRanksRelevantNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/api/search/nginx/" {
			fmt.Fprint(writer, `{"query":"nginx","results":{"exact":{"name":"nginx"},"other":[{"name":"libnginx-mod-http-auth-pam"},{"name":"golang-github-nginxinc-nginx-plus-go-client"},{"name":"nginx-full"},{"name":"libnginx-mod-http-brotli"},{"name":"nginx-core"}]}}`)
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(request.URL.Path, "/api/src/"), "/")
		fmt.Fprintf(writer, `{"package":%q,"versions":[{"version":"1.26.3-1","suites":["trixie"]}]}`, name)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL + "/api/src/", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "nginx", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 3 || candidates[0].Name != "nginx" || candidates[1].Name != "nginx-core" || candidates[2].Name != "nginx-full" {
		t.Fatalf("expected exact and prefix matches first, got %#v", candidates)
	}
}

func TestDebianSearchPackagesNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/api/search/missing-package/" {
			fmt.Fprint(writer, `{"query":"missing-package","results":{"exact":null,"other":[]}}`)
			return
		}
		fmt.Fprint(writer, `{"error":404}`)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL + "/api/src/", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "missing-package", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("expected no candidates for an unknown package, got %#v", candidates)
	}
}

func TestDebianSearchPackagesErrorBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/api/search/nginx/" {
			fmt.Fprint(writer, `{"query":"nginx","results":{"exact":{"name":"nginx"},"other":[]}}`)
			return
		}
		fmt.Fprint(writer, `{"error":404}`)
	}))
	defer server.Close()
	client := DebianClient{SearchBaseURL: server.URL + "/api/src/", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	candidates, err := client.SearchPackages(context.Background(), "nginx", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("expected no candidates when package fetch returns error body, got %#v", candidates)
	}
}
