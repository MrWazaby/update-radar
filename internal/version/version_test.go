package version

import "testing"

func TestCompareSemver(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.10", -1},
		{"v2.0.0", "1.9.9", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0+one", "1.0.0+two", 0},
		{"refs/tags/v3.1.0", "3.0.9", 1},
	}
	for _, test := range tests {
		got, err := CompareSemver(test.a, test.b)
		if err != nil {
			t.Fatalf("CompareSemver(%q, %q): %v", test.a, test.b, err)
		}
		if got != test.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
		}
	}
	if _, err := CompareSemver("not-a-version", "1.0.0"); err == nil {
		t.Fatal("expected invalid semantic version to fail")
	}
}

func TestCompareDebian(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.0~rc1-1", "1.0-1", -1},
		{"1.0-1", "1.0-2", -1},
		{"1:1.0-1", "2.0-1", 1},
		{"1.0-1+b1", "1.0-1", 1},
		{"1.0-1", "1.0-1.0", -1},
		{"1.0-01", "1.0-1", 0},
		{"1.0a-1", "1.0+-1", -1},
		{"2:1.0-1", "1:9.9-9", 1},
	}
	for _, test := range tests {
		if got := CompareDebian(test.a, test.b); got != test.want {
			t.Errorf("CompareDebian(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
		}
	}
}

func TestIsAffected(t *testing.T) {
	tests := []struct {
		installed, affected, fixed string
		ecosystem                  Ecosystem
		want                       bool
	}{
		{"1.2.0", "< 1.3.0", "1.3.0", Semver, true},
		{"1.3.0", "< 1.3.0", "1.3.0", Semver, false},
		{"1.0-1", "", "0", Debian, true},
		{"1.0-2", "", "1.0-2", Debian, false},
		{"1.5.0", ">= 1.0, < 2.0", "", Semver, true},
		{"2.1.0", ">= 1.0, < 2.0", "", Semver, false},
	}
	for _, test := range tests {
		got, err := IsAffected(test.installed, test.affected, test.fixed, test.ecosystem)
		if err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Errorf("IsAffected(%q, %q, %q) = %v, want %v", test.installed, test.affected, test.fixed, got, test.want)
		}
	}
}
