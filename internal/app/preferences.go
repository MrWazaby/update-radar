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
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	DefaultModel string   `json:"default_model"`
	Models      []string `json:"models"`
	Configured  bool     `json:"configured"`
}

var knownAIProviders = []aiProviderInfo{
	{ID: "mistral", Name: "Mistral", DefaultModel: "mistral-small-latest", Models: []string{"mistral-small-latest", "mistral-medium-latest", "mistral-large-latest", "open-mistral-7b", "open-mixtral-8x7b", "open-mixtral-8x22b"}},
	{ID: "openai", Name: "OpenAI", DefaultModel: "gpt-4o-mini", Models: []string{"gpt-4o-mini", "gpt-4o", "gpt-4-turbo", "gpt-3.5-turbo"}},
	{ID: "anthropic", Name: "Anthropic", DefaultModel: "claude-3-haiku-20240307", Models: []string{"claude-3-haiku-20240307", "claude-3-sonnet-20240229", "claude-3-opus-20240229"}},
	{ID: "custom", Name: "Custom OpenAI-compatible", DefaultModel: "", Models: []string{}},
}

func (s *Server) handleGetPreferences(e *core.RequestEvent) error {
	prefs, err := s.getUserPreferences(e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	providers := make([]aiProviderInfo, len(knownAIProviders))
	copy(providers, knownAIProviders)
	for i := range providers {
		if providers[i].ID == "mistral" {
			providers[i].Configured = s.Config.MistralAPIKey != ""
			if s.Config.MistralModel != "" {
				providers[i].DefaultModel = s.Config.MistralModel
			}
		}
	}
	return e.JSON(http.StatusOK, map[string]any{
		"ai_provider":   prefs.GetString("ai_provider"),
		"ai_model":      prefs.GetString("ai_model"),
		"ai_base_url":   prefs.GetString("ai_base_url"),
		"providers":     providers,
		"server_default_model": s.Config.MistralModel,
		"server_provider_configured": s.Config.MistralAPIKey != "",
	})
}

func (s *Server) handleSetPreferences(e *core.RequestEvent) error {
	var body struct {
		AIProvider string `json:"ai_provider"`
		AIModel    string `json:"ai_model"`
		AIBaseURL  string `json:"ai_base_url"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid preferences.", nil)
	}
	body.AIProvider = strings.TrimSpace(body.AIProvider)
	body.AIModel = strings.TrimSpace(body.AIModel)
	body.AIBaseURL = strings.TrimSpace(body.AIBaseURL)
	if body.AIProvider != "" {
		valid := false
		for _, p := range knownAIProviders {
			if p.ID == body.AIProvider {
				valid = true
				break
			}
		}
		if !valid {
			return e.BadRequestError("Unknown AI provider.", nil)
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
	prefs, err := s.getUserPreferences(e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	prefs.Set("ai_provider", body.AIProvider)
	prefs.Set("ai_model", body.AIModel)
	prefs.Set("ai_base_url", body.AIBaseURL)
	if err := s.App.Save(prefs); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{
		"ai_provider": prefs.GetString("ai_provider"),
		"ai_model":    prefs.GetString("ai_model"),
		"ai_base_url": prefs.GetString("ai_base_url"),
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
	if p := strings.TrimSpace(prefs.GetString("ai_provider")); p != "" {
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
