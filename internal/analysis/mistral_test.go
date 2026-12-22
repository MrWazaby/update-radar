package analysis

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMistralStructuredOutputAndMinimalInput(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing server-side authorization")
		}
		if err := json.NewDecoder(request.Body).Decode(&requestBody); err != nil {
			t.Error(err)
		}
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": `{"urgency":"medium","confidence":"high","rationale":"The release contains a security fix.","recommended_action":"Review the advisory before maintenance.","evidence_refs":["CVE-2026-0001"]}`}}},
		})
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "test-model", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	assessment, err := client.Assess(context.Background(), Input{Product: "OpenSSL", CVEs: []CVEEvidence{{ID: "CVE-2026-0001", Severity: "high", SourceURL: "https://example.com/CVE-2026-0001"}}})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Urgency != "medium" {
		t.Fatalf("unexpected assessment: %#v", assessment)
	}
	format := requestBody["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("expected structured outputs, got %#v", format)
	}
	serialized, _ := json.Marshal(requestBody)
	if string(serialized) == "" || contains(string(serialized), "test-key") {
		t.Fatal("credential leaked into prompt payload")
	}
}

func TestMistralUnavailable(t *testing.T) {
	client := MistralClient{}
	if _, err := client.Assess(context.Background(), Input{Product: "OpenSSL"}); err == nil {
		t.Fatal("expected unavailable state")
	}
}

func contains(value, substring string) bool {
	return len(substring) > 0 && len(value) >= len(substring) && stringIndex(value, substring) >= 0
}

func stringIndex(value, substring string) int {
	for index := 0; index+len(substring) <= len(value); index++ {
		if value[index:index+len(substring)] == substring {
			return index
		}
	}
	return -1
}
