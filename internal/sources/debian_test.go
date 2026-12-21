package sources

import (
	"errors"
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
