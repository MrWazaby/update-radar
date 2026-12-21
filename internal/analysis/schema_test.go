package analysis

import (
	"strings"
	"testing"
)

func TestParseAssessment(t *testing.T) {
	valid := `{"urgency":"high","confidence":"medium","rationale":"A security fix affects the installed version.","recommended_action":"Review the vendor advisory and schedule maintenance.","evidence_refs":["https://example.com/advisory","CVE-2026-0001"]}`
	assessment, err := ParseAssessment(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Urgency != "high" {
		t.Fatalf("unexpected assessment: %#v", assessment)
	}
}

func TestParseAssessmentRejectsInvalidOutput(t *testing.T) {
	tests := []string{
		`{"urgency":"emergency","confidence":"high","rationale":"x","recommended_action":"y","evidence_refs":[]}`,
		`{"urgency":"high","confidence":"certain","rationale":"x","recommended_action":"y","evidence_refs":[]}`,
		`{"urgency":"high","confidence":"high","rationale":"x","recommended_action":"y","evidence_refs":[],"status":"done"}`,
		`{"urgency":"high","confidence":"high","rationale":"x","recommended_action":"y","evidence_refs":["https://user:pass@example.com"]}`,
	}
	for _, input := range tests {
		if _, err := ParseAssessment(strings.NewReader(input)); err == nil {
			t.Fatalf("expected rejection for %s", input)
		}
	}
}

func TestInputHashIncludesModelAndPromptVersion(t *testing.T) {
	input := Input{Product: "OpenSSL", TargetVersion: "3.0.16"}
	first := input.Hash("model-a")
	if first != input.Hash("model-a") {
		t.Fatal("input hash is not deterministic")
	}
	if first == input.Hash("model-b") {
		t.Fatal("input hash does not include the model")
	}
}
