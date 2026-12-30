package migrations

import (
	stdjson "encoding/json"
	"fmt"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/migrations"
)

func init() {
	migrations.Register(upRemoveNVD, downRemoveNVD, "1700000007_remove_nvd.go")
}

func upRemoveNVD(txApp core.App) error {
	candidateUpdates := map[string]bool{}
	for {
		vulnerabilities, err := txApp.FindRecordsByFilter("vulnerabilities", "source = 'nvd'", "id", 200, 0)
		if err != nil {
			return err
		}
		if len(vulnerabilities) == 0 {
			break
		}
		ids := make([]string, 0, len(vulnerabilities))
		for _, vulnerability := range vulnerabilities {
			ids = append(ids, vulnerability.Id)
		}
		filter, params := migrationIDFilter("vulnerability", ids)
		for _, collection := range []string{"product_vulnerabilities", "update_vulnerabilities"} {
			links, err := txApp.FindRecordsByFilter(collection, filter, "", 0, 0, params)
			if err != nil {
				return err
			}
			for _, link := range links {
				if collection == "update_vulnerabilities" {
					candidateUpdates[link.GetString("update")] = true
				}
				if err := txApp.Delete(link); err != nil {
					return err
				}
			}
		}
		for _, vulnerability := range vulnerabilities {
			if err := txApp.Delete(vulnerability); err != nil {
				return err
			}
		}
	}

	updates, err := txApp.FindRecordsByFilter("updates", "", "id", 0, 0)
	if err != nil {
		return err
	}
	deleteUpdateRecords := func(updateID string, collections ...string) error {
		for _, collection := range collections {
			records, err := txApp.FindRecordsByFilter(collection, "update = {:update}", "", 0, 0, dbx.Params{"update": updateID})
			if err != nil {
				return err
			}
			for _, record := range records {
				if err := txApp.Delete(record); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, update := range updates {
		evidence, err := migrationEvidence(update)
		if err != nil {
			return fmt.Errorf("decode update %s evidence: %w", update.Id, err)
		}
		hasNVD := candidateUpdates[update.Id] || strings.Contains(update.GetString("dedupe_key"), ":nvd:")
		kept := make([]map[string]any, 0, len(evidence))
		for _, item := range evidence {
			source, _ := item["source"].(string)
			if strings.EqualFold(strings.TrimSpace(source), "nvd") {
				hasNVD = true
				continue
			}
			kept = append(kept, item)
		}
		if !hasNVD {
			continue
		}
		if err := deleteUpdateRecords(update.Id, "ai_questions", "ai_assessments"); err != nil {
			return err
		}
		if len(kept) > 0 {
			if err := migrationPreserveUpdate(txApp, update, kept); err != nil {
				return err
			}
			continue
		}
		findings, err := txApp.FindRecordsByFilter("debian_findings", "update = {:update}", "", 1, 0, dbx.Params{"update": update.Id})
		if err != nil {
			return err
		}
		if update.GetString("related_release") != "" || len(findings) > 0 {
			if err := migrationPreserveUpdate(txApp, update, kept); err != nil {
				return err
			}
			continue
		}
		if err := deleteUpdateRecords(update.Id, "notification_deliveries", "update_states", "status_history", "update_vulnerabilities", "debian_findings"); err != nil {
			return err
		}
		if err := txApp.Delete(update); err != nil {
			return err
		}
	}

	states, err := txApp.FindRecordsByFilter("source_states", "source = 'nvd'", "", 0, 0)
	if err != nil {
		return err
	}
	for _, state := range states {
		if err := txApp.Delete(state); err != nil {
			return err
		}
	}
	return nil
}

func migrationPreserveUpdate(txApp core.App, update *core.Record, evidence []map[string]any) error {
	update.Set("evidence", evidence)
	if strings.Contains(update.GetString("dedupe_key"), ":nvd:") && len(evidence) > 0 {
		source, _ := evidence[0]["source"].(string)
		sourceID, _ := evidence[0]["source_id"].(string)
		confidence, _ := evidence[0]["confidence"].(string)
		productID := update.GetString("product")
		kind := update.GetString("kind")
		targetVersion := update.GetString("target_version")
		if source != "" && sourceID != "" {
			dedupeKey := fmt.Sprintf("%s:%s:%s:%s", productID, kind, source, sourceID)
			if kind == "security" && confidence == "high" && targetVersion != "" {
				dedupeKey = productID + ":security:" + targetVersion
			}
			update.Set("dedupe_key", dedupeKey)
		}
	}
	severity, err := migrationRemainingSeverity(txApp, update)
	if err != nil {
		return err
	}
	if severity != "" {
		update.Set("severity", severity)
	}
	return txApp.Save(update)
}

func migrationRemainingSeverity(txApp core.App, update *core.Record) (string, error) {
	severity := ""
	rank := -1
	links, err := txApp.FindRecordsByFilter("update_vulnerabilities", "update = {:update}", "", 0, 0, dbx.Params{"update": update.Id})
	if err != nil {
		return "", err
	}
	for _, link := range links {
		vulnerability, err := txApp.FindRecordById("vulnerabilities", link.GetString("vulnerability"))
		if err != nil {
			return "", err
		}
		candidate := vulnerability.GetString("severity")
		if migrationSeverityRank(candidate) > rank {
			severity, rank = candidate, migrationSeverityRank(candidate)
		}
	}
	findings, err := txApp.FindRecordsByFilter("debian_findings", "update = {:update}", "", 0, 0, dbx.Params{"update": update.Id})
	if err != nil {
		return "", err
	}
	for _, finding := range findings {
		candidate := migrationDebianSeverity(finding.GetString("urgency"))
		if migrationSeverityRank(candidate) > rank {
			severity, rank = candidate, migrationSeverityRank(candidate)
		}
	}
	if severity == "" && update.GetString("kind") == "release" {
		return "unknown", nil
	}
	return severity, nil
}

func migrationSeverityRank(value string) int {
	switch value {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	case "unknown":
		return 0
	default:
		return -1
	}
}

func migrationDebianSeverity(value string) string {
	switch value {
	case "critical":
		return "critical"
	case "high":
		return "high"
	case "medium", "moderate":
		return "medium"
	case "low", "unimportant":
		return "low"
	default:
		return "unknown"
	}
}

func downRemoveNVD(txApp core.App) error {
	return nil
}

func migrationIDFilter(field string, ids []string) (string, dbx.Params) {
	parts := make([]string, 0, len(ids))
	params := dbx.Params{}
	for index, id := range ids {
		key := fmt.Sprintf("id%d", index)
		parts = append(parts, field+" = {:"+key+"}")
		params[key] = id
	}
	return strings.Join(parts, " || "), params
}

func migrationEvidence(record *core.Record) ([]map[string]any, error) {
	value := record.Get("evidence")
	if value == nil {
		return []map[string]any{}, nil
	}
	var encoded []byte
	var err error
	switch typed := value.(type) {
	case stdjson.RawMessage:
		encoded = typed
	case []byte:
		encoded = typed
	case string:
		encoded = []byte(typed)
	default:
		encoded, err = stdjson.Marshal(value)
	}
	if err != nil {
		return nil, err
	}
	if len(encoded) == 0 || string(encoded) == "null" {
		return []map[string]any{}, nil
	}
	var evidence []map[string]any
	if err := stdjson.Unmarshal(encoded, &evidence); err != nil {
		return nil, err
	}
	return evidence, nil
}
