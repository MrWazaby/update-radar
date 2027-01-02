package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestMistralAskWithWebSearch(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing server-side authorization")
		}
		if err := json.NewDecoder(request.Body).Decode(&requestBody); err != nil {
			t.Error(err)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"outputs":[{"type":"message.output","role":"assistant","content":[{"type":"text","text":"Current answer "},{"type":"tool_reference","tool":"web_search","title":"Vendor advisory","url":"https://example.com/advisory","source":"brave"},{"type":"tool_reference","tool":"web_search","title":"Invalid","url":"javascript:alert(1)"},{"type":"text","text":"with citation."}]}]}`)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "test-model", ConversationsURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	answer, err := client.AskWithWebSearch(context.Background(), QuestionInput{Question: "What is current?", Product: "OpenSSL", Context: "Version 3.0", Assessment: "Review"})
	if err != nil {
		t.Fatal(err)
	}
	if answer.Text != "Current answer with citation." || len(answer.References) != 1 || answer.References[0].URL != "https://example.com/advisory" {
		t.Fatalf("unexpected web answer: %#v", answer)
	}
	if requestBody["store"] != false || requestBody["tools"] == nil || !strings.Contains(fmt.Sprint(requestBody["inputs"]), "What is current?") || !strings.Contains(fmt.Sprint(requestBody["instructions"]), "web_search") {
		t.Fatalf("unexpected conversations request: %#v", requestBody)
	}
	serialized, _ := json.Marshal(requestBody)
	if contains(string(serialized), "test-key") {
		t.Fatal("credential leaked into conversations payload")
	}
}

func TestMistralAskDoesNotEnableWebSearch(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if err := json.NewDecoder(request.Body).Decode(&requestBody); err != nil {
			t.Error(err)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"choices":[{"message":{"content":"Evidence-only answer."}}]}`)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "test-model", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	answer, err := client.Ask(context.Background(), QuestionInput{Question: "Use the evidence."})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Evidence-only answer." || requestBody["tools"] != nil {
		t.Fatalf("default question changed: %q %#v", answer, requestBody)
	}
}

func TestQuestionReferenceValidation(t *testing.T) {
	if _, ok := newQuestionReference("Invalid", "javascript:alert(1)", ""); ok {
		t.Fatal("accepted a non-HTTP citation")
	}
	if _, ok := newQuestionReference("Invalid", "https://example.com/"+strings.Repeat("a", 2000), ""); ok {
		t.Fatal("accepted an oversized citation URL")
	}
	reference, ok := newQuestionReference("", "https://example.com/advisory", "brave")
	if !ok || reference.Title != "example.com" {
		t.Fatalf("expected a host fallback title: %#v", reference)
	}
}

func TestMistralWebSearchRequiresServerKey(t *testing.T) {
	client := MistralClient{AllowEmptyKey: true}
	if _, err := client.AskWithWebSearch(context.Background(), QuestionInput{Question: "Search"}); err == nil {
		t.Fatal("expected web search to reject a key-less custom provider")
	}
}

func TestMistralUnavailable(t *testing.T) {
	client := MistralClient{}
	if _, err := client.Assess(context.Background(), Input{Product: "OpenSSL"}); err == nil {
		t.Fatal("expected unavailable state")
	}
}

func TestMistralAssessErrorKeepsRootCause(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "test-model", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	_, err := client.Assess(context.Background(), Input{Product: "OpenSSL"})
	if err == nil {
		t.Fatal("expected unavailable state")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected the root cause in the logged error, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "test-key") {
		t.Fatalf("credential leaked into the error: %q", err.Error())
	}
}

func TestMistralAssessAcceptsChunkedContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"choices":[{"message":{"content":[{"type":"text","text":"{\"urgency\":\"medium\",\"confidence\":\"high\",\"rationale\":\"The release contains a security fix.\",\"recommended_action\":\"Review the advisory before maintenance.\",\"evidence_refs\":[\"CVE-2026-0001\"]}"}]}}]}`)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "mistral-large-latest", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	assessment, err := client.Assess(context.Background(), Input{Product: "OpenSSL"})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Urgency != "medium" || assessment.Confidence != "high" {
		t.Fatalf("unexpected assessment: %#v", assessment)
	}
}

func TestMistralAskAcceptsChunkedContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"choices":[{"message":{"content":[{"type":"text","text":"Current"},{"type":"text","text":" answer."}]}}]}`)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "mistral-large-latest", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	answer, err := client.Ask(context.Background(), QuestionInput{Question: "Current?", Product: "OpenSSL"})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Current answer." {
		t.Fatalf("unexpected answer: %q", answer)
	}
}

func TestMistralEnvelopeErrorDescribesResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"object":"error","message":"unexpected upstream shape"}`)
	}))
	defer server.Close()
	client := MistralClient{APIKey: "test-key", Model: "test-model", BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1}
	_, err := client.Assess(context.Background(), Input{Product: "OpenSSL"})
	if err == nil {
		t.Fatal("expected unavailable state")
	}
	if !strings.Contains(err.Error(), "no choices") || !strings.Contains(err.Error(), "response keys: message, object") {
		t.Fatalf("expected the response shape in the error, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "unexpected upstream shape") {
		t.Fatalf("sensitive payload leaked into the error: %q", err.Error())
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
