package inventory

import (
	"strings"
	"testing"
)

const validReport = `{"schema_version":"update-radar-inventory/v1","report_id":"report-1","generated_at":"2026-01-02T03:04:05Z","hostname":"web-01","os":"Debian 12","architecture":"amd64","script_version":"1.0.0","packages":[{"name":"openssl","version":"3.0.13-1","manager":"dpkg"}]}`

func TestParseValidReport(t *testing.T) {
	report, err := Parse(strings.NewReader(validReport))
	if err != nil {
		t.Fatal(err)
	}
	if report.ContentHash == "" || len(report.ContentHash) != 64 {
		t.Fatalf("unexpected content hash %q", report.ContentHash)
	}
	if report.GeneratedTime.Location().String() != "UTC" {
		t.Fatalf("timestamp was not normalized to UTC: %v", report.GeneratedTime)
	}
}

func TestParseRejectsInvalidReports(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"schema", strings.Replace(validReport, "update-radar-inventory/v1", "other/v1", 1)},
		{"timestamp", strings.Replace(validReport, "2026-01-02T03:04:05Z", "yesterday", 1)},
		{"manager", strings.Replace(validReport, "dpkg", "curl", 1)},
		{"unknown field", strings.Replace(validReport, `"report_id"`, `"token":"secret","report_id"`, 1)},
		{"control character", strings.Replace(validReport, "web-01", "web\u0001-01", 1)},
		{"multiple values", validReport + `{}`},
		{"null packages", strings.Replace(validReport, `"packages":[{"name":"openssl","version":"3.0.13-1","manager":"dpkg"}]`, `"packages":null`, 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(test.content)); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestParseRejectsOversizedFile(t *testing.T) {
	content := validReport + strings.Repeat(" ", MaxFileSize)
	if _, err := Parse(strings.NewReader(content)); err == nil {
		t.Fatal("expected size error")
	}
}

func TestMatchPackages(t *testing.T) {
	report, err := Parse(strings.NewReader(validReport))
	if err != nil {
		t.Fatal(err)
	}
	report.Packages = append(report.Packages,
		Package{Name: "postgresql-15", Version: "15.10", Manager: "dpkg"},
		Package{Name: "unknown", Version: "1", Manager: "snap"},
	)
	matches := MatchPackages(report, []Product{
		{ID: "openssl", Name: "OpenSSL", PackageNames: []string{"openssl"}},
		{ID: "postgres", Name: "PostgreSQL", DebianSourcePackage: "postgresql-15"},
	})
	if matches[0].Confidence != "high" || matches[1].Confidence != "medium" || matches[2].Confidence != "unmatched" {
		t.Fatalf("unexpected matches: %#v", matches)
	}
}
