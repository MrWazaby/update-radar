package app

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type aiProviderInfo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	DefaultModel string   `json:"default_model"`
	Models       []string `json:"models"`
	Configured   bool     `json:"configured"`
}

var knownAIProviders = []aiProviderInfo{
	{ID: "mistral", Name: "Mistral", DefaultModel: "mistral-small-latest", Models: []string{"mistral-small-latest", "mistral-medium-latest", "mistral-large-latest", "open-mistral-7b", "open-mixtral-8x7b", "open-mixtral-8x22b"}},
	{ID: "openai", Name: "OpenAI", DefaultModel: "gpt-4o-mini", Models: []string{"gpt-4o-mini", "gpt-4o", "gpt-4-turbo", "gpt-3.5-turbo"}},
	{ID: "custom", Name: "Custom OpenAI-compatible", DefaultModel: "", Models: []string{}},
}

func knownAIProvider(id string) *aiProviderInfo {
	for i := range knownAIProviders {
		if knownAIProviders[i].ID == id {
			return &knownAIProviders[i]
		}
	}
	return nil
}

func (s *Server) handleGetPreferences(e *core.RequestEvent) error {
	prefs, err := s.getUserPreferences(e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	providers := make([]aiProviderInfo, len(knownAIProviders))
	copy(providers, knownAIProviders)
	for i := range providers {
		switch providers[i].ID {
		case "mistral":
			providers[i].Configured = s.Config.MistralAPIKey != ""
			if s.Config.MistralModel != "" {
				providers[i].DefaultModel = s.Config.MistralModel
			}
		case "openai":
			providers[i].Configured = s.Config.OpenAIAPIKey != ""
		case "custom":
			providers[i].Configured = true
		}
	}
	return e.JSON(http.StatusOK, map[string]any{
		"ai_provider":                prefs.GetString("ai_provider"),
		"ai_model":                   prefs.GetString("ai_model"),
		"ai_base_url":                prefs.GetString("ai_base_url"),
		"ai_api_key_configured":      prefs.GetBool("ai_api_key_configured"),
		"providers":                  providers,
		"server_default_model":       s.Config.MistralModel,
		"server_provider_configured": s.Config.MistralAPIKey != "",
	})
}

func (s *Server) handleSetPreferences(e *core.RequestEvent) error {
	var body struct {
		AIProvider   string `json:"ai_provider"`
		AIModel      string `json:"ai_model"`
		AIBaseURL    string `json:"ai_base_url"`
		AIAPIKey     string `json:"ai_api_key"`
		RemoveAPIKey bool   `json:"remove_ai_api_key"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid preferences.", nil)
	}
	body.AIProvider = strings.TrimSpace(body.AIProvider)
	body.AIModel = strings.TrimSpace(body.AIModel)
	body.AIBaseURL = strings.TrimSpace(body.AIBaseURL)
	if body.AIProvider != "" && knownAIProvider(body.AIProvider) == nil {
		return e.BadRequestError("Unknown AI provider.", nil)
	}
	if body.AIProvider == "openai" && s.Config.OpenAIAPIKey == "" {
		return e.BadRequestError("OpenAI is not configured on this server. Ask the administrator to set OPENAI_API_KEY.", nil)
	}
	if body.AIProvider == "mistral" && s.Config.MistralAPIKey == "" {
		return e.BadRequestError("Mistral is not configured on this server. Ask the administrator to set MISTRAL_API_KEY.", nil)
	}
	if body.AIProvider == "custom" && body.AIBaseURL == "" {
		prefs, err := s.getUserPreferences(e.Auth.Id)
		if err != nil {
			return s.internalError(e, err)
		}
		if strings.TrimSpace(prefs.GetString("ai_base_url")) == "" {
			return e.BadRequestError("A base URL is required for a custom OpenAI-compatible provider.", nil)
		}
	}
	if len(body.AIModel) > 120 {
		return e.BadRequestError("AI model name must not exceed 120 characters.", nil)
	}
	if len(body.AIBaseURL) > 2000 {
		return e.BadRequestError("AI base URL must not exceed 2000 characters.", nil)
	}
	if body.AIBaseURL != "" && !strings.HasPrefix(body.AIBaseURL, "https://") && !strings.HasPrefix(body.AIBaseURL, "http://") {
		return e.BadRequestError("AI base URL must be a valid HTTP(S) URL.", nil)
	}
	if len(body.AIAPIKey) > 4000 {
		return e.BadRequestError("AI API key is too long.", nil)
	}
	prefs, err := s.getUserPreferences(e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	if body.AIAPIKey != "" || body.RemoveAPIKey {
		ciphertext, err := s.Box.Encrypt(body.AIAPIKey)
		if err != nil {
			return s.internalError(e, err)
		}
		prefs.Set("ai_api_key_ciphertext", ciphertext)
		prefs.Set("ai_api_key_configured", body.AIAPIKey != "")
	}
	prefs.Set("ai_provider", body.AIProvider)
	prefs.Set("ai_model", body.AIModel)
	prefs.Set("ai_base_url", body.AIBaseURL)
	if err := s.App.Save(prefs); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{
		"ai_provider":           prefs.GetString("ai_provider"),
		"ai_model":              prefs.GetString("ai_model"),
		"ai_base_url":           prefs.GetString("ai_base_url"),
		"ai_api_key_configured": prefs.GetBool("ai_api_key_configured"),
	})
}

func (s *Server) getUserPreferences(userID string) (*core.Record, error) {
	record, err := s.App.FindFirstRecordByFilter("user_preferences", "user = {:user}", dbx.Params{"user": userID})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(s.App, "user_preferences"))
		record.Set("user", userID)
		return record, nil
	}
	return record, err
}

func (s *Server) getUserAIConfig(userID string) (provider, model, baseURL string) {
	provider = "mistral"
	model = s.Config.MistralModel
	baseURL = s.Config.MistralBaseURL
	prefs, err := s.getUserPreferences(userID)
	if err != nil {
		return provider, model, baseURL
	}
	if p := strings.TrimSpace(prefs.GetString("ai_provider")); p != "" && knownAIProvider(p) != nil {
		provider = p
	}
	if m := strings.TrimSpace(prefs.GetString("ai_model")); m != "" {
		model = m
	}
	if b := strings.TrimSpace(prefs.GetString("ai_base_url")); b != "" {
		baseURL = b
	}
	return provider, model, baseURL
}
