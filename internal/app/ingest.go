package app

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/MrWazaby/update-radar/internal/inventory"
	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type upsertInput struct {
	ProductID               string
	RelatedReleaseID        string
	Title                   string
	PreviousVersion         string
	TargetVersion           string
	Kind                    string
	Severity                string
	Source                  string
	SourceID                string
	Confidence              string
	Prerelease              bool
	Evidence                Evidence
	VulnerabilityID         string
	VulnerabilityConfidence string
	SourceReference         string
	DebianFindingID         string
}

type upsertResult struct {
	Record *core.Record
	Notify bool
}

func (s *Server) upsertUpdate(txApp core.App, input upsertInput) (*upsertResult, error) {
	dedupeKey, err := updates.DedupeKey(input.ProductID, input.Kind, input.TargetVersion, input.Source, input.SourceID, input.Confidence)
	if err != nil {
		return nil, err
	}
	record, err := txApp.FindFirstRecordByFilter("updates", "dedupe_key = {:key}", dbx.Params{"key": dedupeKey})
	isNew := errors.Is(err, sql.ErrNoRows)
	if isNew {
		record = core.NewRecord(mustCollection(txApp, "updates"))
		record.Set("product", input.ProductID)
		record.Set("dedupe_key", dedupeKey)
		record.Set("kind", input.Kind)
		record.Set("severity", input.Severity)
		record.Set("title", input.Title)
		record.Set("first_seen", mustDateTime(time.Now().UTC()))
		record.Set("evidence", []Evidence{input.Evidence})
	} else if err != nil {
		return nil, err
	}
	notify := isNew
	if !isNew {
		before := evidenceFromRecord(record)
		merged := mergeEvidence(before, []Evidence{input.Evidence})
		notify = len(merged) != len(before)
		record.Set("evidence", merged)
		record.Set("severity", updates.MergeSeverity(record.GetString("severity"), input.Severity))
		if record.GetString("title") == "" {
			record.Set("title", input.Title)
		}
	}
	if input.RelatedReleaseID != "" {
		record.Set("related_release", input.RelatedReleaseID)
	}
	if input.PreviousVersion != "" {
		record.Set("previous_version", input.PreviousVersion)
	}
	if input.TargetVersion != "" {
		record.Set("target_version", input.TargetVersion)
	}
	record.Set("last_seen", mustDateTime(time.Now().UTC()))
	if err := txApp.Save(record); err != nil {
		return nil, err
	}
	if input.VulnerabilityID != "" {
		link, err := txApp.FindFirstRecordByFilter("update_vulnerabilities", "update = {:update} && vulnerability = {:vulnerability}", dbx.Params{"update": record.Id, "vulnerability": input.VulnerabilityID})
		if errors.Is(err, sql.ErrNoRows) {
			link = core.NewRecord(mustCollection(txApp, "update_vulnerabilities"))
			link.Set("update", record.Id)
			link.Set("vulnerability", input.VulnerabilityID)
			link.Set("confidence", input.VulnerabilityConfidence)
			link.Set("source_reference", input.SourceReference)
			if err := txApp.Save(link); err != nil {
				return nil, err
			}
			notify = true
		} else if err != nil {
			return nil, err
		} else {
			link.Set("confidence", input.VulnerabilityConfidence)
			link.Set("source_reference", input.SourceReference)
			if err := txApp.Save(link); err != nil {
				return nil, err
			}
		}
	}
	if input.DebianFindingID != "" {
		finding, err := txApp.FindRecordById("debian_findings", input.DebianFindingID)
		if err != nil {
			return nil, err
		}
		if finding.GetString("update") != record.Id {
			finding.Set("update", record.Id)
			if err := txApp.Save(finding); err != nil {
				return nil, err
			}
			notify = true
		}
	}
	if err := ensureUpdateAudience(txApp, record, input.Prerelease); err != nil {
		return nil, err
	}
	return &upsertResult{Record: record, Notify: notify}, nil
}

func ensureUpdateAudience(txApp core.App, update *core.Record, prerelease bool) error {
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "product = {:product} && enabled = true", "", 1000, 0, dbx.Params{"product": update.GetString("product")})
	if err != nil {
		return err
	}
	product, err := txApp.FindRecordById("products", update.GetString("product"))
	if err != nil {
		return err
	}
	for _, subscription := range subscriptions {
		if prerelease && !subscription.GetBool("include_prereleases") {
			continue
		}
		if !baselineAllowsUpdate(subscription.GetString("baseline_version"), update.GetString("kind"), update.GetString("target_version"), product.GetString("ecosystem")) {
			continue
		}
		if matchesIgnoreTerms(update.GetString("target_version"), update.GetString("title"), parseIgnoreTerms(subscription.GetString("ignore_terms"))) {
			continue
		}
		if !matchesDebianRelease(update, subscription.GetString("debian_release")) {
			continue
		}
		if err := ensureState(txApp, subscription.GetString("user"), update.Id); err != nil {
			return err
		}
	}
	return nil
}

func saveRelease(txApp core.App, input sources.Release) (*core.Record, error) {
	record, err := txApp.FindFirstRecordByFilter("releases", "product = {:product} && source = {:source} && source_id = {:source_id}", dbx.Params{"product": input.ProductID, "source": input.Source, "source_id": input.SourceID})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(txApp, "releases"))
	} else if err != nil {
		return nil, err
	}
	record.Set("product", input.ProductID)
	record.Set("source", input.Source)
	record.Set("source_id", input.SourceID)
	record.Set("tag", input.Tag)
	record.Set("normalized_version", input.Normalized)
	record.Set("title", input.Title)
	record.Set("notes", input.Notes)
	record.Set("published", mustDateTime(input.PublishedAt))
	record.Set("prerelease", input.Prerelease)
	record.Set("draft", input.Draft)
	record.Set("url", input.URL)
	record.Set("payload_hash", input.PayloadHash)
	if err := txApp.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func saveVulnerability(txApp core.App, input sources.Vulnerability) (*core.Record, error) {
	record, err := txApp.FindFirstRecordByFilter("vulnerabilities", "cve_id = {:cve} && source = {:source}", dbx.Params{"cve": input.CVEID, "source": input.Source})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(txApp, "vulnerabilities"))
	} else if err != nil {
		return nil, err
	}
	record.Set("cve_id", input.CVEID)
	record.Set("summary", input.Summary)
	record.Set("published", mustDateTime(input.PublishedAt))
	record.Set("modified", mustDateTime(input.ModifiedAt))
	record.Set("cvss_version", input.CVSSVersion)
	record.Set("cvss_vector", input.CVSSVector)
	record.Set("cvss_score", input.CVSSScore)
	record.Set("severity", input.Severity)
	record.Set("references", input.References)
	record.Set("source", input.Source)
	record.Set("source_url", input.SourceURL)
	if len(input.Configurations) > 0 {
		record.Set("configurations", input.Configurations)
	}
	if len(input.Raw) > 0 {
		record.Set("source_payload", input.Raw)
	}
	if err := txApp.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func saveProductVulnerability(txApp core.App, productID, vulnerabilityID, affectedRange, fixedVersion, confidence, sourceReference string, metadata map[string]any) (*core.Record, error) {
	record, err := txApp.FindFirstRecordByFilter("product_vulnerabilities", "product = {:product} && vulnerability = {:vulnerability} && affected_range = {:range} && fixed_version = {:fixed}", dbx.Params{"product": productID, "vulnerability": vulnerabilityID, "range": affectedRange, "fixed": fixedVersion})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(txApp, "product_vulnerabilities"))
		record.Set("product", productID)
		record.Set("vulnerability", vulnerabilityID)
		record.Set("affected_range", affectedRange)
		record.Set("fixed_version", fixedVersion)
		record.Set("matching_confidence", confidence)
	} else if err != nil {
		return nil, err
	}
	if confidenceRank(confidence) > confidenceRank(record.GetString("matching_confidence")) {
		record.Set("matching_confidence", confidence)
	}
	record.Set("source_reference", sourceReference)
	record.Set("metadata", metadata)
	if err := txApp.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func saveDebianFinding(txApp core.App, productID string, input sources.DebianFinding) (*core.Record, error) {
	record, err := txApp.FindFirstRecordByFilter("debian_findings", "product = {:product} && finding_id = {:finding} && release_name = {:release}", dbx.Params{"product": productID, "finding": input.FindingID, "release": input.Release})
	if errors.Is(err, sql.ErrNoRows) {
		record = core.NewRecord(mustCollection(txApp, "debian_findings"))
	} else if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(input)
	hash := sha256.Sum256(payload)
	record.Set("product", productID)
	record.Set("finding_id", input.FindingID)
	record.Set("cve_id", input.CVEID)
	record.Set("dsa_id", input.DSAID)
	record.Set("description", input.Description)
	record.Set("release_name", input.Release)
	record.Set("status", input.Status)
	record.Set("urgency", input.Urgency)
	record.Set("repositories", input.Repositories)
	record.Set("fixed_version", input.FixedVersion)
	record.Set("fixed_version_zero", input.FixedVersion == "0")
	record.Set("tracker_url", input.TrackerURL)
	record.Set("source_url", input.SourceURL)
	record.Set("source_time", mustDateTime(input.SourceTime))
	record.Set("payload_hash", hex.EncodeToString(hash[:]))
	if err := txApp.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Server) sourceProducts(productID, requiredField string) ([]*core.Record, error) {
	filter := "enabled = true"
	params := dbx.Params{}
	if productID != "" {
		filter += " && id = {:id}"
		params["id"] = productID
	}
	if requiredField != "" {
		filter += " && " + requiredField + " != ''"
	}
	return s.App.FindRecordsByFilter("products", filter, "name", 500, 0, params)
}

func sourceProductMatchData(record *core.Record) sources.ProductMatchData {
	return sources.ProductMatchData{
		ID: record.Id, Name: record.GetString("name"), Vendor: record.GetString("vendor"), CPE: record.GetString("cpe"),
		PURL: record.GetString("purl"), DebianSourcePackage: record.GetString("debian_source_package"), Metadata: metadataMap(record),
	}
}

func inventoryProduct(record *core.Record) inventory.Product {
	return inventory.Product{ID: record.Id, Name: record.GetString("name"), PackageNames: stringSlice(exportedField(record, "package_names")), DebianSourcePackage: record.GetString("debian_source_package")}
}

func metadataMap(record *core.Record) map[string]any {
	value := exportedField(record, "metadata")
	if result, ok := value.(map[string]any); ok {
		return result
	}
	result := map[string]any{}
	encoded, err := json.Marshal(value)
	if err == nil {
		_ = json.Unmarshal(encoded, &result)
	}
	return result
}

func stringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	default:
		return []string{}
	}
}

func (s *Server) sourceMetadata(productID string) map[string]any {
	record, err := s.App.FindFirstRecordByFilter("source_states", "source = 'github' && product_scope = {:scope}", dbx.Params{"scope": productID})
	if err != nil {
		return map[string]any{}
	}
	value := exportedField(record, "metadata")
	if result, ok := value.(map[string]any); ok {
		return result
	}
	return map[string]any{}
}

func metadataETag(metadata map[string]any) string {
	value, _ := metadata["etag"].(string)
	return value
}

func notifyResults(results []*upsertResult) []string {
	ids := make([]string, 0, len(results))
	for _, result := range results {
		if result != nil && result.Notify {
			ids = append(ids, result.Record.Id)
		}
	}
	return ids
}

func (s *Server) notifyPending(ids []string) {
	unique := map[string]bool{}
	for _, id := range ids {
		if unique[id] {
			continue
		}
		unique[id] = true
		if err := s.notifyUpdate(id); err != nil {
			s.App.Logger().Error("notification failed", "update", id, "error", notify.SafeError(err.Error()))
		}
	}
}

func debianSeverity(urgency string) string {
	switch urgency {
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

func sourceError(productID, source string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s %s: %w", source, productID, err)
}
