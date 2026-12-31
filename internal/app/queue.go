package app

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/MrWazaby/update-radar/internal/updates"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type HostImpact struct {
	HostID              string `json:"host_id"`
	DisplayName         string `json:"display_name"`
	InstalledVersion    string `json:"installed_version"`
	Affected            bool   `json:"affected"`
	ApplicabilityStatus string `json:"applicability_status"`
	ApplicabilityNote   string `json:"applicability_note"`
	Confidence          string `json:"confidence"`
	ReportGenerated     string `json:"report_generated"`
	LastImport          string `json:"last_import"`
}

type userAccess struct {
	products        map[string]*core.Record
	productIDs      map[string]bool
	subscribed      map[string]bool
	currentVersions map[string]string
	ignoreTerms     map[string][]string
	debianRelease   map[string]string
	hosts           []*core.Record
	hostsByProduct  map[string][]HostImpact
}

func loadUserAccess(app core.App, userID string) (*userAccess, error) {
	access := &userAccess{products: map[string]*core.Record{}, productIDs: map[string]bool{}, subscribed: map[string]bool{}, currentVersions: map[string]string{}, ignoreTerms: map[string][]string{}, debianRelease: map[string]string{}, hostsByProduct: map[string][]HostImpact{}}
	products, err := app.FindRecordsByFilter("products", "enabled = true && (owner = '' || owner = {:user})", "", 500, 0, dbx.Params{"user": userID})
	if err != nil {
		return nil, err
	}
	for _, product := range products {
		access.products[product.Id] = product
	}
	subscriptions, err := app.FindRecordsByFilter("subscriptions", "user = {:user} && enabled = true", "", 1000, 0, dbx.Params{"user": userID})
	if err != nil {
		return nil, err
	}
	for _, subscription := range subscriptions {
		productID := subscription.GetString("product")
		if access.products[productID] != nil {
			access.productIDs[productID] = true
			access.subscribed[productID] = true
			access.currentVersions[productID] = subscription.GetString("current_version")
			access.ignoreTerms[productID] = parseIgnoreTerms(subscription.GetString("ignore_terms"))
			access.debianRelease[productID] = subscription.GetString("debian_release")
		}
	}
	access.hosts, err = app.FindRecordsByFilter("hosts", "user = {:user}", "-last_import", 500, 0, dbx.Params{"user": userID})
	if err != nil {
		return nil, err
	}
	for _, host := range access.hosts {
		packages, err := app.FindRecordsByFilter("host_packages", "host = {:host}", "", 5000, 0, dbx.Params{"host": host.Id})
		if err != nil {
			return nil, err
		}
		for _, item := range packages {
			productID := item.GetString("matched_product")
			if productID == "" || access.products[productID] == nil {
				continue
			}
			access.productIDs[productID] = true
			access.hostsByProduct[productID] = append(access.hostsByProduct[productID], HostImpact{
				HostID:              host.Id,
				DisplayName:         host.GetString("display_name"),
				InstalledVersion:    item.GetString("installed_version"),
				Affected:            item.GetBool("affected"),
				ApplicabilityStatus: item.GetString("applicability_status"),
				ApplicabilityNote:   item.GetString("applicability_note"),
				Confidence:          item.GetString("match_confidence"),
				ReportGenerated:     formatDate(host, "report_generated"),
				LastImport:          formatDate(host, "last_import"),
			})
		}
	}
	return access, nil
}

func (s *Server) handleQueue(e *core.RequestEvent) error {
	access, err := loadUserAccess(s.App, e.Auth.Id)
	if err != nil {
		return s.internalError(e, err)
	}
	states, err := s.App.FindRecordsByFilter("update_states", "user = {:user}", "", 5000, 0, dbx.Params{"user": e.Auth.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	stateByUpdate := map[string]*core.Record{}
	for _, state := range states {
		stateByUpdate[state.GetString("update")] = state
	}
	byID := map[string]*core.Record{}
	for productID := range access.productIDs {
		records, err := s.App.FindRecordsByFilter("updates", "product = {:product}", "-last_seen", 200, 0, dbx.Params{"product": productID})
		if err != nil {
			return s.internalError(e, err)
		}
		for _, record := range records {
			byID[record.Id] = record
		}
	}
	query := e.Request.URL.Query()
	result := make([]map[string]any, 0, len(byID))
	for _, record := range byID {
		product := access.products[record.GetString("product")]
		if product != nil && !baselineAllowsUpdate(access.currentVersions[record.GetString("product")], record.GetString("kind"), record.GetString("target_version"), product.GetString("ecosystem")) {
			continue
		}
		if matchesIgnoreTerms(record.GetString("target_version"), record.GetString("title"), access.ignoreTerms[record.GetString("product")]) {
			continue
		}
		if !matchesDebianRelease(record, access.debianRelease[record.GetString("product")]) {
			continue
		}
		state := stateByUpdate[record.Id]
		item := updateSummaryDTO(record, product, state, access.hostsByProduct[record.GetString("product")])
		if !matchesQueueFilter(item, query) {
			continue
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i]["last_seen"].(string) > result[j]["last_seen"].(string)
	})
	if len(result) > 200 {
		result = result[:200]
	}
	return e.JSON(http.StatusOK, map[string]any{"updates": result, "total": len(result), "sources": s.sourceHealth(), "products": len(access.productIDs)})
}

func matchesQueueFilter(item map[string]any, query map[string][]string) bool {
	value := func(key string) string {
		values := query[key]
		if len(values) == 0 {
			return ""
		}
		return values[0]
	}
	if expected := value("status"); expected != "" && item["status"] != expected {
		return false
	}
	if expected := value("severity"); expected != "" && item["severity"] != expected {
		return false
	}
	product := item["product"].(map[string]any)
	if expected := value("product"); expected != "" && product["id"] != expected {
		return false
	}
	if expected := value("inventory"); expected != "" {
		impacts := item["inventory"].([]HostImpact)
		switch expected {
		case "affected":
			found := false
			for _, impact := range impacts {
				found = found || impact.Affected
			}
			if !found {
				return false
			}
		case "matched":
			if len(impacts) == 0 {
				return false
			}
		case "none":
			if len(impacts) != 0 {
				return false
			}
		}
	}
	evidence := item["evidence"].([]Evidence)
	if expected := value("source"); expected != "" {
		found := false
		for _, item := range evidence {
			found = found || item.Source == expected
		}
		if !found {
			return false
		}
	}
	if expected := strings.ToLower(strings.TrimSpace(value("q"))); expected != "" {
		haystack := strings.ToLower(strings.Join([]string{
			item["title"].(string), product["name"].(string), item["previous_version"].(string), item["target_version"].(string),
		}, " "))
		for _, item := range evidence {
			haystack += " " + strings.ToLower(item.SourceID+" "+item.Title+" "+item.Summary)
		}
		if !strings.Contains(haystack, expected) {
			return false
		}
	}
	return true
}

func updateSummaryDTO(record *core.Record, product *core.Record, state *core.Record, impacts []HostImpact) map[string]any {
	status := string(updates.ToCheck)
	note := ""
	updated := ""
	if state != nil {
		status = state.GetString("status")
		note = state.GetString("note")
		updated = formatDate(state, "updated_time")
	}
	productDTO := map[string]any{"id": "", "name": "Unknown product", "vendor": "", "ecosystem": "semver"}
	if product != nil {
		productDTO["id"] = product.Id
		productDTO["name"] = product.GetString("name")
		productDTO["vendor"] = product.GetString("vendor")
		productDTO["ecosystem"] = product.GetString("ecosystem")
	}
	if impacts == nil {
		impacts = []HostImpact{}
	}
	return map[string]any{
		"id":               record.Id,
		"product":          productDTO,
		"title":            record.GetString("title"),
		"previous_version": record.GetString("previous_version"),
		"target_version":   record.GetString("target_version"),
		"kind":             record.GetString("kind"),
		"severity":         record.GetString("severity"),
		"first_seen":       formatDate(record, "first_seen"),
		"last_seen":        formatDate(record, "last_seen"),
		"status":           status,
		"note":             note,
		"status_updated":   updated,
		"evidence":         evidenceFromRecord(record),
		"inventory":        impacts,
	}
}

func (s *Server) authorizedUpdate(e *core.RequestEvent) (*core.Record, *userAccess, error) {
	access, err := loadUserAccess(s.App, e.Auth.Id)
	if err != nil {
		return nil, nil, err
	}
	record, err := s.App.FindRecordById("updates", e.Request.PathValue("id"))
	if err != nil || !access.productIDs[record.GetString("product")] {
		return nil, access, err
	}
	return record, access, nil
}

func (s *Server) handleUpdateDetail(e *core.RequestEvent) error {
	record, access, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || record == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	state, err := s.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": e.Auth.Id, "update": record.Id})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return s.internalError(e, err)
	}
	summary := updateSummaryDTO(record, access.products[record.GetString("product")], state, access.hostsByProduct[record.GetString("product")])
	result := map[string]any{"update": summary, "release": nil, "vulnerabilities": []any{}, "debian": []any{}, "assessment": nil, "history": []any{}}
	if releaseID := record.GetString("related_release"); releaseID != "" {
		release, err := s.App.FindRecordById("releases", releaseID)
		if err == nil {
			result["release"] = releaseDTO(release)
		}
	}
	links, err := s.App.FindRecordsByFilter("update_vulnerabilities", "update = {:update}", "", 200, 0, dbx.Params{"update": record.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	vulnerabilities := make([]map[string]any, 0, len(links))
	for _, link := range links {
		vulnerability, err := s.App.FindRecordById("vulnerabilities", link.GetString("vulnerability"))
		if err != nil {
			continue
		}
		item := vulnerabilityDTO(vulnerability)
		item["confidence"] = link.GetString("confidence")
		item["source_reference"] = link.GetString("source_reference")
		vulnerabilities = append(vulnerabilities, item)
	}
	result["vulnerabilities"] = vulnerabilities
	debian, err := s.App.FindRecordsByFilter("debian_findings", "update = {:update}", "-source_time", 200, 0, dbx.Params{"update": record.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	debianDTOs := make([]map[string]any, 0, len(debian))
	for _, finding := range debian {
		debianDTOs = append(debianDTOs, debianFindingDTO(finding))
	}
	result["debian"] = debianDTOs
	assessments, err := s.App.FindRecordsByFilter("ai_assessments", "update = {:update}", "-timestamp", 1, 0, dbx.Params{"update": record.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	if len(assessments) > 0 {
		result["assessment"] = assessmentDTO(assessments[0])
	}
	history, err := s.App.FindRecordsByFilter("status_history", "user = {:user} && update = {:update}", "-timestamp", 100, 0, dbx.Params{"user": e.Auth.Id, "update": record.Id})
	if err != nil {
		return s.internalError(e, err)
	}
	historyDTOs := make([]map[string]any, 0, len(history))
	for _, item := range history {
		historyDTOs = append(historyDTOs, map[string]any{
			"id": item.Id, "previous_status": item.GetString("previous_status"), "new_status": item.GetString("new_status"),
			"note": item.GetString("note"), "timestamp": formatDate(item, "timestamp"),
		})
	}
	result["history"] = historyDTOs
	return e.JSON(http.StatusOK, result)
}

func releaseDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "source": record.GetString("source"), "source_id": record.GetString("source_id"),
		"tag": record.GetString("tag"), "normalized_version": record.GetString("normalized_version"),
		"title": record.GetString("title"), "notes": record.GetString("notes"), "published": formatDate(record, "published"),
		"prerelease": record.GetBool("prerelease"), "draft": record.GetBool("draft"), "url": record.GetString("url"),
		"payload_hash": record.GetString("payload_hash"),
	}
}

func vulnerabilityDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "cve_id": record.GetString("cve_id"), "summary": record.GetString("summary"),
		"published": formatDate(record, "published"), "modified": formatDate(record, "modified"),
		"cvss_version": record.GetString("cvss_version"), "cvss_vector": record.GetString("cvss_vector"),
		"cvss_score": record.GetFloat("cvss_score"), "severity": record.GetString("severity"),
		"references": exportedField(record, "references"), "source": record.GetString("source"), "source_url": record.GetString("source_url"),
	}
}

func debianFindingDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "finding_id": record.GetString("finding_id"), "cve_id": record.GetString("cve_id"), "dsa_id": record.GetString("dsa_id"),
		"description": record.GetString("description"), "release": record.GetString("release_name"), "status": record.GetString("status"),
		"urgency": record.GetString("urgency"), "repositories": exportedField(record, "repositories"),
		"fixed_version": record.GetString("fixed_version"), "fixed_version_zero": record.GetBool("fixed_version_zero"),
		"tracker_url": record.GetString("tracker_url"), "source_url": record.GetString("source_url"), "source_time": formatDate(record, "source_time"),
		"payload_hash": record.GetString("payload_hash"),
	}
}

func assessmentDTO(record *core.Record) map[string]any {
	return map[string]any{
		"id": record.Id, "model": record.GetString("model"), "prompt_version": record.GetString("prompt_version"),
		"input_hash": record.GetString("input_hash"), "urgency": record.GetString("urgency"), "confidence": record.GetString("confidence"),
		"rationale": record.GetString("rationale"), "recommended_action": record.GetString("recommended_action"),
		"evidence_refs": exportedField(record, "evidence_refs"), "timestamp": formatDate(record, "timestamp"),
		"label": "AI analysis", "advisory": true,
	}
}

func (s *Server) handleUpdateState(e *core.RequestEvent) error {
	record, access, err := s.authorizedUpdate(e)
	if errors.Is(err, sql.ErrNoRows) || record == nil {
		return e.NotFoundError("Update not found.", nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := e.BindBody(&body); err != nil {
		return e.BadRequestError("Invalid decision.", nil)
	}
	var state *core.Record
	err = s.App.RunInTransaction(func(txApp core.App) error {
		var err error
		state, err = applyUpdateState(txApp, e.Auth.Id, record, body.Status, body.Note)
		return err
	})
	var decision *decisionError
	if errors.As(err, &decision) {
		return e.BadRequestError(decision.message, nil)
	}
	if err != nil {
		return s.internalError(e, err)
	}
	return e.JSON(http.StatusOK, updateSummaryDTO(record, access.products[record.GetString("product")], state, access.hostsByProduct[record.GetString("product")]))
}

func applyUpdateState(txApp core.App, userID string, record *core.Record, status, note string) (*core.Record, error) {
	current, err := txApp.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": userID, "update": record.Id})
	if errors.Is(err, sql.ErrNoRows) {
		current = core.NewRecord(mustCollection(txApp, "update_states"))
		current.Set("user", userID)
		current.Set("update", record.Id)
		current.Set("status", string(updates.ToCheck))
	} else if err != nil {
		return nil, err
	}
	previous := current.GetString("status")
	note = strings.TrimSpace(note)
	if status == string(updates.WontDo) && note == "" && previous == string(updates.WontDo) {
		note = current.GetString("note")
	}
	note, err = updates.ValidateTransition(previous, status, note)
	if err != nil {
		return nil, &decisionError{message: err.Error()}
	}
	now := mustDateTime(time.Now().UTC())
	current.Set("status", status)
	current.Set("note", note)
	current.Set("updated_time", now)
	if err := txApp.Save(current); err != nil {
		return nil, err
	}
	history := core.NewRecord(mustCollection(txApp, "status_history"))
	history.Set("user", userID)
	history.Set("update", record.Id)
	history.Set("previous_status", previous)
	history.Set("new_status", status)
	history.Set("note", note)
	history.Set("timestamp", now)
	if err := txApp.Save(history); err != nil {
		return nil, err
	}
	return current, nil
}

type decisionError struct {
	message string
}

func (e *decisionError) Error() string { return e.message }
