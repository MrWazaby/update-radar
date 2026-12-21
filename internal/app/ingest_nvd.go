package app

import (
	"context"
	"errors"
	"time"

	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) ingestNVD(ctx context.Context, productID string) error {
	products, err := s.sourceProducts(productID, "")
	if err != nil {
		return err
	}
	var errs []error
	for index, product := range products {
		if index > 0 && s.Config.NVDRequestDelay > 0 {
			if err := sleepContext(ctx, s.Config.NVDRequestDelay); err != nil {
				return err
			}
		}
		keyword := vulnerabilityKeyword(product)
		vulnerabilities, err := s.NVD.FetchCVEs(ctx, keyword)
		if err != nil {
			_ = s.saveSourceState(s.App, "nvd", product.Id, "failed", err.Error(), nil)
			errs = append(errs, sourceError(product.Id, "nvd", err))
			continue
		}
		var pending []string
		err = s.App.RunInTransaction(func(txApp core.App) error {
			for _, item := range vulnerabilities {
				vulnerability, err := saveVulnerability(txApp, item)
				if err != nil {
					return err
				}
				confidence, matched, affectedRange, fixedVersion := sources.MatchVulnerabilityDetails(sourceProductMatchData(product), item, true)
				if !matched {
					continue
				}
				method := "structured"
				if confidence == "low" {
					method = "keyword"
				}
				mapping, err := saveProductVulnerability(txApp, product.Id, vulnerability.Id, affectedRange, fixedVersion, confidence, item.SourceURL, map[string]any{"match_method": method, "keyword": keyword})
				if err != nil {
					return err
				}
				if confidence == "low" {
					continue
				}
				result, err := s.upsertUpdate(txApp, upsertInput{
					ProductID: product.Id, Title: product.GetString("name") + " " + item.CVEID,
					TargetVersion: fixedVersion, Kind: "security", Severity: normalizeSeverity(item.Severity),
					Source: "nvd", SourceID: item.CVEID, Confidence: confidence,
					Evidence:        Evidence{Kind: "cve", Source: "nvd", SourceID: item.CVEID, Title: item.CVEID, URL: item.SourceURL, Confidence: confidence, Summary: item.Summary, AffectedRange: affectedRange, FixedVersion: fixedVersion, SourceTime: item.ModifiedAt.UTC().Format(time.RFC3339)},
					VulnerabilityID: vulnerability.Id, VulnerabilityConfidence: confidence, SourceReference: mapping.GetString("source_reference"),
				})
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
			_ = s.saveSourceState(s.App, "nvd", product.Id, "failed", err.Error(), nil)
			errs = append(errs, sourceError(product.Id, "nvd", err))
			continue
		}
		metadata := map[string]any{"keyword": keyword, "last_item_count": len(vulnerabilities)}
		if err := s.saveSourceState(s.App, "nvd", product.Id, "healthy", "", metadata); err != nil {
			errs = append(errs, err)
		}
		s.notifyPending(pending)
	}
	return errors.Join(errs...)
}

func vulnerabilityKeyword(record *core.Record) string {
	value := exportedField(record, "vulnerability_matching")
	if metadata, ok := value.(map[string]any); ok {
		if keyword, ok := metadata["keyword"].(string); ok && keyword != "" {
			return keyword
		}
	}
	return record.GetString("name")
}

func normalizeSeverity(value string) string {
	switch value {
	case "critical", "high", "medium", "low":
		return value
	default:
		return "unknown"
	}
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
