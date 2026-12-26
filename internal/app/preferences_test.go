package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
)

func TestPreferencesDefaultAndSave(t *testing.T) {
	environment := newTestEnvironment(t, func(config *Config) {
		config.MistralAPIKey = "test-mistral-key"
	})
	auth := environment.registerAndLogin(t, "prefs@example.com")

	response := environment.request(t, http.MethodGet, "/api/v1/preferences", auth.Token, "", nil)
	if response.Status != http.StatusOK {
		t.Fatalf("get preferences status %d: %s", response.Status, response.Body)
	}
	var payload struct {
		AIProvider         string `json:"ai_provider"`
		AIAPIKeyConfigured bool   `json:"ai_api_key_configured"`
		ServerDefaultModel string `json:"server_default_model"`
		Providers          []struct {
			ID         string `json:"id"`
			Configured bool   `json:"configured"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.AIProvider != "" {
		t.Fatalf("expected empty default provider, got %q", payload.AIProvider)
	}
	if payload.ServerDefaultModel != "test-model" {
		t.Fatalf("expected server default model test-model, got %q", payload.ServerDefaultModel)
	}
	configured := map[string]bool{}
	for _, provider := range payload.Providers {
		configured[provider.ID] = provider.Configured
	}
	if !configured["mistral"] {
		t.Fatal("expected mistral provider to be configured")
	}
	if configured["openai"] {
		t.Fatal("expected openai provider to be unconfigured without OPENAI_API_KEY")
	}
	if !configured["custom"] {
		t.Fatal("expected custom provider to always be available")
	}

	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "mistral",
		"ai_model":    "mistral-large-latest",
	})
	if response.Status != http.StatusOK {
		t.Fatalf("save preferences status %d: %s", response.Status, response.Body)
	}

	response = environment.request(t, http.MethodGet, "/api/v1/preferences", auth.Token, "", nil)
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.AIProvider != "mistral" {
		t.Fatalf("expected saved provider mistral, got %q", payload.AIProvider)
	}
}

func TestPreferencesRejectsUnconfiguredProvider(t *testing.T) {
	environment := newTestEnvironment(t, func(config *Config) {
		config.MistralAPIKey = "test-mistral-key"
	})
	auth := environment.registerAndLogin(t, "prefs-openai@example.com")

	response := environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "openai",
		"ai_model":    "gpt-4o-mini",
	})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for unconfigured openai provider, got %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "anthropic",
	})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown provider, got %d: %s", response.Status, response.Body)
	}
}

func TestPreferencesCustomProviderKeyIsEncrypted(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	auth := environment.registerAndLogin(t, "prefs-custom@example.com")

	response := environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "custom",
		"ai_model":    "llama3",
		"ai_base_url": "http://localhost:11434/v1/chat/completions",
		"ai_api_key":  "super-secret-key",
	})
	if response.Status != http.StatusOK {
		t.Fatalf("save custom preferences status %d: %s", response.Status, response.Body)
	}
	if strings.Contains(string(response.Body), "super-secret-key") {
		t.Fatal("response leaked the custom API key")
	}

	record, err := environment.server.App.FindFirstRecordByFilter("user_preferences", "user = {:user}", dbx.Params{"user": auth.UserID})
	if err != nil {
		t.Fatal(err)
	}
	if !record.GetBool("ai_api_key_configured") {
		t.Fatal("expected ai_api_key_configured to be true")
	}
	ciphertext := record.GetString("ai_api_key_ciphertext")
	if ciphertext == "" || ciphertext == "super-secret-key" {
		t.Fatal("expected encrypted API key ciphertext")
	}
	decrypted, err := environment.server.Box.Decrypt(ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if decrypted != "super-secret-key" {
		t.Fatalf("expected decrypted key to round-trip, got %q", decrypted)
	}

	client, err := environment.server.aiClientFor(auth.UserID, "custom", "llama3", "http://localhost:11434/v1/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	if client.APIKey != "super-secret-key" {
		t.Fatal("expected aiClientFor to decrypt the per-user key")
	}
	if !client.AllowEmptyKey {
		t.Fatal("expected custom provider to allow empty keys")
	}
}

func TestPreferencesCustomProviderRequiresBaseURL(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	auth := environment.registerAndLogin(t, "prefs-custom-url@example.com")

	response := environment.jsonRequest(t, http.MethodPut, "/api/v1/preferences", auth.Token, map[string]any{
		"ai_provider": "custom",
	})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for custom provider without base URL, got %d: %s", response.Status, response.Body)
	}
}

func TestAIClientForOpenAIUsesServerKey(t *testing.T) {
	environment := newTestEnvironment(t, func(config *Config) {
		config.OpenAIAPIKey = "test-openai-key"
	})
	auth := environment.registerAndLogin(t, "prefs-openai-key@example.com")

	client, err := environment.server.aiClientFor(auth.UserID, "openai", "gpt-4o-mini", "")
	if err != nil {
		t.Fatal(err)
	}
	if client.APIKey != "test-openai-key" {
		t.Fatalf("expected OpenAI server key, got %q", client.APIKey)
	}
	if client.BaseURL != "https://api.openai.com/v1/chat/completions" {
		t.Fatalf("expected default OpenAI endpoint, got %q", client.BaseURL)
	}

	environment.server.Config.OpenAIAPIKey = ""
	if _, err := environment.server.aiClientFor(auth.UserID, "openai", "gpt-4o-mini", ""); err == nil {
		t.Fatal("expected error when OpenAI is not configured")
	}
}
