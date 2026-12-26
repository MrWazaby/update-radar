package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Channel struct {
	ID               string
	UserID           string
	Name             string
	Type             string
	ServerURL        string
	Destination      string
	Priority         int
	Tags             string
	Markdown         bool
	Enabled          bool
	SecretCiphertext string
}

type Event struct {
	Type     string
	Title    string
	Message  string
	UpdateID string
	ClickURL string
}

type Delivery struct {
	ChannelID    string
	UpdateID     string
	EventType    string
	Status       string
	ResponseCode int
	Error        string
	CreatedAt    time.Time
}

type Sender struct {
	Box       *SecretBox
	Validator DestinationValidator
	Client    *http.Client
}

func (s *Sender) Send(ctx context.Context, channel Channel, event Event) Delivery {
	delivery := Delivery{ChannelID: channel.ID, UpdateID: event.UpdateID, EventType: event.Type, Status: "failed", CreatedAt: time.Now().UTC()}
	if !channel.Enabled {
		delivery.Error = "channel is disabled"
		return delivery
	}
	if s.Box == nil {
		delivery.Error = "secret encryption is not configured"
		return delivery
	}
	secret, err := s.Box.Decrypt(channel.SecretCiphertext)
	if err != nil {
		delivery.Error = "channel secret could not be decrypted"
		return delivery
	}
	endpoint, headers, body, err := buildRequest(channel, secret, event)
	if err != nil {
		delivery.Error = SafeError(err.Error())
		return delivery
	}
	if _, err := s.Validator.Validate(endpoint); err != nil {
		delivery.Error = SafeError(err.Error())
		return delivery
	}
	client := s.Client
	if client == nil {
		client = SafeHTTPClient(s.Validator)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(body))
	if err != nil {
		delivery.Error = "notification request could not be created"
		return delivery
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := client.Do(request)
	if err != nil {
		delivery.Error = "notification receiver could not be reached"
		return delivery
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	delivery.ResponseCode = response.StatusCode
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		delivery.Status = "delivered"
		delivery.Error = ""
	} else {
		delivery.Error = fmt.Sprintf("receiver returned HTTP %d", response.StatusCode)
	}
	return delivery
}

func buildRequest(channel Channel, secret string, event Event) (string, map[string]string, string, error) {
	if strings.TrimSpace(event.Title) == "" || len(event.Message) > 8000 {
		return "", nil, "", errors.New("notification title or message is invalid")
	}
	headers := map[string]string{"Accept": "application/json"}
	body := event.Message
	clickURL := strings.TrimSpace(event.ClickURL)
	switch channel.Type {
	case "ntfy":
		if strings.TrimSpace(channel.Destination) == "" {
			return "", nil, "", errors.New("Ntfy topic is required")
		}
		endpoint := strings.TrimRight(channel.ServerURL, "/") + "/" + url.PathEscape(channel.Destination)
		if secret != "" {
			headers["Authorization"] = "Bearer " + secret
		}
		if channel.Priority > 0 {
			headers["Priority"] = strconv.Itoa(channel.Priority)
		}
		if channel.Tags != "" {
			headers["Tags"] = channel.Tags
		}
		headers["Title"] = event.Title
		if clickURL != "" {
			headers["Click"] = clickURL
			headers["Actions"] = fmt.Sprintf("view, Open in Update Radar, %s", clickURL)
		}
		headers["Content-Type"] = "text/plain; charset=utf-8"
		return endpoint, headers, body, nil
	case "gotify":
		if secret == "" {
			return "", nil, "", errors.New("Gotify application token is required")
		}
		endpoint := strings.TrimRight(channel.ServerURL, "/") + "/message"
		headers["X-Gotify-Key"] = secret
		if channel.Priority > 0 {
			headers["X-Priority"] = strconv.Itoa(channel.Priority)
		}
		headers["Content-Type"] = "text/plain; charset=utf-8"
		if channel.Markdown {
			headers["Content-Type"] = "text/markdown; charset=utf-8"
		}
		body = "**" + event.Title + "**\n\n" + event.Message
		if clickURL != "" {
			if channel.Markdown {
				body += fmt.Sprintf("\n\n[Open in Update Radar](%s)", clickURL)
			} else {
				body += "\n\nOpen in Update Radar: " + clickURL
			}
		}
		return endpoint, headers, body, nil
	default:
		return "", nil, "", errors.New("unsupported notification channel type")
	}
}
