package app

import (
	"fmt"

	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) recomputeApplicabilityTx(txApp core.App, productID string) ([]string, error) {
	product, err := txApp.FindRecordById("products", productID)
	if err != nil {
		return nil, err
	}
	packages, err := txApp.FindRecordsByFilter("host_packages", "matched_product = {:product}", "", 0, 0, dbx.Params{"product": productID})
	if err != nil {
		return nil, err
	}
	mappings, err := txApp.FindRecordsByFilter("product_vulnerabilities", "product = {:product}", "", 0, 0, dbx.Params{"product": productID})
	if err != nil {
		return nil, err
	}
	pending := map[string]bool{}
	for _, item := range packages {
		host, err := txApp.FindRecordById("hosts", item.GetString("host"))
		if err != nil {
			return nil, err
		}
		status := "unknown"
		note := "No vulnerability mapping is available for this package."
		fixedVersion := ""
		for _, mapping := range mappings {
			confidence := mapping.GetString("matching_confidence")
			mappedFixed := mapping.GetString("fixed_version")
			mappedRange := mapping.GetString("affected_range")
			if confidence == "low" {
				status = reviewStatus(status, "review")
				note = "The product mapping is keyword-only and requires review."
				continue
			}
			if mappedFixed == "" && mappedRange == "" || mappedFixed == "0" && mappedRange == "" {
				status = reviewStatus(status, "review")
				if mappedFixed == "0" {
					note = "Debian reports fixed_version: 0 (no fixed version); repository versions are not treated as fixes."
				} else {
					note = "No affected range or fixed version is available; applicability requires review."
				}
				continue
			}
			affected, err := updates.Applicable(item.GetString("installed_version"), mappedRange, mappedFixed, product.GetString("ecosystem"))
			if err != nil {
				status = reviewStatus(status, "review")
				note = "The installed version could not be compared with the source range; review manually."
				continue
			}
			if affected {
				status = "affected"
				note = "The installed version matches the source affected range and is older than the fixed version."
				if mappedFixed != "" && mappedFixed != "0" {
					fixedVersion = mappedFixed
				}
				vulnerability, err := txApp.FindRecordById("vulnerabilities", mapping.GetString("vulnerability"))
				if err != nil {
					return nil, err
				}
				result, err := s.upsertUpdate(txApp, applicabilityUpdateInput(product, item, mapping, vulnerability))
				if err != nil {
					return nil, err
				}
				if err := ensureState(txApp, host.GetString("user"), result.Record.Id); err != nil {
					return nil, err
				}
				if result.Notify {
					pending[result.Record.Id] = true
				}
			} else if status != "affected" && status != "review" {
				status = "not_affected"
				note = "The installed version does not match the affected range or already contains the fixed version."
			}
		}
		item.Set("affected", status == "affected")
		item.Set("applicability_status", status)
		item.Set("applicability_note", note)
		item.Set("fixed_version", fixedVersion)
		if err := txApp.Save(item); err != nil {
			return nil, err
		}
	}
	ids := make([]string, 0, len(pending))
	for id := range pending {
		ids = append(ids, id)
	}
	return ids, nil
}

func reviewStatus(current, candidate string) string {
	if current == "affected" {
		return current
	}
	return candidate
}

func normalizeSeverity(value string) string {
	switch value {
	case "critical", "high", "medium", "low":
		return value
	default:
		return "unknown"
	}
}

func applicabilityUpdateInput(product, item, mapping, vulnerability *core.Record) upsertInput {
	metadata := metadataMap(mapping)
	source := vulnerability.GetString("source")
	sourceID := vulnerability.GetString("cve_id")
	kind := "cve"
	if release, _ := metadata["release"].(string); release != "" {
		sourceID += ":" + release
		kind = "debian"
	}
	fixedVersion := mapping.GetString("fixed_version")
	targetVersion := fixedVersion
	if targetVersion == "0" {
		targetVersion = ""
	}
	confidence := mapping.GetString("matching_confidence")
	input := upsertInput{
		ProductID: product.Id, Title: product.GetString("name") + " " + vulnerability.GetString("cve_id"),
		TargetVersion: targetVersion, Kind: "security", Severity: normalizeSeverity(vulnerability.GetString("severity")),
		Source: source, SourceID: sourceID, Confidence: confidence,
		Evidence:        Evidence{Kind: kind, Source: source, SourceID: vulnerability.GetString("cve_id"), Title: vulnerability.GetString("cve_id"), URL: mapping.GetString("source_reference"), Confidence: confidence, Summary: vulnerability.GetString("summary"), AffectedRange: mapping.GetString("affected_range"), FixedVersion: fixedVersion, SourceTime: formatDate(vulnerability, "modified")},
		VulnerabilityID: vulnerability.Id, VulnerabilityConfidence: confidence, SourceReference: mapping.GetString("source_reference"),
	}
	if release, _ := metadata["release"].(string); release != "" {
		input.Evidence.Release = release
		input.Evidence.Status, _ = metadata["status"].(string)
		input.Evidence.Urgency, _ = metadata["urgency"].(string)
		if repositories, ok := metadata["repositories"].(map[string]any); ok {
			input.Evidence.Repositories = map[string]string{}
			for name, value := range repositories {
				input.Evidence.Repositories[name] = fmt.Sprint(value)
			}
		}
		if sourceTime, _ := metadata["source_time"].(string); sourceTime != "" {
			input.Evidence.SourceTime = sourceTime
		}
	}
	return input
}
