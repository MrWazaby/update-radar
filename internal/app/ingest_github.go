package app

import (
	"context"
	"errors"
	"time"

	"github.com/MrWazaby/update-radar/internal/version"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *Server) ingestGitHub(ctx context.Context, productID string) error {
	products, err := s.sourceProducts(productID, "repository_owner")
	if err != nil {
		return err
	}
	var errs []error
	for _, product := range products {
		if product.GetString("repository_name") == "" {
			continue
		}
		metadata := s.sourceMetadata(product.Id)
		result, err := s.GitHub.FetchReleases(ctx, product.Id, product.GetString("repository_owner"), product.GetString("repository_name"), metadataETag(metadata))
		if err != nil {
			_ = s.saveSourceState(s.App, "github", product.Id, "failed", err.Error(), nil)
			errs = append(errs, sourceError(product.Id, "github", err))
			continue
		}
		if metadata["etag"] == nil && result.ETag != "" {
			metadata["etag"] = result.ETag
		} else if result.ETag != "" {
			metadata["etag"] = result.ETag
		}
		if result.Remaining >= 0 {
			metadata["rate_limit_remaining"] = result.Remaining
		}
		if !result.Reset.IsZero() {
			metadata["rate_limit_reset"] = result.Reset.UTC().Format(time.RFC3339)
		}
		if result.NotModified {
			if err := s.saveSourceState(s.App, "github", product.Id, "healthy", "", metadata); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		var pending []string
		err = s.App.RunInTransaction(func(txApp core.App) error {
			for _, item := range result.Releases {
				audience, err := releaseAudience(txApp, product.Id, item.Prerelease)
				if err != nil {
					return err
				}
				release, err := saveRelease(txApp, item)
				if err != nil {
					return err
				}
				if audience == 0 {
					continue
				}
				previous, err := previousReleaseVersion(txApp, product, release)
				if err != nil {
					return err
				}
				result, err := s.upsertUpdate(txApp, upsertInput{
					ProductID: product.Id, RelatedReleaseID: release.Id, Title: product.GetString("name") + " " + item.Normalized + " release",
					PreviousVersion: previous, TargetVersion: item.Normalized, Kind: "release", Severity: "unknown",
					Source: "github", SourceID: item.SourceID, Confidence: "high", Prerelease: item.Prerelease,
					Evidence: Evidence{Kind: "release", Source: "github", SourceID: item.SourceID, Title: item.Title, URL: item.URL, Confidence: "high", Summary: item.Notes, FixedVersion: item.Normalized, SourceTime: item.PublishedAt.UTC().Format(time.RFC3339), PayloadHash: item.PayloadHash},
				})
				if err != nil {
					return err
				}
				if result.Notify {
					pending = append(pending, result.Record.Id)
				}
			}
			return nil
		})
		if err != nil {
			_ = s.saveSourceState(s.App, "github", product.Id, "failed", err.Error(), nil)
			errs = append(errs, sourceError(product.Id, "github", err))
			continue
		}
		if err := s.saveSourceState(s.App, "github", product.Id, "healthy", "", metadata); err != nil {
			errs = append(errs, err)
		}
		s.notifyPending(pending)
	}
	return errors.Join(errs...)
}

func releaseAudience(txApp core.App, productID string, prerelease bool) (int, error) {
	subscriptions, err := txApp.FindRecordsByFilter("subscriptions", "product = {:product} && enabled = true", "", 1000, 0, dbx.Params{"product": productID})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, subscription := range subscriptions {
		if prerelease && !subscription.GetBool("include_prereleases") {
			continue
		}
		count++
	}
	return count, nil
}

func previousReleaseVersion(txApp core.App, product *core.Record, current *core.Record) (string, error) {
	releases, err := txApp.FindRecordsByFilter("releases", "product = {:product}", "-published", 500, 0, dbx.Params{"product": product.Id})
	if err != nil {
		return "", err
	}
	currentVersion := current.GetString("normalized_version")
	best := ""
	for _, candidate := range releases {
		if candidate.Id == current.Id {
			continue
		}
		candidateVersion := candidate.GetString("normalized_version")
		comparison, err := version.Compare(candidateVersion, currentVersion, version.Ecosystem(product.GetString("ecosystem")))
		if err != nil || comparison >= 0 {
			continue
		}
		if best == "" {
			best = candidateVersion
			continue
		}
		newer, err := version.IsNewer(candidateVersion, best, version.Ecosystem(product.GetString("ecosystem")))
		if err == nil && newer {
			best = candidateVersion
		}
	}
	return best, nil
}

func (s *Server) backfillReleases(txApp core.App, userID, productID string) error {
	product, err := accessibleProduct(txApp, productID, userID)
	if err != nil {
		return err
	}
	subscription, err := subscriptionFor(txApp, userID, productID)
	if err != nil {
		return err
	}
	releases, err := txApp.FindRecordsByFilter("releases", "product = {:product}", "published", 500, 0, dbx.Params{"product": productID})
	if err != nil {
		return err
	}
	for _, release := range releases {
		if release.GetBool("draft") || release.GetBool("prerelease") && !subscription.GetBool("include_prereleases") {
			continue
		}
		if !baselineAllows(subscription.GetString("baseline_version"), release.GetString("normalized_version"), product.GetString("ecosystem")) {
			continue
		}
		previous, err := previousReleaseVersion(txApp, product, release)
		if err != nil {
			return err
		}
		_, err = s.upsertUpdate(txApp, upsertInput{
			ProductID: productID, RelatedReleaseID: release.Id, Title: product.GetString("name") + " " + release.GetString("normalized_version") + " release",
			PreviousVersion: previous, TargetVersion: release.GetString("normalized_version"), Kind: "release", Severity: "unknown",
			Source: release.GetString("source"), SourceID: release.GetString("source_id"), Confidence: "high", Prerelease: release.GetBool("prerelease"),
			Evidence: Evidence{Kind: "release", Source: release.GetString("source"), SourceID: release.GetString("source_id"), Title: release.GetString("title"), URL: release.GetString("url"), Confidence: "high", Summary: release.GetString("notes"), FixedVersion: release.GetString("normalized_version"), SourceTime: formatDate(release, "published"), PayloadHash: release.GetString("payload_hash")},
		})
		if err != nil {
			return err
		}
	}
	return nil
}
