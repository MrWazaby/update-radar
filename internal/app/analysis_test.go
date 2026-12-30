package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

func createQuestionUpdate(t *testing.T, environment *testEnvironment) (testAuth, string) {
	t.Helper()
	auth := environment.registerAndLogin(t, "questions@example.com")
	product := core.NewRecord(mustCollection(environment.server.App, "products"))
	product.Set("name", "Question Product")
	product.Set("slug", "question-product")
	product.Set("enabled", true)
	product.Set("ecosystem", "semver")
	if err := environment.server.App.Save(product); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureSubscription(environment.server.App, auth.UserID, product.Id); err != nil {
		t.Fatal(err)
	}
	update := core.NewRecord(mustCollection(environment.server.App, "updates"))
	update.Set("product", product.Id)
	update.Set("title", "Question Product 1.1.0")
	update.Set("previous_version", "1.0.0")
	update.Set("target_version", "1.1.0")
	update.Set("kind", "security")
	update.Set("severity", "high")
	update.Set("dedupe_key", "question-update")
	update.Set("first_seen", mustDateTime(time.Now().UTC()))
	update.Set("last_seen", mustDateTime(time.Now().UTC()))
	update.Set("evidence", []any{})
	if err := environment.server.App.Save(update); err != nil {
		t.Fatal(err)
	}
	if err := ensureState(environment.server.App, auth.UserID, update.Id); err != nil {
		t.Fatal(err)
	}
	assessment := core.NewRecord(mustCollection(environment.server.App, "ai_assessments"))
	assessment.Set("update", update.Id)
	assessment.Set("model", "test-model")
	assessment.Set("prompt_version", "test-prompt")
	assessment.Set("input_hash", strings.Repeat("a", 64))
	assessment.Set("urgency", "medium")
	assessment.Set("confidence", "high")
	assessment.Set("rationale", "Review the update evidence.")
	assessment.Set("recommended_action", "Review before maintenance.")
	assessment.Set("evidence_refs", []string{})
	assessment.Set("timestamp", mustDateTime(time.Now().UTC()))
	if err := environment.server.App.Save(assessment); err != nil {
		t.Fatal(err)
	}
	return auth, update.Id
}

func TestAskQuestionWithInternetSearch(t *testing.T) {
	var requestBody map[string]any
	conversations := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer server-key" {
			t.Error("missing Mistral authorization")
		}
		if err := json.NewDecoder(request.Body).Decode(&requestBody); err != nil {
			t.Error(err)
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"outputs":[{"type":"tool.execution","name":"web_search"},{"type":"message.output","role":"assistant","content":[{"type":"text","text":"Current answer."},{"type":"tool_reference","tool":"web_search","title":"Vendor advisory","url":"https://example.com/advisory","source":"brave"}]}]}`)
	}))
	defer conversations.Close()
	environment := newTestEnvironment(t, func(config *Config) {
		config.MistralAPIKey = "server-key"
		config.MistralConversationsURL = conversations.URL
	})
	auth, updateID := createQuestionUpdate(t, environment)

	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+updateID+"/questions", auth.Token, map[string]any{
		"question": "What do current vendor advisories say?", "search_internet": true,
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("web question status %d: %s", response.Status, response.Body)
	}
	var payload struct {
		Answer         string `json:"answer"`
		InternetSearch bool   `json:"internet_search"`
		References     []struct {
			Title  string `json:"title"`
			URL    string `json:"url"`
			Source string `json:"source"`
		} `json:"references"`
	}
	decodeResponse(t, response, &payload)
	if payload.Answer != "Current answer." || !payload.InternetSearch || len(payload.References) != 1 || payload.References[0].URL != "https://example.com/advisory" {
		t.Fatalf("unexpected web answer: %s", response.Body)
	}
	if requestBody["store"] != false || requestBody["tools"] == nil || !strings.Contains(fmt.Sprint(requestBody["inputs"]), "current vendor advisories") {
		t.Fatalf("unexpected conversations request: %#v", requestBody)
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/updates/"+updateID+"/questions", auth.Token, nil)
	var history struct {
		Questions []struct {
			InternetSearch bool  `json:"internet_search"`
			References     []any `json:"references"`
		} `json:"questions"`
	}
	decodeResponse(t, response, &history)
	if len(history.Questions) != 1 || !history.Questions[0].InternetSearch || len(history.Questions[0].References) != 1 {
		t.Fatalf("web citation was not retained: %s", response.Body)
	}
}

func TestAskQuestionWithoutInternetSearchUsesChatCompletions(t *testing.T) {
	var conversationsCalls atomic.Int32
	conversations := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conversationsCalls.Add(1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer conversations.Close()
	chat := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["tools"] != nil {
			t.Error("default question unexpectedly enabled tools")
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"choices":[{"message":{"content":"Evidence-only answer."}}]}`)
	}))
	defer chat.Close()
	environment := newTestEnvironment(t, func(config *Config) {
		config.MistralAPIKey = "server-key"
		config.MistralBaseURL = chat.URL
		config.MistralConversationsURL = conversations.URL
	})
	auth, updateID := createQuestionUpdate(t, environment)

	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+updateID+"/questions", auth.Token, map[string]any{"question": "Use only the evidence."})
	if response.Status != http.StatusCreated || conversationsCalls.Load() != 0 {
		t.Fatalf("default question status %d, conversations calls %d: %s", response.Status, conversationsCalls.Load(), response.Body)
	}
	var payload struct {
		Answer         string `json:"answer"`
		InternetSearch bool   `json:"internet_search"`
		References     []any  `json:"references"`
	}
	decodeResponse(t, response, &payload)
	if payload.Answer != "Evidence-only answer." || payload.InternetSearch || len(payload.References) != 0 {
		t.Fatalf("unexpected default answer: %s", response.Body)
	}
}

func TestAskQuestionInternetSearchRequiresMistral(t *testing.T) {
	var conversationsCalls atomic.Int32
	conversations := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conversationsCalls.Add(1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer conversations.Close()
	environment := newTestEnvironment(t, func(config *Config) {
		config.MistralAPIKey = "server-key"
		config.OpenAIAPIKey = "openai-key"
		config.MistralConversationsURL = conversations.URL
	})
	auth, updateID := createQuestionUpdate(t, environment)
	response := environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "openai", "ai_model": "gpt-4o-mini", "ai_base_url": "",
	})
	if response.Status != http.StatusOK {
		t.Fatalf("preference status %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+updateID+"/questions", auth.Token, map[string]any{
		"question": "Search the web.", "search_internet": true,
	})
	if response.Status != http.StatusBadRequest || conversationsCalls.Load() != 0 {
		t.Fatalf("unsupported provider status %d, conversations calls %d: %s", response.Status, conversationsCalls.Load(), response.Body)
	}
	if count, err := environment.server.App.CountRecords("ai_questions"); err != nil || count != 0 {
		t.Fatalf("unsupported web question was stored: %d, %v", count, err)
	}
}
