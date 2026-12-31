package app

import "testing"

func TestParseIgnoreTerms(t *testing.T) {
	terms := parseIgnoreTerms("rc, dev, beta")
	if len(terms) != 3 || terms[0] != "rc" || terms[1] != "dev" || terms[2] != "beta" {
		t.Fatalf("unexpected terms: %v", terms)
	}
	if terms := parseIgnoreTerms(""); len(terms) != 0 {
		t.Fatalf("empty string should produce no terms, got %v", terms)
	}
	if terms := parseIgnoreTerms("  ,  , "); len(terms) != 0 {
		t.Fatalf("blank entries should be skipped, got %v", terms)
	}
	if terms := parseIgnoreTerms("DEV"); len(terms) != 1 || terms[0] != "dev" {
		t.Fatalf("terms should be lowercased, got %v", terms)
	}
}

func TestMatchesIgnoreTerms(t *testing.T) {
	cases := []struct {
		name          string
		targetVersion string
		title         string
		terms         []string
		want          bool
	}{
		{name: "no terms matches nothing", targetVersion: "v4.0.1", title: "immich v4.0.1 release", terms: nil, want: false},
		{name: "dev does not match stable version", targetVersion: "v4.0.1", title: "immich v4.0.1 release", terms: []string{"dev"}, want: false},
		{name: "dev matches dev suffix", targetVersion: "v4.0.1-dev", title: "immich v4.0.1-dev release", terms: []string{"dev"}, want: true},
		{name: "rc matches rc suffix", targetVersion: "v4.0.1-rc1", title: "immich v4.0.1-rc1 release", terms: []string{"rc"}, want: true},
		{name: "rc does not match stable", targetVersion: "v4.0.1", title: "immich v4.0.1 release", terms: []string{"rc"}, want: false},
		{name: "beta matches beta", targetVersion: "v4.0.1-beta.2", title: "immich v4.0.1-beta.2 release", terms: []string{"beta"}, want: true},
		{name: "multiple terms any match", targetVersion: "v4.0.1-rc1", title: "immich v4.0.1-rc1 release", terms: []string{"dev", "rc"}, want: true},
		{name: "multiple terms no match", targetVersion: "v4.0.1", title: "immich v4.0.1 release", terms: []string{"dev", "rc", "beta"}, want: false},
		{name: "case insensitive", targetVersion: "V4.0.1-DEV", title: "Immich V4.0.1-DEV release", terms: []string{"dev"}, want: true},
		{name: "term in title only", targetVersion: "v4.0.1", title: "immich v4.0.1 development release", terms: []string{"development"}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesIgnoreTerms(tc.targetVersion, tc.title, tc.terms); got != tc.want {
				t.Fatalf("matchesIgnoreTerms(%q, %q, %v) = %v, want %v", tc.targetVersion, tc.title, tc.terms, got, tc.want)
			}
		})
	}
}
