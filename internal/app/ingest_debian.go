package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) ingestDebian(ctx context.Context, productID string) error {
	findings, err := s.Debian.Fetch(ctx)
	if err != nil {
		return err
	}
	byPackage := map[string][]sources.DebianFinding{}
	for _, finding := range findings {
		byPackage[finding.SourcePackage] = append(byPackage[finding.SourcePackage], finding)
	}
	products, err := s.sourceProducts(productID, "debian_source_package")
	if err != nil {
		return err
	}
	var errs []error
	for _, product := range products {
		matched := byPackage[product.GetString("debian_source_package")]
		var pending []string
		err = s.App.RunInTransaction(func(txApp core.App) error {
			for _, item := range matched {
				finding, err := saveDebianFinding(txApp, product.Id, item)
				if err != nil {
					return err
				}
				if item.Status == "not-affected" {
					continue
				}
				var vulnerability *core.Record
				var mapping *core.Record
				if item.CVEID != "" {
					raw, _ := json.Marshal(item)
					vulnerability, err = saveVulnerability(txApp, sources.Vulnerability{
						CVEID: item.CVEID, Summary: item.Description, PublishedAt: item.SourceTime, ModifiedAt: item.SourceTime,
						Severity: debianSeverity(item.Urgency), References: []string{item.TrackerURL}, Source: "debian",
						SourceURL: item.TrackerURL, Raw: raw,
					})
					if err != nil {
						return err
					}
					mapping, err = saveProductVulnerability(txApp, product.Id, vulnerability.Id, "", item.FixedVersion, "high", item.TrackerURL, map[string]any{
						"release": item.Release, "status": item.Status, "urgency": item.Urgency, "repositories": item.Repositories,
						"source_time": item.SourceTime.UTC().Format(time.RFC3339), "fixed_version_zero": item.FixedVersion == "0",
					})
					if err != nil {
						return err
					}
				}
				targetVersion := item.FixedVersion
				if targetVersion == "0" {
					targetVersion = ""
				}
				input := upsertInput{
					ProductID: product.Id, Title: product.GetString("name") + " " + item.FindingID + " (" + item.Release + ")",
					TargetVersion: targetVersion, Kind: "security", Severity: debianSeverity(item.Urgency),
					Source: "debian", SourceID: item.FindingID + ":" + item.Release, Confidence: "high", DebianFindingID: finding.Id,
					Evidence: Evidence{Kind: "debian", Source: "debian", SourceID: item.FindingID, Title: item.FindingID, URL: item.TrackerURL, Confidence: "high", Summary: item.Description, FixedVersion: item.FixedVersion, Release: item.Release, Status: item.Status, Urgency: item.Urgency, Repositories: item.Repositories, SourceTime: item.SourceTime.UTC().Format(time.RFC3339)},
				}
				if vulnerability != nil {
					input.VulnerabilityID = vulnerability.Id
					input.VulnerabilityConfidence = "high"
					input.SourceReference = mapping.GetString("source_reference")
				}
				result, err := s.upsertUpdate(txApp, input)
				if err != nil {
					return err
				}
				if result.Notify {
					pending = append(pending, result.Record.Id)
				}
			}
			ids, err := s.recomputeApplicabilityTx(txApp, product.Id)
			pending = append(pending, ids...)
			return err
		})
		if err != nil {
			_ = s.saveSourceState(s.App, "debian", product.Id, "failed", err.Error(), nil)
			errs = append(errs, sourceError(product.Id, "debian", err))
			continue
		}
		metadata := map[string]any{"source_package": product.GetString("debian_source_package"), "last_item_count": len(matched)}
		if len(matched) > 0 {
			metadata["source_time"] = matched[0].SourceTime.UTC().Format(time.RFC3339)
		}
		if err := s.saveSourceState(s.App, "debian", product.Id, "healthy", "", metadata); err != nil {
			errs = append(errs, err)
		}
		s.notifyPending(pending)
	}
	return errors.Join(errs...)
}
