package app

import "testing"

func TestBaselineAllowsUpdate(t *testing.T) {
	cases := []struct {
		name          string
		baseline      string
		kind          string
		targetVersion string
		ecosystem     string
		want          bool
	}{
		{name: "empty baseline allows release", baseline: "", kind: "release", targetVersion: "1.0.0", ecosystem: "semver", want: true},
		{name: "empty baseline allows security", baseline: "", kind: "security", targetVersion: "1.0.0", ecosystem: "semver", want: true},
		{name: "release above baseline allowed", baseline: "1.0.0", kind: "release", targetVersion: "1.1.0", ecosystem: "semver", want: true},
		{name: "release at baseline hidden", baseline: "1.1.0", kind: "release", targetVersion: "1.1.0", ecosystem: "semver", want: false},
		{name: "release below baseline hidden", baseline: "1.2.0", kind: "release", targetVersion: "1.1.0", ecosystem: "semver", want: false},
		{name: "security fix above baseline allowed", baseline: "1.26.3-3", kind: "security", targetVersion: "1.26.3-3+deb13u1", ecosystem: "debian", want: true},
		{name: "security fix at baseline hidden", baseline: "1.26.3-3", kind: "security", targetVersion: "1.26.3-3", ecosystem: "debian", want: false},
		{name: "security fix below baseline hidden", baseline: "1.26.3-3", kind: "security", targetVersion: "1.22.1-9+deb12u1", ecosystem: "debian", want: false},
		{name: "security fix from older release hidden", baseline: "1.26.3-3", kind: "security", targetVersion: "1.14.2-1+deb10u3", ecosystem: "debian", want: false},
		{name: "security without fix version hidden when baseline set", baseline: "1.26.3-3", kind: "security", targetVersion: "", ecosystem: "debian", want: false},
		{name: "security without fix version shown when no baseline", baseline: "", kind: "security", targetVersion: "", ecosystem: "debian", want: true},
		{name: "release without version shown when baseline set", baseline: "1.26.3-3", kind: "release", targetVersion: "", ecosystem: "debian", want: true},
		{name: "review kind not filtered", baseline: "1.2.0", kind: "review", targetVersion: "1.0.0", ecosystem: "semver", want: true},
		{name: "unknown kind not filtered", baseline: "1.2.0", kind: "other", targetVersion: "1.0.0", ecosystem: "semver", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := baselineAllowsUpdate(tc.baseline, tc.kind, tc.targetVersion, tc.ecosystem); got != tc.want {
				t.Fatalf("baselineAllowsUpdate(%q, %q, %q, %q) = %v, want %v", tc.baseline, tc.kind, tc.targetVersion, tc.ecosystem, got, tc.want)
			}
		})
	}
}
