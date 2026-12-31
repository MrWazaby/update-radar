package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

func mustCollection(app core.App, name string) *core.Collection {
	collection, err := app.FindCollectionByNameOrId(name)
	if err != nil {
		panic(fmt.Sprintf("missing collection %s: %v", name, err))
	}
	return collection
}

func mustDateTime(value time.Time) types.DateTime {
	parsed, err := types.ParseDateTime(value.UTC())
	if err != nil {
		panic(err)
	}
	return parsed
}

func formatDate(record *core.Record, field string) string {
	value := record.GetDateTime(field)
	if value.IsZero() {
		return ""
	}
	return value.Time().UTC().Format(time.RFC3339)
}

func exportedField(record *core.Record, field string) any {
	value := record.PublicExport()[field]
	if value == nil {
		return nil
	}
	definition := record.Collection().Fields.GetByName(field)
	if definition == nil || definition.Type() != "json" {
		return value
	}
	var normalized any
	if decodeJSONValue(value, &normalized) {
		return normalized
	}
	return value
}

func decodeJSONValue(value any, target any) bool {
	var err error
	switch typed := value.(type) {
	case json.RawMessage:
		err = json.Unmarshal(typed, target)
	case []byte:
		err = json.Unmarshal(typed, target)
	case string:
		err = json.Unmarshal([]byte(typed), target)
	default:
		var encoded []byte
		encoded, err = json.Marshal(value)
		if err == nil {
			err = json.Unmarshal(encoded, target)
		}
	}
	return err == nil
}

func jsonMap(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	result := map[string]any{}
	decodeJSONValue(value, &result)
	return result
}

func accessibleProduct(app core.App, productID, userID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("products", "id = {:id} && enabled = true && (owner = '' || owner = {:user})", dbx.Params{"id": productID, "user": userID})
}

func subscriptionFor(app core.App, userID, productID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("subscriptions", "user = {:user} && product = {:product}", dbx.Params{"user": userID, "product": productID})
}

func ensureState(app core.App, userID, updateID string) error {
	existing, err := app.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": userID, "update": updateID})
	if err == nil && existing != nil {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	now := mustDateTime(time.Now().UTC())
	state := core.NewRecord(mustCollection(app, "update_states"))
	state.Set("user", userID)
	state.Set("update", updateID)
	state.Set("status", string(updates.ToCheck))
	state.Set("note", "")
	state.Set("updated_time", now)
	if err := app.Save(state); err != nil {
		return err
	}
	history := core.NewRecord(mustCollection(app, "status_history"))
	history.Set("user", userID)
	history.Set("update", updateID)
	history.Set("previous_status", "")
	history.Set("new_status", string(updates.ToCheck))
	history.Set("note", "Update detected")
	history.Set("timestamp", now)
	return app.Save(history)
}

func ensureProductStates(app core.App, userID, productID string) error {
	product, err := app.FindRecordById("products", productID)
	if err != nil {
		return err
	}
	baseline := ""
	ignoreTerms := []string{}
	debianRelease := ""
	if subscription, err := subscriptionFor(app, userID, productID); err == nil {
		baseline = subscription.GetString("baseline_version")
		ignoreTerms = parseIgnoreTerms(subscription.GetString("ignore_terms"))
		debianRelease = subscription.GetString("debian_release")
	}
	records, err := app.FindRecordsByFilter("updates", "product = {:product}", "", 1000, 0, dbx.Params{"product": productID})
	if err != nil {
		return err
	}
	for _, record := range records {
		if !baselineAllowsUpdate(baseline, record.GetString("kind"), record.GetString("target_version"), product.GetString("ecosystem")) {
			continue
		}
		if matchesIgnoreTerms(record.GetString("target_version"), record.GetString("title"), ignoreTerms) {
			continue
		}
		if !matchesDebianRelease(record, debianRelease) {
			continue
		}
		if err := ensureState(app, userID, record.Id); err != nil {
			return err
		}
	}
	return nil
}

func ensureSubscription(app core.App, userID, productID string) (*core.Record, error) {
	record, err := subscriptionFor(app, userID, productID)
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(app, "subscriptions"))
		record.Set("user", userID)
		record.Set("product", productID)
		record.Set("enabled", true)
		record.Set("include_prereleases", false)
		record.Set("release_notifications", true)
		record.Set("security_notifications", true)
	} else if err != nil {
		return nil, err
	}
	if err := app.Save(record); err != nil {
		return nil, err
	}
	if err := ensureProductStates(app, userID, productID); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Server) saveSourceState(app core.App, source, scope, health, message string, metadata map[string]any) error {
	record, err := app.FindFirstRecordByFilter("source_states", "source = {:source} && product_scope = {:scope}", dbx.Params{"source": source, "scope": scope})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(app, "source_states"))
		record.Set("source", source)
		record.Set("product_scope", scope)
	} else if err != nil {
		return err
	}
	now := mustDateTime(time.Now().UTC())
	record.Set("last_attempt", now)
	if health == "healthy" {
		record.Set("last_success", now)
	}
	record.Set("health", health)
	record.Set("redacted_error", notify.SafeError(message))
	if metadata != nil {
		record.Set("metadata", metadata)
	}
	for _, candidate := range s.Scheduler.Health() {
		if candidate.Name == source && !candidate.NextRun.IsZero() {
			record.Set("next_run", mustDateTime(candidate.NextRun))
		}
	}
	return app.Save(record)
}

func (s *Server) loadSourceHealth() []sources.Health {
	records, err := s.App.FindRecordsByFilter("source_states", "product_scope = ''", "source", 100, 0)
	byName := map[string]sources.Health{}
	if err == nil {
		for _, record := range records {
			health := sources.Health{
				Name:        record.GetString("source"),
				LastSuccess: record.GetDateTime("last_success").Time().UTC(),
				LastAttempt: record.GetDateTime("last_attempt").Time().UTC(),
				NextRun:     record.GetDateTime("next_run").Time().UTC(),
				State:       record.GetString("health"),
				Error:       record.GetString("redacted_error"),
			}
			byName[health.Name] = health
		}
	}
	for _, health := range s.Scheduler.Health() {
		if current, exists := byName[health.Name]; exists {
			if current.LastSuccess.After(health.LastSuccess) {
				health.LastSuccess = current.LastSuccess
			}
			if health.LastAttempt.Before(current.LastAttempt) {
				health.LastAttempt = current.LastAttempt
				health.State = current.State
				health.Error = current.Error
			}
			if health.NextRun.IsZero() {
				health.NextRun = current.NextRun
			}
		}
		byName[health.Name] = health
	}
	disabled := s.Config.DisableScheduler || s.Scheduler.Paused()
	digestConfigured := true
	if count, err := s.App.CountRecords("notification_channels", dbx.HashExp{"enabled": true}); err == nil {
		digestConfigured = count > 0
	}
	result := make([]sources.Health, 0, len(byName))
	for _, name := range []string{"github", "debian", "digest"} {
		if health, exists := byName[name]; exists {
			interval := s.Config.GitHubInterval
			switch name {
			case "debian":
				interval = s.Config.DebianInterval
			case "digest":
				interval = s.Config.DigestInterval
			}
			result = append(result, deriveSourceHealth(health, disabled, interval, name != "digest" || digestConfigured, time.Now().UTC()))
		}
	}
	return result
}

func deriveSourceHealth(health sources.Health, disabled bool, interval time.Duration, configured bool, now time.Time) sources.Health {
	if health.State == "" {
		health.State = "not_configured"
	}
	if disabled {
		health.State = "disabled"
		return health
	}
	if !configured {
		health.State = "not_configured"
		return health
	}
	if health.State == "healthy" && !health.LastSuccess.IsZero() && interval > 0 && now.Sub(health.LastSuccess) > 2*interval {
		health.State = "stale"
	}
	return health
}
