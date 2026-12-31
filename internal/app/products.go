package app

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/MrWazaby/update-radar/internal/notify"
	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/MrWazaby/update-radar/internal/version"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type productInput struct {
	Name                string   `json:"name"`
	Vendor              string   `json:"vendor"`
	Description         string   `json:"description"`
	Homepage            string   `json:"homepage"`
	RepositoryOwner     string   `json:"repository_owner"`
	RepositoryName      string   `json:"repository_name"`
	PackageNames        []string `json:"package_names"`
	DebianSourcePackage string   `json:"debian_source_package"`
	CPE                 string   `json:"cpe"`
	PURL                string   `json:"purl"`
	Ecosystem           string   `json:"ecosystem"`
	CVEIDs              []string `json:"cve_ids"`
	BaselineVersion     string   `json:"baseline_version"`
	DebianRelease       string   `json:"debian_release"`
}

var (
	productRepoPart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	productCVEID    = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)
	slugPattern     = regexp.MustCompile(`[^a-z0-9]+`)
)

func (s *Server) handleProducts(e *core.RequestEvent) error {
	records, err := s.App.FindRecordsByFilter("products", "enabled = true && (owner = '' || owner = {:user})", "name", 500, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	subscriptions, err := s.App.FindRecordsByFilter("subscriptions", "user = {:user}", "", 1000, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	byProduct := map[string]*core.Record{}
	for _, subscription := range subscriptions {
		byProduct[subscription.GetString("product")] = subscription
	}
	reviewCounts := map[string]int{}
	reviews, err := s.App.FindRecordsByFilter("product_vulnerabilities", "matching_confidence = 'low'", "", 1000, 0)
	if err != nil {
		return s.internalError(e, err)
	}
	for _, review := range reviews {
		reviewCounts[review.GetString("product")]++
	}
	result := make([]map[string]any, 0, len(records))
	for _, record := range records {
		item := productDTO(record, byProduct[record.Id])
		item["review_count"] = reviewCounts[record.Id]
		result = append(result, item)
	}
	return e.JSON(http.StatusOK, map[string]any{"products": result, "total": len(result)})
}

func (s *Server) handleDiscoverProducts(e *core.RequestEvent) error {
	query := strings.TrimSpace(e.Request.URL.Query().Get("q"))
	if query == "" {
		return e.BadRequestError("Enter a search query.", nil)
	}
	if len(query) > 200 {
		return e.BadRequestError("Search query must not exceed 200 characters.", nil)
	}
	var githubResults []sources.RepositoryCandidate
	var debianResults []sources.DebianPackageCandidate
	var githubErr, debianErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		githubResults, githubErr = s.GitHub.SearchRepositories(e.Request.Context(), query, 8)
	}()
	go func() {
		defer wg.Done()
		debianResults, debianErr = s.Debian.SearchPackages(e.Request.Context(), query, 8)
	}()
	wg.Wait()
	if githubErr == nil {
		var releasesWg sync.WaitGroup
		for index := range githubResults {
			releasesWg.Add(1)
			go func(candidate *sources.RepositoryCandidate) {
				defer releasesWg.Done()
				tag, published, err := s.GitHub.FetchLatestRelease(e.Request.Context(), candidate.Owner, candidate.Name)
				if err != nil || tag == "" {
					return
				}
				candidate.LatestVersion = tag
				candidate.ReleaseDate = published.Format(time.RFC3339)
			}(&githubResults[index])
		}
		releasesWg.Wait()
	}
	if githubErr != nil && debianErr != nil {
		return e.JSON(http.StatusBadGateway, map[string]any{
			"code":    http.StatusBadGateway,
			"message": "Live product search is unavailable right now. Try again shortly.",
			"data":    map[string]any{},
		})
	}
	if githubResults == nil {
		githubResults = []sources.RepositoryCandidate{}
	}
	if debianResults == nil {
		debianResults = []sources.DebianPackageCandidate{}
	}
	return e.JSON(http.StatusOK, map[string]any{
		"github": map[string]any{"results": githubResults, "error": discoverErrorString(githubErr)},
		"debian": map[string]any{"results": debianResults, "error": discoverErrorString(debianErr)},
		"total":  len(githubResults) + len(debianResults),
	})
}

func discoverErrorString(err error) string {
	if err == nil {
		return ""
	}
	return notify.SafeError(err.Error())
}

func productDTO(record *core.Record, subscription *core.Record) map[string]any {
	return map[string]any{
		"id":                     record.Id,
		"name":                   record.GetString("name"),
		"slug":                   record.GetString("slug"),
		"vendor":                 record.GetString("vendor"),
		"description":            record.GetString("description"),
		"homepage":               record.GetString("homepage"),
		"repository_owner":       record.GetString("repository_owner"),
		"repository_name":        record.GetString("repository_name"),
		"package_names":          exportedField(record, "package_names"),
		"debian_source_package":  record.GetString("debian_source_package"),
		"cpe":                    record.GetString("cpe"),
		"purl":                   record.GetString("purl"),
		"ecosystem":              record.GetString("ecosystem"),
		"custom":                 record.GetString("owner") != "",
		"vulnerability_matching": exportedField(record, "vulnerability_matching"),
		"cve_ids":                metadataCVEIDs(record),
		"created":                formatDate(record, "created"),
		"updated":                formatDate(record, "updated"),
		"subscription":           subscriptionDTO(subscription),
	}
}

func metadataCVEIDs(record *core.Record) []string {
	metadata, ok := exportedField(record, "metadata").(map[string]any)
	if !ok {
		return []string{}
	}
	value, ok := metadata["cve_ids"].([]any)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(value))
	for _, item := range value {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func subscriptionDTO(record *core.Record) any {
	if record == nil {
		return nil
	}
	return map[string]any{
		"id":                     record.Id,
		"enabled":                record.GetBool("enabled"),
		"include_prereleases":    record.GetBool("include_prereleases"),
		"release_notifications":  record.GetBool("release_notifications"),
		"security_notifications": record.GetBool("security_notifications"),
		"baseline_version":       record.GetString("baseline_version"),
		"current_version":        record.GetString("current_version"),
		"ignore_terms":           record.GetString("ignore_terms"),
		"debian_release":         record.GetString("debian_release"),
		"created":                formatDate(record, "created"),
		"updated":                formatDate(record, "updated"),
	}
}

func (s *Server) handleSubscribe(e *core.RequestEvent) error {
	product, err := accessibleProduct(s.App, e.Request.PathValue("id"), e.Auth.Id)
	if err != nil {
		return e.NotFoundError("Product not found.", nil)
	}
	var body struct {
		Enabled               *bool   `json:"enabled"`
		IncludePrereleases    *bool   `json:"include_prereleases"`
		ReleaseNotifications  *bool   `json:"release_notifications"`
		SecurityNotifications *bool   `json:"security_notifications"`
		BaselineVersion       *string `json:"baseline_version"`
		CurrentVersion        *string `json:"current_version"`
		IgnoreTerms           *string `json:"ignore_terms"`
		DebianRelease         *string `json:"debian_release"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid subscription settings.", nil)
	}
	if body.IgnoreTerms != nil && len(strings.TrimSpace(*body.IgnoreTerms)) > 500 {
		return e.BadRequestError("Ignore terms must not exceed 500 characters.", nil)
	}
	var subscription *core.Record
	err = s.App.RunInTransaction(func(txApp core.App) error {
		record, err := subscriptionFor(txApp, e.Auth.Id, product.Id)
		isNew := errors.Is(err, sql.ErrNoRows)
		if isNew {
			record = core.NewRecord(mustCollection(txApp, "subscriptions"))
			record.Set("user", e.Auth.Id)
			record.Set("product", product.Id)
			record.Set("enabled", true)
			record.Set("include_prereleases", false)
			record.Set("release_notifications", true)
			record.Set("security_notifications", true)
		} else if err != nil {
			return err
		}
		setBoolIfProvided(record, "enabled", body.Enabled)
		setBoolIfProvided(record, "include_prereleases", body.IncludePrereleases)
		setBoolIfProvided(record, "release_notifications", body.ReleaseNotifications)
		setBoolIfProvided(record, "security_notifications", body.SecurityNotifications)
		if body.BaselineVersion != nil {
			record.Set("baseline_version", strings.TrimSpace(*body.BaselineVersion))
		} else if isNew {
			record.Set("baseline_version", latestReleaseVersion(txApp, product))
		}
		if body.CurrentVersion != nil {
			record.Set("current_version", strings.TrimSpace(*body.CurrentVersion))
		}
		if body.DebianRelease != nil {
			record.Set("debian_release", strings.TrimSpace(*body.DebianRelease))
		}
		if record.GetString("baseline_version") != "" && record.GetString("current_version") == "" {
			record.Set("current_version", record.GetString("baseline_version"))
		}
		ignoreTermsChanged := false
		if body.IgnoreTerms != nil {
			normalized := strings.TrimSpace(*body.IgnoreTerms)
			if record.GetString("ignore_terms") != normalized {
				ignoreTermsChanged = true
			}
			record.Set("ignore_terms", normalized)
		}
		if err := txApp.Save(record); err != nil {
			return err
		}
		subscription = record
		if ignoreTermsChanged {
			if err := pruneIgnoredUpdateStates(txApp, e.Auth.Id, product, record.GetString("ignore_terms")); err != nil {
				return err
			}
		}
		if err := ensureProductStates(txApp, e.Auth.Id, product.Id); err != nil {
			return err
		}
		return s.backfillReleases(txApp, e.Auth.Id, product.Id)
	})
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"product": productDTO(product, subscription), "subscription": subscriptionDTO(subscription)})
}

func matchesDebianRelease(update *core.Record, release string) bool {
	release = strings.TrimSpace(strings.ToLower(release))
	if release == "" {
		return true
	}
	evidence := evidenceFromRecord(update)
	hasDebianEvidence := false
	for _, item := range evidence {
		if item.Source != "debian" && item.Kind != "debian" {
			continue
		}
		hasDebianEvidence = true
		if strings.EqualFold(strings.TrimSpace(item.Release), release) {
			return true
		}
	}
	return !hasDebianEvidence
}

func parseIgnoreTerms(raw string) []string {
	parts := strings.Split(raw, ",")
	terms := make([]string, 0, len(parts))
	for _, part := range parts {
		term := strings.ToLower(strings.TrimSpace(part))
		if term != "" {
			terms = append(terms, term)
		}
	}
	return terms
}

func matchesIgnoreTerms(targetVersion, title string, terms []string) bool {
	if len(terms) == 0 {
		return false
	}
	haystack := strings.ToLower(targetVersion + " " + title)
	for _, term := range terms {
		if strings.Contains(haystack, term) {
			return true
		}
	}
	return false
}

func pruneIgnoredUpdateStates(txApp core.App, userID string, product *core.Record, rawTerms string) error {
	terms := parseIgnoreTerms(rawTerms)
	if len(terms) == 0 {
		return nil
	}
	updateRecords, err := txApp.FindRecordsByFilter("updates", "product = {:product}", "", 0, 0, dbx.Params{"product": product.Id})
	if err != nil {
		return err
	}
	for _, update := range updateRecords {
		if !matchesIgnoreTerms(update.GetString("target_version"), update.GetString("title"), terms) {
			continue
		}
		states, err := txApp.FindRecordsByFilter("update_states", "user = {:user} && update = {:update} && status = 'to_check'", "", 0, 0, dbx.Params{"user": userID, "update": update.Id})
		if err != nil {
			return err
		}
		for _, state := range states {
			history, err := txApp.FindRecordsByFilter("status_history", "user = {:user} && update = {:update}", "", 0, 0, dbx.Params{"user": userID, "update": update.Id})
			if err != nil {
				return err
			}
			for _, item := range history {
				if err := txApp.Delete(item); err != nil {
					return err
				}
			}
			if err := txApp.Delete(state); err != nil {
				return err
			}
		}
	}
	return nil
}

func setBoolIfProvided(record *core.Record, field string, value *bool) {
	if value != nil {
		record.Set(field, *value)
	}
}

func (s *Server) handleBumpVersion(e *core.RequestEvent) error {
	product, err := accessibleProduct(s.App, e.Request.PathValue("id"), e.Auth.Id)
	if err != nil {
		return e.NotFoundError("Product not found.", nil)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid version bump request.", nil)
	}
	newVersion := strings.TrimSpace(body.Version)
	if newVersion == "" || len(newVersion) > 255 {
		return e.BadRequestError("Version must contain 1 to 255 characters.", nil)
	}
	subscription, err := subscriptionFor(s.App, e.Auth.Id, product.Id)
	if err != nil {
		return e.NotFoundError("Subscription not found.", nil)
	}
	ecosystem := product.GetString("ecosystem")
	if _, err := version.Compare(newVersion, newVersion, version.Ecosystem(ecosystem)); err != nil {
		return e.BadRequestError("Invalid version format for this product's ecosystem.", nil)
	}
	err = s.App.RunInTransaction(func(txApp core.App) error {
		subscription.Set("current_version", newVersion)
		subscription.Set("baseline_version", newVersion)
		if err := txApp.Save(subscription); err != nil {
			return err
		}
		updateRecords, err := txApp.FindRecordsByFilter("updates", "product = {:product} && target_version != ''", "", 0, 0, dbx.Params{"product": product.Id})
		if err != nil {
			return err
		}
		for _, update := range updateRecords {
			target := strings.TrimSpace(update.GetString("target_version"))
			if target == "" {
				continue
			}
			comparison, err := version.Compare(target, newVersion, version.Ecosystem(ecosystem))
			if err != nil || comparison > 0 {
				continue
			}
			state, err := txApp.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": e.Auth.Id, "update": update.Id})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && state.GetString("status") == string(updates.WontDo) {
				continue
			}
			if _, err := applyUpdateState(txApp, e.Auth.Id, update, string(updates.Done), "Resolved by version bump to "+newVersion); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"product": productDTO(product, subscription), "subscription": subscriptionDTO(subscription)})
}

func (s *Server) handleUnsubscribe(e *core.RequestEvent) error {
	product, err := accessibleProduct(s.App, e.Request.PathValue("id"), e.Auth.Id)
	if err != nil {
		return e.NotFoundError("Product not found.", nil)
	}
	subscription, err := subscriptionFor(s.App, e.Auth.Id, product.Id)
	if errors.Is(err, sql.ErrNoRows) {
		return e.NotFoundError("Subscription not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	if err := s.App.Delete(subscription); err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCreateProduct(e *core.RequestEvent) error {
	var input productInput
	if err := e.BindBody(&input); err != nil {
		return e.BadRequestError("Invalid custom product.", nil)
	}
	if err := validateProductInput(&input); err != nil {
		return e.BadRequestError(err.Error(), nil)
	}
	var created *core.Record
	var subscription *core.Record
	var err error
	err = s.App.RunInTransaction(func(txApp core.App) error {
		record := core.NewRecord(mustCollection(txApp, "products"))
		applyProductInput(record, &input)
		record.Set("owner", e.Auth.Id)
		record.Set("enabled", true)
		record.Set("slug", uniqueProductSlug(input.Name, e.Auth.Id))
		if err := txApp.Save(record); err != nil {
			return err
		}
		created = record
		subscription, err = ensureSubscription(txApp, e.Auth.Id, record.Id)
		if err != nil {
			return err
		}
		baseline := strings.TrimSpace(input.BaselineVersion)
		if baseline == "" {
			baseline = latestReleaseVersion(txApp, record)
		}
		subscription.Set("baseline_version", baseline)
		if baseline != "" && subscription.GetString("current_version") == "" {
			subscription.Set("current_version", baseline)
		}
		if release := strings.TrimSpace(input.DebianRelease); release != "" {
			subscription.Set("debian_release", release)
		}
		return txApp.Save(subscription)
	})
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusCreated, productDTO(created, subscription))
}

func (s *Server) handleUpdateProduct(e *core.RequestEvent) error {
	record, err := s.App.FindFirstRecordByFilter("products", "id = {:id} && owner = {:user}", dbx.Params{"id": e.Request.PathValue("id"), "user": e.Auth.Id})
	if err != nil {
		return e.NotFoundError("Custom product not found.", nil)
	}
	var input productInput
	if err := e.BindBody(&input); err != nil {
		return e.BadRequestError("Invalid custom product.", nil)
	}
	if err := validateProductInput(&input); err != nil {
		return e.BadRequestError(err.Error(), nil)
	}
	applyProductInput(record, &input)
	if err := s.App.Save(record); err != nil {
		return s.internalError(e, err)
	}
	subscription, _ := subscriptionFor(s.App, e.Auth.Id, record.Id)
	return e.JSON(http.StatusOK, productDTO(record, subscription))
}

func (s *Server) handleDeleteProduct(e *core.RequestEvent) error {
	record, err := s.App.FindFirstRecordByFilter("products", "id = {:id} && owner = {:user}", dbx.Params{"id": e.Request.PathValue("id"), "user": e.Auth.Id})
	if err != nil {
		return e.NotFoundError("Custom product not found.", nil)
	}
	err = s.App.RunInTransaction(func(txApp core.App) error {
		packages, err := txApp.FindRecordsByFilter("host_packages", "matched_product = {:product}", "", 0, 0, dbx.Params{"product": record.Id})
		if err != nil {
			return err
		}
		for _, item := range packages {
			item.Set("matched_product", "")
			item.Set("match_confidence", "unmatched")
			if err := txApp.Save(item); err != nil {
				return err
			}
		}
		return txApp.Delete(record)
	})
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, map[string]any{"ok": true})
}

func applyProductInput(record *core.Record, input *productInput) {
	record.Set("name", strings.TrimSpace(input.Name))
	record.Set("vendor", strings.TrimSpace(input.Vendor))
	record.Set("description", strings.TrimSpace(input.Description))
	record.Set("homepage", strings.TrimSpace(input.Homepage))
	record.Set("repository_owner", strings.TrimSpace(input.RepositoryOwner))
	record.Set("repository_name", strings.TrimSpace(input.RepositoryName))
	record.Set("package_names", input.PackageNames)
	record.Set("debian_source_package", strings.TrimSpace(input.DebianSourcePackage))
	record.Set("cpe", strings.TrimSpace(input.CPE))
	record.Set("purl", strings.TrimSpace(input.PURL))
	record.Set("ecosystem", input.Ecosystem)
	record.Set("vulnerability_matching", map[string]any{"keyword": strings.TrimSpace(input.Name)})
	record.Set("metadata", map[string]any{"cve_ids": input.CVEIDs})
}

func validateProductInput(input *productInput) error {
	input.Name = strings.TrimSpace(input.Name)
	input.Ecosystem = strings.TrimSpace(input.Ecosystem)
	if input.Name == "" || len(input.Name) > 120 {
		return errors.New("Product name must contain 1 to 120 characters.")
	}
	if input.Ecosystem == "" {
		input.Ecosystem = "semver"
	}
	if input.Ecosystem != "semver" && input.Ecosystem != "debian" {
		return errors.New("Ecosystem must be semver or debian.")
	}
	if len(input.Vendor) > 120 || len(input.Description) > 5000 || len(input.DebianSourcePackage) > 255 || len(input.CPE) > 1000 || len(input.PURL) > 1000 {
		return errors.New("One or more product fields are too long.")
	}
	if len(input.BaselineVersion) > 255 {
		return errors.New("Baseline version must not exceed 255 characters.")
	}
	if input.Homepage != "" {
		parsed, err := url.ParseRequestURI(input.Homepage)
		if err != nil || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" {
			return errors.New("Homepage must be a valid HTTP(S) URL without credentials.")
		}
	}
	if (input.RepositoryOwner == "") != (input.RepositoryName == "") {
		return errors.New("GitHub repository owner and name must be provided together.")
	}
	if input.RepositoryOwner != "" && (!productRepoPart.MatchString(input.RepositoryOwner) || !productRepoPart.MatchString(input.RepositoryName)) {
		return errors.New("GitHub repository owner or name is invalid.")
	}
	if len(input.PackageNames) > 50 {
		return errors.New("A custom product can contain at most 50 package names.")
	}
	for index, name := range input.PackageNames {
		input.PackageNames[index] = strings.TrimSpace(name)
		if input.PackageNames[index] == "" || len(input.PackageNames[index]) > 255 {
			return fmt.Errorf("Package name %d is invalid.", index+1)
		}
	}
	if len(input.CVEIDs) > 100 {
		return errors.New("Explicit CVE mappings are limited to 100 entries.")
	}
	for _, identifier := range input.CVEIDs {
		if !productCVEID.MatchString(identifier) {
			return errors.New("Explicit CVE mappings contain an invalid CVE ID.")
		}
	}
	return nil
}

func uniqueProductSlug(name, userID string) string {
	base := strings.Trim(slugPattern.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "product"
	}
	if len(base) > 80 {
		base = base[:80]
	}
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	prefix := userID
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return fmt.Sprintf("%s-%s-%s", base, prefix, hex.EncodeToString(random))
}
