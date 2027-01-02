package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type MistralClient struct {
	APIKey           string
	Model            string
	BaseURL          string
	ConversationsURL string
	HTTPClient       *http.Client
	MaxAttempts      int
	AllowEmptyKey    bool
	Sleep            func(context.Context, time.Duration) error
}

type UnavailableError struct {
	Message string
}

func (e *UnavailableError) Error() string { return e.Message }

type QuestionInput struct {
	Question   string `json:"question"`
	Product    string `json:"product"`
	Context    string `json:"context"`
	Assessment string `json:"assessment"`
}

type QuestionReference struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Source string `json:"source,omitempty"`
}

type QuestionAnswer struct {
	Text       string              `json:"text"`
	References []QuestionReference `json:"references"`
}

func (c *MistralClient) Ask(ctx context.Context, input QuestionInput) (string, error) {
	if strings.TrimSpace(c.APIKey) == "" && !c.AllowEmptyKey {
		return "", &UnavailableError{Message: "Mistral analysis is not configured"}
	}
	model := c.Model
	if model == "" {
		model = "mistral-small-latest"
	}
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://api.mistral.ai/v1/chat/completions"
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	question := strings.TrimSpace(input.Question)
	if question == "" || len(question) > 2000 {
		return "", errors.New("question must contain 1 to 2000 characters")
	}
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "You are a maintenance assistant for Update Radar. Answer the user's question using only the supplied update evidence and prior assessment. Be concise and factual. Never infer host exposure, change severity, or change workflow status. If the evidence does not support an answer, say so."},
			{"role": "user", "content": fmt.Sprintf("Product: %s\n\nEvidence context:\n%s\n\nPrior assessment:\n%s\n\nQuestion: %s", input.Product, input.Context, input.Assessment, question)},
		},
		"temperature": 0,
		"max_tokens":  1024,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 3
	}
	var lastError error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<attempt) * 250 * time.Millisecond
			delay += time.Duration(rand.IntN(200)) * time.Millisecond
			if err := c.sleep(ctx, delay); err != nil {
				return "", err
			}
		}
		answer, retryAfter, err := c.attemptAsk(ctx, client, baseURL, body)
		if err == nil {
			return answer, nil
		}
		lastError = err
		var statusError *responseStatusError
		if errors.As(err, &statusError) && statusError.status != http.StatusTooManyRequests && statusError.status < 500 {
			return "", err
		}
		if retryAfter > 0 {
			if err := c.sleep(ctx, retryAfter); err != nil {
				return "", err
			}
		}
	}
	return "", &UnavailableError{Message: fmt.Sprintf("Mistral analysis is unavailable: %v", lastError)}
}

func (c *MistralClient) attemptAsk(ctx context.Context, client *http.Client, baseURL string, body []byte) (string, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL, bytes.NewReader(body))
	if err != nil {
		return "", 0, err
	}
	if c.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", parseRetryAfter(response.Header.Get("Retry-After")), &responseStatusError{status: response.StatusCode}
	}
	answer, err := parseChatEnvelope(response.Body)
	if err != nil {
		return "", 0, err
	}
	if answer == "" {
		return "", 0, errors.New("empty Mistral response")
	}
	if len(answer) > 4000 {
		answer = answer[:4000]
	}
	return answer, 0, nil
}

func (c *MistralClient) AskWithWebSearch(ctx context.Context, input QuestionInput) (*QuestionAnswer, error) {
	if strings.TrimSpace(c.APIKey) == "" {
		return nil, &UnavailableError{Message: "Mistral web search is not configured"}
	}
	model := c.Model
	if model == "" {
		model = "mistral-small-latest"
	}
	baseURL := c.ConversationsURL
	if baseURL == "" {
		baseURL = "https://api.mistral.ai/v1/conversations"
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	question := strings.TrimSpace(input.Question)
	if question == "" || len(question) > 2000 {
		return nil, errors.New("question must contain 1 to 2000 characters")
	}
	payload := map[string]any{
		"model":        model,
		"instructions": "You are a maintenance assistant for Update Radar. Answer using the supplied update evidence and prior assessment. When current or external information is needed, use web_search and cite the returned sources. Be concise and factual. Never infer host exposure, change severity, or change workflow status. If the evidence does not support an answer, say so. Do not include secrets or private hostnames in search queries.",
		"inputs":       fmt.Sprintf("Product: %s\n\nEvidence context:\n%s\n\nPrior assessment:\n%s\n\nQuestion: %s", input.Product, input.Context, input.Assessment, question),
		"tools":        []map[string]string{{"type": "web_search"}},
		"store":        false,
		"stream":       false,
		"completion_args": map[string]any{
			"temperature": 0,
			"max_tokens":  1024,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 3
	}
	var lastError error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<attempt) * 250 * time.Millisecond
			delay += time.Duration(rand.IntN(200)) * time.Millisecond
			if err := c.sleep(ctx, delay); err != nil {
				return nil, err
			}
		}
		answer, retryAfter, err := c.attemptWebSearch(ctx, client, baseURL, body)
		if err == nil {
			return answer, nil
		}
		lastError = err
		var statusError *responseStatusError
		if errors.As(err, &statusError) && statusError.status != http.StatusTooManyRequests && statusError.status < 500 {
			return nil, err
		}
		if retryAfter > 0 {
			if err := c.sleep(ctx, retryAfter); err != nil {
				return nil, err
			}
		}
	}
	return nil, &UnavailableError{Message: fmt.Sprintf("Mistral web search is unavailable: %v", lastError)}
}

func (c *MistralClient) attemptWebSearch(ctx context.Context, client *http.Client, baseURL string, body []byte) (*QuestionAnswer, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+c.APIKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, parseRetryAfter(response.Header.Get("Retry-After")), &responseStatusError{status: response.StatusCode}
	}
	var envelope struct {
		Outputs []struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"outputs"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&envelope); err != nil {
		return nil, 0, errors.New("invalid Mistral conversation envelope")
	}
	answerParts := make([]string, 0, len(envelope.Outputs))
	references := make([]QuestionReference, 0)
	seenReferences := map[string]bool{}
	for _, output := range envelope.Outputs {
		if output.Type != "message.output" || output.Role != "assistant" {
			continue
		}
		text, outputReferences, err := parseConversationContent(output.Content)
		if err != nil {
			return nil, 0, err
		}
		if strings.TrimSpace(text) != "" {
			answerParts = append(answerParts, text)
		}
		for _, reference := range outputReferences {
			if seenReferences[reference.URL] {
				continue
			}
			seenReferences[reference.URL] = true
			if len(references) < 10 {
				references = append(references, reference)
			}
		}
	}
	answer := strings.TrimSpace(strings.Join(answerParts, "\n"))
	if answer == "" {
		return nil, 0, errors.New("empty Mistral conversation response")
	}
	return &QuestionAnswer{Text: truncateConversationText(answer, 4000), References: references}, 0, nil
}

func parseConversationContent(raw json.RawMessage) (string, []QuestionReference, error) {
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain, []QuestionReference{}, nil
	}
	var chunks []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Tool   string `json:"tool"`
		Title  string `json:"title"`
		URL    string `json:"url"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal(raw, &chunks); err != nil {
		return "", nil, errors.New("invalid Mistral conversation content")
	}
	var text strings.Builder
	references := make([]QuestionReference, 0)
	for _, chunk := range chunks {
		if chunk.Type == "text" {
			text.WriteString(chunk.Text)
			continue
		}
		if chunk.Type != "tool_reference" || chunk.Tool != "web_search" && chunk.Tool != "web_search_premium" {
			continue
		}
		reference, ok := newQuestionReference(chunk.Title, chunk.URL, chunk.Source)
		if ok {
			references = append(references, reference)
		}
	}
	return text.String(), references, nil
}

func newQuestionReference(title, rawURL, source string) (QuestionReference, bool) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.User != nil || parsed.Host == "" || parsed.Scheme != "https" && parsed.Scheme != "http" {
		return QuestionReference{}, false
	}
	normalizedURL := parsed.String()
	if len(normalizedURL) > 2000 {
		return QuestionReference{}, false
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = parsed.Host
	}
	return QuestionReference{
		Title:  truncateConversationText(title, 300),
		URL:    normalizedURL,
		Source: truncateConversationText(strings.TrimSpace(source), 100),
	}, true
}

func truncateConversationText(value string, maximum int) string {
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

func (c *MistralClient) Assess(ctx context.Context, input Input) (*Assessment, error) {
	if strings.TrimSpace(c.APIKey) == "" && !c.AllowEmptyKey {
		return nil, &UnavailableError{Message: "Mistral analysis is not configured"}
	}
	model := c.Model
	if model == "" {
		model = "mistral-small-latest"
	}
	baseURL := c.BaseURL
	if baseURL == "" {
		baseURL = "https://api.mistral.ai/v1/chat/completions"
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	assessment, err := c.requestAssessment(ctx, client, baseURL, model, input, true)
	if err != nil {
		var responseError *responseStatusError
		if errors.As(err, &responseError) && responseError.status == http.StatusBadRequest {
			assessment, err = c.requestAssessment(ctx, client, baseURL, model, input, false)
		}
	}
	if err != nil {
		return nil, &UnavailableError{Message: fmt.Sprintf("Mistral analysis is unavailable: %v", err)}
	}
	return assessment, nil
}

type responseStatusError struct {
	status int
}

func (e *responseStatusError) Error() string {
	return fmt.Sprintf("Mistral returned HTTP %d", e.status)
}

func (c *MistralClient) requestAssessment(ctx context.Context, client *http.Client, baseURL, model string, input Input, structured bool) (*Assessment, error) {
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 3
	}
	var lastError error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<attempt) * 250 * time.Millisecond
			delay += time.Duration(rand.IntN(200)) * time.Millisecond
			if err := c.sleep(ctx, delay); err != nil {
				return nil, err
			}
		}
		assessment, retryAfter, err := c.attempt(ctx, client, baseURL, model, input, structured)
		if err == nil {
			return assessment, nil
		}
		lastError = err
		var statusError *responseStatusError
		if errors.As(err, &statusError) && statusError.status != http.StatusTooManyRequests && statusError.status < 500 {
			return nil, err
		}
		if retryAfter > 0 {
			if err := c.sleep(ctx, retryAfter); err != nil {
				return nil, err
			}
		}
	}
	return nil, lastError
}

func (c *MistralClient) attempt(ctx context.Context, client *http.Client, baseURL, model string, input Input, structured bool) (*Assessment, time.Duration, error) {
	minimal, err := json.Marshal(input)
	if err != nil {
		return nil, 0, err
	}
	responseFormat := map[string]any{"type": "json_object"}
	if structured {
		responseFormat = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "update_radar_assessment",
				"strict": true,
				"schema": Schema(),
			},
		}
	}
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "Assess update urgency using only the supplied evidence. Return advisory guidance only. Never infer host exposure, change severity, or change workflow status. Use only evidence_refs present in the input."},
			{"role": "user", "content": string(minimal)},
		},
		"response_format": responseFormat,
		"temperature":     0,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	if c.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, parseRetryAfter(response.Header.Get("Retry-After")), &responseStatusError{status: response.StatusCode}
	}
	content, err := parseChatEnvelope(response.Body)
	if err != nil {
		return nil, 0, err
	}
	assessment, err := ParseAssessment(strings.NewReader(content))
	return assessment, 0, err
}

func parseChatEnvelope(body io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return "", err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return "", fmt.Errorf("invalid Mistral response envelope: %v", err)
	}
	keys := make([]string, 0, len(top))
	for key := range top {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var envelope struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || len(envelope.Choices) == 0 {
		return "", fmt.Errorf("invalid Mistral response envelope: no choices (response keys: %s)", strings.Join(keys, ", "))
	}
	content, _, err := parseConversationContent(envelope.Choices[0].Message.Content)
	if err != nil {
		return "", fmt.Errorf("invalid Mistral response envelope: unreadable content (response keys: %s)", strings.Join(keys, ", "))
	}
	return strings.TrimSpace(content), nil
}

func (c *MistralClient) sleep(ctx context.Context, delay time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parseRetryAfter(value string) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if timestamp, err := http.ParseTime(value); err == nil {
		if delay := time.Until(timestamp); delay > 0 {
			return delay
		}
	}
	return 0
}
