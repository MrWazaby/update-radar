package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type channelInput struct {
	Name          string          `json:"name"`
	Type          string          `json:"type"`
	ServerURL     string          `json:"server_url"`
	Destination   string          `json:"destination"`
	Secret        string          `json:"secret"`
	RemoveSecret  bool            `json:"remove_secret"`
	Priority      int             `json:"priority"`
	Tags          string          `json:"tags"`
	Markdown      bool            `json:"markdown"`
	Enabled       *bool           `json:"enabled"`
	EventPolicies map[string]bool `json:"event_policies"`
}

func (s *Server) handleNotifications(e *core.RequestEvent) error {
	channels, err := s.App.FindRecordsByFilter("notification_channels", "user = {:user}", "name", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	channelDTOs := make([]map[string]any, 0, len(channels))
	deliveryDTOs := make([]map[string]any, 0)
	for _, channel := range channels {
		channelDTOs = append(channelDTOs, channelDTO(channel))
		deliveries, err := s.App.FindRecordsByFilter("notification_deliveries", "channel = {:channel}", "-timestamp", 100, 0, dbx.Params{"channel": channel.Id})
		if err != nil {
			return s.internalError(e, err)
		}
		for _, delivery := range deliveries {
			deliveryDTOs = append(deliveryDTOs, deliveryDTO(delivery))
		}
	}
	return e.JSON(http.StatusOK, map[string]any{"channels": channelDTOs, "deliveries": deliveryDTOs})
}

func channelDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "name": record.GetString("name"), "type": record.GetString("type"),
		"server_url": record.GetString("server_url"), "destination": record.GetString("destination"),
		"enabled": record.GetBool("enabled"), "priority": record.GetInt("priority"), "tags": record.GetString("tags"),
		"markdown": record.GetBool("markdown"), "event_policies": exportedField(record, "event_policies"),
		"secret_configured": record.GetBool("secret_configured"), "created": formatDate(record, "created"), "updated": formatDate(record, "updated"),
	}
}

func deliveryDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "channel_id": record.GetString("channel"), "update_id": record.GetString("update"),
		"event_type": record.GetString("event_type"), "status": record.GetString("status"),
		"response_code": record.GetInt("response_code"), "redacted_error": record.GetString("redacted_error"),
		"timestamp": formatDate(record, "timestamp"),
	}
}

func (s *Server) handleCreateChannel(e *core.RequestEvent) error {
	var input channelInput
	if err := e.BindBody(&input); err != nil {
		return e.BadRequestError("Invalid notification channel.", nil)
	}
	if err := s.validateChannelInput(&input, true); err != nil {
		return e.BadRequestError(err.Error(), nil)
	}
	ciphertext, err := s.Box.Encrypt(input.Secret)
	if err != nil {
		return s.internalError(e, err)
	}
	record := core.NewRecord(mustCollection(s.App, "notification_channels"))
	applyChannelInput(record, &input)
	record.Set("user", e.Auth.Id)
	record.Set("secret_ref", randomSecretRef())
	record.Set("secret_ciphertext", ciphertext)
	record.Set("secret_configured", input.Secret != "")
	if input.Enabled == nil {
		record.Set("enabled", false)
	}
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusCreated, channelDTO(record))
}

func (s *Server) handleUpdateChannel(e *core.RequestEvent) error {
	record, err := s.App.FindFirstRecordByFilter("notification_channels", "id = {:id} && user = {:user}", dbx.Params{"id": e.Request.PathValue("id"), "user": e.Auth.Id})
	if err != nil {
		return e.NotFoundError("Notification channel not found.", nil)
	}
	var input channelInput
	if err := e.BindBody(&input); err != nil {
		return e.BadRequestError("Invalid notification channel.", nil)
	}
	if err := s.validateChannelInput(&input, false); err != nil {
		return e.BadRequestError(err.Error(), nil)
	}
	if input.Type == "gotify" && input.Secret == "" && record.GetString("type") != "gotify" {
		return e.BadRequestError("Gotify application token is required when switching channel types.", nil)
	}
	if input.Secret != "" || input.RemoveSecret {
		ciphertext, err := s.Box.Encrypt(input.Secret)
		if err != nil {
			return s.internalError(e, err)
		}
		record.Set("secret_ciphertext", ciphertext)
		record.Set("secret_configured", input.Secret != "")
	}
	applyChannelInput(record, &input)
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, channelDTO(record))
}

func (s *Server) handleDeleteChannel(e *core.RequestEvent) error {
	record, err := s.App.FindFirstRecordByFilter("notification_channels", "id = {:id} && user = {:user}", dbx.Params{"id": e.Request.PathValue("id"), "user": e.Auth.Id})
	if err != nil {
		return e.NotFoundError("Notification channel not found.", nil)
	}
	if err := s.App.Delete(record); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) validateChannelInput(input *channelInput, creating bool) error {
	input.Name = strings.TrimSpace(input.Name)
	input.ServerURL = strings.TrimRight(strings.TrimSpace(input.ServerURL), "/")
	input.Destination = strings.TrimSpace(input.Destination)
	if input.Name == "" || len(input.Name) > 120 || len(input.ServerURL) > 2000 || len(input.Destination) > 1000 || len(input.Tags) > 500 {
		return errors.New("Channel name, server URL, destination, or tags are invalid.")
	}
	if input.Type != "ntfy" && input.Type != "gotify" {
		return errors.New("Channel type must be Ntfy or Gotify.")
	}
	if input.Type == "ntfy" && input.Destination == "" {
		return errors.New("Ntfy topic is required.")
	}
	if input.Type == "gotify" && creating && input.Secret == "" {
		return errors.New("Gotify application token is required.")
	}
	if input.Type == "gotify" && input.RemoveSecret {
		return errors.New("Gotify application token cannot be removed.")
	}
	if input.Priority < 0 || input.Priority > 10 {
		return errors.New("Priority must be between 0 and 10.")
	}
	validator := notify.DestinationValidator{AllowPrivate: s.Config.AllowPrivateNotificationTargets}
	if _, err := validator.Validate(input.ServerURL); err != nil {
		return fmt.Errorf("Notification destination is not allowed: %w", err)
	}
	policies := map[string]bool{"release": true, "security": true, "digest": false}
	for key, value := range input.EventPolicies {
		if key != "release" && key != "security" && key != "digest" {
			return errors.New("Event policy contains an unsupported event type.")
		}
		policies[key] = value
	}
	input.EventPolicies = policies
	return nil
}

func applyChannelInput(record *core.Record, input *channelInput) {
	record.Set("name", input.Name)
	record.Set("type", input.Type)
	record.Set("server_url", input.ServerURL)
	record.Set("destination", input.Destination)
	record.Set("priority", input.Priority)
	record.Set("tags", input.Tags)
	record.Set("markdown", input.Markdown)
	record.Set("event_policies", input.EventPolicies)
	if input.Enabled != nil {
		record.Set("enabled", *input.Enabled)
	}
}

func randomSecretRef() string {
	value := make([]byte, 16)
	_, _ = rand.Read(value)
	return hex.EncodeToString(value)
}

func (s *Server) handleTestChannel(e *core.RequestEvent) error {
	record, err := s.App.FindFirstRecordByFilter("notification_channels", "id = {:id} && user = {:user}", dbx.Params{"id": e.Request.PathValue("id"), "user": e.Auth.Id})
	if err != nil {
		return e.NotFoundError("Notification channel not found.", nil)
	}
	channel := channelFromRecord(record)
	channel.Enabled = true
	delivery := s.sender().Send(e.Request.Context(), channel, notify.Event{Type: "test", Title: "Update Radar test", Message: "This test was sent from your Update Radar dashboard.", ClickURL: s.updateURL("")})
	saved, err := s.saveDelivery(record.Id, "", delivery)
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"delivery": deliveryDTO(saved), "channel": channelDTO(record)})
}

func (s *Server) sender() *notify.Sender {
	return &notify.Sender{Box: s.Box, Validator: notify.DestinationValidator{AllowPrivate: s.Config.AllowPrivateNotificationTargets}}
}

func channelFromRecord(record *core.Record) notify.Channel {
	return notify.Channel{
		ID: record.Id, UserID: record.GetString("user"), Name: record.GetString("name"), Type: record.GetString("type"),
		ServerURL: record.GetString("server_url"), Destination: record.GetString("destination"), Priority: record.GetInt("priority"),
		Tags: record.GetString("tags"), Markdown: record.GetBool("markdown"), Enabled: record.GetBool("enabled"),
		SecretCiphertext: record.GetString("secret_ciphertext"),
	}
}

func (s *Server) saveDelivery(channelID, updateID string, delivery notify.Delivery) (*core.Record, error) {
	record := core.NewRecord(mustCollection(s.App, "notification_deliveries"))
	record.Set("channel", channelID)
	record.Set("update", updateID)
	record.Set("event_type", delivery.EventType)
	record.Set("status", delivery.Status)
	record.Set("response_code", delivery.ResponseCode)
	record.Set("redacted_error", notify.SafeError(delivery.Error))
	record.Set("timestamp", mustDateTime(delivery.CreatedAt))
	if err := s.App.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Server) notifyUpdate(updateID string) error {
	update, err := s.App.FindRecordById("updates", updateID)
	if err != nil {
		return err
	}
	product, err := s.App.FindRecordById("products", update.GetString("product"))
	if err != nil {
		return err
	}
	eventType := update.GetString("kind")
	if eventType != "release" {
		eventType = "security"
	}
	subscriptions, err := s.App.FindRecordsByFilter("subscriptions", "product = {:product} && enabled = true", "", 1000, 0, dbx.Params{"product": product.Id})
	if err != nil {
		return err
	}
	var errs []error
	for _, subscription := range subscriptions {
		if eventType == "release" && !subscription.GetBool("release_notifications") || eventType == "security" && !subscription.GetBool("security_notifications") {
			continue
		}
		if !baselineAllowsUpdate(subscription.GetString("baseline_version"), update.GetString("kind"), update.GetString("target_version"), product.GetString("ecosystem")) {
			continue
		}
		channels, err := s.App.FindRecordsByFilter("notification_channels", "user = {:user} && enabled = true", "", 100, 0, dbx.Params{"user": subscription.GetString("user")})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, channel := range channels {
			if !channelPolicy(channel, eventType) {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			clickURL := s.updateURL(update.Id)
			delivery := s.sender().Send(ctx, channelFromRecord(channel), notify.Event{Type: eventType, Title: update.GetString("title"), Message: notificationMessage(update), UpdateID: update.Id, ClickURL: clickURL})
			cancel()
			if _, err := s.saveDelivery(channel.Id, update.Id, delivery); err != nil {
				errs = append(errs, err)
			}
			if delivery.Status != "delivered" {
				errs = append(errs, errors.New(delivery.Error))
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Server) updateURL(updateID string) string {
	base := s.configuredOrigin()
	if base == "" {
		return ""
	}
	if updateID == "" {
		return base + "/updates"
	}
	return base + "/updates/" + updateID
}

func notificationMessage(update *core.Record) string {
	message := update.GetString("title")
	if update.GetString("previous_version") != "" || update.GetString("target_version") != "" {
		message += fmt.Sprintf("\n%s → %s", update.GetString("previous_version"), update.GetString("target_version"))
	}
	for _, evidence := range evidenceFromRecord(update) {
		if evidence.URL != "" {
			message += "\n" + evidence.URL
			break
		}
	}
	return message
}

func channelPolicy(record *core.Record, eventType string) bool {
	policies, ok := exportedField(record, "event_policies").(map[string]any)
	if !ok {
		return eventType != "digest"
	}
	value, exists := policies[eventType]
	if !exists {
		return eventType != "digest"
	}
	enabled, ok := value.(bool)
	return ok && enabled
}

func (s *Server) runDigest(ctx context.Context) (resultErr error) {
	defer func() { s.recordSchedulerResult("digest", resultErr) }()
	channels, err := s.App.FindRecordsByFilter("notification_channels", "enabled = true", "", 1000, 0)
	if err != nil {
		return err
	}
	var errs []error
	for _, channel := range channels {
		if !channelPolicy(channel, "digest") {
			continue
		}
		subscriptions, err := s.App.FindRecordsByFilter("subscriptions", "user = {:user} && enabled = true", "", 1000, 0, dbx.Params{"user": channel.GetString("user")})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		since := time.Now().UTC().Add(-24 * time.Hour)
		byID := map[string]*core.Record{}
		for _, subscription := range subscriptions {
			records, err := s.App.FindRecordsByFilter("updates", "product = {:product} && last_seen >= {:since}", "-last_seen", 50, 0, dbx.Params{"product": subscription.GetString("product"), "since": mustDateTime(since)})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			for _, update := range records {
				kind := update.GetString("kind")
				if kind == "release" && !subscription.GetBool("release_notifications") || kind != "release" && !subscription.GetBool("security_notifications") {
					continue
				}
				product, err := s.App.FindRecordById("products", update.GetString("product"))
				if err != nil {
					continue
				}
				if !baselineAllowsUpdate(subscription.GetString("baseline_version"), kind, update.GetString("target_version"), product.GetString("ecosystem")) {
					continue
				}
				byID[update.Id] = update
			}
		}
		if len(byID) == 0 {
			continue
		}
		updates := make([]*core.Record, 0, len(byID))
		for _, update := range byID {
			updates = append(updates, update)
		}
		lines := make([]string, 0, len(updates))
		for _, update := range updates {
			lines = append(lines, "• "+update.GetString("title")+" "+update.GetString("target_version"))
			if len(lines) >= 50 {
				break
			}
		}
		delivery := s.sender().Send(ctx, channelFromRecord(channel), notify.Event{Type: "digest", Title: "Update Radar digest", Message: strings.Join(lines, "\n"), ClickURL: s.updateURL("")})
		if _, err := s.saveDelivery(channel.Id, "", delivery); err != nil {
			errs = append(errs, err)
		}
		if delivery.Status != "delivered" {
			errs = append(errs, errors.New(delivery.Error))
		}
	}
	return errors.Join(errs...)
}
