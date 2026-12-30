package updates

import "testing"

func TestValidateTransition(t *testing.T) {
	for _, status := range []string{"to_check", "in_progress", "done", "wont_do"} {
		if !ValidStatus(status) {
			t.Errorf("status %q should be valid", status)
		}
	}
	if _, err := ValidateTransition("done", "to_check", "Reopened after review"); err != nil {
		t.Fatalf("reversible transition failed: %v", err)
	}
	if _, err := ValidateTransition("to_check", "wont_do", ""); err == nil {
		t.Fatal("Won't do must require a note")
	}
	if _, err := ValidateTransition("to_check", "automatic", "note"); err == nil {
		t.Fatal("invalid status was accepted")
	}
}

func TestDedupeKeyUsesStableIdentifiersAndMergesHighConfidenceSecurity(t *testing.T) {
	first, err := DedupeKey("product", "security", "3.0.16-1", "debian", "CVE-2026-0001", "high")
	if err != nil {
		t.Fatal(err)
	}
	second, err := DedupeKey("product", "security", "3.0.16-1", "other", "CVE-2026-0001", "high")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("high-confidence evidence did not merge: %q != %q", first, second)
	}
	low, _ := DedupeKey("product", "security", "3.0.16-1", "other", "CVE-2026-0001", "low")
	if low == first {
		t.Fatal("uncertain match was silently merged")
	}
	releaseFirst, _ := DedupeKey("product", "release", "1.0.0", "github", "123", "high")
	releaseSecond, _ := DedupeKey("product", "release", "renamed-title", "github", "123", "high")
	if releaseFirst != releaseSecond {
		t.Fatal("release dedupe depends on a title instead of a stable source ID")
	}
}

func TestMergeSeverityAndApplicability(t *testing.T) {
	if got := MergeSeverity("medium", "critical"); got != "critical" {
		t.Fatalf("unexpected severity %q", got)
	}
	if got := MergeSeverity("critical", "low"); got != "critical" {
		t.Fatalf("severity was lowered: %q", got)
	}
	affected, err := Applicable("3.0.13-1", "", "3.0.16-1", "debian")
	if err != nil || !affected {
		t.Fatalf("expected affected host, got %v, %v", affected, err)
	}
	affected, err = Applicable("3.0.16-1", "", "3.0.16-1", "debian")
	if err != nil || affected {
		t.Fatalf("fixed host remained affected: %v, %v", affected, err)
	}
}
