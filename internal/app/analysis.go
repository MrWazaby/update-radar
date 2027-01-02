package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MrWazaby/update-radar/internal/analysis"
	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) handleAnalyze(e *core.RequestEvent) error {
	update, access, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || update == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	product := access.products[update.GetString("product")]
	subscription, err := subscriptionFor(s.App, e.Auth.Id, product.Id)
	if err != nil || !subscription.GetBool("enabled") {
		return e.ForbiddenError("Enable the product subscription before requesting an assessment.", nil)
	}
	provider, model, baseURL := s.getUserAIConfig(e.Auth.Id)
	client, err := s.aiClientFor(e.Auth.Id, provider, model, baseURL)
	if err != nil {
		s.App.Logger().Error("ai analysis client unavailable", "update", update.Id, "provider", provider, "model", model, "error", notify.SafeError(err.Error()))
		return e.JSON(http.StatusServiceUnavailable, map[string]any{
			"message": "AI analysis is unavailable. Deterministic evidence is still available.",
			"data":    map[string]any{"code": "analysis_unavailable"},
			"status":  http.StatusServiceUnavailable,
		})
	}
	input := s.analysisInput(update, product)
	inputHash := input.Hash(model)
	cached, err := s.App.FindFirstRecordByFilter("ai_assessments", "update = {:update} && model = {:model} && prompt_version = {:prompt} && input_hash = {:hash}", dbx.Params{"update": update.Id, "model": model, "prompt": analysis.PromptVersion, "hash": inputHash})
	if err == nil {
		return e.JSON(http.StatusOK, map[string]any{"assessment": assessmentDTO(cached), "cached": true})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return s.internalError(e, err)
	}
	assessment, err := client.Assess(e.Request.Context(), input)
	if err != nil {
		s.App.Logger().Error("ai analysis failed", "update", update.Id, "provider", provider, "model", model, "error", notify.SafeError(err.Error()))
		return e.JSON(http.StatusServiceUnavailable, map[string]any{
			"message": "AI analysis is unavailable. Deterministic evidence is still available.",
			"data":    map[string]any{"code": "analysis_unavailable"},
			"status":  http.StatusServiceUnavailable,
		})
	}
	record := core.NewRecord(mustCollection(s.App, "ai_assessments"))
	record.Set("update", update.Id)
	record.Set("model", model)
	record.Set("prompt_version", analysis.PromptVersion)
	record.Set("input_hash", inputHash)
	record.Set("urgency", assessment.Urgency)
	record.Set("confidence", assessment.Confidence)
	record.Set("rationale", assessment.Rationale)
	record.Set("recommended_action", assessment.RecommendedAction)
	record.Set("evidence_refs", assessment.EvidenceRefs)
	record.Set("timestamp", mustDateTime(time.Now().UTC()))
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusCreated, map[string]any{"assessment": assessmentDTO(record), "cached": false})
}

func (s *Server) aiClientFor(userID, provider, model, baseURL string) (*analysis.MistralClient, error) {
	var apiKey string
	allowEmptyKey := false
	switch provider {
	case "openai":
		apiKey = s.Config.OpenAIAPIKey
		if apiKey == "" {
			return nil, errors.New("OpenAI is not configured on this server")
		}
		if baseURL == "" {
			baseURL = s.Config.OpenAIBaseURL
		}
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1/chat/completions"
		}
	case "custom":
		if baseURL == "" {
			return nil, errors.New("a base URL is required for a custom AI provider")
		}
		allowEmptyKey = true
		prefs, err := s.getUserPreferences(userID)
		if err == nil && prefs.GetBool("ai_api_key_configured") {
			apiKey, err = s.Box.Decrypt(prefs.GetString("ai_api_key_ciphertext"))
			if err != nil {
				return nil, errors.New("the custom AI API key could not be decrypted")
			}
		}
	default:
		provider = "mistral"
		apiKey = s.Config.MistralAPIKey
		if baseURL == "" {
			baseURL = s.Config.MistralBaseURL
		}
	}
	if model == "" {
		model = s.Config.MistralModel
	}
	return &analysis.MistralClient{
		APIKey:           apiKey,
		Model:            model,
		BaseURL:          baseURL,
		ConversationsURL: s.Config.MistralConversationsURL,
		AllowEmptyKey:    allowEmptyKey,
	}, nil
}

func (s *Server) handleAskQuestion(e *core.RequestEvent) error {
	update, access, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || update == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	product := access.products[update.GetString("product")]
	subscription, err := subscriptionFor(s.App, e.Auth.Id, product.Id)
	if err != nil || !subscription.GetBool("enabled") {
		return e.ForbiddenError("Enable the product subscription before asking questions.", nil)
	}
	var body struct {
		Question       string `json:"question"`
		SearchInternet bool   `json:"search_internet"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid question.", nil)
	}
	question := strings.TrimSpace(body.Question)
	if question == "" || len(question) > 2000 {
		return e.BadRequestError("Question must contain 1 to 2000 characters.", nil)
	}
	assessments, err := s.App.FindRecordsByFilter("ai_assessments", "update = {:update}", "-timestamp", 1, 0, dbx.Params{"update": update.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	var assessment *core.Record
	if len(assessments) > 0 {
		assessment = assessments[0]
	}
	input := s.analysisInput(update, product)
	contextParts := []string{
		fmt.Sprintf("Product: %s", input.Product),
		fmt.Sprintf("Previous version: %s", input.PreviousVersion),
		fmt.Sprintf("Target version: %s", input.TargetVersion),
	}
	if input.ReleaseNotes != "" {
		contextParts = append(contextParts, fmt.Sprintf("Release notes: %s", truncateText(input.ReleaseNotes, 4000)))
	}
	for _, cve := range input.CVEs {
		contextParts = append(contextParts, fmt.Sprintf("CVE %s (%s, CVSS %.1f): %s", cve.ID, cve.Severity, cve.CVSSScore, truncateText(cve.Summary, 500)))
	}
	for _, debian := range input.Debian {
		contextParts = append(contextParts, fmt.Sprintf("Debian %s [%s/%s] fixed=%s: urgency=%s", debian.ID, debian.Status, debian.Urgency, debian.FixedVersion, debian.Urgency))
	}
	assessmentText := "No prior assessment available."
	if assessment != nil {
		assessmentText = fmt.Sprintf("Urgency: %s, Confidence: %s\nRationale: %s\nRecommended action: %s",
			assessment.GetString("urgency"), assessment.GetString("confidence"),
			assessment.GetString("rationale"), assessment.GetString("recommended_action"))
	}
	provider, model, baseURL := s.getUserAIConfig(e.Auth.Id)
	if body.SearchInternet && provider != "mistral" {
		return e.BadRequestError("Internet search is available only with the Mistral provider.", nil)
	}
	client, err := s.aiClientFor(e.Auth.Id, provider, model, baseURL)
	if err != nil {
		s.App.Logger().Error("ai assistant client unavailable", "update", update.Id, "provider", provider, "model", model, "error", notify.SafeError(err.Error()))
		return e.JSON(http.StatusServiceUnavailable, map[string]any{
			"message": "AI assistant is unavailable. Deterministic evidence is still available.",
			"data":    map[string]any{"code": "analysis_unavailable"},
			"status":  http.StatusServiceUnavailable,
		})
	}
	questionInput := analysis.QuestionInput{
		Question:   question,
		Product:    product.GetString("name"),
		Context:    strings.Join(contextParts, "\n"),
		Assessment: assessmentText,
	}
	var answer *analysis.QuestionAnswer
	if body.SearchInternet {
		answer, err = client.AskWithWebSearch(e.Request.Context(), questionInput)
	} else {
		var text string
		text, err = client.Ask(e.Request.Context(), questionInput)
		answer = &analysis.QuestionAnswer{Text: text, References: []analysis.QuestionReference{}}
	}
	if err != nil {
		s.App.Logger().Error("ai assistant question failed", "update", update.Id, "provider", provider, "model", model, "internet_search", body.SearchInternet, "error", notify.SafeError(err.Error()))
		return e.JSON(http.StatusServiceUnavailable, map[string]any{
			"message": "AI assistant is unavailable. Deterministic evidence is still available.",
			"data":    map[string]any{"code": "analysis_unavailable"},
			"status":  http.StatusServiceUnavailable,
		})
	}
	record := core.NewRecord(mustCollection(s.App, "ai_questions"))
	record.Set("user", e.Auth.Id)
	record.Set("update", update.Id)
	record.Set("question", question)
	record.Set("answer", answer.Text)
	record.Set("model", model)
	record.Set("internet_search", body.SearchInternet)
	record.Set("references", answer.References)
	record.Set("timestamp", mustDateTime(time.Now().UTC()))
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusCreated, questionDTO(record))
}

func (s *Server) handleListQuestions(e *core.RequestEvent) error {
	update, _, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || update == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	questions, err := s.App.FindRecordsByFilter("ai_questions", "user = {:user} && update = {:update}", "timestamp", 100, 0, dbx.Params{"user": e.Auth.Id, "update": update.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	result := make([]map[string]any, 0, len(questions))
	for _, record := range questions {
		result = append(result, questionDTO(record))
	}
	return e.JSON(http.StatusOK, map[string]any{"questions": result})
}

func questionDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id":              record.Id,
		"question":        record.GetString("question"),
		"answer":          record.GetString("answer"),
		"model":           record.GetString("model"),
		"internet_search": record.GetBool("internet_search"),
		"references":      questionReferences(record),
		"timestamp":       formatDate(record, "timestamp"),
	}
}

func questionReferences(record *core.Record) []analysis.QuestionReference {
	references := make([]analysis.QuestionReference, 0)
	encoded, err := json.Marshal(exportedField(record, "references"))
	if err != nil {
		return references
	}
	if err := json.Unmarshal(encoded, &references); err != nil || references == nil {
		return make([]analysis.QuestionReference, 0)
	}
	return references
}

func (s *Server) analysisInput(update, product *core.Record) analysis.Input {
	input := analysis.Input{
		Product: product.GetString("name"), PreviousVersion: update.GetString("previous_version"), TargetVersion: update.GetString("target_version"),
		CVEs: []analysis.CVEEvidence{}, Debian: []analysis.DebianEvidence{},
	}
	if releaseID := update.GetString("related_release"); releaseID != "" {
		if release, err := s.App.FindRecordById("releases", releaseID); err == nil {
			input.ReleaseNotes = truncateText(release.GetString("notes"), 8000)
		}
	}
	links, err := s.App.FindRecordsByFilter("update_vulnerabilities", "update = {:update}", "", 20, 0, dbx.Params{"update": update.Id})
	if err == nil {
		for _, link := range links {
			vulnerability, err := s.App.FindRecordById("vulnerabilities", link.GetString("vulnerability"))
			if err != nil {
				continue
			}
			input.CVEs = append(input.CVEs, analysis.CVEEvidence{
				ID: vulnerability.GetString("cve_id"), Summary: truncateText(vulnerability.GetString("summary"), 2000),
				CVSSScore: vulnerability.GetFloat("cvss_score"), CVSSVector: vulnerability.GetString("cvss_vector"),
				Severity: vulnerability.GetString("severity"), SourceURL: vulnerability.GetString("source_url"),
			})
		}
	}
	findings, err := s.App.FindRecordsByFilter("debian_findings", "update = {:update}", "", 20, 0, dbx.Params{"update": update.Id})
	if err == nil {
		for _, finding := range findings {
			input.Debian = append(input.Debian, analysis.DebianEvidence{
				ID: finding.GetString("finding_id"), Status: finding.GetString("status"), FixedVersion: finding.GetString("fixed_version"),
				Urgency: finding.GetString("urgency"), SourceURL: finding.GetString("tracker_url"),
			})
		}
	}
	return input
}

func truncateText(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	if maximum <= 0 {
		return ""
	}
	for maximum > 0 && !utf8.RuneStart(value[maximum]) {
		maximum--
	}
	return value[:maximum]
}
